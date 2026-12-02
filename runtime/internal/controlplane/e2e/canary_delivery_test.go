//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// A canary reaches the fleets that serve the environment: the snapshot carries the candidate and its
// share, the agent activates both releases and reports the split it applied, and the control plane
// compares that split with the desired one. These tests run the real coordinator, reconciler and
// agent against PostgreSQL; only the data plane runtime is faked.

func intp(n int) *int { return &n }

// canaryScene deploys v1 to dev, converges, publishes v2 and returns everything a scenario needs.
type canaryScene struct {
	s      *stack.Stack
	tn     stack.Tenant
	st     *site
	agent  agents.Agent
	v1, v2 agents.Release
	key    string
}

func newCanaryScene(t *testing.T) canaryScene {
	t.Helper()
	s := stack.New(t)
	tn := s.NewTenant()
	st := newSite(t, s, "nonprod", tn.Account)
	a, v1 := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	converge(t, s, st)
	v2 := s.Republish(t, tn, a.ID, 0.3)
	return canaryScene{s: s, tn: tn, st: st, agent: a, v1: v1, v2: v2, key: key(tn.Account.ID, a.ID, "dev")}
}

func (c canaryScene) apply(t *testing.T, version int, strategy deploy.Strategy) deploy.Rollout {
	t.Helper()
	r, err := c.s.Deploy.ApplyRollout(c.s.Env.Ctx(), c.tn.Developer, deploy.ApplyRolloutInput{
		AgentID: c.agent.ID, Environment: "dev", Spec: deploy.RolloutSpec{Version: intp(version), Strategy: strategy},
	})
	if err != nil {
		t.Fatalf("apply v%d %s: %v", version, strategy.Type, err)
	}
	return r
}

func steps(percents ...int) deploy.Strategy {
	s := deploy.Strategy{Type: deploy.StrategyCanary}
	for _, p := range percents {
		s.Steps = append(s.Steps, deploy.Step{Percent: p})
	}
	return s
}

