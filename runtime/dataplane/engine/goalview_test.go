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
		"stopped because the world changed, under any plan": {
			run:  goalRun{status: runPaused, goal: "ACTIVE", revision: 3, ops: map[string]steps.OpState{"r/stop/cmd_0ab1": steps.StateSucceeded}},
			want: GoalStopped, reason: "CHANGED", reports: []string{reportEventID("r1", "r/stop/cmd_0ab1")},
		},
		"stopped twice under one plan": {
			run:  goalRun{status: runPaused, goal: "ACTIVE", revision: 1, ops: map[string]steps.OpState{"r/stop/expired": steps.StateSucceeded, "r/stop/refused": steps.StateSucceeded}},
			want: GoalStopped,
		},
		"stopped with steps left": {
			run:  goalRun{status: runPaused, goal: "ACTIVE", plan: lookThenAct(nil), ops: map[string]steps.OpState{"r/stop/refused": steps.StateSucceeded}},
			want: GoalStopped, reason: "REFUSED", reports: []string{reportEventID("r1", "r/stop/refused")},
		},
		"over before there was a plan": {
			run:  goalRun{status: "COMPLETED", ops: map[string]steps.OpState{reportUnsupported: steps.StateSucceeded}},
			want: GoalEnded, reports: []string{reportEventID("r1", reportUnsupported)},
		},
		"stopped by the person before there was a plan": {
			run:  goalRun{status: "CANCELLED", stopping: true, ops: map[string]steps.OpState{"r/abandon/cmd_1": steps.StateSucceeded}},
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
			if goesOn := v.State.Open() && v.State != GoalStopped; tc.run.plan != nil && goesOn != (len(v.Left) > 0) {
				t.Errorf("%s has %v left", v.State, v.Left)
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

	// Of steps that stand for each other the others are not left to do once one is done, whether or not they promise the same.
	for _, promise := range []string{"", "way"} {
		p := &taskplanner.Plan{
			Steps:        []taskplanner.Step{{Key: "ride", Capability: "a.b", Satisfies: promise}, {Key: "walk", Capability: "c.d", Satisfies: promise}, {Key: "tell", Capability: "e.f"}},
			Alternatives: []taskplanner.Alternative{{Key: "way", Branches: []string{"ride", "walk"}}},
		}
		r = goalRun{id: "r1", goal: "ACTIVE", plan: p, ops: map[string]steps.OpState{}}
		check("neither way was tried", nil, []string{"ride", "walk", "tell"}, nil)
		r.ops[key(p, "ride")] = steps.StateSucceeded
		check("one way was taken", []string{"ride"}, []string{"tell"}, nil)
	}
}

// The standing goals are told with their number, why they are paused or ended, and each with its own latest round.
func TestTheStandingGoalsAreListedWithTheirLastRound(t *testing.T) {
	next := time.Date(2030, 1, 1, 7, 0, 0, 0, time.UTC)
	in := []StandingView{
		{id: "b", number: 2, starter: "par_a", Task: "b", Status: "ACTIVE", next: next},
		{id: "c", number: 3, starter: "par_b", Task: "c", Status: "ENDED", Reason: "until"},
		{id: "d", number: 4, starter: "par_a", Task: "d", Status: "PAUSED", Reason: "failure", next: next},
		{id: "g", number: 7, starter: "par_a", Task: "g", Status: "ACTIVE", On: []string{"k"}, next: next},
	}
	got := standingViews(in, map[string]*GoalView{"b": {State: GoalAchieved}, "d": {State: GoalStopped}}, "par_a")
	var refs []string
	for _, v := range got {
		refs = append(refs, v.Ref+string(v.State))
	}
	if want := []string{"s2REPEATS", "s3REPEATS_ENDED", "s4REPEATS_PAUSED", "s7REPEATS"}; !slices.Equal(refs, want) {
		t.Fatalf("%v, want %v", refs, want)
	}
	if got[0].Round == nil || got[0].Round.State != GoalAchieved || !got[0].Next.Equal(next) || got[1].Round != nil || got[1].Reason != "STANDING_UNTIL" || got[2].Reason != "STANDING_FAILED" ||
		got[0].Others || !got[1].Others {
		t.Errorf("%+v", got)
	}
	if !got[2].Next.IsZero() || !got[3].Next.IsZero() {
		t.Error("a paused goal, or one that events start, has no next time")
	}
}
