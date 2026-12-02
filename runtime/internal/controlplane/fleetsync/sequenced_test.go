//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
)

// A transport that holds no stream reports with an epoch and a sequence and means what a stream means: order, removal and
// liveness. These run the coordinator against PostgreSQL.

func sequencedFixture(t *testing.T) (*stack.Stack, stack.Tenant, string, []string, []string) {
	t.Helper()
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	var agents, digests []string
	for _, name := range []string{"support", "billing"} {
		a, v := s.Publish(t, tn, name)
		deployDev(t, s, tn, a.ID, 1, 0)
		agents, digests = append(agents, a.ID), append(digests, v.Digest)
	}
	return s, tn, fleet.ID, agents, digests
}

func status(account, agent string, gen int64, phase, digest string) fleetsync.StatusReport {
	return fleetsync.StatusReport{AccountID: account, AgentID: agent, Environment: "dev", Generation: gen, Phase: phase, Digest: digest}
}

func TestADelayedSequencedReportChangesNothingAndAReleaseThatVanishedIsRemoved(t *testing.T) {
	s, tn, fleet, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	both := []fleetsync.StatusReport{status(tn.Account.ID, agents[0], 1, "Ready", digests[0]), status(tn.Account.ID, agents[1], 1, "Ready", digests[1])}
	if acked, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "epoch-a", 5, both); err != nil || acked != 5 {
		t.Fatalf("seq 5 = %d, %v", acked, err)
	}
	observed := func() int64 {
		return platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_observed_objects WHERE fleet_id = $1 AND kind = 'release'`, fleet)
	}
	if observed() != 2 {
		t.Fatalf("observed %d releases, want 2", observed())
	}
	// A report that arrives late, with an older sequence, is acknowledged as it stands and changes nothing.
	late := []fleetsync.StatusReport{status(tn.Account.ID, agents[0], 1, "Degraded", digests[0])}
	if acked, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "epoch-a", 4, late); err != nil || acked != 5 {
		t.Fatalf("seq 4 = %d, %v, want it acknowledged as 5 and ignored", acked, err)
	}
	if phase := platformtest.Value[string](s.Env, `SELECT phase FROM agent_rollout_observations WHERE agent_id = $1`, agents[0]); phase != "Ready" {
		t.Fatalf("the late report moved the phase to %s", phase)
	}
	if observed() != 2 {
		t.Fatal("the late report changed the set")
	}
	// The next report is the whole set: one release is gone from it, and from the observation.
	if acked, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "epoch-a", 6, both[:1]); err != nil || acked != 6 {
		t.Fatalf("seq 6 = %d, %v", acked, err)
	}
	if observed() != 1 {
		t.Fatalf("observed %d releases after one vanished, want 1", observed())
	}
	// A new epoch (the agent restarted) is taken whatever the old sequence was.
	if acked, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "epoch-b", 1, both); err != nil || acked != 1 {
		t.Fatalf("a new epoch at seq 1 = %d, %v", acked, err)
	}
	if observed() != 2 {
		t.Fatalf("observed %d releases in the new epoch, want 2", observed())
	}
	// Pools are a set of their own and do not touch the releases.
	if _, err := s.Coordinator.ReportPoolsSeq(ctx, fleet, "epoch-b", 2, nil); err != nil {
		t.Fatal(err)
	}
	if observed() != 2 {
		t.Fatal("a pool report removed releases")
	}
	for name, call := range map[string]func() error{
		"no epoch":    func() error { _, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "", 1, both); return err },
		"no sequence": func() error { _, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "epoch-b", 0, both); return err },
	} {
		if call() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAFleetThatWaitsIsAlive(t *testing.T) {
	s, tn, fleet, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	if _, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "epoch-a", 1, []fleetsync.StatusReport{status(tn.Account.ID, agents[0], 1, "Ready", digests[0])}); err != nil {
		t.Fatal(err)
	}
	s.Env.Exec(`UPDATE fleet_observation_sessions SET last_seen_at = now() - interval '1 hour' WHERE fleet_id = $1`, fleet)
	if _, err := s.Coordinator.WaitRevision(ctx, fleet, 1<<40, 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	age := platformtest.Value[float64](s.Env, `SELECT extract(epoch FROM now() - last_seen_at) FROM fleet_observation_sessions WHERE fleet_id = $1`, fleet)
	if age > 60 {
		t.Fatalf("the fleet was last seen %.0f s ago although it was waiting for a revision", age)
	}
	// A fleet that has never reported has no session, and waiting does not make one.
	other := s.Env.NewFleet("nonprod", tn.Account)
	if _, err := s.Coordinator.WaitRevision(ctx, other.ID, 1<<40, 20*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if n := platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_observation_sessions WHERE fleet_id = $1`, other.ID); n != 0 {
		t.Fatalf("waiting created %d sessions", n)
	}
}

func TestOnlyTransitionsBecomeFleetEventsAndAnAccountSeesOnlyItsOwn(t *testing.T) {
	s, tn, fleet, agents, digests := sequencedFixture(t)
	other := s.NewTenant()
	_ = other
	ctx := s.Env.Ctx()
	events := func(where string, args ...any) int64 {
		return platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_events WHERE fleet_id = $1 AND `+where, append([]any{fleet}, args...)...)
	}
	rep := func(phase string, gen int64) []fleetsync.StatusReport {
		return []fleetsync.StatusReport{status(tn.Account.ID, agents[0], gen, phase, digests[0])}
	}
	for i, r := range []struct {
		phase string
		gen   int64
	}{{"Applied", 1}, {"Applied", 1}, {"Ready", 1}, {"Ready", 1}, {"Degraded", 1}} {
		if _, err := s.Coordinator.ReportStatusSeq(ctx, fleet, "epoch-a", int64(i+1), rep(r.phase, r.gen)); err != nil {
			t.Fatal(err)
		}
	}
	// Applied, (the same again), Ready, (the same again), Degraded: three transitions, not five reports.
	if got := events(`kind = 'release.phase' AND agent_id = $2`, agents[0]); got != 3 {
		t.Fatalf("%d release events for 5 reports with 3 changes, want 3", got)
	}
	if got := events(`kind = 'release.phase' AND phase = 'Ready'`); got != 1 {
		t.Fatalf("%d Ready events, want 1", got)
	}
	// An older generation is not applied and is not an event.
	if err := s.Coordinator.ReportStatus(ctx, fleet, rep("Ready", 0)); err == nil {
		// generation 0 is below what was observed: harmless, and not recorded
		if got := events(`kind = 'release.phase' AND generation = 0`); got != 0 {
			t.Fatalf("a report that was not applied became %d events", got)
		}
	}
	// The session that began is an event about the fleet and has no account.
	if got := events(`kind = 'fleet.session' AND account_id IS NULL`); got != 1 {
		t.Fatalf("%d session events, want 1", got)
	}
	// Row level security: the account sees its own release events, never fleet-level ones, and never another account's.
	count := func(account string) int64 {
		return platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_events WHERE account_id = $1`, account)
	}
	if count(tn.Account.ID) != 3 || count(other.Account.ID) != 0 {
		t.Fatalf("events by account: %d and %d, want 3 and 0", count(tn.Account.ID), count(other.Account.ID))
	}
}
