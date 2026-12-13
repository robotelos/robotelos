//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"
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

// pinnedURL reads the address the deployment of a generation pins for a server, in slot (stable or candidate).
func pinnedURL(t *testing.T, f fixture, agentID string, generation int64, serverID, slot string) string {
	t.Helper()
	return platformtest.Value[string](f.env, `SELECT url FROM agent_rollout_connections
		WHERE account_id = $1 AND agent_id = $2 AND generation = $3 AND server_id = $4 AND slot = $5`,
		f.acct.ID, agentID, generation, serverID, slot)
}

// served is one MCP server of an agent with its default binding and the binding version of each address it had.
type served struct {
	agent     agents.Agent
	serverID  string
	bindingID string
	// versionOf maps an address to the binding version that set it.
	versionOf map[string]string
}

// publishWithServer creates an agent whose version 1 uses one MCP server, bound for every environment to the address
// https://a.example.test/mcp. republish keeps the server, so versions 2 and 3 use it too.
func (f fixture) publishWithServer(t *testing.T, name string) served {
	t.Helper()
	const address = "https://a.example.test/mcp"
	tool := f.acct.NewUnboundTool("lookup", `{"name":"lookup","inputSchema":{"type":"object"}}`)
	bindingID := f.acct.BindDefault(tool.ServerID, address)
	a, d, err := f.agents.CreateAgent(f.env.Ctx(), f.owner, agents.CreateAgent{Name: name, Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID,
		Servers: []agents.ServerPin{{ServerID: tool.ServerID, Tools: []string{"lookup"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.agents.CreateRelease(f.env.Ctx(), f.owner, a.ID, d.Revision); err != nil {
		t.Fatal(err)
	}
	s := served{agent: a, serverID: tool.ServerID, bindingID: bindingID, versionOf: map[string]string{}}
	s.versionOf[address] = platformtest.Value[string](f.env, `SELECT current_version_id::text FROM mcp_server_bindings WHERE id = $1`, bindingID)
	return s
}

// moveTo changes the address of the server's binding and remembers the binding version that set it.
func (s served) moveTo(t *testing.T, f fixture, address string) {
	t.Helper()
	changeAddress(t, f, s.bindingID, address)
	s.versionOf[address] = platformtest.Value[string](f.env, `SELECT current_version_id::text FROM mcp_server_bindings WHERE id = $1`, s.bindingID)
}

// currentGeneration is the generation the agent's rollout in env is at now: the one fleets read.
func (s served) currentGeneration(t *testing.T, f fixture, env string) int64 {
	t.Helper()
	return platformtest.Value[int64](f.env, `SELECT generation FROM agent_rollouts WHERE agent_id = $1 AND environment_name = $2`, s.agent.ID, env)
}

// expectPinned checks that the current generation in env pins the server in slot at address, through the binding
// version that set that address.
func (s served) expectPinned(t *testing.T, f fixture, env, slot, address string) {
	t.Helper()
	g := s.currentGeneration(t, f, env)
	var url, bindingVersion string
	if err := f.env.Admin.QueryRow(f.env.Ctx(), `SELECT url, binding_version_id::text FROM agent_rollout_connections c
		JOIN environments e ON e.id = c.environment_id
		WHERE c.account_id = $1 AND c.agent_id = $2 AND e.environment_name = $3 AND c.generation = $4 AND c.slot = $5 AND c.server_id = $6`,
		f.acct.ID, s.agent.ID, env, g, slot, s.serverID).Scan(&url, &bindingVersion); err != nil {
		t.Fatalf("generation %d in %s pins no %s connection: %v", g, env, slot, err)
	}
	if url != address || bindingVersion != s.versionOf[address] {
		t.Fatalf("generation %d in %s pins %s at %q (binding version %s), want %q (binding version %s)", g, env, slot, url, bindingVersion, address, s.versionOf[address])
	}
}

// expectNoCandidate checks that the current generation in env pins nothing in the candidate slot.
func (s served) expectNoCandidate(t *testing.T, f fixture, env string) {
	t.Helper()
	g := s.currentGeneration(t, f, env)
	if n := platformtest.Value[int64](f.env, `SELECT count(*) FROM agent_rollout_connections c JOIN environments e ON e.id = c.environment_id
		WHERE c.agent_id = $1 AND e.environment_name = $2 AND c.generation = $3 AND c.slot = 'candidate'`, s.agent.ID, env, g); n != 0 {
		t.Fatalf("generation %d in %s still pins %d candidate connections", g, env, n)
	}
}

func (f fixture) advance(t *testing.T, a agents.Agent, env string) deploy.Rollout {
	t.Helper()
	r, err := f.deploy.AdvanceRollout(f.env.Ctx(), f.developer, deploy.AdvanceInput{AgentID: a.ID, Environment: env})
	if err != nil {
		t.Fatalf("AdvanceRollout(%s): %v", env, err)
	}
	return r
}

// completed marks the revision of a generation as observed healthy, as the fleets' reports would.
func (s served) completed(t *testing.T, f fixture, env string, generation int64) {
	t.Helper()
	f.env.Exec(`UPDATE agent_rollout_revisions SET status = 'completed' WHERE agent_id = $1 AND environment_name = $2 AND generation = $3`, s.agent.ID, env, generation)
}

// A canary keeps the connections it was given when it started. A step and the completion carry them, even after the
// binding changed; the completion makes them the stable ones and leaves no candidate connection behind.
func TestAStepAndACompletionKeepTheCandidatesPinnedConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "canary")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	v2 := f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
	s.expectPinned(t, f, "dev", "candidate", "https://b.example.test/mcp")

	s.moveTo(t, f, "https://c.example.test/mcp")
	step := f.advance(t, s.agent, "dev")
	if step.Status.CurrentStep != 1 || step.Status.CandidateVersion != 2 {
		t.Fatalf("after the step: %+v", step.Status)
	}
	s.expectPinned(t, f, "dev", "candidate", "https://b.example.test/mcp")
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")

	done := f.advance(t, s.agent, "dev")
	if done.Status.CurrentVersion != 2 || done.Status.CandidateVersion != 0 || done.Status.Digest != v2.Digest {
		t.Fatalf("after the completion: %+v, want v2 (%s) stable", done.Status, v2.Digest)
	}
	s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
	s.expectNoCandidate(t, f, "dev")
}

// An abort ends the candidate; the stable release keeps the connections it serves, not the binding as it is now.
func TestAnAbortKeepsTheStableConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "abort")
	v1 := platformtest.Value[string](f.env, `SELECT r.digest FROM agent_releases r JOIN agent_versions v ON v.id = r.agent_version_id WHERE v.agent_id = $1 AND v.version = 1`, s.agent.ID)
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
	s.moveTo(t, f, "https://c.example.test/mcp")

	aborted := f.apply(t, s.agent, "dev", ver(1), gen(2))
	if aborted.Generation != 3 || aborted.Status.CandidateVersion != 0 || aborted.Status.Digest != v1 {
		t.Fatalf("after the abort: %+v", aborted)
	}
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
	s.expectNoCandidate(t, f, "dev")
}

// A rollback restores the connections the release had in the revision it returns to: as the stable release of an
// immediate deployment, and as the candidate of a canary.
func TestRollbackRestoresThePreviousConnections(t *testing.T) {
	t.Run("a stable release", func(t *testing.T) {
		f := newFixture(t)
		s := f.publishWithServer(t, "rollback")
		f.apply(t, s.agent, "dev", ver(1), gen(0))
		s.completed(t, f, "dev", 1)
		f.republish(t, s.agent.ID, 0.3)
		s.moveTo(t, f, "https://b.example.test/mcp")
		f.apply(t, s.agent, "dev", ver(2), gen(1))
		s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
		s.moveTo(t, f, "https://c.example.test/mcp")

		rb, err := f.deploy.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "dev", ExpectedGeneration: 2})
		if err != nil || rb.VersionNumber != 1 || rb.Generation != 3 {
			t.Fatalf("Rollback = %+v, %v", rb, err)
		}
		s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
		s.expectNoCandidate(t, f, "dev")
	})
	t.Run("the candidate of a canary", func(t *testing.T) {
		f := newFixture(t)
		s := f.publishWithServer(t, "rollback")
		f.apply(t, s.agent, "dev", ver(1), gen(0))
		f.republish(t, s.agent.ID, 0.3)
		f.republish(t, s.agent.ID, 0.5)
		s.moveTo(t, f, "https://b.example.test/mcp")
		f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
		s.completed(t, f, "dev", 2) // v2 was observed healthy as the candidate
		s.moveTo(t, f, "https://c.example.test/mcp")
		f.apply(t, s.agent, "dev", ver(3), gen(2))
		// v3 replaces the canary of v2 as the stable release: it starts to serve, so it is pinned now, not given the
		// connections of the candidate it replaces.
		s.expectPinned(t, f, "dev", "stable", "https://c.example.test/mcp")
		s.moveTo(t, f, "https://d.example.test/mcp")

		rb, err := f.deploy.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "dev", ExpectedGeneration: 3})
		if err != nil || rb.VersionNumber != 2 {
			t.Fatalf("Rollback = %+v, %v", rb, err)
		}
		s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
		s.expectNoCandidate(t, f, "dev")
		if got := pinnedURL(t, f, s.agent.ID, 3, s.serverID, "stable"); got != "https://c.example.test/mcp" {
			t.Fatalf("generation 3 pins %q, want the address v3 started with", got)
		}
	})
	t.Run("the candidate of a canary step", func(t *testing.T) {
		f := newFixture(t)
		s := f.publishWithServer(t, "rollback")
		f.apply(t, s.agent, "dev", ver(1), gen(0))
		f.republish(t, s.agent.ID, 0.3)
		f.republish(t, s.agent.ID, 0.5)
		s.moveTo(t, f, "https://b.example.test/mcp")
		f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
		s.moveTo(t, f, "https://c.example.test/mcp")
		if step := f.advance(t, s.agent, "dev"); step.Generation != 3 || step.Status.CandidateVersion != 2 {
			t.Fatalf("after the step: %+v", step)
		}
		s.completed(t, f, "dev", 3) // only the step of v2 was observed healthy
		s.moveTo(t, f, "https://d.example.test/mcp")
		f.apply(t, s.agent, "dev", ver(3), gen(3))
		s.moveTo(t, f, "https://e.example.test/mcp")

		rb, err := f.deploy.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "dev", ExpectedGeneration: 4})
		if err != nil || rb.VersionNumber != 2 {
			t.Fatalf("Rollback = %+v, %v", rb, err)
		}
		s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
		s.expectNoCandidate(t, f, "dev")
	})
	t.Run("the candidate of a blue/green", func(t *testing.T) {
		f := newFixture(t)
		s := f.publishWithServer(t, "rollback")
		f.apply(t, s.agent, "dev", ver(1), gen(0))
		f.republish(t, s.agent.ID, 0.3)
		f.republish(t, s.agent.ID, 0.5)
		s.moveTo(t, f, "https://b.example.test/mcp")
		f.applyStrategy(t, s.agent, "dev", 2, deploy.Strategy{Type: deploy.StrategyBlueGreen, Match: "robotelos.io/channel=preview"}, false, gen(1))
		s.completed(t, f, "dev", 2) // v2 was observed healthy as the blue/green candidate
		s.moveTo(t, f, "https://c.example.test/mcp")
		f.apply(t, s.agent, "dev", ver(3), gen(2))
		s.moveTo(t, f, "https://d.example.test/mcp")

		rb, err := f.deploy.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "dev", ExpectedGeneration: 3})
		if err != nil || rb.VersionNumber != 2 {
			t.Fatalf("Rollback = %+v, %v", rb, err)
		}
		s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
		s.expectNoCandidate(t, f, "dev")
	})
}

