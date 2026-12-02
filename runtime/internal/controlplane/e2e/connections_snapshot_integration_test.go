//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// The snapshot the fleet receives carries the connection each deployed MCP server is pinned to, and the snapshot still
// verifies: the address is covered by the digest the fleet checks.
func TestTheFleetSnapshotCarriesThePinnedConnectionOfEachServer(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()

	tool := tn.Account.NewUnboundTool("lookup", `{"name":"lookup","inputSchema":{"type":"object"}}`)
	bindingID := tn.Account.BindDefault(tool.ServerID, "https://docs.example.test/mcp")

	a, d, err := s.Agents.CreateAgent(ctx, tn.Owner, agents.CreateAgent{Name: "connected", Spec: agents.Spec{
		ModelVersionID: tn.Deps.ModelVersionID, PromptVersionID: tn.Deps.PromptVersionID,
		Servers: []agents.ServerPin{{ServerID: tool.ServerID, Tools: []string{"lookup"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Agents.CreateRelease(ctx, tn.Owner, a.ID, d.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}

	snap, err := s.Coordinator.Snapshot(ctx, fl.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := snap.Verify(); err != nil {
		t.Fatalf("the snapshot does not verify: %v", err)
	}
	var found bool
	for _, it := range snap.Items {
		if it.AgentID != a.ID {
			continue
		}
		found = true
		if len(it.Connections) != 1 {
			t.Fatalf("the item carries %d connections, want the one pinned server: %+v", len(it.Connections), it.Connections)
		}
		c := it.Connections[0]
		if c.URL != "https://docs.example.test/mcp" || c.ServerID != tool.ServerID || c.Slot != "stable" {
			t.Fatalf("connection = %+v, want the address of the binding in dev for the stable slot", c)
		}
		if c.SecretRef != "secret://mcp-bindings/"+bindingID {
			t.Fatalf("the secret reference is %q; the fleet gets a reference, never a value", c.SecretRef)
		}
	}
	if !found {
		t.Fatal("the deployed agent is not in the snapshot")
	}
}

// The snapshot tells the fleet whose calls a personal agent admits: its owner's subject, and nothing for a team agent.
func TestTheSnapshotAllowsOnlyTheOwnerOfAPersonalAgent(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()

	a, d, err := s.Agents.CreateAgent(ctx, tn.Developer, agents.CreateAgent{Name: "mine", Scope: "personal", Spec: agents.Spec{
		ModelVersionID: tn.Deps.ModelVersionID, PromptVersionID: tn.Deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Agents.CreateRelease(ctx, tn.Developer, a.ID, d.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Coordinator.Snapshot(ctx, fl.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := snap.Verify(); err != nil {
		t.Fatalf("the snapshot does not verify: %v", err)
	}
	for _, it := range snap.Items {
		if it.AgentID == a.ID {
			if want := "par_" + tn.Developer.UserID; it.AllowedSubject != want {
				t.Fatalf("the snapshot allows subject %q for the personal agent, want its owner's %q", it.AllowedSubject, want)
			}
			return
		}
	}
	t.Fatal("the personal agent is not in the snapshot")
}
