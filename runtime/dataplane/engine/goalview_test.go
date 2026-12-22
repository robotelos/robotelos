// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// lookThenAct is a plan of two steps: look, then act; watch makes the first a watch or a wait.
func lookThenAct(watch *taskplanner.Watch) *taskplanner.Plan {
	return &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "look", Capability: "source.read", Watch: watch},
		{Key: "act", Capability: "thing.do", DependsOn: []string{"look"}},
	}}
}

// Every state of a goal follows from the ledger alone, and in the order in which it matters to the person: what is over, what they asked
// for and is not applied yet, what stopped, what they put on hold, what waits for them, what waits for the world, and only then the work.
func TestTheStateOfAGoalFollowsFromTheLedger(t *testing.T) {
	until, due := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC), time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)
	watch := &taskplanner.Watch{EverySeconds: 60, Until: until.Format(time.RFC3339), Field: "x", Op: "exists"}
	wait := &taskplanner.Watch{Until: until.Format(time.RFC3339)}
	if watch.PureWait() || !wait.PureWait() {
		t.Fatal("the watch and the wait of this test are not what they say")
	}
	timer := map[string]time.Time{"r1/timer/cap:look": due}
	key := func(p *taskplanner.Plan, step string) string { return opKeyFor(p, "cap:"+step) }
	question := []byte(`{"ask":[{"field":"time","description":"What time."}]}`)
	yes, asks := []string{"Does the thing."}, []string{"How many."}

	for name, tc := range map[string]struct {
		run       goalRun
		asks, yes []string
		want      GoalState
		reason    string
		reports   []string
	}{
		"no plan yet":              {run: goalRun{status: runRunning}, want: GoalPlanning},
		"a question before a plan": {run: goalRun{status: "COMPLETED", question: question}, want: GoalNeedsAnswer},
		"steps under way":          {run: goalRun{status: runRunning, goal: "ACTIVE", plan: lookThenAct(nil)}, want: GoalWorking},
		"waits for a value":        {run: goalRun{status: runRunning, goal: "ACTIVE", plan: lookThenAct(nil)}, asks: asks, want: GoalNeedsAnswer},
		"waits for a yes":          {run: goalRun{status: runRunning, goal: "ACTIVE", plan: lookThenAct(nil)}, yes: yes, asks: asks, want: GoalNeedsApproval},
		"watches":                  {run: goalRun{status: runRunning, goal: "ACTIVE", plan: lookThenAct(watch), timers: timer}, want: GoalWatching},
		"waits for a time":         {run: goalRun{status: runRunning, goal: "ACTIVE", plan: lookThenAct(wait), timers: timer}, want: GoalWaiting},
		"a yes comes before a watch": {
			run: goalRun{status: runRunning, goal: "ACTIVE", plan: lookThenAct(watch), timers: timer}, yes: yes, want: GoalNeedsApproval,
		},
		"a change that is recorded":        {run: goalRun{status: runRunning, goal: "ACTIVE", pending: true, plan: lookThenAct(nil)}, yes: yes, want: GoalChanging},
		"a stop that is recorded":          {run: goalRun{status: runRunning, goal: "ACTIVE", pending: true, stopping: true}, want: GoalStopping},
		"on hold, with a question open":    {run: goalRun{status: runRunning, goal: "SUSPENDED", plan: lookThenAct(nil)}, asks: asks, want: GoalOnHold},
		"achieved, while it still reports": {run: goalRun{status: runRunning, goal: "ACHIEVED", plan: lookThenAct(nil)}, want: GoalAchieved},
		"achieved and told": {
			run:  goalRun{status: "COMPLETED", goal: "ACHIEVED", plan: lookThenAct(nil), ops: map[string]steps.OpState{"r/goal_1/achieved": steps.StateSucceeded}},
			want: GoalAchieved, reports: []string{reportEventID("r1", "r/goal_1/achieved")},
		},
		"stopped by itself": {
			run:  goalRun{status: runPaused, goal: "ACTIVE", revision: 1, ops: map[string]steps.OpState{"r/stop/refused": steps.StateSucceeded}},
			want: GoalStopped, reason: "REFUSED", reports: []string{reportEventID("r1", "r/stop/refused")},
		},
		"stopped under an earlier plan too": {
			run:  goalRun{status: runPaused, goal: "ACTIVE", revision: 2, ops: map[string]steps.OpState{"r/stop/refused": steps.StateSucceeded, "r/stop/uncertain/2": steps.StateFailed}},
			want: GoalStopped, reason: "UNCERTAIN",
		},
		"ended without being achieved": {
			run:  goalRun{status: "COMPLETED", goal: "ABANDONED", revision: 1, ops: map[string]steps.OpState{"r/stop/watch_ended": steps.StateSucceeded}},
			want: GoalEnded, reason: "WATCH_ENDED", reports: []string{reportEventID("r1", "r/stop/watch_ended")},
		},
		"dropped by the person": {
			run:  goalRun{status: "CANCELLED", goal: "ABANDONED", stopping: true, ops: map[string]steps.OpState{"r/abandon/cmd_1": steps.StateSucceeded}},
			want: GoalDropped, reports: []string{reportEventID("r1", "r/abandon/cmd_1")},
		},
		"dropped after it had stopped": {
			run:  goalRun{status: "CANCELLED", goal: "ABANDONED", stopping: true, revision: 1, ops: map[string]steps.OpState{"r/stop/refused": steps.StateSucceeded}},
			want: GoalDropped,
		},
	} {
		t.Run(name, func(t *testing.T) {
			tc.run.id, tc.run.rank = "r1", 7
			v := tc.run.view(tc.asks, tc.yes)
			if v.State != tc.want || v.Reason != tc.reason || !slices.Equal(v.Reports, tc.reports) || v.Ref != "g7" {
				t.Errorf("%+v, want %s (%s) %v", v, tc.want, tc.reason, tc.reports)
			}
			if waits := v.State == GoalWatching || v.State == GoalWaiting; waits != v.Until.Equal(until) || (v.State == GoalWatching) != v.Next.Equal(due) {
				t.Errorf("until %s, next %s for %s", v.Until, v.Next, v.State)
			}
			if asked := v.State == GoalNeedsAnswer || v.State == GoalNeedsApproval; asked != (len(v.Asks) > 0) {
				t.Errorf("%s asks %v", v.State, v.Asks)
			}
		})
	}

	// What was done, what is left and what is in doubt come from the state of each step under the plan it belongs to.
	p := lookThenAct(watch)
	r := goalRun{id: "r1", goal: "ACTIVE", plan: p, ops: map[string]steps.OpState{}}
	check := func(step string, done, left, uncertain []string) {
		t.Helper()
		var v GoalView
		r.steps(&v)
		if !slices.Equal(v.Done, done) || !slices.Equal(v.Left, left) || !slices.Equal(v.Uncertain, uncertain) {
			t.Errorf("%s: done %v, left %v, uncertain %v", step, v.Done, v.Left, v.Uncertain)
		}
	}
	check("before anything", nil, []string{"look", "act"}, nil)
	r.ops[key(p, "act")] = steps.StateUnknown
	check("the act was sent and nothing came back", []string{"look"}, nil, []string{"act"})
	r.ops[key(p, "act")] = steps.StateSucceeded
	check("both are done", []string{"look", "act"}, nil, nil)
	r.ops[key(p, "act")] = steps.StateFailed
	check("the act failed", []string{"look"}, nil, nil)
}