// A new candidate that replaces a running one starts to serve: it is pinned with the binding as it is now, not given
// the connections of the candidate it replaces. The stable release keeps its own.
func TestANewCandidateReplacingAnotherIsPinnedAnew(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "replace")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	f.republish(t, s.agent.ID, 0.3)
	f.republish(t, s.agent.ID, 0.5)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
	s.expectPinned(t, f, "dev", "candidate", "https://b.example.test/mcp")
	s.moveTo(t, f, "https://c.example.test/mcp")

	r := f.applyStrategy(t, s.agent, "dev", 3, canary(10, 50), false, gen(2))
	if r.Generation != 3 || r.Status.CandidateVersion != 3 {
		t.Fatalf("after the replacement: %+v", r)
	}
	s.expectPinned(t, f, "dev", "candidate", "https://c.example.test/mcp")
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
}

// A rollback to a production promotion that started a blue/green restores the connections its candidate ran with.
func TestARollbackToAPromotedBlueGreenRestoresTheCandidatesConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "gated")
	evaluate := func(version int) {
		t.Helper()
		if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: s.agent.ID, VersionNumber: version, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
			t.Fatal(err)
		}
	}
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	evaluate(1)
	first := f.applyProd(t, s.agent, 1, gen(0))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	f.republish(t, s.agent.ID, 0.3)
	f.apply(t, s.agent, "dev", ver(2), gen(1))
	evaluate(2)
	s.moveTo(t, f, "https://b.example.test/mcp")
	r := f.applyStrategy(t, s.agent, "prod", 2, deploy.Strategy{Type: deploy.StrategyBlueGreen, Match: "robotelos.io/channel=preview"}, false, gen(1))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, r.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	s.expectPinned(t, f, "prod", "candidate", "https://b.example.test/mcp")
	s.completed(t, f, "prod", 2) // the promoted blue/green candidate was observed healthy
	s.moveTo(t, f, "https://c.example.test/mcp")

	f.applyProd(t, s.agent, 1, gen(2)) // the stable release again: an abort
	s.expectPinned(t, f, "prod", "stable", "https://a.example.test/mcp")

	rb, err := f.deploy.Rollback(f.env.Ctx(), f.maintainer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "prod", ExpectedGeneration: 3})
	if err != nil || rb.VersionNumber != 2 {
		t.Fatalf("Rollback = %+v, %v", rb, err)
	}
	s.expectPinned(t, f, "prod", "stable", "https://b.example.test/mcp")
}

