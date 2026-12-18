package session

import (
	"reflect"
	"testing"
	"time"
)

func TestProviderStackStatusAndPluginLines(t *testing.T) {
	resolved := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		stack     *ProviderStack
		wantState string
		wantLines []string
	}{
		{name: "nil", stack: nil, wantState: "", wantLines: nil},
		{
			name:      "not resolved",
			stack:     &ProviderStack{Provider: "p"},
			wantState: "not resolved yet",
			wantLines: []string{},
		},
		{
			name:      "error wins",
			stack:     &ProviderStack{Provider: "p", ResolvedAt: resolved, Error: "broken env"},
			wantState: "unknown: broken env",
			wantLines: []string{},
		},
		{
			name: "resolved",
			stack: &ProviderStack{Provider: "p", ResolvedAt: resolved, Plugins: []StackPlugin{
				{Name: "superpowers", Version: "5.1.0", Skills: []string{"brainstorming", "writing-plans"}},
				{Name: "hm", MCPs: []StackMCP{{Name: "homeassistant"}, {Name: "kitchenowl"}}},
				{Name: "bare"},
			}},
			wantState: "3 plugins, 2 skills, 2 MCPs",
			wantLines: []string{
				"superpowers 5.1.0  skills: brainstorming, writing-plans",
				"hm  mcps: homeassistant, kitchenowl",
				"bare",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.stack.Status(); got != tt.wantState {
				t.Errorf("Status() = %q, want %q", got, tt.wantState)
			}
			if got := tt.stack.PluginLines(); !reflect.DeepEqual(got, tt.wantLines) {
				t.Errorf("PluginLines() = %#v, want %#v", got, tt.wantLines)
			}
		})
	}
}

func TestStackForDisplay(t *testing.T) {
	withIsolatedHomeAndConfig(t, `
[claude]
stack_provider = "my-provider"
`)
	fresh := NewInstanceWithGroupAndTool("s", t.TempDir(), "", "claude")
	got := fresh.StackForDisplay()
	if got == nil || got.Provider != "my-provider" || !got.ResolvedAt.IsZero() {
		t.Fatalf("unresolved provider session: %+v", got)
	}

	cached := &ProviderStack{Provider: "my-provider", ResolvedAt: time.Now()}
	fresh.ProviderStack = cached
	if fresh.StackForDisplay() != cached {
		t.Fatal("cached stack not preferred")
	}

	none := NewInstanceWithGroupAndTool("s", t.TempDir(), "", "codex")
	if got := none.StackForDisplay(); got != nil {
		t.Fatalf("session without provider shows %+v", got)
	}
}
