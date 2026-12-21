package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/asheshgoplani/agent-deck/internal/session"
)

// handleSessionRefreshStack runs a session's stack_provider again and caches
// the result (stack_provider.go). Use it after the provider's stack changed,
// for example after installing a plugin; the running agent only picks the
// change up on its next restart.
func handleSessionRefreshStack(profile string, args []string) {
	fs := flag.NewFlagSet("session refresh-stack", flag.ContinueOnError)
	jsonOutput := fs.Bool("json", false, "Output as JSON")
	quiet := fs.Bool("quiet", false, "Minimal output")
	quietShort := fs.Bool("q", false, "Minimal output (short)")

	fs.Usage = func() {
		fmt.Println("Usage: agent-deck session refresh-stack <session>")
		fmt.Println()
		fmt.Println("Run the session tool's stack_provider again and cache what it reports.")
		fmt.Println("agent-deck already runs it at every start and restart.")
		fmt.Println()
		fmt.Println("Options:")
		fs.PrintDefaults()
		fmt.Println()
		fmt.Println("Examples:")
		fmt.Println("  agent-deck session refresh-stack my-session")
		fmt.Println("  agent-deck session refresh-stack my-session --json")
	}

	if err := parseCLIFlags(fs, normalizeArgs(fs, args)); err != nil {
		exitCLI(1)
	}
	if fs.NArg() < 1 {
		fs.Usage()
		exitCLI(1)
	}

	out := NewCLIOutput(*jsonOutput, *quiet || *quietShort)

	storage, instances, groupsData, err := loadSessionData(profile)
	if err != nil {
		out.Error(err.Error(), ErrCodeNotFound)
		exitCLI(1)
	}
	inst, errMsg, errCode := ResolveSession(fs.Arg(0), instances)
	if inst == nil {
		out.Error(errMsg, errCode)
		exitCLI(2)
		return
	}
	if !inst.HasStackProvider() {
		out.Error(fmt.Sprintf("session %q has no stack_provider for tool %q", inst.Title, inst.Tool), ErrCodeInvalidOperation)
		exitCLI(1)
		return
	}

	stack := inst.RefreshProviderStack()

	groupTree := session.NewGroupTreeWithGroups(instances, groupsData)
	if err := storage.SaveWithGroups(instances, groupTree); err != nil {
		out.Error(fmt.Sprintf("failed to save: %v", err), ErrCodeInvalidOperation)
		exitCLI(1)
	}

	var sb strings.Builder
	writeStackLines(&sb, stack)
	out.Print(sb.String(), map[string]interface{}{
		"success":       stack.Error == "",
		"session_id":    inst.ID,
		"session_title": inst.Title,
		"stack":         stack,
	})
	if stack.Error != "" {
		exitCLI(1)
	}
}