// A rollback to a revision that pinned nothing (a completed revoke) pins the binding as it is now.
func TestARollbackToARevisionWithoutConnectionsPinsTheCurrentBinding(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "fallback")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, s.agent.ID, "dev", gen(1)); err != nil {
		t.Fatal(err)
	}
	s.completed(t, f, "dev", 2) // only the revoke of v1 counts as known-good
	f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.apply(t, s.agent, "dev", ver(2), gen(2))
	s.moveTo(t, f, "https://c.example.test/mcp")

	rb, err := f.deploy.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "dev", ExpectedGeneration: 3})
	if err != nil || rb.VersionNumber != 1 {
		t.Fatalf("Rollback = %+v, %v", rb, err)
	}
	s.expectPinned(t, f, "dev", "stable", "https://c.example.test/mcp")
}

// Pausing, resuming and changing the steps of the same candidate are new generations of the same canary: the
// candidate and the stable release keep their connections.
func TestPausingResumingAndChangingTheStrategyKeepTheCandidatesConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "pause")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
	s.moveTo(t, f, "https://c.example.test/mcp")

	for i, change := range []struct {
		strategy deploy.Strategy
		paused   bool
	}{{canary(10, 50), true}, {canary(10, 50), false}, {canary(20, 40, 60), false}} {
		r := f.applyStrategy(t, s.agent, "dev", 2, change.strategy, change.paused, gen(int64(2+i)))
		if r.Generation != int64(3+i) || r.Status.CandidateVersion != 2 {
			t.Fatalf("change %d: %+v", i, r)
		}
		s.expectPinned(t, f, "dev", "candidate", "https://b.example.test/mcp")
		s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
	}
}

// A blue/green made the stable release by an apply without a strategy keeps the connections it ran with.
func TestABlueGreenMadeStableKeepsItsConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "bluegreen")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.applyStrategy(t, s.agent, "dev", 2, deploy.Strategy{Type: deploy.StrategyBlueGreen, Match: "robotelos.io/channel=preview"}, false, gen(1))
	s.moveTo(t, f, "https://c.example.test/mcp")

	flip := f.apply(t, s.agent, "dev", ver(2), gen(2))
	if flip.Status.CurrentVersion != 2 || flip.Status.CandidateVersion != 0 {
		t.Fatalf("after the flip: %+v", flip.Status)
	}
	s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
	s.expectNoCandidate(t, f, "dev")
}

