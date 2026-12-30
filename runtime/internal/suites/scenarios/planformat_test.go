//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Plans that an engine cannot run (robotelos/robotelos#1056, plan 3.68).

// plannedOnly is a world with one run that is planned and waits for a yes, and whose engine is gone.
func plannedOnly(t *testing.T) (*world, *Restaurant) {
	t.Helper()
	taxi := &Restaurant{}
	w := plannerWorld(t, taxiPlan)
	w.catalog, w.providers = withApproval(t), map[string]engine.Provider{"taxi.book": taxi}
	w.interp.On(askTaxiTable, InterpretWork).On("go ahead", InterpretApprove)
	return w, taxi
}

func (w *world) storedPlan() taskplanner.Plan {
	w.t.Helper()
	var p taskplanner.Plan
	if err := json.Unmarshal([]byte(w.str(`SELECT plan::text FROM robotelos_engine_runs WHERE plan IS NOT NULL`)), &p); err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) storePlan(p taskplanner.Plan) {
	w.t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET plan = $1::json, wake_at = now() WHERE plan IS NOT NULL`, string(raw)); err != nil {
		w.t.Fatal(err)
	}
}

// After a rollback the older engine leaves the run of the newer one alone, a yes for it included, and works on others. The newer engine
// finishes it.
func TestPF1_AnEngineLeavesAPlanOfALaterFormatToOneThatKnowsIt(t *testing.T) {
	w, taxi := plannedOnly(t)
	w.start(w.engine("engine-old", engine.Hooks{}))
	talk := w.converse()
	if err := talk.conv.Send(w.ctx, askTaxiTable); err != nil {
		t.Fatal(err)
	}
	w.eventually("the yes to be asked for", w.approvalOpen)
	w.eventually("the run to rest", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE lease_until IS NULL AND status = 'RUNNING'`) == 1
	})
	p := w.storedPlan()
	p.Needs = taskplanner.PlanFormat + 1
	p, err := p.WithStepOpKey("taxi", p.Steps[0].OpKey) // seals the plan again
	if err != nil {
		t.Fatal(err)
	}
	w.storePlan(p)
	epoch := w.count(`SELECT epoch FROM robotelos_engine_runs`)
	if err := talk.conv.Send(w.ctx, "go ahead"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the yes to be recorded", func() bool { return w.count(`SELECT count(*) FROM robotelos_engine_commands`) == 1 })
	time.Sleep(1500 * time.Millisecond)
	if made, _ := taxi.Counts(); made != 0 || w.count(`SELECT epoch FROM robotelos_engine_runs`) != epoch {
		t.Fatalf("the older engine took the run: %d taxis", made)
	}
	w.start(w.engine("engine-new", engine.Hooks{PlanFormat: taskplanner.PlanFormat + 1}))
	talk.hear("Done:")
	if made, _ := taxi.Counts(); made != 1 {
		t.Errorf("%d taxis, want 1", made)
	}
}

// A damaged plan is looked at once: the run is paused with the reason for an operator, and nothing is sent.
func TestPF2_ADamagedPlanIsParkedForAnOperator(t *testing.T) {
	w, taxi := plannedOnly(t)
	w.start(w.engine("engine-1", engine.Hooks{}))
	if err := w.converse().conv.Send(w.ctx, askTaxiTable); err != nil {
		t.Fatal(err)
	}
	w.eventually("the yes to be asked for", w.approvalOpen)
	w.eventually("the run to rest", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE lease_until IS NULL AND status = 'RUNNING'`) == 1
	})
	p := w.storedPlan()
	p.Steps[0].Input = json.RawMessage(`{"date":"2030-06-15","time":"18:00","destination":"elsewhere"}`)
	w.storePlan(p)
	w.eventually("the run to be paused", func() bool { return w.str(`SELECT status FROM robotelos_engine_runs`) == "PAUSED" })
	if why := w.str(`SELECT pause_reason FROM robotelos_engine_runs`); !strings.Contains(why, "the stored plan is damaged") {
		t.Errorf("the reason is %q", why)
	}
	epoch := w.count(`SELECT epoch FROM robotelos_engine_runs`)
	time.Sleep(2500 * time.Millisecond)
	if now := w.count(`SELECT epoch FROM robotelos_engine_runs`); now != epoch {
		t.Errorf("the run was taken %d more times", now-epoch)
	}
	if made, _ := taxi.Counts(); made != 0 {
		t.Errorf("%d taxis, want none", made)
	}
}
