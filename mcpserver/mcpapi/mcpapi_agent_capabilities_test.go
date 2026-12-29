// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"testing"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func TestAgentToolsCarryTheCapabilities(t *testing.T) {
	want := &controlplanev1.AgentCapability{
		Capability: "calendar.busy", ServerId: "srv1", Tool: "freebusy", Access: "read",
		Input: map[string]string{"from": "start", "to": "end"}, Output: map[string]string{"busy": "events"},
	}
	given := map[string]any{
		"capability": "calendar.busy", "server_id": "srv1", "tool": "freebusy", "access": "read",
		"input": map[string]any{"from": "start", "to": "end"}, "output": map[string]any{"busy": "events"},
	}
	h := newHarness(t)
	callAgentTool(t, h, "CreateAgent", map[string]any{"account_id": "a1", "name": "support", "model_version_id": "mv1", "capabilities": []any{given}})
	if got := h.agents.spec.GetCapabilities(); len(got) != 1 || !proto.Equal(got[0], want) {
		t.Fatalf("create sent %v", got)
	}
	draft := storedDraft()
	draft.Spec.Capabilities = []*controlplanev1.AgentCapability{want}
	h.agents.draft = draft
	// Left out, the draft keeps them; the spec read is changed in place, so every call gets its own.
	callAgentTool(t, h, "UpdateAgentDraft", map[string]any{"account_id": "a1", "agent_id": "x1", "max_steps": 9})
	if got := h.agents.spec.GetCapabilities(); len(got) != 1 || !proto.Equal(got[0], want) {
		t.Fatalf("an update that names none sent %v", got)
	}
	callAgentTool(t, h, "UpdateAgentDraft", map[string]any{"account_id": "a1", "agent_id": "x1", "capabilities": []any{}})
	if got := h.agents.spec.GetCapabilities(); len(got) != 0 {
		t.Fatalf("an empty list did not clear them: %v", got)
	}
}