// A canary held because a fleet reports it Degraded is paused in a new generation; both releases keep their
// connections.
func TestADegradedHoldKeepsTheConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "degraded")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	v2 := f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.applyStrategy(t, s.agent, "dev", 2, timed(time.Minute, time.Minute), false, gen(1))
	fleet := f.env.NewFleet("nonprod", f.acct)
	f.env.Exec(`INSERT INTO agent_rollout_observations (account_id, agent_id, environment_id, fleet_id, observed_generation, observed_release_digest, phase,
			observed_candidate_digest, observed_candidate_percent)
		SELECT $1, $2, e.id, $3, 2, r.digest, 'Degraded', $4, 10 FROM environments e, agent_rollouts a JOIN agent_releases r ON r.id = a.release_id
		WHERE e.account_id = $1 AND e.environment_name = 'dev' AND a.agent_id = $2 AND a.environment_id = e.id`,
		f.acct.ID, s.agent.ID, fleet.ID, v2.Digest)
	s.moveTo(t, f, "https://c.example.test/mcp")
	f.age(t, s.agent, time.Hour)
	f.due(t)

	held := f.rollout(t, s.agent, "dev")
	if held.Generation != 3 || !held.Status.Paused || held.Status.CurrentStep != 0 {
		t.Fatalf("a degraded canary was not held: %+v", held)
	}
	s.expectPinned(t, f, "dev", "candidate", "https://b.example.test/mcp")
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
}

// In a gated environment the candidate is pinned when the promotion is approved, not when it is requested: an address
// changed while it waited is the one it gets. A step and the completion then keep it.
func TestAnApprovedCanaryInProductionKeepsTheConnectionsPinnedAtApproval(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "gated")
	evaluate := func(version int) {
		t.Helper()
		if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: s.agent.ID, VersionNumber: version, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
			t.Fatal(err)
		}
	}
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	evaluate(1)
	first := f.applyProd(t, s.agent, 1, gen(0))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	f.republish(t, s.agent.ID, 0.3)
	f.apply(t, s.agent, "dev", ver(2), gen(1))
	evaluate(2)
	r := f.applyStrategy(t, s.agent, "prod", 2, canary(10, 50), false, gen(1))
	s.moveTo(t, f, "https://b.example.test/mcp")
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, r.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	s.expectPinned(t, f, "prod", "candidate", "https://b.example.test/mcp")
	s.expectPinned(t, f, "prod", "stable", "https://a.example.test/mcp")

	s.moveTo(t, f, "https://c.example.test/mcp")
	f.advance(t, s.agent, "prod")
	s.expectPinned(t, f, "prod", "candidate", "https://b.example.test/mcp")
	s.expectPinned(t, f, "prod", "stable", "https://a.example.test/mcp")
	f.advance(t, s.agent, "prod")
	s.expectPinned(t, f, "prod", "stable", "https://b.example.test/mcp")
	s.expectNoCandidate(t, f, "prod")
}

// A canary promoted into production and aborted there: the abort keeps the stable connections, and a rollback to the
// promotion that started the canary restores the connections the candidate ran with.
func TestAProductionAbortAndARollbackToAPromotedCandidateKeepTheirConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "gated")
	evaluate := func(version int) {
		t.Helper()
		if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: s.agent.ID, VersionNumber: version, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
			t.Fatal(err)
		}
	}
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	evaluate(1)
	first := f.applyProd(t, s.agent, 1, gen(0))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	f.republish(t, s.agent.ID, 0.3)
	f.apply(t, s.agent, "dev", ver(2), gen(1))
	evaluate(2)
	s.moveTo(t, f, "https://b.example.test/mcp")
	r := f.applyStrategy(t, s.agent, "prod", 2, canary(10, 50), false, gen(1))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, r.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	s.completed(t, f, "prod", 2) // the promoted candidate was observed healthy
	s.moveTo(t, f, "https://c.example.test/mcp")

	f.applyProd(t, s.agent, 1, gen(2)) // the stable release again: an abort, which needs no approval
	s.expectPinned(t, f, "prod", "stable", "https://a.example.test/mcp")
	s.expectNoCandidate(t, f, "prod")

	rb, err := f.deploy.Rollback(f.env.Ctx(), f.maintainer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "prod", ExpectedGeneration: 3})
	if err != nil || rb.VersionNumber != 2 {
		t.Fatalf("Rollback = %+v, %v", rb, err)
	}
	s.expectPinned(t, f, "prod", "stable", "https://b.example.test/mcp")
}

