//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"errors"
	"strconv"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// Review findings on the observation stream (ADR 0015, decision 4). Each test states what the ADR promises and fails
// today for the reason named in its comment. They run against PostgreSQL like the other tests of this package.

func releaseObject(account, agent string, gen int64, phase, digest string) fleet.ObservedObject {
	return fleet.ObservedObject{Kind: "release", Name: account + "/" + agent + "/dev", Generation: gen, Phase: phase, Digest: digest}
}

// Finding 1. ADR 0015 decision 4: "an object that disappeared while disconnected disappears". The code deletes it from
// fleet_observed_objects, but the status read model and the reconciler read agent_rollout_observations, which keeps the
// last observation of a release the fleet no longer reports.
func TestAReleaseThatVanishedFromAFleetIsNoLongerObservedWhereStatusIsRead(t *testing.T) {
	s, tn, fleetID, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	both := []fleetsync.StatusReport{status(tn.Account.ID, agents[0], 1, "Ready", digests[0]), status(tn.Account.ID, agents[1], 1, "Ready", digests[1])}
	if _, err := s.Coordinator.ReportStatusSeq(ctx, fleetID, "epoch-a", 1, both); err != nil {
		t.Fatal(err)
	}
	// The fleet stops serving the second agent and reports only the first.
	if _, err := s.Coordinator.ReportStatusSeq(ctx, fleetID, "epoch-a", 2, both[:1]); err != nil {
		t.Fatal(err)
	}
	if n := platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_observed_objects WHERE fleet_id = $1 AND kind = 'release'`, fleetID); n != 1 {
		t.Fatalf("fleet_observed_objects holds %d releases, want 1 (this part works)", n)
	}
	if n := platformtest.Value[int64](s.Env, `SELECT count(*) FROM agent_rollout_observations WHERE fleet_id = $1 AND agent_id = $2`, fleetID, agents[1]); n != 0 {
		t.Fatalf("agent_rollout_observations still holds %d row(s) of a release the fleet no longer reports; status and the settle step read it", n)
	}
}

// Finding 1, over the stream: the same rule for a delete message and for a new epoch whose state of the world omits a release.
func TestTheStreamRemovesAVanishedReleaseFromTheStatusTablesToo(t *testing.T) {
	s, tn, fleetID, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	if err := s.Coordinator.BeginObservation(ctx, fleetID, "epoch-a", "test"); err != nil {
		t.Fatal(err)
	}
	world := []fleet.ObservedObject{
		releaseObject(tn.Account.ID, agents[0], 1, "Ready", digests[0]),
		releaseObject(tn.Account.ID, agents[1], 1, "Ready", digests[1]),
	}
	if _, err := s.Coordinator.ApplyState(ctx, fleetID, "epoch-a", 1, world); err != nil {
		t.Fatal(err)
	}
	rows := func(agent string) int64 {
		return platformtest.Value[int64](s.Env, `SELECT count(*) FROM agent_rollout_observations WHERE fleet_id = $1 AND agent_id = $2`, fleetID, agent)
	}
	if rows(agents[0]) != 1 || rows(agents[1]) != 1 {
		t.Fatalf("setup: %d and %d observation rows, want 1 and 1", rows(agents[0]), rows(agents[1]))
	}
	// An explicit delete message.
	if _, err := s.Coordinator.ApplyDelete(ctx, fleetID, "epoch-a", 2, "release", tn.Account.ID+"/"+agents[1]+"/dev"); err != nil {
		t.Fatal(err)
	}
	if rows(agents[1]) != 0 {
		t.Errorf("a delete message left %d observation row(s)", rows(agents[1]))
	}
	// A restarted agent (new epoch) whose state of the world no longer has the first release.
	if err := s.Coordinator.BeginObservation(ctx, fleetID, "epoch-b", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Coordinator.ApplyState(ctx, fleetID, "epoch-b", 1, nil); err != nil {
		t.Fatal(err)
	}
	if rows(agents[0]) != 0 {
		t.Errorf("an empty state of the world in a new epoch left %d observation row(s)", rows(agents[0]))
	}
}

// Finding 2. A stream that has been superseded must not write after the newer stream has. The session check and the write to the
// status tables are separate transactions, so a slow old stream can land its write last. This is a race: it runs many rounds and
// fails if the old stream's phase ever wins. A pass is not proof; a failure is.
func TestASupersededStreamCannotOverwriteWhatTheNewerStreamReported(t *testing.T) {
	s, tn, fleetID, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	const rounds = 300
	stale := 0
	for i := 0; i < rounds; i++ {
		oldEpoch, newEpoch := "old-"+strconv.Itoa(i), "new-"+strconv.Itoa(i)
		if err := s.Coordinator.BeginObservation(ctx, fleetID, oldEpoch, "test"); err != nil {
			t.Fatal(err)
		}
		var start, done sync.WaitGroup
		start.Add(1)
		done.Add(2)
		go func() { // the old stream reports Progressing
			defer done.Done()
			start.Wait()
			_, _ = s.Coordinator.ApplyUpsert(ctx, fleetID, oldEpoch, 1, releaseObject(tn.Account.ID, agents[0], 1, "Applied", digests[0]))
		}()
		go func() { // the new stream begins and reports Ready
			defer done.Done()
			start.Wait()
			if err := s.Coordinator.BeginObservation(ctx, fleetID, newEpoch, "test"); err != nil {
				return
			}
			_, _ = s.Coordinator.ApplyUpsert(ctx, fleetID, newEpoch, 1, releaseObject(tn.Account.ID, agents[0], 1, "Ready", digests[0]))
		}()
		start.Done()
		done.Wait()
		// The new stream began after the old one; whatever the old one managed, the table must end with the new stream's word.
		if phase := platformtest.Value[string](s.Env, `SELECT phase FROM agent_rollout_observations WHERE fleet_id = $1 AND agent_id = $2`, fleetID, agents[0]); phase != "Ready" {
			stale++
		}
	}
	if stale > 0 {
		t.Fatalf("in %d of %d rounds a superseded stream's report overwrote the newer stream's", stale, rounds)
	}
}

// Finding 3. A repeated hello with the epoch the session already has must not rewind the sequence: the stream's own order is what
// makes a delayed message harmless. Today BeginObservation sets last_seq = 0 on any hello, so a delayed older message is applied.
func TestARepeatedHelloOfTheSameEpochDoesNotLetAnOldMessageThrough(t *testing.T) {
	s, tn, fleetID, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	if err := s.Coordinator.BeginObservation(ctx, fleetID, "epoch-a", "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Coordinator.ApplyUpsert(ctx, fleetID, "epoch-a", 5, releaseObject(tn.Account.ID, agents[0], 1, "Ready", digests[0])); err != nil {
		t.Fatal(err)
	}
	// The same agent run says hello again (a retried connect, or a second connection of the same run).
	if err := s.Coordinator.BeginObservation(ctx, fleetID, "epoch-a", "test"); err != nil {
		t.Fatal(err)
	}
	if last := platformtest.Value[int64](s.Env, `SELECT last_seq FROM fleet_observation_sessions WHERE fleet_id = $1`, fleetID); last != 5 {
		t.Errorf("last_seq is %d after a repeated hello of the same epoch, want 5", last)
	}
	// A message of that run that was delayed in the network: sequence 3, an older state.
	acked, err := s.Coordinator.ApplyUpsert(ctx, fleetID, "epoch-a", 3, releaseObject(tn.Account.ID, agents[0], 1, "Degraded", digests[0]))
	if err != nil {
		t.Fatal(err)
	}
	if acked != 5 {
		t.Errorf("the delayed message was acknowledged as %d, want it ignored and answered with 5", acked)
	}
	if phase := platformtest.Value[string](s.Env, `SELECT phase FROM agent_rollout_observations WHERE fleet_id = $1 AND agent_id = $2`, fleetID, agents[0]); phase != "Ready" {
		t.Errorf("the delayed message moved the phase to %s", phase)
	}
}

// Finding 3, the part that needs a decision. Two runs of one agent (a rolling update) each supersede the other. This pins the
// current rule so a change to it is deliberate: a stream with an epoch that is not the current one gets ErrSuperseded.
func TestAStreamWithAnEpochThatIsNotCurrentIsToldItIsSuperseded(t *testing.T) {
	s, tn, fleetID, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	if err := s.Coordinator.BeginObservation(ctx, fleetID, "epoch-a", "test"); err != nil {
		t.Fatal(err)
	}
	if err := s.Coordinator.BeginObservation(ctx, fleetID, "epoch-b", "test"); err != nil {
		t.Fatal(err)
	}
	_, err := s.Coordinator.ApplyUpsert(ctx, fleetID, "epoch-a", 1, releaseObject(tn.Account.ID, agents[0], 1, "Ready", digests[0]))
	if !errors.Is(err, fleetsync.ErrSuperseded) {
		t.Fatalf("a write from the older epoch returned %v, want ErrSuperseded", err)
	}
}
