package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Tests for the hand-off: a session whose tool has a stack_provider gets no
// MCP, skill or plugin writes from agent-deck (garbas/flox-deck#2).

const handoffConfig = `
[claude]
stack_provider = "printf '{\"plugins\":[]}'"

[mcps.memory]
command = "echo"

[groups."work".claude]
skills = ["store/alpha"]
mcps = ["memory"]
`

func TestRefuseIfStackProviderManaged(t *testing.T) {
	withIsolatedHomeAndConfig(t, handoffConfig)

	managed := NewInstanceWithGroupAndTool("s", t.TempDir(), "work", "claude")
	err := managed.RefuseIfStackProviderManaged()
	if !errors.Is(err, ErrStackProviderManaged) {
		t.Fatalf("claude session: err = %v, want ErrStackProviderManaged", err)
	}
	if !strings.Contains(err.Error(), "managed by stack provider") {
		t.Fatalf("message %q does not say it is managed by the stack provider", err)
	}

	unmanaged := NewInstanceWithGroupAndTool("s", t.TempDir(), "work", "codex")
	if err := unmanaged.RefuseIfStackProviderManaged(); err != nil {
		t.Fatalf("codex session without provider refused: %v", err)
	}

	var nilInst *Instance
	if err := nilInst.RefuseIfStackProviderManaged(); err != nil {
		t.Fatalf("nil instance refused: %v", err)
	}
}

func TestStackProviderHandoff_MCPWritersRefuse(t *testing.T) {
	withIsolatedHomeAndConfig(t, handoffConfig)
	project := t.TempDir()
	inst := NewInstanceWithGroupAndTool("s", project, "work", "claude")

	if err := inst.WriteLocalMCPConfig([]string{"memory"}); !errors.Is(err, ErrStackProviderManaged) {
		t.Fatalf("WriteLocalMCPConfig err = %v, want ErrStackProviderManaged", err)
	}
	if err := inst.WriteGlobalMCPConfig([]string{"memory"}); !errors.Is(err, ErrStackProviderManaged) {
		t.Fatalf("WriteGlobalMCPConfig err = %v, want ErrStackProviderManaged", err)
	}
	if _, err := os.Stat(filepath.Join(project, ".mcp.json")); !os.IsNotExist(err) {
		t.Fatalf(".mcp.json was written (stat err = %v)", err)
	}
}

func TestStackProviderHandoff_LoadoutSkipped(t *testing.T) {
	tmpHome := withIsolatedHomeAndConfig(t, handoffConfig)
	setupLoadoutStore(t, tmpHome)
	project := t.TempDir()
	inst := NewInstanceWithGroupAndTool("s", project, "work/sub", "claude")

	if warnings := ApplyConfiguredLoadout(inst); len(warnings) != 0 {
		t.Fatalf("warnings: %v", warnings)
	}
	for _, p := range []string{
		filepath.Join(project, ".claude", "skills", "alpha"),
		filepath.Join(project, ".agent-deck", "skills.toml"),
		filepath.Join(project, ".mcp.json"),
	} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("loadout wrote %s for a provider session (lstat err = %v)", p, err)
		}
	}
}

func TestStackProviderHandoff_RestartMCPRegenSkipped(t *testing.T) {
	withIsolatedHomeAndConfig(t, handoffConfig)
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, ".mcp.json"), []byte(`{"mcpServers":{"memory":{"command":"echo"}}}`), 0o600); err != nil {
		t.Fatalf("seed .mcp.json: %v", err)
	}
	before, _ := os.ReadFile(filepath.Join(project, ".mcp.json"))
	inst := NewInstanceWithGroupAndTool("s", project, "work", "claude")

	if err := inst.regenerateMCPConfig(); err != nil {
		t.Fatalf("regenerateMCPConfig: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(project, ".mcp.json"))
	if string(after) != string(before) {
		t.Fatalf(".mcp.json rewritten:\nbefore %s\nafter  %s", before, after)
	}
}

func TestStackProviderHandoff_PluginsFieldRefused(t *testing.T) {
	withIsolatedHomeAndConfig(t, handoffConfig)
	inst := NewInstanceWithGroupAndTool("s", t.TempDir(), "work", "claude")

	_, _, err := SetField(inst, FieldPlugins, "anything", nil)
	if err == nil || !strings.Contains(err.Error(), "managed by stack provider") {
		t.Fatalf("SetField(plugins) err = %v, want a stack provider refusal", err)
	}
	if len(inst.Plugins) != 0 {
		t.Fatalf("plugins changed: %v", inst.Plugins)
	}
}