// A revoked generation pins nothing, so serving the release again pins the binding as it is then.
func TestServingAgainAfterARevokePinsTheCurrentBinding(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "revoke")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	if _, err := f.deploy.RevokeRollout(f.env.Ctx(), f.maintainer, s.agent.ID, "dev", gen(1)); err != nil {
		t.Fatal(err)
	}
	if n := platformtest.Value[int64](f.env, `SELECT count(*) FROM agent_rollout_connections WHERE agent_id = $1 AND generation = 2`, s.agent.ID); n != 0 {
		t.Fatalf("the revoked generation pins %d connections", n)
	}
	s.moveTo(t, f, "https://b.example.test/mcp")
	back := f.apply(t, s.agent, "dev", ver(1), gen(2))
	if back.Generation != 3 || back.Status.State != "ACTIVE" {
		t.Fatalf("serving again = %+v", back)
	}
	s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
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
	if got := pinnedURL(t, f, a.ID, first.Generation, tool.ServerID, "stable"); got != "https://first.example.test/mcp" {
		t.Fatalf("the deployment pins %q, want the address of the binding in dev", got)
	}

	// A written connection cannot be edited: the pin is what the generation was made with.
	if _, err := f.env.App.Exec(f.env.Ctx(), `UPDATE agent_rollout_connections SET url = 'https://tampered.example.test/mcp'
		WHERE agent_id = $1 AND generation = $2`, a.ID, first.Generation); err == nil {
		t.Fatal("an edit of a pinned connection was accepted")
	}

	// The address changes. The environment keeps the address it was deployed with.
	changeAddress(t, f, bindingID, "https://second.example.test/mcp")
	if got := pinnedURL(t, f, a.ID, first.Generation, tool.ServerID, "stable"); got != "https://first.example.test/mcp" {
		t.Fatalf("a change of the binding moved the pinned address of a running deployment to %q", got)
	}

	// Rolling out again pins the address that applies now.
	f.republish(t, a.ID, 0.3)
	second := f.deployTo(t, a, 2, "dev", first.Generation)
	if got := pinnedURL(t, f, a.ID, second.Generation, tool.ServerID, "stable"); got != "https://second.example.test/mcp" {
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

// serverName is the name the rollout file uses for the agent's MCP server.
func (s served) serverName(t *testing.T, f fixture) string {
	t.Helper()
	return platformtest.Value[string](f.env, `SELECT name FROM mcp_servers WHERE id = $1`, s.serverID)
}

// named is the connection of the agent's server that names binding version n of its default binding.
func (s served) named(t *testing.T, f fixture, n int) []deploy.RolloutConnection {
	t.Helper()
	return []deploy.RolloutConnection{{Server: s.serverName(t, f), BindingVersion: n, Scope: deploy.ScopeDefault}}
}

// applyConnections applies version to dev with strategy and the named connections.
func (f fixture) applyConnections(s served, version int, strategy deploy.Strategy, conns []deploy.RolloutConnection, expected *int64) (deploy.Rollout, error) {
	return f.applyConnectionsIn(s, "dev", version, strategy, conns, expected)
}

// applyConnectionsIn applies version to env with strategy and the named connections.
func (f fixture) applyConnectionsIn(s served, env string, version int, strategy deploy.Strategy, conns []deploy.RolloutConnection, expected *int64) (deploy.Rollout, error) {
	return f.deploy.ApplyRollout(f.env.Ctx(), f.developer, deploy.ApplyRolloutInput{
		AgentID: s.agent.ID, Environment: env, Spec: deploy.RolloutSpec{Version: ver(version), Strategy: strategy, Connections: conns}, ExpectedGeneration: expected,
	})
}

// revisions counts the generations written for the agent in env.
func (s served) revisions(t *testing.T, f fixture, env string) int64 {
	t.Helper()
	return platformtest.Value[int64](f.env, `SELECT count(*) FROM agent_rollout_revisions WHERE agent_id = $1 AND environment_name = $2`, s.agent.ID, env)
}

// expectUnchanged checks that a refused apply wrote nothing: the generation and the number of revisions are as before.
func (s served) expectUnchanged(t *testing.T, f fixture, generation, revisions int64) {
	t.Helper()
	if g, n := s.currentGeneration(t, f, "dev"), s.revisions(t, f, "dev"); g != generation || n != revisions {
		t.Fatalf("a refused apply wrote: generation %d, %d revisions; want %d and %d", g, n, generation, revisions)
	}
}

// Applying the connections a generation already pins writes nothing, also when the binding has a newer version: the
// rollout names the version it wants, and that is what runs. Leaving them out keeps them too.
func TestApplyingTheSameConnectionsAgainWritesNothing(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "same")
	s.moveTo(t, f, "https://b.example.test/mcp")
	// Nothing serves yet: the first apply pins the version it names, here the older one.
	first, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 1), gen(0))
	if err != nil || first.Generation != 1 {
		t.Fatalf("first apply = %+v, %v", first, err)
	}
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
	if got := first.Spec.Connections; len(got) != 1 || got[0] != s.named(t, f, 1)[0] {
		t.Fatalf("the rollout reads back connections %+v, want %+v", got, s.named(t, f, 1))
	}
	for _, conns := range [][]deploy.RolloutConnection{s.named(t, f, 1), nil} {
		again, err := f.applyConnections(s, 1, deploy.Strategy{}, conns, gen(1))
		if err != nil || again.Generation != 1 {
			t.Fatalf("applying %+v again = %+v, %v; want generation 1", conns, again, err)
		}
	}
	s.expectUnchanged(t, f, 1, 1)
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
}

// A binding version named for the release that serves makes one new generation of the same release: the digest stays,
// the generation pins the named version, and the fleet's snapshot carries its address.
func TestANamedBindingVersionMakesOneGenerationOfTheSameRelease(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "rebind")
	fl := f.env.NewFleet("nonprod", f.acct)
	co, err := fleetsync.New(f.env.Control, f.env.Fleet)
	if err != nil {
		t.Fatal(err)
	}
	before := f.apply(t, s.agent, "dev", ver(1), gen(0))
	s.moveTo(t, f, "https://b.example.test/mcp")

	r, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 2), gen(1))
	if err != nil {
		t.Fatalf("rebind = %v", err)
	}
	if r.Generation != 2 || r.Status.Digest != before.Status.Digest || r.Status.CurrentVersion != 1 || r.Status.CandidateVersion != 0 {
		t.Fatalf("after the rebind: %+v, want generation 2 of the same release %s", r, before.Status.Digest)
	}
	if got := r.Spec.Connections; len(got) != 1 || got[0].BindingVersion != 2 {
		t.Fatalf("the rollout reads back %+v, want binding version 2", got)
	}
	s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
	if k := platformtest.Value[string](f.env, `SELECT kind FROM agent_rollout_revisions WHERE agent_id = $1 AND generation = 2`, s.agent.ID); k != "rebind" {
		t.Fatalf("the revision is a %q, want a rebind", k)
	}
	if again, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 2), gen(2)); err != nil || again.Generation != 2 {
		t.Fatalf("the same rebind again = %+v, %v; want generation 2", again, err)
	}
	if n := s.revisions(t, f, "dev"); n != 2 {
		t.Fatalf("%d revisions, want 2", n)
	}

	snap, err := co.Snapshot(f.env.Ctx(), fl.ID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, it := range snap.Items {
		if it.AgentID != s.agent.ID || it.Environment != "dev" {
			continue
		}
		found = true
		if it.Generation != 2 || it.Digest != before.Status.Digest || len(it.Connections) != 1 || it.Connections[0].URL != "https://b.example.test/mcp" {
			t.Fatalf("the snapshot item = generation %d, digest %s, connections %+v; want generation 2 of %s at the new address", it.Generation, it.Digest, it.Connections, before.Status.Digest)
		}
	}
	if !found {
		t.Fatal("the snapshot has no item for the agent in dev")
	}
}

