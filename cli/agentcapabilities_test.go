// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// get then apply must send the capabilities back as the draft holds them (ADR 0058).
func TestGetThenApplyKeepsTheCapabilitiesOfAnAgent(t *testing.T) {
	e := newCLIEnv(t)
	e.agents.storedSpec = &controlplanev1.AgentSpec{
		ModelVersionId: agentModelID, Strategy: new(controlplanev1.AgentStrategy_AGENT_STRATEGY_GOAL_TASK),
		McpServers: []*controlplanev1.McpServerPin{{ServerId: agentServerID, ServerVersionId: agentServerVer, Tools: []string{"freebusy"}}},
		Capabilities: []*controlplanev1.AgentCapability{{
			Capability: "calendar.busy", ServerId: agentServerID, Tool: "freebusy", Access: "read",
			Input: map[string]string{"from": "start", "to": "end"}, Output: map[string]string{"busy": "events", "busy.start": "events.begin"},
		}},
	}
	out := getOut(t, e, "agent", "support", "-o", "yaml")
	for _, line := range []string{"  capabilities:\n", "capability: calendar.busy", "server: " + agentServerID, "access: read", "busy.start: events.begin"} {
		if !strings.Contains(out, line) {
			t.Errorf("the file misses %q:\n%s", line, out)
		}
	}
	applied, err := applyStdin(t, e, out)
	if err != nil {
		t.Fatalf("apply of the printed file: %v %q", err, applied)
	}
	if sent := e.agents.draft.GetSpec(); !proto.Equal(sent, e.agents.storedSpec) {
		t.Errorf("the spec sent = %v\nwant %v", sent, e.agents.storedSpec)
	}
}

func TestAnAgentFileRefusesAnIncompleteCapability(t *testing.T) {
	const head = "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\nspec:\n  model: m\n  capabilities:\n"
	for name, entry := range map[string]string{
		"no capability": "    - server: s\n      tool: t\n",
		"no server":     "    - capability: calendar.busy\n      tool: t\n",
		"no tool":       "    - capability: calendar.busy\n      server: s\n",
		"unknown key":   "    - capability: calendar.busy\n      server: s\n      tool: t\n      acces: read\n",
	} {
		if _, _, err := parseAgent("agent.yaml", []byte(head+entry)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

type listedMcpServers struct {
	controlplanev1.McpServersClient
}

func (listedMcpServers) ListMcpServers(context.Context, *controlplanev1.ListMcpServersRequest, ...grpc.CallOption) (*controlplanev1.ListMcpServersResponse, error) {
	return &controlplanev1.ListMcpServersResponse{Servers: []*controlplanev1.McpServer{{Id: agentServerID, Name: "calendar"}}}, nil
}

// A file may name the server of a capability as it names the server of a pin.
func TestApplyResolvesTheServerNameOfACapability(t *testing.T) {
	spec := &controlplanev1.AgentSpec{Capabilities: []*controlplanev1.AgentCapability{{ServerId: "calendar"}}}
	if err := resolveServerPins(context.Background(), platformClients{McpServers: listedMcpServers{}}, "a1", spec); err != nil {
		t.Fatal(err)
	}
	if got := spec.GetCapabilities()[0].GetServerId(); got != agentServerID {
		t.Fatalf("server = %q, want %q", got, agentServerID)
	}
}
