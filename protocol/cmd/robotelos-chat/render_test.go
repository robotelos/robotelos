// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

func event(t *testing.T, typ string, content any) protocol.Event {
	t.Helper()
	const sender = "par_agent"
	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	return protocol.Event{Type: typ, Sender: sender, Content: raw}
}

func TestMessagesAreShown(t *testing.T) {
	line, ok := renderEvent(event(t, protocol.TypeMessage, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("hello")}}))
	if !ok || line != "[par_agent] hello" {
		t.Fatalf("got %q %v", line, ok)
	}
}

// The quickstart asks for a command that needs approval. Only an obligation and a surface
// are emitted, and the terminal must show the approval, not stay silent after the user's message.
func TestOpenApprovalIsShownAsItsPrompt(t *testing.T) {
	oc := protocol.ObligationContent{
		Kind: "approval", Version: 1, Status: protocol.ObligationOpen,
		Prompt: []protocol.Part{protocol.TextPart("Run ls -la?")},
		Target: &protocol.ObligationTarget{Summary: "run ls -la"},
	}
	line, ok := renderEvent(event(t, protocol.TypeObligation, oc))
	if !ok || !strings.Contains(line, "approval requested") || !strings.Contains(line, "Run ls -la?") {
		t.Fatalf("an open approval must be shown with its prompt, got %q %v", line, ok)
	}
}

func TestOpenApprovalWithoutPromptUsesItsSummary(t *testing.T) {
	oc := protocol.ObligationContent{
		Kind: "approval", Status: protocol.ObligationOpen,
		Target: &protocol.ObligationTarget{Summary: "delete the report"},
	}
	line, ok := renderEvent(event(t, protocol.TypeObligation, oc))
	if !ok || !strings.Contains(line, "delete the report") {
		t.Fatalf("got %q %v", line, ok)
	}
}

func TestResolvedObligationsAndSurfacesAreNotRepeated(t *testing.T) {
	done := protocol.ObligationContent{
		Kind: "approval", Status: protocol.ObligationAnswered,
		Prompt: []protocol.Part{protocol.TextPart("Run ls -la?")},
	}
	if line, ok := renderEvent(event(t, protocol.TypeObligation, done)); ok {
		t.Fatalf("a resolved approval is not a prompt, got %q", line)
	}
	if line, ok := renderEvent(event(t, protocol.TypeSurface, map[string]any{"format": "a2ui/1.0"})); ok {
		t.Fatalf("the surface duplicates the obligation, got %q", line)
	}
}