// A generation keeps the binding version it pinned when the binding moves on, until an apply names another. An older
// version may be named: that is how a binding is rolled back. A release that starts to serve pins what is named.
func TestAGenerationKeepsItsBindingUntilAnApplyNamesAnother(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "keep")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	s.moveTo(t, f, "https://b.example.test/mcp")
	if _, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 2), gen(1)); err != nil {
		t.Fatal(err)
	}
	s.moveTo(t, f, "https://c.example.test/mcp")
	if r := f.apply(t, s.agent, "dev", ver(1), gen(2)); r.Generation != 2 {
		t.Fatalf("an apply that names nothing wrote generation %d", r.Generation)
	}
	s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")

	if r, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 3), gen(2)); err != nil || r.Generation != 3 {
		t.Fatalf("naming version 3 = %+v, %v", r, err)
	}
	s.expectPinned(t, f, "dev", "stable", "https://c.example.test/mcp")
	if r, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 1), gen(3)); err != nil || r.Generation != 4 {
		t.Fatalf("naming the older version 1 = %+v, %v", r, err)
	}
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")

	f.republish(t, s.agent.ID, 0.3)
	if r, err := f.applyConnections(s, 2, deploy.Strategy{}, s.named(t, f, 2), gen(4)); err != nil || r.Generation != 5 || r.Status.CurrentVersion != 2 {
		t.Fatalf("a new release naming version 2 = %+v, %v", r, err)
	}
	s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
}

// A connection that does not name an existing binding version of a server the release uses, in the scope that applies,
// is refused, and nothing is written.
func TestANamedBindingVersionThatDoesNotExistIsRefused(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "missing")
	name := s.serverName(t, f)
	if _, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 9), gen(0)); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a first apply naming a missing version = %v, want a failed precondition", err)
	}
	if n := s.revisions(t, f, "dev"); n != 0 {
		t.Fatalf("a refused first apply wrote %d revisions", n)
	}
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	for _, c := range []struct {
		name  string
		conns []deploy.RolloutConnection
		want  error
	}{
		{"a missing version", s.named(t, f, 9), core.ErrFailedPrecondition},
		{"an unknown server", []deploy.RolloutConnection{{Server: "nope", BindingVersion: 1, Scope: deploy.ScopeDefault}}, core.ErrFailedPrecondition},
		{"a server named twice", append(s.named(t, f, 1), s.named(t, f, 1)...), core.ErrFailedPrecondition},
		{"the other scope", []deploy.RolloutConnection{{Server: name, BindingVersion: 1, Scope: deploy.ScopeEnvironment}}, core.ErrFailedPrecondition},
		{"no scope", []deploy.RolloutConnection{{Server: name, BindingVersion: 1}}, core.ErrInvalid},
		{"no version", []deploy.RolloutConnection{{Server: name, Scope: deploy.ScopeDefault}}, core.ErrInvalid},
		{"no server", []deploy.RolloutConnection{{BindingVersion: 1, Scope: deploy.ScopeDefault}}, core.ErrInvalid},
	} {
		if _, err := f.applyConnections(s, 1, deploy.Strategy{}, c.conns, gen(1)); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
	_, err := f.deploy.ApplyRollout(f.env.Ctx(), f.maintainer, deploy.ApplyRolloutInput{
		AgentID: s.agent.ID, Environment: "dev",
		Spec: deploy.RolloutSpec{Version: ver(1), Revoked: true, Connections: s.named(t, f, 1)}, ExpectedGeneration: gen(1),
	})
	if !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a revoke with connections = %v, want invalid", err)
	}
	s.expectUnchanged(t, f, 1, 1)
}

// A binding-only change runs at once or not at all: with a canary or a blue/green it is refused. A new candidate may
// only name what it would be pinned with now.
func TestABindingOnlyChangeWithACanaryIsRefused(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "canary")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	s.moveTo(t, f, "https://b.example.test/mcp")
	for _, st := range []deploy.Strategy{canary(10, 50), {Type: deploy.StrategyBlueGreen, Match: "robotelos.io/channel=preview"}} {
		if _, err := f.applyConnections(s, 1, st, s.named(t, f, 2), gen(1)); !errors.Is(err, core.ErrFailedPrecondition) {
			t.Fatalf("a binding-only change with %s = %v, want a failed precondition", st.Type, err)
		}
	}
	s.expectUnchanged(t, f, 1, 1)

	f.republish(t, s.agent.ID, 0.3)
	if _, err := f.applyConnections(s, 2, canary(10, 50), s.named(t, f, 1), gen(1)); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a new candidate naming another version than the current one = %v, want a failed precondition", err)
	}
	s.expectUnchanged(t, f, 1, 1)
	if r, err := f.applyConnections(s, 2, canary(10, 50), s.named(t, f, 2), gen(1)); err != nil || r.Generation != 2 || r.Status.CandidateVersion != 2 {
		t.Fatalf("a new candidate naming the current version = %+v, %v", r, err)
	}
	s.expectPinned(t, f, "dev", "candidate", "https://b.example.test/mcp")
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
}

// While a candidate runs, a binding change is refused for either release; the stable release named with the
// connections it has ends the candidate, as it does without them.
func TestABindingOnlyChangeNextToACandidateIsRefused(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "candidate")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
	s.moveTo(t, f, "https://c.example.test/mcp")
	for _, c := range []struct {
		name     string
		version  int
		strategy deploy.Strategy
	}{{"the stable release", 1, deploy.Strategy{}}, {"the candidate made stable", 2, deploy.Strategy{}}, {"the same canary", 2, canary(10, 50)}} {
		if _, err := f.applyConnections(s, c.version, c.strategy, s.named(t, f, 3), gen(2)); !errors.Is(err, core.ErrFailedPrecondition) {
			t.Errorf("%s with another binding = %v, want a failed precondition", c.name, err)
		}
	}
	s.expectUnchanged(t, f, 2, 2)

	r, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 1), gen(2))
	if err != nil || r.Generation != 3 || r.Status.CandidateVersion != 0 {
		t.Fatalf("the stable release with its own connections = %+v, %v; want an abort", r, err)
	}
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
}

