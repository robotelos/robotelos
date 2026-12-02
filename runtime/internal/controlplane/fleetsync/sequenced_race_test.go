//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync_test

import (
	"strconv"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

// Two runs of an agent report over the unary calls at once. The fleet's session is taken by whichever call reaches it
// last, and the status that is read must be that call's: the order of the session and the order of the status tables
// cannot differ. A race, so it runs many rounds; a pass is not proof, a failure is.
func TestTheStatusTablesFollowTheSessionWhenTwoRunsReportAtOnce(t *testing.T) {
	s, tn, fleetID, agents, digests := sequencedFixture(t)
	ctx := s.Env.Ctx()
	const rounds = 300
	disagree := 0
	for i := 0; i < rounds; i++ {
		a, b := "run-a-"+strconv.Itoa(i), "run-b-"+strconv.Itoa(i)
		var start, done sync.WaitGroup
		start.Add(1)
		done.Add(2)
		go func() {
			defer done.Done()
			start.Wait()
			_, _ = s.Coordinator.ReportStatusSeq(ctx, fleetID, a, 1, []fleetsync.StatusReport{status(tn.Account.ID, agents[0], 1, "Applied", digests[0])})
		}()
		go func() {
			defer done.Done()
			start.Wait()
			_, _ = s.Coordinator.ReportStatusSeq(ctx, fleetID, b, 1, []fleetsync.StatusReport{status(tn.Account.ID, agents[0], 1, "Ready", digests[0])})
		}()
		start.Done()
		done.Wait()
		epoch := platformtest.Value[string](s.Env, `SELECT epoch FROM fleet_observation_sessions WHERE fleet_id = $1`, fleetID)
		want := "Applied"
		if epoch == b {
			want = "Ready"
		}
		if phase := platformtest.Value[string](s.Env, `SELECT phase FROM agent_rollout_observations WHERE fleet_id = $1 AND agent_id = $2`, fleetID, agents[0]); phase != want {
			disagree++
		}
	}
	if disagree > 0 {
		t.Fatalf("in %d of %d rounds the status tables showed the run that no longer holds the session", disagree, rounds)
	}
}
