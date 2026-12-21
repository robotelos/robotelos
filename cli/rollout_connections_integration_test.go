//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
)

// A rollout file names the binding version of an MCP server: get rollout prints the pin, and naming another version
// writes one generation of the same release (issue 448).
func TestARolloutFileNamesABindingVersion(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	a, d, err := h.s.Agents.CreateAgent(h.s.Env.Ctx(), tn.Owner, agents.CreateAgent{Name: "support", Spec: agents.Spec{
		ModelVersionID: tn.Deps.ModelVersionID, PromptVersionID: tn.Deps.PromptVersionID,
		Servers: []agents.ServerPin{{ServerID: tn.Deps.ServerID, Tools: []string{tn.Deps.ToolName}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.Agents.CreateRelease(h.s.Env.Ctx(), tn.Owner, a.ID, d.Revision); err != nil {
		t.Fatal(err)
	}
	must := func(line string) string {
		t.Helper()
		out, err := h.run(dev, line)
		if err != nil {
			t.Fatalf("robotelos %s: %v\n%s", line, err, out)
		}
		return out
	}
	rollout := func(spec string) string {
		return resource(t, "rollout.yaml", "kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n  version: 1\n"+spec)
	}
	must("apply -f " + rollout("") + " --account " + acct)
	server := queryValue[string](t, h, `SELECT name FROM mcp_servers WHERE id = $1`, tn.Deps.ServerID)
	bindingID := queryValue[string](t, h, `SELECT binding_id::text FROM agent_rollout_connections WHERE agent_id = $1`, a.ID)
	pinned := queryValue[int32](t, h, `SELECT bv.version FROM agent_rollout_connections c JOIN mcp_server_binding_versions bv ON bv.id = c.binding_version_id WHERE c.agent_id = $1`, a.ID)
	scope := "environment"
	if queryValue[bool](t, h, `SELECT environment_id IS NULL FROM mcp_server_bindings WHERE id = $1`, bindingID) {
		scope = "default"
	}
	if out := must("get rollout support/dev --account " + acct); !strings.Contains(out, "connection "+server+": binding version "+strconv.Itoa(int(pinned))+" ("+scope+")") {
		t.Fatalf("get rollout does not print the pin:\n%s", out)
	}
	next := pinned + 1
	h.s.Env.Exec(`INSERT INTO mcp_server_binding_versions (account_id, binding_id, version, url, secret_ref) VALUES ($1, $2, $3, 'https://next.example.test/mcp', $4)`,
		acct, bindingID, next, "secret://mcp-bindings/"+bindingID)
	named := rollout("  connections:\n  - server: " + server + "\n    bindingVersion: " + strconv.Itoa(int(next)) + "\n    scope: " + scope + "\n")
	if out := must("apply -f " + named + " --account " + acct); !strings.Contains(out, "generation 2 changed") {
		t.Fatalf("naming another binding version: %q", out)
	}
	if out := must("apply -f " + named + " --account " + acct); !strings.Contains(out, "generation 2 unchanged") {
		t.Fatalf("naming it again: %q", out)
	}
	if out := must("get rollout support/dev --account " + acct); !strings.Contains(out, "binding version "+strconv.Itoa(int(next))) {
		t.Fatalf("get rollout after the rebind:\n%s", out)
	}
}

// queryValue reads the one value a query returns, through the admin pool of the harness's database.
func queryValue[T any](t *testing.T, h *cliHarness, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := h.s.Env.Admin.QueryRow(h.s.Env.Ctx(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return v
}
