// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package behavior

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Measurement M0 of issue 48 (https://github.com/robotelos/robotelos/issues/48), B3 and B4 at the level of the tree. No model: a scripted
// proposal is compiled and lowered, and the outcomes of the leaves are written by the test. Each test PINS today's behavior, so that
// main stays green; the comment says what is measured and which issue turns it around.

func proposed(steps ...taskplanner.ProposedStep) taskplanner.Plan {
	var p taskplanner.Proposal
	p.PlanFormat, p.Intent = taskplanner.Format, "GOAL"
	p.Goal.Statement = "An evening out"
	p.Steps = steps
	plan, err := taskplanner.Compile(p, nil)
	if err != nil {
		panic(err)
	}
	return plan
}

func step(key, capability string, after ...string) taskplanner.ProposedStep {
	return taskplanner.ProposedStep{Key: key, Capability: capability, Input: json.RawMessage(`{}`), DependsOn: after}
}

func keysOf(p taskplanner.Plan) []string {
	var out []string
	for _, s := range p.Steps {
		out = append(out, s.Key)
	}
	return out
}

// walk runs the tree the way the engine does: every step it hands out succeeds, except the one in refuse, which is refused. It returns
// the steps in the order they were handed out and the status the tree ends with.
func walk(t *testing.T, plan taskplanner.Plan, refuse string) ([]string, Status) {
	t.Helper()
	tree := Lower(plan)
	outcomes := map[string]Outcome{}
	var order []string
	for range plan.Steps {
		d, err := Next(tree, outcomes)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Intents) == 0 {
			return order, d.Status
		}
		for _, in := range d.Intents {
			order = append(order, in.StepKey)
			if in.StepKey == refuse {
				outcomes[in.NodeKey] = Refused
			} else {
				outcomes[in.NodeKey] = Succeeded
			}
		}
	}
	d, err := Next(tree, outcomes)
	if err != nil {
		t.Fatal(err)
	}
	return order, d.Status
}

// B3. Measures: two steps with no dependency, written table first and reminder second. Pinned: they run in the order of their keys
// (plan.go order: the smallest ready key first), not in the order written. A written dependsOn is what orders them. The design of the
// planner fallback ordering (no issue yet, follow-up) flips the first part.
func TestLongPlansPinStepsWithoutDependencyRunByKeyNotInWrittenOrder(t *testing.T) {
	free := proposed(step("z_table", "restaurant.reserve"), step("a_reminder", "reminder.create"))
	if got := keysOf(free); !slices.Equal(got, []string{"a_reminder", "z_table"}) {
		t.Fatalf("the plan order is %v, want the reminder first although it was written second", got)
	}
	if order, status := walk(t, free, ""); !slices.Equal(order, []string{"a_reminder", "z_table"}) || status != Success {
		t.Fatalf("handed out %v (%s), want the reminder before the table", order, status)
	}

	ordered := proposed(step("z_table", "restaurant.reserve"), step("a_reminder", "reminder.create", "z_table"))
	if order, status := walk(t, ordered, ""); !slices.Equal(order, []string{"z_table", "a_reminder"}) || status != Success {
		t.Fatalf("with dependsOn handed out %v (%s), want the table before the reminder", order, status)
	}
}

// eveningPlan is the base request as a proposal: a table, and after it a taxi there, a reminder and a taxi back, written in that order
// (table, taxi_there, reminder, taxi_back).
func eveningPlan() taskplanner.Plan {
	return proposed(
		step("table", "restaurant.reserve"),
		step("taxi_there", "taxi.book", "table"),
		step("reminder", "reminder.create", "table"),
		step("taxi_back", "taxi.book", "table"),
	)
}

// B3, four steps. Measures: the order of the base request. Pinned: the table first (it is depended on), then the three that wait for it
// by key: reminder, taxi_back, taxi_there; the taxi back goes before the taxi there. No issue yet: a follow-up decides whether independent steps run in the written order.
func TestLongPlansPinFourStepsThatWaitForTheTableRunByKey(t *testing.T) {
	want := []string{"table", "reminder", "taxi_back", "taxi_there"}
	if got := keysOf(eveningPlan()); !slices.Equal(got, want) {
		t.Fatalf("plan order %v, want %v", got, want)
	}
	if order, status := walk(t, eveningPlan(), ""); !slices.Equal(order, want) || status != Success {
		t.Fatalf("handed out %v (%s), want %v", order, status, want)
	}
}

// B4. Measures: a refusal at each of the four positions of the run order. Pinned: the tree is one sequence, so the first refusal stops
// every later step, also the ones that do not depend on the refused one (the reminder and the taxis depend only on the table). Steps
// before the refusal stay done; the tree does not undo them. Known fault: issue 49 (a refusal stops steps that do not depend on it).
// Issue 49 flips the rows where later steps are not started.
func TestLongPlansPinARefusalStopsEveryLaterStepAtEachPosition(t *testing.T) {
	for _, tc := range []struct {
		refuse string
		handed []string // handed out, the refused one last
	}{
		{"table", []string{"table"}},
		{"reminder", []string{"table", "reminder"}},
		{"taxi_back", []string{"table", "reminder", "taxi_back"}},
		{"taxi_there", []string{"table", "reminder", "taxi_back", "taxi_there"}},
	} {
		t.Run(tc.refuse, func(t *testing.T) {
			order, status := walk(t, eveningPlan(), tc.refuse)
			if !slices.Equal(order, tc.handed) || status != Failure {
				t.Fatalf("refused %s: handed out %v (%s), want %v and %s", tc.refuse, order, status, tc.handed, Failure)
			}
		})
	}
}
