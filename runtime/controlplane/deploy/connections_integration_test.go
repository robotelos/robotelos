//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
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
