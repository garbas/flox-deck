package session

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseStackProviderOutput(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    []StackPlugin
		wantErr string
	}{
		{
			name: "valid",
			in: `{"plugins":[{"name":"superpowers","version":"5.1.0","source":"flox",
				"skills":["brainstorming"],"mcps":[{"name":"kitchenowl","transport":"stdio"}]}]}`,
			want: []StackPlugin{{
				Name: "superpowers", Version: "5.1.0", Source: "flox",
				Skills: []string{"brainstorming"},
				MCPs:   []StackMCP{{Name: "kitchenowl", Transport: "stdio"}},
			}},
		},
		{
			name: "unknown fields are ignored",
			in:   `{"agent":"claude","plugins":[{"name":"hm","path":"/x","skills":[]}]}`,
			want: []StackPlugin{{Name: "hm", Skills: []string{}}},
		},
		{name: "no plugins", in: `{"plugins":[]}`, want: []StackPlugin{}},
		{name: "bad json", in: `not json`, wantErr: "parsing stack provider output"},
		{name: "plugin without name", in: `{"plugins":[{"version":"1"}]}`, wantErr: "plugin 0 has no name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseStackProviderOutput([]byte(tt.in))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			gotJSON, _ := json.Marshal(got)
			wantJSON, _ := json.Marshal(tt.want)
			if string(gotJSON) != string(wantJSON) {
				t.Fatalf("got %s, want %s", gotJSON, wantJSON)
			}
		})
	}
}

func TestRunStackProvider(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name        string
		command     string
		timeout     time.Duration
		wantPlugins int
		wantErr     string
	}{
		{
			name:        "valid output",
			command:     `printf '{"plugins":[{"name":"a"},{"name":"b"}]}'`,
			timeout:     5 * time.Second,
			wantPlugins: 2,
		},
		{
			name:        "runs in the project dir",
			command:     `test "$(pwd -P)" = "$(cd ` + dir + ` && pwd -P)" && printf '{"plugins":[{"name":"here"}]}'`,
			timeout:     5 * time.Second,
			wantPlugins: 1,
		},
		{
			name:    "bad json",
			command: `echo nope`,
			timeout: 5 * time.Second,
			wantErr: "parsing stack provider output",
		},
		{
			name:    "non-zero exit reports first stderr line",
			command: `printf '\nbroken env\nsecond line\n' >&2; exit 3`,
			timeout: 5 * time.Second,
			wantErr: "broken env",
		},
		{
			name:    "non-zero exit without stderr",
			command: `exit 4`,
			timeout: 5 * time.Second,
			wantErr: "running stack provider",
		},
		{
			name:    "missing command",
			command: `definitely-not-a-stack-provider-cmd`,
			timeout: 5 * time.Second,
			wantErr: "not found",
		},
		{
			name:    "timeout",
			command: `sleep 10`,
			timeout: 200 * time.Millisecond,
			wantErr: "timed out",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			got := RunStackProvider(context.Background(), tt.command, dir, tt.timeout)
			if got == nil {
				t.Fatal("RunStackProvider returned nil")
			}
			if elapsed := time.Since(start); elapsed > tt.timeout+3*time.Second {
				t.Fatalf("took %s, timeout was %s", elapsed, tt.timeout)
			}
			if got.Provider != tt.command {
				t.Errorf("Provider = %q, want %q", got.Provider, tt.command)
			}
			if got.ResolvedAt.IsZero() {
				t.Error("ResolvedAt not set")
			}
			if tt.wantErr != "" {
				if !strings.Contains(got.Error, tt.wantErr) {
					t.Fatalf("Error = %q, want containing %q", got.Error, tt.wantErr)
				}
				if len(got.Plugins) != 0 {
					t.Fatalf("failed run kept plugins: %+v", got.Plugins)
				}
				return
			}
			if got.Error != "" {
				t.Fatalf("unexpected Error %q", got.Error)
			}
			if len(got.Plugins) != tt.wantPlugins {
				t.Fatalf("got %d plugins, want %d", len(got.Plugins), tt.wantPlugins)
			}
		})
	}
}

