package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/asheshgoplani/agent-deck/internal/session"
)

// providerStackRefreshedMsg reports a finished stack_provider run started
// from the TUI (hotkeyRefreshStack).
type providerStackRefreshedMsg struct {
	sessionID string
	stack     *session.ProviderStack
}

// refreshProviderStack runs the session's stack_provider off the UI
// goroutine. The instance is looked up again by id when the command runs,
// because a storage reload can replace the pointer in the meantime.
func (h *Home) refreshProviderStack(inst *session.Instance) tea.Cmd {
	id := inst.ID
	return func() tea.Msg {
		h.instancesMu.RLock()
		current := h.instanceByID[id]
		h.instancesMu.RUnlock()
		if current == nil {
			return providerStackRefreshedMsg{sessionID: id}
		}
		return providerStackRefreshedMsg{sessionID: id, stack: current.RefreshProviderStack()}
	}
}

// handleProviderStackRefreshed saves the refreshed stack and reports it in
// the footer.
func (h *Home) handleProviderStackRefreshed(msg providerStackRefreshedMsg) {
	if msg.stack == nil {
		h.setError(fmt.Errorf("refreshing stack: session no longer exists"))
		return
	}
	h.saveInstances()
	if msg.stack.Error != "" {
		h.setError(fmt.Errorf("stack %s", msg.stack.Status()))
		return
	}
	h.setNotice("Stack refreshed: %s", msg.stack.Status())
}

// stackManagedHint is the footer text shown instead of opening the MCP,
// skill or plugin dialog for a session whose stack a provider owns.
func (h *Home) stackManagedHint(err error) error {
	hint := "the preview pane lists them"
	if key := h.actionKey(hotkeyRefreshStack); key != "" {
		hint += "; " + key + " refreshes"
	}
	return fmt.Errorf("%w (%s)", err, hint)
}

// renderProviderStackLines writes the session's cached provider stack into
// the preview pane, dimmed: it is shown, not managed, by agent-deck. Each
// line is cut to width display cells.
func renderProviderStackLines(b *strings.Builder, stack *session.ProviderStack, width int) {
	if stack == nil {
		return
	}
	labelStyle := lipgloss.NewStyle().Foreground(ColorText)
	dim := lipgloss.NewStyle().Foreground(ColorTextDim)
	if stack.Error != "" {
		dim = lipgloss.NewStyle().Foreground(ColorYellow)
	}
	const label = "Stack:   "
	status := stack.Status() + " · managed by " + stack.Provider
	b.WriteString(labelStyle.Render(label))
	b.WriteString(dim.Render(truncateDisplay(status, max(width-len(label), 1), "…")))
	b.WriteString("\n")
	const indent = "         "
	for _, line := range stack.PluginLines() {
		b.WriteString(indent)
		b.WriteString(dim.Render(truncateDisplay(line, max(width-len(indent), 1), "…")))
		b.WriteString("\n")
	}
}
