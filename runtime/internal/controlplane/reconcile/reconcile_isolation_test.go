//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reconcile_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/reconcile"
)

// One event that cannot be handled must not stop the others: it is backed off, retried and finally parked,
// and everything behind it reaches the fleets in the same pass.
func TestAPoisonEventIsBackedOffAndParkedWithoutBlockingTheOthers(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	worker, err := reconcile.New(s.Env.Control, reconcile.WithEventHook(func(_ context.Context, _ int64, eventType string) error {
		if eventType == "test.poison" {
			return errors.New("cannot be handled")
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	// The poison event is older than the real work behind it.
	s.Env.Exec(`INSERT INTO outbox_events (event_type, payload) VALUES ('test.poison', '{}')`)
	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	before := revision(s, fleet.ID)

	res, err := worker.Dispatch(ctx)
	if err != nil || res.Failed != 1 || res.Events == 0 {
		t.Fatalf("Dispatch = %+v, %v, want the poison event failed and the rest handled", res, err)
	}
	if after := revision(s, fleet.ID); after <= before {
		t.Fatalf("fleet revision %d -> %d: the deployment behind the poison event must still reach the fleet", before, after)
	}
	attempts := func() (int, bool) {
		return int(platformtest.Value[int32](s.Env, `SELECT attempts FROM outbox_events WHERE event_type = 'test.poison'`)),
			platformtest.Value[bool](s.Env, `SELECT next_attempt_at > now() FROM outbox_events WHERE event_type = 'test.poison'`)
	}
	if n, later := attempts(); n != 1 || !later {
		t.Fatalf("attempts = %d, retry in the future = %v, want 1 and a backoff", n, later)
	}
	// Backed off: an immediate second pass does not touch it.
	if res, _ := worker.Dispatch(ctx); res.Failed != 0 {
		t.Fatalf("a backed-off event was retried at once: %+v", res)
	}
	// Each retry fails again until it is parked.
	for range reconcile.MaxEventAttempts {
		s.Env.Exec(`UPDATE outbox_events SET next_attempt_at = now() WHERE event_type = 'test.poison' AND processed_at IS NULL`)
		if _, err := worker.Dispatch(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := worker.Parked(ctx); err != nil || n != 1 {
		t.Fatalf("parked = %d, %v, want 1", n, err)
	}
	s.Env.Exec(`UPDATE outbox_events SET next_attempt_at = now() WHERE event_type = 'test.poison'`)
	if res, _ := worker.Dispatch(ctx); res.Failed != 0 {
		t.Fatalf("a parked event was tried again: %+v", res)
	}
	// Retention removes what was handled and keeps what is parked.
	if _, err := worker.Prune(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE processed_at IS NULL OR last_error IS NOT NULL`); got != 1 {
		t.Fatalf("after pruning %d events remain unprocessed or parked, want only the parked one", got)
	}
	if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE processed_at IS NOT NULL AND last_error IS NULL`); got != 0 {
		t.Fatalf("%d handled events survived the pruning", got)
	}
}

// A Degraded report within the progress deadline is a condition, not an outcome: one probe that flakes must not
// fail a promotion for good. Past the deadline it fails.
func TestADegradedReportFailsTheDeploymentOnlyAfterTheProgressDeadline(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	worker, err := reconcile.New(s.Env.Control, reconcile.WithProgressDeadline(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	a, v1 := s.Publish(t, tn, "support")
	d, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	report(s, fleet.ID, tn.Account.ID, a.ID, "dev", 1, "Degraded", v1.Digest)
	if _, err := worker.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if status, msg := deployment(s, d.ID); status != "applying" || msg == "" {
		t.Fatalf("within the deadline: status %q, message %q, want applying with the condition", status, msg)
	}
	s.Env.Exec(`UPDATE agent_rollout_revisions SET started_at = now() - interval '2 hours' WHERE id = $1`, d.ID)
	if _, err := worker.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if status, _ := deployment(s, d.ID); status != "failed" {
		t.Fatalf("past the deadline: status %q, want failed", status)
	}
}

// A change reaches the fleets when it is committed, not at the next tick: the reconciler is woken by the database.
func TestTheReconcilerDispatchesAtOnceNotAtTheNextTick(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fleet := s.Env.NewFleet("nonprod", tn.Account)
	ctx, cancel := context.WithCancel(s.Env.Ctx())
	defer cancel()
	worker, err := reconcile.New(s.Env.Control)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = worker.Run(ctx, time.Hour) }() // the tick is out of the picture
	time.Sleep(500 * time.Millisecond)             // the listener connects, and the first pass runs
	before := revision(s, fleet.ID)
	a, _ := s.Publish(t, tn, "support")
	started := time.Now()
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	for revision(s, fleet.ID) <= before {
		if time.Since(started) > 3*time.Second {
			t.Fatalf("the fleet revision stayed at %d for 3 s after a deployment with an hour-long tick", before)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Logf("a deployment reached the fleet revision after %v", time.Since(started).Round(time.Millisecond))
}

// One revision that cannot be settled does not stop the others: it is reported, left for the next pass, and the rest
// are settled in the same one.
func TestADeploymentThatCannotBeSettledDoesNotBlockTheOthers(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	a, v1 := s.Publish(t, tn, "support")
	b, v2 := s.Publish(t, tn, "billing")
	var firstID, secondID string
	for i, ag := range []string{a.ID, b.ID} {
		d, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: ag, VersionNumber: 1, Environment: "dev"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			firstID = d.ID
		} else {
			secondID = d.ID
		}
	}
	report(s, fl.ID, tn.Account.ID, a.ID, "dev", 1, "Ready", v1.Digest)
	report(s, fl.ID, tn.Account.ID, b.ID, "dev", 1, "Ready", v2.Digest)
	worker, err := reconcile.New(s.Env.Control, reconcile.WithSettleHook(func(_ context.Context, id string) error {
		if id == firstID {
			return errors.New("cannot be settled")
		}
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	res, err := worker.Settle(ctx)
	if err == nil || !strings.Contains(err.Error(), "cannot be settled") {
		t.Fatalf("Settle error = %v, want the failure reported", err)
	}
	if res.Completed != 1 {
		t.Fatalf("Settle = %+v, want the healthy revision completed", res)
	}
	if first, _ := deployment(s, firstID); first != "applying" {
		t.Fatalf("the failing revision is %q, want it left applying", first)
	}
	if second, _ := deployment(s, secondID); second != "completed" {
		t.Fatalf("the healthy revision is %q, want completed", second)
	}
}

// With no deadline set on the worker, each environment's own decides: five minutes to begin with, and 0 fails at once.
func TestTheEnvironmentsOwnProgressDeadlineDecidesWhenADegradedDeploymentFails(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	worker, err := reconcile.New(s.Env.Control) // no override: the environment's policy applies
	if err != nil {
		t.Fatal(err)
	}
	a, v1 := s.Publish(t, tn, "support")
	d, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"})
	if err != nil {
		t.Fatal(err)
	}
	report(s, fl.ID, tn.Account.ID, a.ID, "dev", 1, "Degraded", v1.Digest)
	if _, err := worker.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if status, _ := deployment(s, d.ID); status != "applying" {
		t.Fatalf("under the default of five minutes a Degraded deployment is %q, want applying", status)
	}
	s.Env.Exec(`UPDATE environments SET progress_deadline_seconds = 0 WHERE account_id = $1 AND environment_name = 'dev'`, tn.Account.ID)
	if _, err := worker.Settle(ctx); err != nil {
		t.Fatal(err)
	}
	if status, _ := deployment(s, d.ID); status != "failed" {
		t.Fatalf("with a deadline of 0 it is %q, want failed", status)
	}
}

// The history of a rollout is bounded: the newest revisions stay, older finished ones go, and what is still applying or
// named by a promotion never does.
func TestTheHistoryOfARolloutKeepsTheNewestRevisionsAndNothingThatIsStillNeeded(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	ctx := s.Env.Ctx()
	worker, err := reconcile.New(s.Env.Control)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := s.Publish(t, tn, "support")
	for v := 2; v <= 4; v++ {
		s.Republish(t, tn, a.ID, 0.1*float64(v))
	}
	var generation int64
	for v := 1; v <= 4; v++ {
		d, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: v, Environment: "dev", ExpectedGeneration: generation})
		if err != nil {
			t.Fatal(err)
		}
		generation = d.Generation
	}
	count := func() int64 {
		return platformtest.Value[int64](s.Env, `SELECT count(*) FROM agent_rollout_revisions WHERE agent_id = $1`, a.ID)
	}
	total := count()
	if total != 4 {
		t.Fatalf("setup: %d revisions, want 4", total)
	}
	s.Env.Exec(`UPDATE agent_rollout_revisions SET status = 'completed' WHERE agent_id = $1 AND status = 'applying'`, a.ID)
	if _, err := worker.PruneRevisions(ctx, 0); err == nil {
		t.Fatal("a history of no revisions was accepted")
	}
	// Name the oldest one in a promotion: it must survive.
	oldest := platformtest.Value[string](s.Env, `SELECT id::text FROM agent_rollout_revisions WHERE agent_id = $1 ORDER BY generation LIMIT 1`, a.ID)
	s.Env.Exec(`INSERT INTO promotion_requests (account_id, agent_id, release_id, source_environment_id, target_environment_id, expected_target_generation, requested_by, deployment_id)
		SELECT $1, $2, d.release_id, e1.id, e2.id, 0, $3, d.id FROM agent_rollout_revisions d, environments e1, environments e2
		WHERE d.id = $4 AND e1.account_id = $1 AND e1.environment_name = 'dev' AND e2.account_id = $1 AND e2.environment_name = 'prod'`, tn.Account.ID, a.ID, tn.Developer.UserID, oldest)
	deleted, err := worker.PruneRevisions(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := total - 3; deleted != want { // the newest two and the one a promotion names stay
		t.Fatalf("deleted %d of %d revisions, want %d", deleted, total, want)
	}
	if platformtest.Value[int64](s.Env, `SELECT count(*) FROM agent_rollout_revisions WHERE id = $1`, oldest) != 1 {
		t.Fatal("a revision that a promotion names was deleted")
	}
	if deleted, _ := worker.PruneRevisions(ctx, 2); deleted != 0 {
		t.Fatalf("a second pass deleted %d", deleted)
	}
}

// A reconciler that dies in the middle of a pass loses nothing: its events were not marked handled, and the next worker
// handles each exactly once.
func TestAReconcilerThatDiesMidPassLeavesEveryEventForTheNextOne(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(s.Env.Ctx(), tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	pending := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE processed_at IS NULL`)
	if pending == 0 {
		t.Fatal("setup: nothing to dispatch")
	}
	before := revision(s, fl.ID)

	dying, die := context.WithCancel(s.Env.Ctx())
	a1, err := reconcile.New(s.Env.Control, reconcile.WithEventHook(func(context.Context, int64, string) error {
		die() // the process is gone before it commits anything
		return context.Canceled
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a1.Dispatch(dying); err == nil {
		t.Fatal("the pass of a dying worker reported success")
	}
	if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE processed_at IS NULL`); got != pending {
		t.Fatalf("%d events pending after the crash, want all %d still pending", got, pending)
	}
	if revision(s, fl.ID) != before {
		t.Fatal("a fleet revision moved although the pass never committed")
	}

	b, err := reconcile.New(s.Env.Control)
	if err != nil {
		t.Fatal(err)
	}
	res, err := b.Dispatch(s.Env.Ctx())
	if err != nil || int64(res.Events) != pending {
		t.Fatalf("the next worker handled %+v, %v, want all %d events", res, err, pending)
	}
	if revision(s, fl.ID) <= before {
		t.Fatal("the fleet never learned of the change")
	}
	if again, _ := b.Dispatch(s.Env.Ctx()); again.Events != 0 {
		t.Fatalf("a second pass handled %d events: they must be handled once", again.Events)
	}
}

// Retention never breaks a fleet's cursor: the revision a fleet follows is its own row, not the outbox's, so deleting
// what was handled changes nothing a fleet reads, and what is still pending stays.
func TestPruningTheOutboxChangesNothingAFleetReadsAndKeepsWhatIsPending(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	a, _ := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconciler.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	rev := revision(s, fl.ID)
	snapBefore, err := s.Coordinator.Snapshot(ctx, fl.ID)
	if err != nil {
		t.Fatal(err)
	}
	// A new change stays pending while the old ones are pruned.
	s.Republish(t, tn, a.ID, 0.4)
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 2, Environment: "dev", ExpectedGeneration: 1}); err != nil {
		t.Fatal(err)
	}
	pending := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE processed_at IS NULL`)
	handled := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE processed_at IS NOT NULL`)
	worker, _ := reconcile.New(s.Env.Control)
	deleted, err := worker.Prune(ctx, 0)
	if err != nil || deleted != handled {
		t.Fatalf("Prune = %d, %v, want the %d handled events deleted", deleted, err, handled)
	}
	if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE processed_at IS NULL`); got != pending {
		t.Fatalf("%d events pending after pruning, want %d", got, pending)
	}
	if revision(s, fl.ID) != rev {
		t.Fatal("pruning moved a fleet's revision")
	}
	if snapAfter, err := s.Coordinator.Snapshot(ctx, fl.ID); err != nil || snapAfter.Revision != snapBefore.Revision {
		t.Fatalf("the snapshot after pruning = %d, %v, want revision %d", snapAfter.Revision, err, snapBefore.Revision)
	}
	// And the pending change still reaches the fleet.
	if _, err := worker.Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	if revision(s, fl.ID) <= rev {
		t.Fatal("a pending change was lost by pruning")
	}
}

// What fleets reported is kept for weeks; the audit trail is not pruned with it.
func TestFleetEventsAreKeptForTheirRetentionAndTheAuditTrailIsNotTouched(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	a, v := s.Publish(t, tn, "support")
	if _, err := s.Deploy.Deploy(ctx, tn.Developer, deploy.DeployInput{AgentID: a.ID, VersionNumber: 1, Environment: "dev"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Coordinator.ReportStatusSeq(ctx, fl.ID, "e", 1, []fleetsync.StatusReport{{AccountID: tn.Account.ID, AgentID: a.ID, Environment: "dev", Generation: 1, Phase: "Ready", Digest: v.Digest}}); err != nil {
		t.Fatal(err)
	}
	total := platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_events`)
	audits := platformtest.Value[int64](s.Env, `SELECT count(*) FROM audit_events`)
	s.Env.Exec(`UPDATE fleet_events SET created_at = now() - interval '100 days' WHERE kind = 'fleet.session'`)
	s.Env.Exec(`UPDATE audit_events SET created_at = now() - interval '1000 days'`)
	worker, _ := reconcile.New(s.Env.Control)
	deleted, err := worker.PruneFleetEvents(ctx, reconcile.FleetEventRetention)
	if err != nil || deleted != 1 {
		t.Fatalf("PruneFleetEvents = %d, %v, want the one event older than 90 days", deleted, err)
	}
	if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_events`); got != total-1 {
		t.Fatalf("%d events remain, want %d", got, total-1)
	}
	if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM audit_events`); got != audits {
		t.Fatalf("the audit trail went from %d to %d rows: it is not pruned with the fleet events", audits, got)
	}
}

// A prune deletes in batches, and the batch boundaries must not change what it deletes: none, fewer than a batch, exactly
// a batch, an exact multiple, a multiple and a remainder. Parked events (an error recorded), recent ones and unhandled
// ones stay in every case.
func TestPruningTheOutboxInBatchesDeletesExactlyTheOldHandledEvents(t *testing.T) {
	s := stack.New(t)
	ctx := s.Env.Ctx()
	worker, err := reconcile.New(s.Env.Control, reconcile.WithPruneBatch(3))
	if err != nil {
		t.Fatal(err)
	}
	for _, old := range []int{0, 1, 3, 9, 10} {
		s.Env.Exec(`DELETE FROM outbox_events WHERE event_type LIKE 'test.prune.%'`)
		s.Env.Exec(`INSERT INTO outbox_events (event_type, payload, processed_at) SELECT 'test.prune.old', '{}', now() - interval '30 days' FROM generate_series(1, ` + itoa(old) + `)`)
		s.Env.Exec(`INSERT INTO outbox_events (event_type, payload, processed_at, last_error) VALUES ('test.prune.parked', '{}', now() - interval '30 days', 'poison')`)
		s.Env.Exec(`INSERT INTO outbox_events (event_type, payload, processed_at) VALUES ('test.prune.recent', '{}', now())`)
		s.Env.Exec(`INSERT INTO outbox_events (event_type, payload) VALUES ('test.prune.pending', '{}')`)
		deleted, err := worker.Prune(ctx, reconcile.OutboxRetention)
		if err != nil || deleted != int64(old) {
			t.Fatalf("with %d old handled events Prune = %d, %v", old, deleted, err)
		}
		if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE event_type = 'test.prune.old'`); got != 0 {
			t.Fatalf("%d old handled events remain after pruning %d", got, old)
		}
		if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM outbox_events WHERE event_type IN ('test.prune.parked', 'test.prune.recent', 'test.prune.pending')`); got != 3 {
			t.Fatalf("%d of the parked, recent and pending events remain, want 3", got)
		}
	}
}

// The same for the fleet events: only those older than the retention go, whatever the batch size.
func TestPruningFleetEventsInBatchesDeletesExactlyTheOldOnes(t *testing.T) {
	s := stack.New(t)
	tn := s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	worker, err := reconcile.New(s.Env.Control, reconcile.WithPruneBatch(3))
	if err != nil {
		t.Fatal(err)
	}
	for _, old := range []int{0, 1, 3, 9, 10} {
		s.Env.Exec(`DELETE FROM fleet_events WHERE fleet_id = '` + fl.ID + `'`)
		s.Env.Exec(`INSERT INTO fleet_events (fleet_id, kind, message, created_at) SELECT '` + fl.ID + `', 'fleet.session', 'old', now() - interval '100 days' FROM generate_series(1, ` + itoa(old) + `)`)
		s.Env.Exec(`INSERT INTO fleet_events (fleet_id, kind, message) VALUES ('` + fl.ID + `', 'fleet.session', 'recent')`)
		deleted, err := worker.PruneFleetEvents(ctx, reconcile.FleetEventRetention)
		if err != nil || deleted != int64(old) {
			t.Fatalf("with %d old events PruneFleetEvents = %d, %v", old, deleted, err)
		}
		if got := platformtest.Value[int64](s.Env, `SELECT count(*) FROM fleet_events WHERE fleet_id = '`+fl.ID+`'`); got != 1 {
			t.Fatalf("%d events remain after pruning %d, want the one recent event", got, old)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
