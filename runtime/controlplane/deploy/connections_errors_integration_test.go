//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy_test

import (
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// boundedDeploy is a deployment service whose connections give up a lock wait after a short bound, the way a
// production process does with ROBOTELOS_DB_LOCK_TIMEOUT.
func boundedDeploy(t *testing.T, f fixture) *deploy.Service {
	t.Helper()
	ds, err := deploy.New(f.env.Bounded(f.env.Schema.App, 300*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

// holdTableLock takes a table lock in mode in a second session and keeps it until the returned release or the end of
// the test.
func holdTableLock(t *testing.T, f fixture, table, mode string) (release func()) {
	t.Helper()
	ctx := f.env.Ctx()
	holder, err := f.env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `LOCK TABLE `+table+` IN `+mode+` MODE`); err != nil {
		_ = holder.Rollback(ctx)
		t.Fatal(err)
	}
	done := false
	release = func() {
		if !done {
			done = true
			_ = holder.Rollback(ctx)
		}
	}
	t.Cleanup(release)
	return release
}

// expectNothingWritten checks that the rollout in env is still at generation g and that generation g+1 has neither a
// revision nor a connection: the refused change was rolled back as a whole.
func (s served) expectNothingWritten(t *testing.T, f fixture, env string, g int64) {
	t.Helper()
	if now := s.currentGeneration(t, f, env); now != g {
		t.Fatalf("the rollout in %s is at generation %d, want it unchanged at %d", env, now, g)
	}
	if n := platformtest.Value[int64](f.env, `SELECT count(*) FROM agent_rollout_revisions WHERE agent_id = $1 AND environment_name = $2 AND generation = $3`,
		s.agent.ID, env, g+1); n != 0 {
		t.Fatalf("generation %d has %d revisions after the refused change", g+1, n)
	}
	if n := platformtest.Value[int64](f.env, `SELECT count(*) FROM agent_rollout_connections c JOIN environments e ON e.id = c.environment_id
		WHERE c.agent_id = $1 AND e.environment_name = $2 AND c.generation = $3`, s.agent.ID, env, g+1); n != 0 {
		t.Fatalf("generation %d pins %d connections after the refused change", g+1, n)
	}
}

// rolledForward deploys v1 to dev at the first address, marks it known-good, and deploys v2 at a second address, so
// a rollback returns to v1 and restores the connections of generation 1.
func rolledForward(t *testing.T, f fixture) served {
	t.Helper()
	s := f.publishWithServer(t, "rollback")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	s.completed(t, f, "dev", 1)
	f.republish(t, s.agent.ID, 0.3)
	s.moveTo(t, f, "https://b.example.test/mcp")
	f.apply(t, s.agent, "dev", ver(2), gen(1))
	return s
}

// A stable release whose generation holds fewer connections than its version has MCP servers (a generation written
// before connections were pinned) cannot be carried into a canary: the change is refused, not served without the
// missing connection.
func TestACanaryIsRefusedWhenTheStableConnectionsCannotAllBeCarried(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "short")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	f.republish(t, s.agent.ID, 0.3)
	f.env.Exec(`DELETE FROM agent_rollout_connections WHERE agent_id = $1 AND generation = 1`, s.agent.ID)

	err := f.applyStrategyErr(s.agent, "dev", ver(2), canary(10, 50), false)
	if err == nil {
		t.Fatal("a canary was started although the stable connections could not be carried")
	}
	if errors.Is(err, core.ErrFailedPrecondition) || errors.Is(err, core.ErrInvalid) {
		t.Fatalf("err = %v, want an internal error, not a caller error", err)
	}
	s.expectNothingWritten(t, f, "dev", 1)
}

// A step whose connections cannot be copied because another session holds the table fails with a lock timeout and
// leaves the canary where it was.
func TestAStepThatCannotCopyTheConnectionsTimesOutAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	s := f.publishWithServer(t, "step")
	f.apply(t, s.agent, "dev", ver(1), gen(0))
	f.republish(t, s.agent.ID, 0.3)
	f.applyStrategy(t, s.agent, "dev", 2, canary(10, 50), false, gen(1))
	ds := boundedDeploy(t, f)

	for _, lock := range []struct{ table, mode string }{
		{"agent_rollout_connections", "EXCLUSIVE"},    // the count reads, the copy waits
		{"agent_version_servers", "ACCESS EXCLUSIVE"}, // the count of the version's servers waits
	} {
		release := holdTableLock(t, f, lock.table, lock.mode)
		_, err := ds.AdvanceRollout(f.env.Ctx(), f.developer, deploy.AdvanceInput{AgentID: s.agent.ID, Environment: "dev"})
		release()
		if !errors.Is(err, pglock.ErrLockTimeout) {
			t.Fatalf("%s locked: err = %v, want ErrLockTimeout", lock.table, err)
		}
		s.expectNothingWritten(t, f, "dev", 2)
	}
	s.expectPinned(t, f, "dev", "candidate", "https://a.example.test/mcp")
}

// A rollback that cannot read or copy the connections it restores fails with a lock timeout and leaves the release it
// was asked to replace in place.
func TestARollbackThatCannotRestoreTheConnectionsTimesOutAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	s := rolledForward(t, f)
	ds := boundedDeploy(t, f)

	for _, lock := range []struct{ table, mode string }{
		{"agent_version_servers", "ACCESS EXCLUSIVE"},     // the count of the version's servers waits
		{"agent_rollout_connections", "ACCESS EXCLUSIVE"}, // the count of the revision's connections waits
		{"agent_rollout_connections", "EXCLUSIVE"},        // the count reads, the copy waits
	} {
		release := holdTableLock(t, f, lock.table, lock.mode)
		_, err := ds.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "dev", ExpectedGeneration: 2})
		release()
		if !errors.Is(err, pglock.ErrLockTimeout) {
			t.Fatalf("%s in %s mode locked: err = %v, want ErrLockTimeout", lock.table, lock.mode, err)
		}
		s.expectNothingWritten(t, f, "dev", 2)
	}
	s.expectPinned(t, f, "dev", "stable", "https://b.example.test/mcp")

	// Once the tables are free the same rollback restores the connections of generation 1.
	if _, err := ds.Rollback(f.env.Ctx(), f.developer, deploy.RollbackInput{AgentID: s.agent.ID, Environment: "dev", ExpectedGeneration: 2}); err != nil {
		t.Fatalf("Rollback after the locks were released: %v", err)
	}
	s.expectPinned(t, f, "dev", "stable", "https://a.example.test/mcp")
}
