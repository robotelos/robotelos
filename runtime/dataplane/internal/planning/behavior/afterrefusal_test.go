// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package behavior

import (
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Issue #49, step one: after a refused unit of the root, a later unit runs only if every step in it is marked (Step.AfterRefusal),
// needs no approval or confirmation, and every unit it depends on succeeded. Everything else is skipped. A refusal by the person
// (a declined approval or confirmation) and every failure that is not a refusal stop everything.

func st(key, capability string, marked bool, deps ...string) taskplanner.Step {
	return taskplanner.Step{Key: key, Capability: capability, Input: []byte(`{}`), DependsOn: deps, AfterRefusal: marked}
}

func plan(alts []taskplanner.Alternative, steps ...taskplanner.Step) taskplanner.Plan {
	return taskplanner.Plan{Steps: steps, Alternatives: alts}
}

func gated(s taskplanner.Step, approval bool) taskplanner.Step {
	if approval {
		s.Approval = true
	} else {
		s.Confirm = true
	}
	return s
}

func next(t *testing.T, p taskplanner.Plan, out map[string]Outcome) Decision {
	t.Helper()
	d, err := Next(Lower(p), out)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func intentOf(d Decision) string {
	if len(d.Intents) != 1 {
		return ""
	}
	return d.Intents[0].StepKey
}

func TestAfterRefusal(t *testing.T) {
	table := []taskplanner.Alternative{{Key: "table", Branches: []string{"t1", "t2"}}}
	cases := []struct {
		name    string
		plan    taskplanner.Plan
		out     map[string]Outcome
		intent  string   // the step that starts, or "" when none does
		status  Status   // when no step starts
		refused bool     // the final failure is a refusal
		decl    bool     // the final failure is a refusal of the person
		skipped []string // the steps skipped, on the final failure
	}{
		{
			name: "a marked unit after a refusal runs",
			plan: plan(nil, st("table", "r", false), st("reminder", "m", true)), out: map[string]Outcome{"cap:table": Refused}, intent: "reminder",
		},
		{
			name: "then the run ends with the first refusal",
			plan: plan(nil, st("table", "r", false), st("reminder", "m", true)), out: map[string]Outcome{"cap:table": Refused, "cap:reminder": Succeeded},
			status: Failure, refused: true,
		},
		{
			name: "a marked unit that runs is running",
			plan: plan(nil, st("table", "r", false), st("reminder", "m", true)), out: map[string]Outcome{"cap:table": Refused, "cap:reminder": Started},
			status: Running,
		},
		{
			name: "an unmarked unit is skipped, a marked one after it still runs",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", false), st("reminder", "m", true)), out: map[string]Outcome{"cap:table": Refused}, intent: "reminder",
			skipped: []string{"taxi"},
		},
		{
			name: "the skipped steps are listed at the end",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", false), st("reminder", "m", true)),
			out:  map[string]Outcome{"cap:table": Refused, "cap:reminder": Succeeded}, status: Failure, refused: true, skipped: []string{"taxi"},
		},
		{
			name: "marked but depending on the refused step is skipped",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", true, "table")), out: map[string]Outcome{"cap:table": Refused},
			status: Failure, refused: true, skipped: []string{"taxi"},
		},
		{
			name: "marked but depending on a skipped step is skipped",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", true, "table"), st("note", "n", true, "taxi")), out: map[string]Outcome{"cap:table": Refused},
			status: Failure, refused: true, skipped: []string{"taxi", "note"},
		},
		{
			name: "marked and depending on a step that succeeded after the refusal runs",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", true), st("note", "n", true, "taxi")), out: map[string]Outcome{"cap:table": Refused, "cap:taxi": Succeeded},
			intent: "note",
		},
		{
			name: "marked but depending on a refused set is skipped",
			plan: plan(table, st("t1", "r", false), st("t2", "r", false), st("taxi", "t", true, "table")), out: map[string]Outcome{"cap:t1": Refused, "cap:t2": Refused},
			status: Failure, refused: true, skipped: []string{"taxi"},
		},
		{
			name: "marked but needing an approval is skipped",
			plan: plan(nil, st("table", "r", false), gated(st("taxi", "t", true), true)), out: map[string]Outcome{"cap:table": Refused},
			status: Failure, refused: true, skipped: []string{"taxi"},
		},
		{
			name: "marked but needing a confirmation is skipped",
			plan: plan(nil, st("table", "r", false), gated(st("taxi", "t", true), false)), out: map[string]Outcome{"cap:table": Refused},
			status: Failure, refused: true, skipped: []string{"taxi"},
		},
		{
			name: "a failure that is not a refusal stops everything",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", true), st("note", "n", true)), out: map[string]Outcome{"cap:table": Refused, "cap:taxi": Failed},
			status: Failure,
		},
		{
			name: "a later failure names the steps passed over before it",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", false), st("note", "n", true)), out: map[string]Outcome{"cap:table": Refused, "cap:note": Failed},
			status: Failure, skipped: []string{"taxi"},
		},
		{
			name: "a running unit names only the steps passed over so far",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", false), st("note", "n", true), st("late", "l", false)),
			out:  map[string]Outcome{"cap:table": Refused, "cap:note": Started}, status: Running, skipped: []string{"taxi"},
		},
		{
			name: "a declined approval stops everything",
			plan: plan(nil, gated(st("table", "r", false), true), st("taxi", "t", true)), out: map[string]Outcome{"await:table": Refused},
			status: Failure, refused: true, decl: true,
		},
		{
			name: "a gated step after a refusal is skipped and never asked",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", true), gated(st("note", "n", true), false), st("late", "l", true)),
			out:  map[string]Outcome{"cap:table": Refused, "cap:taxi": Succeeded}, intent: "late", skipped: []string{"note"},
		},
		{
			name: "a set with a declined branch and all refused stops",
			plan: plan(table, gated(st("t1", "r", false), true), st("t2", "r", false), st("taxi", "t", true)),
			out:  map[string]Outcome{"await:t1": Refused, "cap:t2": Refused}, status: Failure, refused: true, decl: true,
		},
		{
			name: "a set refused by its providers only lets the root go on",
			plan: plan(table, st("t1", "r", false), st("t2", "r", false), st("taxi", "t", true)), out: map[string]Outcome{"cap:t1": Refused, "cap:t2": Refused},
			intent: "taxi",
		},
		{
			name: "a set that recovered from a refused branch runs on as today",
			plan: plan(table, st("t1", "r", false), st("t2", "r", false), st("taxi", "t", false, "table")), out: map[string]Outcome{"cap:t1": Refused, "cap:t2": Succeeded},
			intent: "taxi",
		},
		{
			name: "a set that recovered from a declined branch runs on as today",
			plan: plan(table, gated(st("t1", "r", false), true), st("t2", "r", false), st("taxi", "t", false, "table")), out: map[string]Outcome{"await:t1": Refused, "cap:t2": Succeeded},
			intent: "taxi",
		},
		{
			name: "a later set with one unmarked branch is skipped",
			plan: plan([]taskplanner.Alternative{{Key: "ride", Branches: []string{"r1", "r2"}}}, st("table", "r", false), st("r1", "t", true), st("r2", "t", false)),
			out:  map[string]Outcome{"cap:table": Refused}, status: Failure, refused: true, skipped: []string{"r1", "r2"},
		},
		{
			name: "a later set with all branches marked runs",
			plan: plan([]taskplanner.Alternative{{Key: "ride", Branches: []string{"r1", "r2"}}}, st("table", "r", false), st("r1", "t", true), st("r2", "t", true)),
			out:  map[string]Outcome{"cap:table": Refused, "cap:r1": Refused}, intent: "r2",
		},
		{
			name: "a plan with no marked step stops at the first refusal as today",
			plan: plan(nil, st("table", "r", false), st("taxi", "t", false), st("note", "n", false)), out: map[string]Outcome{"cap:table": Refused},
			status: Failure, refused: true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := next(t, c.plan, c.out)
			if got := intentOf(d); got != c.intent {
				t.Fatalf("started %q, want %q: %+v", got, c.intent, d)
			}
			if !reflect.DeepEqual(d.Skipped, c.skipped) {
				t.Errorf("skipped %v, want %v", d.Skipped, c.skipped)
			}
			if c.intent != "" {
				return
			}
			if d.Status != c.status || d.Refused != c.refused || d.Declined != c.decl || len(d.Intents) != 0 || len(d.Awaits) != 0 {
				t.Errorf("decision %+v, want status %s refused %v declined %v", d, c.status, c.refused, c.decl)
			}
		})
	}
}

// A plan with no marked step gives exactly today's decision after a refusal: the first failure, with no path, no intents and no list.
func TestAnUnmarkedPlanGivesTodaysDecisionAfterARefusal(t *testing.T) {
	d := next(t, plan(nil, st("table", "r", false), st("taxi", "t", false, "table")), map[string]Outcome{"cap:table": Refused})
	if want := (Decision{Status: Failure, Refused: true}); !reflect.DeepEqual(d, want) {
		t.Errorf("decision %+v, want %+v", d, want)
	}
}

// RootFailed tells whether a unit of the root failed, so that the engine does not announce a next step that will not come.
func TestRootFailedIsSetOnlyWhenAUnitOfTheRootFailed(t *testing.T) {
	table := []taskplanner.Alternative{{Key: "table", Branches: []string{"t1", "t2"}}}
	recovered := next(t, plan(table, st("t1", "r", false), st("t2", "r", false), st("taxi", "t", false)), map[string]Outcome{"cap:t1": Refused, "cap:t2": Succeeded})
	if recovered.RootFailed {
		t.Error("a set that recovered is no failed unit")
	}
	past := next(t, plan(nil, st("table", "r", false), st("taxi", "t", true)), map[string]Outcome{"cap:table": Refused})
	if !past.RootFailed || intentOf(past) != "taxi" {
		t.Errorf("a run past a refusal has a failed unit: %+v", past)
	}
}
