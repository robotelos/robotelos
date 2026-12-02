//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// changeAddress writes a new version of the binding with the address url and makes it the current one.
func changeAddress(t *testing.T, f fixture, bindingID, url string) {
	t.Helper()
	versionID := uuid.NewString()
	n := platformtest.Value[int32](f.env, `SELECT count(*)::int FROM mcp_server_binding_versions WHERE binding_id = $1`, bindingID) + 1
	f.env.Exec(`INSERT INTO mcp_server_binding_versions (id, account_id, binding_id, version, url, secret_ref) VALUES ($1, $2, $3, $4, $5, $6)`,
		versionID, f.acct.ID, bindingID, n, url, "secret://mcp-bindings/"+bindingID)
	f.env.Exec(`UPDATE mcp_server_bindings SET current_version_id = $2, version = $3 WHERE id = $1`, bindingID, versionID, n)
}

// pinnedURL reads the address the deployment of a generation pins for a server, in the stable slot.
func pinnedURL(t *testing.T, f fixture, agentID string, generation int64, serverID string) string {
	t.Helper()
	return platformtest.Value[string](f.env, `SELECT url FROM agent_rollout_connections
		WHERE account_id = $1 AND agent_id = $2 AND generation = $3 AND server_id = $4 AND slot = 'stable'`,
		f.acct.ID, agentID, generation, serverID)
}

// A deployment pins the connection of each MCP server its version uses. A change of the address writes a new binding
// version, which reaches the environment only when the agent is rolled out again.
func TestADeploymentPinsTheAddressAndAnAddressChangeReachesItOnlyByARollout(t *testing.T) {
	f := newFixture(t)
	tool := f.acct.NewUnboundTool("lookup", `{"name":"lookup","inputSchema":{"type":"object"}}`)
	bindingID := f.acct.BindDefault(tool.ServerID, "https://first.example.test/mcp")

	a, d, err := f.agents.CreateAgent(f.env.Ctx(), f.owner, agents.CreateAgent{Name: "pinned", Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID,
		Servers: []agents.ServerPin{{ServerID: tool.ServerID, Tools: []string{"lookup"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.agents.CreateRelease(f.env.Ctx(), f.owner, a.ID, d.Revision); err != nil {
		t.Fatal(err)
	}
	first := f.deployTo(t, a, 1, "dev", 0)
	if got := pinnedURL(t, f, a.ID, first.Generation, tool.ServerID); got != "https://first.example.test/mcp" {
		t.Fatalf("the deployment pins %q, want the address of the binding in dev", got)
	}

	// A written connection cannot be edited: the pin is what the generation was made with.
	if _, err := f.env.App.Exec(f.env.Ctx(), `UPDATE agent_rollout_connections SET url = 'https://tampered.example.test/mcp'
		WHERE agent_id = $1 AND generation = $2`, a.ID, first.Generation); err == nil {
		t.Fatal("an edit of a pinned connection was accepted")
	}

	// The address changes. The environment keeps the address it was deployed with.
	changeAddress(t, f, bindingID, "https://second.example.test/mcp")
	if got := pinnedURL(t, f, a.ID, first.Generation, tool.ServerID); got != "https://first.example.test/mcp" {
		t.Fatalf("a change of the binding moved the pinned address of a running deployment to %q", got)
	}

	// Rolling out again pins the address that applies now.
	f.republish(t, a.ID, 0.3)
	second := f.deployTo(t, a, 2, "dev", first.Generation)
	if got := pinnedURL(t, f, a.ID, second.Generation, tool.ServerID); got != "https://second.example.test/mcp" {
		t.Fatalf("the new deployment pins %q, want the changed address", got)
	}
}

// A server with no binding that applies in the environment cannot be deployed: the deployment names the server and
// the environment instead of starting with a missing address.
func TestADeploymentRefusesAServerWithoutABindingInItsEnvironment(t *testing.T) {
	f := newFixture(t)
	tool := f.acct.NewUnboundTool("lookup", `{"name":"lookup","inputSchema":{"type":"object"}}`)
	a, d, err := f.agents.CreateAgent(f.env.Ctx(), f.owner, agents.CreateAgent{Name: "unbound", Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID,
		Servers: []agents.ServerPin{{ServerID: tool.ServerID, Tools: []string{"lookup"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.agents.CreateRelease(f.env.Ctx(), f.owner, a.ID, d.Revision); err != nil {
		t.Fatal(err)
	}
	_, err = f.deploy.Deploy(f.env.Ctx(), f.developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	if !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("Deploy without a binding = %v, want a failed precondition", err)
	}
}