// The audit entry of a rebind names the server, the scope and the binding version before and after, and no address
// or reference of a credential.
func TestARebindIsAuditedWithoutASecret(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "audit")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	s.moveTo(t, f, "https://b.example.test/mcp")
	if _, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 2), gen(1)); err != nil {
		t.Fatal(err)
	}
	detail := platformtest.Value[string](f.env, `SELECT detail::text FROM audit_events WHERE account_id = $1 AND action = 'deployment.rebind' AND resource_id = $2`, f.acct.ID, s.agent.ID)
	var got struct {
		Connections []struct {
			Server, Scope, ScopeBefore  string
			VersionBefore, VersionAfter int
		} `json:"connections"`
	}
	if err := json.Unmarshal([]byte(detail), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Connections) != 1 || got.Connections[0].Server != s.serverName(t, f) || got.Connections[0].Scope != "default" || got.Connections[0].ScopeBefore != "default" ||
		got.Connections[0].VersionBefore != 1 || got.Connections[0].VersionAfter != 2 {
		t.Fatalf("the audit detail = %s", detail)
	}
	for _, leak := range []string{"secret://", "example.test"} {
		if strings.Contains(detail, leak) {
			t.Fatalf("the audit detail carries %q: %s", leak, detail)
		}
	}
}

// A rollback to a release whose last known-good revision was a rebind restores the connections of that rebind.
func TestRollbackAfterARebindRestoresItsConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "rollback")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	s.moveTo(t, f, "https://b.example.test/mcp")
	if _, err := f.applyConnections(s, 1, deploy.Strategy{}, s.named(t, f, 2), gen(1)); err != nil {
		t.Fatal(err)
	}
	s.completed(t, f, "dev", 2)
	f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://c.example.test/mcp")
	f.apply(t, s.agent, "dev", ver(2), gen(2))
	s.moveTo(t, f, "https://d.example.test/mcp")

	rb, err := f.deploy.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "dev", ExpectedGeneration: 3})
	if err != nil || rb.VersionNumber != 1 || rb.Generation != 4 {
		t.Fatalf("Rollback = %+v, %v", rb, err)
	}
	s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")
}

// In a gated environment, connections that differ from what the release runs with are refused and nothing is written:
// no promotion, no audit entry, no generation. Before anything serves there, any named connection is refused. The
// connections it runs with are accepted and read back, and write nothing either.
func TestAGatedEnvironmentRefusesDifferingConnectionsAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "gated")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	if _, err := f.deploy.RecordEvaluation(f.env.Ctx(), f.developer, deploy.EvaluationInput{AgentID: s.agent.ID, VersionNumber: 1, Environment: "dev", Name: "smoke", Passed: true}); err != nil {
		t.Fatal(err)
	}
	promotions := func() int64 {
		return platformtest.Value[int64](f.env, `SELECT count(*) FROM promotion_requests WHERE account_id = $1`, f.acct.ID)
	}
	audits := func() int64 {
		return platformtest.Value[int64](f.env, `SELECT count(*) FROM audit_events WHERE account_id = $1`, f.acct.ID)
	}
	expectNothingWritten := func(what string, generation, revisions, promotionsBefore, auditsBefore int64) {
		t.Helper()
		if g, n := platformtest.Value[int64](f.env, `SELECT COALESCE((SELECT generation FROM agent_rollouts WHERE agent_id = $1 AND environment_name = 'prod'), 0)`, s.agent.ID), s.revisions(t, f, "prod"); g != generation || n != revisions {
			t.Fatalf("%s wrote: generation %d, %d revisions; want %d and %d", what, g, n, generation, revisions)
		}
		if p, a := promotions(), audits(); p != promotionsBefore || a != auditsBefore {
			t.Fatalf("%s wrote: %d promotions, %d audit entries; want %d and %d", what, p, a, promotionsBefore, auditsBefore)
		}
	}

	p0, a0 := promotions(), audits()
	if _, err := f.applyConnectionsIn(s, "prod", 1, deploy.Strategy{}, s.named(t, f, 1), gen(0)); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("connections where nothing serves = %v, want a failed precondition", err)
	}
	expectNothingWritten("a refused first apply", 0, 0, p0, a0)

	first := f.applyProd(t, s.agent, 1, gen(0))
	if _, err := f.deploy.ApprovePromotion(f.env.Ctx(), f.maintainer, first.Status.PendingPromotion, "ok"); err != nil {
		t.Fatal(err)
	}
	s.expectPinned(t, f, "prod", "stable", "https://a.example.test/mcp")
	s.moveTo(t, f, "https://b.example.test/mcp")

	p1, a1 := promotions(), audits()
	if _, err := f.applyConnectionsIn(s, "prod", 1, deploy.Strategy{}, s.named(t, f, 2), gen(1)); !errors.Is(err, core.ErrFailedPrecondition) {
		t.Fatalf("a binding change in prod = %v, want a failed precondition", err)
	}
	expectNothingWritten("a refused binding change", 1, 1, p1, a1)
	s.expectPinned(t, f, "prod", "stable", "https://a.example.test/mcp")

	same, err := f.applyConnectionsIn(s, "prod", 1, deploy.Strategy{}, s.named(t, f, 1), gen(1))
	if err != nil || same.Generation != 1 || same.Status.PendingPromotion != "" {
		t.Fatalf("the connections prod runs with = %+v, %v; want generation 1 and no promotion", same, err)
	}
	if got := same.Spec.Connections; len(got) != 1 || got[0] != s.named(t, f, 1)[0] {
		t.Fatalf("prod reads back connections %+v, want %+v", got, s.named(t, f, 1))
	}
	expectNothingWritten("an apply of the same connections", 1, 1, p1, a1)
}