func (c canaryScene) status(t *testing.T) deploy.Status {
	t.Helper()
	st, err := c.s.Deploy.Status(c.s.Env.Ctx(), c.tn.Developer, c.agent.ID, "dev")
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestACanaryReachesTheFleetAndTheAppliedSplitIsReported(t *testing.T) {
	c := newCanaryScene(t)
	r := c.apply(t, 2, steps(5, 25, 50))
	converge(t, c.s, c.st)

	got, ok := c.st.runtime.Loaded(c.key)
	if !ok || got.Digest != c.v1.Digest || got.CandidateDigest != c.v2.Digest || got.CandidatePercent != 5 || got.Generation != r.Generation {
		t.Fatalf("the runtime serves %+v, want stable v1 with candidate v2 at 5 percent at generation %d", got, r.Generation)
	}
	st := c.status(t)
	if st.Phase != deploy.PhaseReady || len(st.Observations) != 1 || st.Observations[0].CandidateDigest != c.v2.Digest || st.Observations[0].CandidatePercent != 5 {
		t.Fatalf("status = %+v, want Ready with the fleet's applied split 5 percent on v2", st)
	}
}

func TestAStepReachesTheFleetAndAFleetThatWasAwayAppliesOnlyTheLatest(t *testing.T) {
	c := newCanaryScene(t)
	c.apply(t, 2, steps(5, 25, 50))
	converge(t, c.s, c.st)

	// The fleet is unreachable while a person takes two steps.
	c.st.link.SetDown(true)
	for range 2 {
		if _, err := c.s.Deploy.AdvanceRollout(c.s.Env.Ctx(), c.tn.Developer, deploy.AdvanceInput{AgentID: c.agent.ID, Environment: "dev"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := c.st.runtime.Loaded(c.key); got.CandidatePercent != 5 {
		t.Fatalf("a fleet that is away keeps serving what it had: %+v", got)
	}
	c.st.link.SetDown(false)
	converge(t, c.s, c.st)

	got, _ := c.st.runtime.Loaded(c.key)
	if got.CandidatePercent != 50 || got.CandidateDigest != c.v2.Digest {
		t.Fatalf("after the fleet returned it serves %+v, want v2 at 50 percent", got)
	}
	if st := c.status(t); st.Phase != deploy.PhaseReady {
		t.Fatalf("status = %+v, want Ready", st)
	}
}

func TestACandidateTheDataPlaneRefusesLeavesTheStableReleaseServingAndIsDegraded(t *testing.T) {
	c := newCanaryScene(t)
	c.st.runtime.RejectDigest(c.v2.Digest)
	c.apply(t, 2, steps(10))
	converge(t, c.s, c.st)

	got, ok := c.st.runtime.Loaded(c.key)
	if !ok || got.Digest != c.v1.Digest || got.CandidateDigest != "" || got.CandidatePercent != 0 {
		t.Fatalf("the runtime serves %+v, want stable v1 alone", got)
	}
	st := c.status(t)
	if st.Phase != deploy.PhaseDegraded || len(st.Observations) != 1 || st.Observations[0].CandidateDigest != "" {
		t.Fatalf("status = %+v, want Degraded and no applied candidate", st)
	}
}

func TestAbortingACanaryRemovesTheCandidateFromTheFleetAndPromotingMakesItStable(t *testing.T) {
	c := newCanaryScene(t)
	c.apply(t, 2, steps(5, 50))
	converge(t, c.s, c.st)

	c.apply(t, 1, deploy.Strategy{}) // the stable version again: abort
	converge(t, c.s, c.st)
	got, _ := c.st.runtime.Loaded(c.key)
	if got.Digest != c.v1.Digest || got.CandidateDigest != "" {
		t.Fatalf("after the abort the runtime serves %+v, want stable v1 alone", got)
	}
	if st := c.status(t); st.Phase != deploy.PhaseReady {
		t.Fatalf("after the abort status = %+v, want Ready", st)
	}

	c.apply(t, 2, steps(5))
	converge(t, c.s, c.st)
	c.apply(t, 2, deploy.Strategy{}) // the candidate with no strategy: promote
	converge(t, c.s, c.st)
	got, _ = c.st.runtime.Loaded(c.key)
	if got.Digest != c.v2.Digest || got.CandidateDigest != "" || got.CandidatePercent != 0 {
		t.Fatalf("after the promotion the runtime serves %+v, want v2 alone", got)
	}
	if st := c.status(t); st.Phase != deploy.PhaseReady {
		t.Fatalf("after the promotion status = %+v, want Ready", st)
	}
}

func TestAFleetThatReportsAnotherSplitThanDesiredIsDegradedAndAnImpossibleReportIsRefused(t *testing.T) {
	c := newCanaryScene(t)
	r := c.apply(t, 2, steps(20))
	ctx := c.s.Env.Ctx()
	report := func(percent int, digest string) error {
		return c.s.Coordinator.ReportStatus(ctx, c.st.fleet.ID, []fleet.StatusReport{{
			AccountID: c.tn.Account.ID, AgentID: c.agent.ID, Environment: "dev", Generation: r.Generation,
			Phase: "Ready", Digest: c.v1.Digest, CandidateDigest: digest, CandidatePercent: percent,
		}})
	}
	// Ready at the desired generation, but with no candidate: the split was not applied.
	if err := report(0, ""); err != nil {
		t.Fatal(err)
	}
	if st := c.status(t); st.Phase != deploy.PhaseDegraded {
		t.Fatalf("a fleet without the desired split: status = %+v, want Degraded", st)
	}
	// The right candidate at the wrong share is also not the desired split.
	if err := report(5, c.v2.Digest); err != nil {
		t.Fatal(err)
	}
	if st := c.status(t); st.Phase != deploy.PhaseDegraded {
		t.Fatalf("a fleet at another share: status = %+v, want Degraded", st)
	}
	if err := report(20, c.v2.Digest); err != nil {
		t.Fatal(err)
	}
	if st := c.status(t); st.Phase != deploy.PhaseReady {
		t.Fatalf("the desired split: status = %+v, want Ready", st)
	}
	for name, tc := range map[string]struct {
		percent int
		digest  string
	}{"a share above 100": {101, c.v2.Digest}, "a negative share": {-1, c.v2.Digest}, "a share without a candidate": {5, ""}} {
		if err := report(tc.percent, tc.digest); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}
}

// After the control database is restored its revisions are lower than what the fleet accepted. Without an
// epoch the fleet would ignore it for ever and report on a state it no longer follows; with one, rotating it
// makes the fleet take the snapshot.
func TestAFleetFollowsARestoredControlDatabaseOnceItsEpochIsRotated(t *testing.T) {
	c := newCanaryScene(t)
	ctx := c.s.Env.Ctx()
	c.apply(t, 2, steps(5))
	converge(t, c.s, c.st)
	c.apply(t, 1, deploy.Strategy{})
	converge(t, c.s, c.st)
	accepted := c.st.agent.Accepted()
	if accepted < 3 {
		t.Fatalf("setup: the fleet accepted revision %d", accepted)
	}
	// The database goes back in time: lower revision, same epoch. The fleet refuses it.
	c.s.Env.Exec(`UPDATE fleet_revisions SET revision = 1 WHERE fleet_id = $1`, c.st.fleet.ID)
	if err := c.st.agent.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := c.st.agent.Accepted(); got != accepted {
		t.Fatalf("a lower revision of the same epoch moved the agent from %d to %d", accepted, got)
	}
	// An operator rotates the epoch; the fleet takes the snapshot whatever its revision.
	epoch, err := c.s.Coordinator.RotateEpoch(ctx)
	if err != nil || epoch == "" {
		t.Fatalf("RotateEpoch = %q, %v", epoch, err)
	}
	if err := c.st.agent.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := c.st.agent.Accepted(); got != 2 {
		t.Fatalf("after the epoch changed the agent accepted revision %d, want the restored 2", got)
	}
	if st := c.status(t); st.Phase != deploy.PhaseReady {
		t.Fatalf("status = %+v, want Ready under the new epoch", st)
	}
}