// The standing goals keep their numbers when an old one that ended is left out, and each carries its own latest round.
func TestTheStandingGoalsAreListedWithTheirLastRound(t *testing.T) {
	next := time.Date(2030, 1, 1, 7, 0, 0, 0, time.UTC)
	in := []StandingView{
		{id: "a", Task: "a", Status: "ENDED"},
		{id: "b", Task: "b", Status: "ACTIVE", next: next},
		{id: "c", Task: "c", Status: "ENDED", Reason: "horizon"},
		{id: "d", Task: "d", Status: "PAUSED", Reason: "failure", next: next},
		{id: "e", Task: "e", Status: "ENDED"},
		{id: "f", Task: "f", Status: "ENDED"},
		{id: "g", Task: "g", Status: "ACTIVE", On: []string{"k"}, next: next},
	}
	got := standingViews(in, map[string]*GoalView{"b": {State: GoalAchieved}, "d": {State: GoalStopped}})
	var refs []string
	for _, v := range got {
		refs = append(refs, v.Ref+string(v.State))
	}
	if want := []string{"s2REPEATS", "s3REPEATS_ENDED", "s4REPEATS_PAUSED", "s5REPEATS_ENDED", "s6REPEATS_ENDED", "s7REPEATS"}; !slices.Equal(refs, want) {
		t.Fatalf("%v, want %v", refs, want)
	}
	if got[0].Round == nil || got[0].Round.State != GoalAchieved || !got[0].Next.Equal(next) || got[1].Round != nil || got[2].Reason != "FAILURE" {
		t.Errorf("%+v", got)
	}
	if !got[2].Next.IsZero() || !got[5].Next.IsZero() {
		t.Error("a paused goal, or one that events start, has no next time")
	}
}
