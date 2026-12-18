package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/asheshgoplani/agent-deck/internal/session"
)

func TestRenderProviderStackLines(t *testing.T) {
	var none strings.Builder
	renderProviderStackLines(&none, nil, 80)
	if none.Len() != 0 {
		t.Fatalf("nil stack rendered %q", none.String())
	}

	stack := &session.ProviderStack{
		Provider:   "flox-agent list --json --agent claude",
		ResolvedAt: time.Now(),
		Plugins: []session.StackPlugin{
			{Name: "superpowers", Skills: []string{"brainstorming"}},
			{Name: "hm", MCPs: []session.StackMCP{{Name: "kitchenowl"}}},
		},
	}
	var b strings.Builder
	renderProviderStackLines(&b, stack, 80)
	lines := strings.Split(strings.TrimRight(ansi.Strip(b.String()), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.HasPrefix(lines[0], "Stack:   2 plugins, 1 skills, 1 MCPs · managed by flox-agent") {
		t.Errorf("status line = %q", lines[0])
	}
	if lines[1] != "         superpowers  skills: brainstorming" || lines[2] != "         hm  mcps: kitchenowl" {
		t.Errorf("plugin lines = %q", lines[1:])
	}

	var narrow strings.Builder
	renderProviderStackLines(&narrow, stack, 30)
	for _, line := range strings.Split(strings.TrimRight(ansi.Strip(narrow.String()), "\n"), "\n") {
		if w := ansi.StringWidth(line); w > 30 {
			t.Errorf("line %q is %d cells wide, limit 30", line, w)
		}
	}

	var failed strings.Builder
	renderProviderStackLines(&failed, &session.ProviderStack{Provider: "p", Error: "broken env"}, 80)
	if got := ansi.Strip(failed.String()); !strings.Contains(got, "unknown: broken env") {
		t.Errorf("error stack rendered %q", got)
	}
}