func TestInstanceStackProviderResolution(t *testing.T) {
	cfg := &UserConfig{
		Claude: ClaudeSettings{StackProvider: "claude-provider"},
		Tools: map[string]ToolDef{
			"mytool":  {Command: "mytool", StackProvider: "tool-provider"},
			"plain":   {Command: "plain"},
			"wrapped": {Command: "wrapped", CompatibleWith: "claude"},
		},
	}
	tests := []struct {
		tool string
		want string
	}{
		{tool: "claude", want: "claude-provider"},
		{tool: "mytool", want: "tool-provider"},
		{tool: "wrapped", want: "claude-provider"},
		{tool: "plain", want: ""},
		{tool: "codex", want: ""},
	}
	if got := (&Instance{Tool: "claude"}).stackProviderFrom(nil); got != "" {
		t.Fatalf("nil config resolved %q", got)
	}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			inst := &Instance{Tool: tt.tool}
			if got := inst.stackProviderFrom(cfg); got != tt.want {
				t.Fatalf("stackProviderFrom() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRefreshProviderStackCachesResult(t *testing.T) {
	inst := &Instance{Tool: "claude", ProjectPath: t.TempDir()}
	if inst.GetProviderStack() != nil {
		t.Fatal("stack cached before first run")
	}
	got := inst.refreshProviderStackWith(`printf '{"plugins":[{"name":"p","skills":["s"]}]}'`)
	if got == nil || got.Error != "" || len(got.Plugins) != 1 || got.Plugins[0].Name != "p" {
		t.Fatalf("RefreshProviderStack() = %+v", got)
	}
	if inst.GetProviderStack() != got {
		t.Fatal("result not cached on the instance")
	}

	noProvider := &Instance{Tool: "codex", ProjectPath: t.TempDir()}
	if got := noProvider.refreshProviderStackWith(""); got != nil || noProvider.GetProviderStack() != nil {
		t.Fatalf("tool without provider cached %+v", got)
	}
}

func TestProviderStackToolDataRoundTrip(t *testing.T) {
	stack := &ProviderStack{
		Provider:   "p",
		ResolvedAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
		Plugins:    []StackPlugin{{Name: "a", Skills: []string{"x"}, MCPs: []StackMCP{{Name: "m"}}}},
	}
	td := editToolData(json.RawMessage(`{"other":1}`), func(m toolDataFields) bool {
		return applyProviderStack(m, stack)
	})
	got := ReadProviderStackFromToolData(td)
	if got == nil || got.Provider != "p" || !got.ResolvedAt.Equal(stack.ResolvedAt) ||
		len(got.Plugins) != 1 || got.Plugins[0].MCPs[0].Name != "m" {
		t.Fatalf("round trip = %+v", got)
	}
	if !strings.Contains(string(td), `"other":1`) {
		t.Fatalf("sibling key lost: %s", td)
	}

	cleared := editToolData(td, func(m toolDataFields) bool { return applyProviderStack(m, nil) })
	if ReadProviderStackFromToolData(cleared) != nil || strings.Contains(string(cleared), toolDataProviderStackKey) {
		t.Fatalf("nil stack did not clear the key: %s", cleared)
	}

	failed := &ProviderStack{Provider: "p", Error: "boom"}
	td = editToolData(nil, func(m toolDataFields) bool { return applyProviderStack(m, failed) })
	if got := ReadProviderStackFromToolData(td); got == nil || got.Error != "boom" {
		t.Fatalf("failed stack round trip = %+v", got)
	}

	if ReadProviderStackFromToolData(json.RawMessage(`garbage`)) != nil {
		t.Fatal("malformed blob should read as nil")
	}
}

// TestProviderStackSurvivesRowRoundTrip covers the save and both load paths:
// instanceToRow writes the extras key, instanceDataFromRow (fast decode) and
// applyRowToolDataSlow read it back.
func TestProviderStackSurvivesRowRoundTrip(t *testing.T) {
	inst := NewInstance("stack", t.TempDir())
	inst.ProviderStack = &ProviderStack{
		Provider: "p",
		Plugins:  []StackPlugin{{Name: "a", Skills: []string{"x"}}},
	}
	row, err := instanceToRow(inst)
	if err != nil {
		t.Fatalf("instanceToRow: %v", err)
	}
	fast := instanceDataFromRow(row)
	if fast.ProviderStack == nil || fast.ProviderStack.Plugins[0].Name != "a" {
		t.Fatalf("fast path lost the stack: %+v", fast.ProviderStack)
	}
	slow := &InstanceData{}
	applyRowToolDataSlow(slow, row)
	if slow.ProviderStack == nil || slow.ProviderStack.Plugins[0].Skills[0] != "x" {
		t.Fatalf("slow path lost the stack: %+v", slow.ProviderStack)
	}
}
