// Stack provider: an external command that tells agent-deck which plugins,
// skills and MCP servers a session has.
//
// A tool opts in with `stack_provider` ([claude].stack_provider or
// [tools.X].stack_provider). agent-deck runs the command once per spawn, in
// the session's project directory, and caches the result on the session.
// The provider owns that stack: agent-deck only shows it.
//
// The cached result lives in the tool_data extras zone (key
// "provider_stack"), like instructions_files_persist.go: no SQL migration,
// and the key is deleted when there is nothing to store.
package session

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"github.com/asheshgoplani/agent-deck/internal/childenv"
)

const (
	// toolDataProviderStackKey is the tool_data extras key the cached stack
	// is stored under.
	toolDataProviderStackKey = "provider_stack"

	// stackProviderTimeout bounds one provider run, so a hung provider
	// cannot hold up a spawn.
	stackProviderTimeout = 5 * time.Second
)

// ProviderStack is what a stack provider reported for a session, or why it
// could not report. Exactly one of Plugins and Error is meaningful: a run
// that failed has Error set and no plugins.
type ProviderStack struct {
	// Provider is the command that produced this stack.
	Provider string `json:"provider"`
	// ResolvedAt is when the provider ran. Zero when it has not run yet.
	ResolvedAt time.Time `json:"resolved_at,omitzero"`
	// Plugins is the parsed provider output. Empty when the provider failed.
	Plugins []StackPlugin `json:"plugins,omitempty"`
	// Error is the first line of the failure, empty on success.
	Error string `json:"error,omitempty"`
}

// StackPlugin is one plugin in a provider's output. Providers may print
// extra fields; agent-deck ignores them.
type StackPlugin struct {
	Name    string     `json:"name"`
	Version string     `json:"version,omitempty"`
	Source  string     `json:"source,omitempty"`
	Skills  []string   `json:"skills,omitempty"`
	MCPs    []StackMCP `json:"mcps,omitempty"`
}

// StackMCP is one MCP server a plugin provides.
type StackMCP struct {
	Name      string `json:"name"`
	Transport string `json:"transport,omitempty"`
}

// stackProviderOutput is the schema a provider prints on stdout.
type stackProviderOutput struct {
	Plugins []StackPlugin `json:"plugins"`
}

// ParseStackProviderOutput parses a provider's stdout. Unknown fields are
// ignored; a plugin without a name is an error.
func ParseStackProviderOutput(out []byte) ([]StackPlugin, error) {
	var parsed stackProviderOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, fmt.Errorf("parsing stack provider output: %w", err)
	}
	for idx, p := range parsed.Plugins {
		if strings.TrimSpace(p.Name) == "" {
			return nil, fmt.Errorf("parsing stack provider output: plugin %d has no name", idx)
		}
	}
	return parsed.Plugins, nil
}

// RunStackProvider runs command through `sh -c` in dir and returns what it
// reported. It never returns nil: a failed run (command missing, non-zero
// exit, bad JSON, timeout) returns a stack with Error set.
func RunStackProvider(ctx context.Context, command, dir string, timeout time.Duration) *ProviderStack {
	stack := &ProviderStack{Provider: command, ResolvedAt: time.Now()}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", command) //nolint:gosec // the command is the user's own config value
	cmd.Dir = dir
	cmd.Env = childenv.ForLaunch("")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// Do not wait for grandchildren that keep the pipes open after a kill.
	cmd.WaitDelay = time.Second

	err := cmd.Run()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		stack.Error = fmt.Sprintf("stack provider timed out after %s", timeout)
		return stack
	case err != nil:
		if line := firstLine(stderr.String()); line != "" {
			stack.Error = line
		} else {
			stack.Error = fmt.Sprintf("running stack provider: %v", err)
		}
		return stack
	}

	plugins, perr := ParseStackProviderOutput(stdout.Bytes())
	if perr != nil {
		stack.Error = perr.Error()
		return stack
	}
	stack.Plugins = plugins
	return stack
}

// StackProvider returns the stack_provider command configured for this
// session's tool, or "" when it has none. A [tools.X] entry wins; a
// Claude-compatible session otherwise uses [claude].stack_provider.
func (i *Instance) StackProvider() string {
	config, _ := LoadUserConfig()
	return i.stackProviderFrom(config)
}

// stackProviderFrom resolves the stack_provider for this session's tool
// from config. A nil config has no provider.
func (i *Instance) stackProviderFrom(config *UserConfig) string {
	if config == nil {
		return ""
	}
	if def, ok := config.Tools[i.Tool]; ok {
		if p := strings.TrimSpace(def.StackProvider); p != "" {
			return p
		}
	}
	toolDef := func(name string) *ToolDef {
		if def, ok := config.Tools[name]; ok {
			return &def
		}
		return nil
	}
	if claudeCompatible(i.Tool, toolDef) || instInvokesClaudeBinary(i) {
		return strings.TrimSpace(config.Claude.StackProvider)
	}
	return ""
}

