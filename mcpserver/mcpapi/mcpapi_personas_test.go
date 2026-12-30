// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakePersonas keeps the spec the tool sent and answers with it.
type fakePersonas struct {
	controlplanev1.UnimplementedPersonasServer
	mu   sync.Mutex
	spec *controlplanev1.PersonaSpec
}

func (f *fakePersonas) CreatePersona(_ context.Context, r *controlplanev1.CreatePersonaRequest) (*controlplanev1.Persona, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.spec = r.GetSpec()
	if r.GetSpec().GetName() == "taken" {
		return nil, status.Error(codes.Aborted, "a persona with that name or identity already exists")
	}
	return &controlplanev1.Persona{Id: "p1", Name: r.GetSpec().GetName(), Traits: r.GetSpec().GetTraits(), Speech: r.GetSpec().GetSpeech(), Version: 1}, nil
}

func TestPersonaToolsCarryTraitsAndSpeechAndNeedOnlyAName(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	call := func(arguments map[string]any) (*mcp.CallToolResult, *controlplanev1.PersonaSpec) {
		t.Helper()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: AuthoringToolForMethod["Personas/CreatePersona"], Arguments: arguments})
		if err != nil {
			t.Fatalf("create persona: %v", err)
		}
		if result.IsError {
			t.Fatalf("create persona: %+v", result.Content[0])
		}
		h.personas.mu.Lock()
		defer h.personas.mu.Unlock()
		return result, h.personas.spec
	}

	result, spec := call(map[string]any{
		"account_id": "a1", "name": "caller", "traits": []any{"curt"},
		"speech": map[string]any{"style": "hesitant", "fillers": []any{"um"}, "self_corrections": []any{"no, wait"}, "pause_ms": 250, "rate": 0.5},
	})
	speech := spec.GetSpeech()
	if !slices.Equal(spec.GetTraits(), []string{"curt"}) || speech.GetStyle() != "hesitant" || !slices.Equal(speech.GetFillers(), []string{"um"}) ||
		!slices.Equal(speech.GetSelfCorrections(), []string{"no, wait"}) || speech.GetPauseMs() != 250 || speech.GetRate() != 0.5 {
		t.Fatalf("spec sent = %v", spec)
	}
	out := fmt.Sprint(result.StructuredContent)
	for _, want := range []string{"curt", "hesitant", "um", "no, wait", "250", "0.5"} {
		if !strings.Contains(out, want) {
			t.Fatalf("the result lacks %q: %s", want, out)
		}
	}

	if _, spec := call(map[string]any{"account_id": "a1", "name": "bare"}); spec.GetTone() != "" || spec.GetSpeech() != nil || len(spec.GetTraits()) != 0 {
		t.Fatalf("a name only spec = %v", spec)
	}
}

// The service's conflict for a taken persona name (#675) reaches the caller of create_persona as a tool error with its
// code and text. The service is a fake here; the conflict itself is tested in runtime/controlplane/testfixtures.
func TestCreatePersonaShowsTheNameConflict(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      AuthoringToolForMethod["Personas/CreatePersona"],
		Arguments: map[string]any{"account_id": "a1", "name": "taken"},
	})
	if err != nil {
		t.Fatalf("create persona: %v", err)
	}
	if !result.IsError {
		t.Fatal("a taken name must be a tool error")
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(text.Text, "Aborted") || !strings.Contains(text.Text, "a persona with that name or identity already exists") {
		t.Fatalf("refusal = %+v, want Aborted with the conflict text", result.Content[0])
	}
}