// A rebind that names one server keeps the pin of every server it does not name, even when that server's binding has
// moved on since the deployment.
func TestARebindKeepsThePinsOfTheServersItDoesNotName(t *testing.T) {
	f := newFixture(t)
	toolA := f.acct.NewUnboundTool("lookup", `{"name":"lookup","inputSchema":{"type":"object"}}`)
	toolB := f.acct.NewUnboundTool("search", `{"name":"search","inputSchema":{"type":"object"}}`)
	bindingA := f.acct.BindDefault(toolA.ServerID, "https://a1.example.test/mcp")
	bindingB := f.acct.BindDefault(toolB.ServerID, "https://b1.example.test/mcp")
	a, d, err := f.agents.CreateAgent(f.env.Ctx(), f.owner, agents.CreateAgent{Name: "two", Spec: agents.Spec{
		ModelVersionID: f.deps.ModelVersionID, PromptVersionID: f.deps.PromptVersionID,
		Servers: []agents.ServerPin{{ServerID: toolA.ServerID, Tools: []string{"lookup"}}, {ServerID: toolB.ServerID, Tools: []string{"search"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.agents.CreateRelease(f.env.Ctx(), f.owner, a.ID, d.Revision); err != nil {
		t.Fatal(err)
	}
	sA := served{agent: a, serverID: toolA.ServerID, bindingID: bindingA, versionOf: map[string]string{}}
	sB := served{agent: a, serverID: toolB.ServerID, bindingID: bindingB, versionOf: map[string]string{}}
	sA.versionOf["https://a1.example.test/mcp"] = platformtest.Value[string](f.env, `SELECT current_version_id::text FROM mcp_server_bindings WHERE id = $1`, bindingA)
	sB.versionOf["https://b1.example.test/mcp"] = platformtest.Value[string](f.env, `SELECT current_version_id::text FROM mcp_server_bindings WHERE id = $1`, bindingB)

	f.apply(t, a, "dev", ver(1), gen(0))
	sB.moveTo(t, f, "https://b2.example.test/mcp")
	sA.moveTo(t, f, "https://a2.example.test/mcp")

	r, err := f.applyConnections(sA, 1, deploy.Strategy{}, sA.named(t, f, 2), gen(1))
	if err != nil || r.Generation != 2 {
		t.Fatalf("rebind of A = %+v, %v; want generation 2", r, err)
	}
	sA.expectPinned(t, f, "dev", "stable", "https://a2.example.test/mcp")
	sB.expectPinned(t, f, "dev", "stable", "https://b1.example.test/mcp")
}

// Staging is not gated: a binding change there rolls out at once as one generation of the same release (issue 448,
// acceptance 4), and the same connections again write nothing.
func TestABindingChangeInStagingRollsOutAtOnce(t *testing.T) {
	f := newFixture(t)
	f.acct.EnableEnvironment("stg")
	s := f.publishWithServer(t, "staging")
	before := f.apply(t, s.agent, "stg", ver(1), gen(0))
	s.moveTo(t, f, "https://b.example.test/mcp")

	r, err := f.applyConnectionsIn(s, "stg", 1, deploy.Strategy{}, s.named(t, f, 2), gen(1))
	if err != nil || r.Generation != 2 || r.Status.Digest != before.Status.Digest || r.Status.PendingPromotion != "" {
		t.Fatalf("a binding change in stg = %+v, %v; want generation 2 of %s", r, err, before.Status.Digest)
	}
	if got := r.Spec.Connections; len(got) != 1 || got[0] != s.named(t, f, 2)[0] {
		t.Fatalf("stg reads back connections %+v, want %+v", got, s.named(t, f, 2))
	}
	s.expectPinned(t, f, "stg", "stable", "https://b.example.test/mcp")
	if k := platformtest.Value[string](f.env, `SELECT kind FROM agent_rollout_revisions WHERE agent_id = $1 AND environment_name = 'stg' AND generation = 2`, s.agent.ID); k != "rebind" {
		t.Fatalf("the revision is a %q, want a rebind", k)
	}
	if again, err := f.applyConnectionsIn(s, "stg", 1, deploy.Strategy{}, s.named(t, f, 2), gen(2)); err != nil || again.Generation != 2 {
		t.Fatalf("the same connections again = %+v, %v; want generation 2", again, err)
	}
	if n := s.revisions(t, f, "stg"); n != 2 {
		t.Fatalf("%d revisions in stg, want 2", n)
	}
}

// While a candidate runs, the rollout names the candidate's release and reads back the connections of the candidate
// slot, not those of the stable release.
func TestARunningCandidateReadsBackItsOwnConnections(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "readback")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	r := f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
	if r.Status.CandidateVersion != 2 || *r.Spec.Version != 2 {
		t.Fatalf("after the canary: %+v", r)
	}
	if got := r.Spec.Connections; len(got) != 1 || got[0] != s.named(t, f, 2)[0] {
		t.Fatalf("the apply reads back %+v, want the candidate's %+v", got, s.named(t, f, 2))
	}
	got, err := f.deploy.GetRollout(f.env.Ctx(), f.reporter, s.agent.ID, "dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Spec.Connections) != 1 || got.Spec.Connections[0] != s.named(t, f, 2)[0] {
		t.Fatalf("GetRollout reads back %+v, want the candidate's %+v", got.Spec.Connections, s.named(t, f, 2))
	}
}