// HasStackProvider reports whether this session's stack is owned by a
// stack provider.
func (i *Instance) HasStackProvider() bool {
	return i.StackProvider() != ""
}

// GetProviderStack returns the cached provider stack, or nil when the
// provider has not run for this session.
func (i *Instance) GetProviderStack() *ProviderStack {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.ProviderStack
}

// ErrStackProviderManaged is returned when agent-deck is asked to change
// the MCPs, skills or plugins of a session whose stack is owned by a stack
// provider. Match it with errors.Is.
var ErrStackProviderManaged = errors.New("managed by stack provider")

// RefuseIfStackProviderManaged returns an error wrapping
// ErrStackProviderManaged when this session's tool has a stack provider,
// nil otherwise.
func (i *Instance) RefuseIfStackProviderManaged() error {
	if i == nil {
		return nil
	}
	if provider := i.StackProvider(); provider != "" {
		return fmt.Errorf("MCPs, skills and plugins of this session are %w %q", ErrStackProviderManaged, provider)
	}
	return nil
}

// RefreshProviderStack runs the session's stack provider and caches the
// result. It is a no-op returning nil when the tool has no provider. A
// failed run is cached too (Error set); it never blocks the caller for more
// than stackProviderTimeout.
func (i *Instance) RefreshProviderStack() *ProviderStack {
	return i.refreshProviderStackWith(i.StackProvider())
}

// refreshProviderStackWith runs provider (a no-op for "") and caches the
// result on the instance.
func (i *Instance) refreshProviderStackWith(provider string) *ProviderStack {
	if provider == "" {
		return nil
	}
	stack := RunStackProvider(context.Background(), provider, i.ProjectPath, stackProviderTimeout)
	if stack.Error != "" {
		sessionLog.Warn("stack_provider_failed",
			slog.String("instance_id", i.ID),
			slog.String("provider", provider),
			slog.String("error", stack.Error))
	}
	i.mu.Lock()
	i.ProviderStack = stack
	i.mu.Unlock()
	return stack
}

// applyProviderStack merges the cached stack into the given tool_data blob,
// removing the key when there is none. Sibling keys are preserved; a stack
// that cannot be encoded leaves the blob unchanged.
func applyProviderStack(m toolDataFields, stack *ProviderStack) bool {
	if stack == nil {
		delete(m, toolDataProviderStackKey)
		return true
	}
	raw, err := json.Marshal(stack)
	if err != nil {
		return false
	}
	m[toolDataProviderStackKey] = raw
	return true
}

// ReadProviderStackFromToolData extracts the cached stack. Returns nil for
// missing, malformed or legacy rows.
func ReadProviderStackFromToolData(td json.RawMessage) *ProviderStack {
	if len(td) == 0 {
		return nil
	}
	var blob struct {
		ProviderStack *ProviderStack `json:"provider_stack"`
	}
	if err := json.Unmarshal(td, &blob); err != nil {
		return nil
	}
	return blob.ProviderStack
}

// StackForDisplay returns what to show for this session's stack: the cached
// stack, or, when the tool has a provider that has not run yet, a stack
// naming only the provider. Nil when there is nothing to show.
func (i *Instance) StackForDisplay() *ProviderStack {
	if stack := i.GetProviderStack(); stack != nil {
		return stack
	}
	if provider := i.StackProvider(); provider != "" {
		return &ProviderStack{Provider: provider}
	}
	return nil
}

// Status is a one-line summary of the stack for humans: "unknown: <error>",
// "not resolved yet" or "<n> plugins, <n> skills, <n> MCPs".
func (s *ProviderStack) Status() string {
	switch {
	case s == nil:
		return ""
	case s.Error != "":
		return "unknown: " + s.Error
	case s.ResolvedAt.IsZero():
		return "not resolved yet"
	}
	skills, mcps := 0, 0
	for _, p := range s.Plugins {
		skills += len(p.Skills)
		mcps += len(p.MCPs)
	}
	return fmt.Sprintf("%d plugins, %d skills, %d MCPs", len(s.Plugins), skills, mcps)
}

// PluginLines renders one line per plugin:
// "<name> <version>  skills: a, b  mcps: x". Empty parts are left out.
func (s *ProviderStack) PluginLines() []string {
	if s == nil {
		return nil
	}
	lines := make([]string, 0, len(s.Plugins))
	for _, p := range s.Plugins {
		var b strings.Builder
		b.WriteString(p.Name)
		if p.Version != "" {
			b.WriteString(" " + p.Version)
		}
		if len(p.Skills) > 0 {
			b.WriteString("  skills: " + strings.Join(p.Skills, ", "))
		}
		if len(p.MCPs) > 0 {
			names := make([]string, 0, len(p.MCPs))
			for _, m := range p.MCPs {
				names = append(names, m.Name)
			}
			b.WriteString("  mcps: " + strings.Join(names, ", "))
		}
		lines = append(lines, b.String())
	}
	return lines
}
