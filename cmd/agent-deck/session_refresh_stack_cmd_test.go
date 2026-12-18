package main

import (
	"strings"
	"testing"
	"time"

	"github.com/asheshgoplani/agent-deck/internal/session"
)

func TestWriteStackLines(t *testing.T) {
	var sb strings.Builder
	writeStackLines(&sb, &session.ProviderStack{
		Provider:   "prov",
		ResolvedAt: time.Now(),
		Plugins:    []session.StackPlugin{{Name: "a", Version: "1", Skills: []string{"x"}}},
	})
	want := "Stack:   1 plugins, 1 skills, 0 MCPs (managed by prov)\n         a 1  skills: x\n"
	if sb.String() != want {
		t.Fatalf("got %q, want %q", sb.String(), want)
	}

	sb.Reset()
	writeStackLines(&sb, &session.ProviderStack{Provider: "prov", Error: "boom"})
	if sb.String() != "Stack:   unknown: boom (managed by prov)\n" {
		t.Fatalf("error stack: %q", sb.String())
	}
}
