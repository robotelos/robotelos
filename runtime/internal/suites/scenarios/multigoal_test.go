//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

// Several goals in one conversation (docs/architecture/robotelos-agent/DESIGN-MULTI-GOAL.md, layer 1). Both requests are for a ride that
// needs the person's yes, with the same step key: everything that was keyed by the conversation or by the step alone must be keyed by the run.

// The check asks back a time nobody said: the request names the taxi time the scripted plan uses.
const secondRide = "Get me a second ride by 21:00 with a taxi at 18:30"

// twoRides starts two requests in one conversation and waits until both asked for a yes.
func twoRides(t *testing.T) (w *world, first, second string) {
	t.Helper()
	w, _, first, second = twoRidesIn(t)
	return w, first, second
}

// twoRidesIn is twoRides, and also gives the conversation they are in, to go on talking in it.
func twoRidesIn(t *testing.T) (w *world, c *talk, first, second string) {
	t.Helper()
	w, _, _ = replanWorld(t, JustATaxi, JustATaxi)
	w.interp.On(secondRide, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c = w.converse()
	c.say(askToGo, "yes or no")
	w.eventually("the first approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	c.say(secondRide, "yes or no")
	w.eventually("both approvals to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 2
	})
	first = w.str(`SELECT run_id FROM robotelos_engine_runs ORDER BY created_at ASC LIMIT 1`)
	second = w.str(`SELECT run_id FROM robotelos_engine_runs ORDER BY created_at DESC LIMIT 1`)
	if first == second {
		t.Fatal("two requests, one run")
	}
	return w, c, first, second
}

// A question of one request does not close the question of another: each run keeps its own open approval.
func TestAQuestionOfOneRequestDoesNotCloseTheQuestionOfAnother(t *testing.T) {
	w, first, second := twoRides(t)
	for _, run := range []string{first, second} {
		if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND run_id = $1`, run); got != 1 {
			t.Errorf("run %s has %d open approvals, want 1", run, got)
		}
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE status = 'SUPERSEDED'`); got != 0 {
		t.Errorf("%d approvals were superseded by the other request", got)
	}
}

// S49: the person drops one goal; the other stays active, unchanged, and finishes when its yes comes.
func TestAbandoningOneGoalLeavesTheOtherActiveAndItFinishes(t *testing.T) {
	w, first, second := twoRides(t)
	account, conversation := w.ids()
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{
		AccountID: account, ConversationID: conversation, TriggerEventID: "evt_forget_first", Reason: "forget the first ride", By: w.starter(), RunID: first,
	}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the first run to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE run_id = $1 AND status = 'CANCELLED'`, first) == 1
	})
	if got := w.str(`SELECT g.status FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id WHERE r.run_id = $1`, second); got != "ACTIVE" {
		t.Errorf("the other goal is %s, want ACTIVE", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, second); got != "RUNNING" {
		t.Errorf("the other run is %s, want RUNNING", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND run_id = $1`, second); got != 1 {
		t.Errorf("the question of the other goal was closed: %d open", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'CANCELLED' AND run_id = $1`, first); got != 1 {
		t.Errorf("the question of the dropped goal stays open: %d cancelled", got)
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("a taxi was sent while only questions were open: %d", inv)
	}

	// The person says yes to the other goal's question: it finishes, one ride only.
	waitID := w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND run_id = $1`, second)
	if _, err := engine.RequestApproval(w.ctx, w.appDB(), engine.ApprovalDecision{
		AccountID: account, ConversationID: conversation, TriggerEventID: "evt_yes_second", Decision: engine.DecisionApprove, WaitID: waitID, By: w.starter(),
	}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the other goal to be achieved", func() bool {
		return w.str(`SELECT g.status FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id WHERE r.run_id = $1`, second) == "ACHIEVED"
	})
	if _, inv := w.taxi.Counts(); inv != 1 {
		t.Errorf("%d taxi calls, want exactly 1 (the goal that was dropped must not send)", inv)
	}
	if got := w.str(`SELECT g.status FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id WHERE r.run_id = $1`, first); got != "ABANDONED" {
		t.Errorf("the dropped goal is %s, want ABANDONED", got)
	}
}

// One message can stop two goals: two commands, one per run, not one command that was "asked before".
func TestOneMessageCanStopTwoGoals(t *testing.T) {
	w, first, second := twoRides(t)
	account, conversation := w.ids()
	for _, run := range []string{first, second} {
		rec, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{
			AccountID: account, ConversationID: conversation, TriggerEventID: "evt_forget_both", Reason: "forget both", By: w.starter(), RunID: run,
		})
		if err != nil || !rec.Created || rec.RunID != run {
			t.Fatalf("run %s: %+v %v", run, rec, err)
		}
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ABANDON'`); n != 2 {
		t.Errorf("%d commands, want 2", n)
	}
	w.eventually("both runs to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 2
	})
}

// Without a run id the old rule stands only while there is one candidate; with two it is ambiguous and nothing is recorded.
func TestAStopWithoutATargetIsAmbiguousWhenTwoGoalsAreOpen(t *testing.T) {
	w, _, _ := twoRides(t)
	account, conversation := w.ids()
	_, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{
		AccountID: account, ConversationID: conversation, TriggerEventID: "evt_forget", Reason: "forget it", By: w.starter(),
	})
	if !errors.Is(err, engine.ErrAmbiguous) {
		t.Fatalf("want ErrAmbiguous, got %v", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands were recorded for an ambiguous wish", n)
	}
}

// The work items of a conversation are listed with a stable ref (g1, g2, in the order of creation, over all runs) and what they are.
func TestOpenWorkItemsAreListedWithStableRefs(t *testing.T) {
	w, first, second := twoRides(t)
	account, conversation := w.ids()
	items, err := engine.OpenWorkItems(w.ctx, w.appDB(), account, conversation, engine.Owner{})
	if err != nil || len(items) != 2 {
		t.Fatalf("%+v %v", items, err)
	}
	if items[0].RunID != first || items[0].Ref != "g1" || items[1].RunID != second || items[1].Ref != "g2" {
		t.Errorf("refs follow the order of creation: %+v", items)
	}
	// g1 ends; g2 keeps its ref, and the ref is not reused.
	if _, err := engine.RequestAbandon(w.ctx, w.appDB(), engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_x", By: w.starter(), RunID: first}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the first run to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE run_id = $1 AND status = 'CANCELLED'`, first) == 1
	})
	items, err = engine.OpenWorkItems(w.ctx, w.appDB(), account, conversation, engine.Owner{})
	if err != nil || len(items) != 1 || items[0].Ref != "g2" || items[0].RunID != second {
		t.Errorf("g2 keeps its ref after g1 ended: %+v %v", items, err)
	}
}

// RA1: a person's new goals are admitted at a rate, not up to a number of open ones (ADR 0065 decision 6). Six goals in two conversations
// within a minute at a rate of five: the sixth is refused and starts no run; a repeated delivery is neither refused nor made twice;
// another person, and work asked without a person, are not counted; and once the first goal is older than the window the sixth is
// admitted, while all five are still open. The check is made where the run is made, under the lock of the owner.
func TestRA1_APersonsNewGoalsAreAdmittedAtARate(t *testing.T) {
	w := newWorld(t)
	db := w.appDB()
	const rate = 5
	submit := func(conversation, event, who string) (string, bool, error) {
		return engine.Submit(w.ctx, db, engine.Request{
			AccountID: "acct_1", ConversationID: conversation, TriggerEventID: event, AgentID: "concierge", Environment: "test", Text: "Get me a ride " + event,
			Origin: engine.Origin{Principal: who}, AdmissionsPerMinute: rate,
		})
	}
	var runs []string
	for i := range rate {
		conversation := []string{"conv_phone", "conv_app"}[i%2]
		run, created, err := submit(conversation, "evt_"+string(rune('a'+i)), alice.ID)
		if err != nil || !created {
			t.Fatalf("request %d: %v %v", i+1, created, err)
		}
		runs = append(runs, run)
	}
	if _, _, err := submit("conv_app", "evt_sixth", alice.ID); !errors.Is(err, engine.ErrAdmissionRate) {
		t.Fatalf("the sixth request within a minute: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != rate {
		t.Errorf("%d runs, want %d", n, rate)
	}
	// A run whose environment the engine has not filled yet still counts for its owner.
	w.exec(`UPDATE robotelos_engine_runs SET owner_environment = NULL WHERE run_id = $1`, runs[1])
	if _, _, err := submit("conv_app", "evt_sixth", alice.ID); !errors.Is(err, engine.ErrAdmissionRate) {
		t.Errorf("with a run whose environment is not filled yet: %v", err)
	}
	w.exec(`UPDATE robotelos_engine_runs SET owner_environment = 'test' WHERE run_id = $1`, runs[1]) // as the engine fills it
	// A request that was made already is not made twice, and is not refused: the delivery of a message can be repeated.
	if run, created, err := submit("conv_phone", "evt_a", alice.ID); err != nil || created || run != runs[0] {
		t.Errorf("a repeated delivery: %s %v %v", run, created, err)
	}
	// Another person has a rate of their own, and work asked without a person is not taken at all (ADR 0065 decision 2).
	if _, _, err := submit("conv_bob", "evt_bob", bob.ID); err != nil {
		t.Errorf("another person: %v", err)
	}
	if _, _, err := submit("conv_nobody", "evt_nobody", ""); !errors.Is(err, engine.ErrNoOwner) {
		t.Errorf("work without a person: %v, want ErrNoOwner", err)
	}
	// The window moves on: the first goal is older than a minute, and the sixth is admitted with all five still open.
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET created_at = now() - interval '2 minutes' WHERE run_id = $1`, runs[0]); err != nil {
		t.Fatal(err)
	}
	if _, created, err := submit("conv_app", "evt_sixth", alice.ID); err != nil || !created {
		t.Errorf("after the window moved on: %v %v", created, err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE owner_principal = $1 AND status = 'RUNNING'`, alice.ID); n != rate+1 {
		t.Errorf("%d of the person's runs are open, want %d: there is no limit of open goals", n, rate+1)
	}
	// The rate is reached again. A run the engine made to ask whether to cancel what a stop found is no goal the person started.
	if _, _, err := submit("conv_app", "evt_seventh", alice.ID); !errors.Is(err, engine.ErrAdmissionRate) {
		t.Fatalf("the seventh request: %v", err)
	}
	w.exec(`UPDATE robotelos_engine_runs SET request = jsonb_set(request::jsonb, '{cancel}', '{"thing_id": "thg_1", "type": "booking"}')::json WHERE run_id = $1`, runs[1])
	if _, created, err := submit("conv_app", "evt_seventh", alice.ID); err != nil || !created {
		t.Errorf("with an offer to cancel among the runs: %v %v", created, err)
	}
}

// RA2: the person hears it: with the rate reached, the next request starts nothing, and they are told to ask again in a moment.
func TestRA2_ARequestAboveTheRateIsToldToThePerson(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, JustATaxi)
	w.agent.AdmissionsPerMinute = 2
	// The check asks back a time nobody said: each request names the taxi time of the scripted plan.
	texts := []string{askToGo, "Get me ride two with a taxi at 18:30", "Get me ride three with a taxi at 18:30"}
	for _, text := range texts[1:] {
		w.interp.On(text, InterpretWork)
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	for i, text := range texts[:2] {
		c.say(text, "yes or no")
		want := i + 1
		w.eventually("the approval to be open", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == want
		})
	}
	c.say(texts[2], "in a moment")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 2 {
		t.Errorf("%d runs, want 2: the request above the rate started nothing", n)
	}
}

// S49 through the conversation: the person says "forget the taxi" while two goals are open; a small second question picks the one they mean
// (here the first), and only that one is dropped. The other stays active.
func TestTheWishToStopNamesTheGoalItIsAboutAndOnlyThatOneStops(t *testing.T) {
	w, c, first, second := twoRidesIn(t)
	w.interp.On("Forget the first ride", InterpretCancel)
	w.chooser.On("Forget the first ride", "g1")
	c.say("Forget the first ride", "Stopped")
	w.eventually("the first run to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE run_id = $1 AND status = 'CANCELLED'`, first) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, second); got != "RUNNING" {
		t.Errorf("the other run is %s, want RUNNING", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND run_id = $1`, second); got != 1 {
		t.Errorf("the question of the other goal was closed: %d open", got)
	}
	if asked := w.chooser.Asked(); len(asked) != 2 || len(asked[0].Candidates) != 2 || asked[0].Act != interaction.ActCancelWork {
		t.Errorf("the chooser was not asked twice about both goals: %+v", asked)
	}
}

// A wish that points at none of them is not carried out: the person is asked which, and nothing is recorded.
func TestAWishThatPointsAtNoneOfTheGoalsIsAskedAbout(t *testing.T) {
	w, c, _, _ := twoRidesIn(t)
	w.interp.On("Forget it", InterpretCancel)
	c.say("Forget it", "Which one do you mean?")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands were recorded for a wish that names no work", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'RUNNING'`); n != 2 {
		t.Errorf("%d runs are running, want both", n)
	}
}

// With one piece of work open there is nothing to choose: the chooser is not asked.
func TestWithOneGoalOpenTheChooserIsNotAsked(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi)
	w.interp.On("Forget the ride", InterpretCancel)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	c.say("Forget the ride", "Stopped")
	if got := len(w.chooser.Asked()); got != 0 {
		t.Errorf("the chooser was asked %d times for a single goal", got)
	}
}

// A change names the goal it is about: the plan of that run is revised and the other run is left as it was.
func TestAChangeRevisesThePlanOfTheNamedGoalOnly(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, JustATaxi, OnFootInstead)
	w.interp.On(secondRide, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askToGo, "yes or no")
	w.eventually("the first approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	c.say(secondRide, "yes or no")
	w.eventually("both approvals to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 2
	})
	first := w.str(`SELECT run_id FROM robotelos_engine_runs ORDER BY created_at ASC LIMIT 1`)
	second := w.str(`SELECT run_id FROM robotelos_engine_runs ORDER BY created_at DESC LIMIT 1`)
	account, conversation := w.ids()

	// Without a name, two goals are ambiguous and nothing is recorded.
	if _, err := engine.RequestReplan(w.ctx, w.appDB(), engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_c0", Words: amendment, By: w.starter()}); !errors.Is(err, engine.ErrAmbiguous) {
		t.Fatalf("a change that names no goal: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Fatalf("%d commands for an ambiguous change", n)
	}

	if _, err := engine.RequestReplan(w.ctx, w.appDB(), engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_c1", Words: amendment, By: w.starter(), RunID: second}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the second goal to be achieved on foot", func() bool {
		return w.str(`SELECT g.status FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id WHERE r.run_id = $1`, second) == "ACHIEVED"
	})
	if got := w.str(`SELECT plan_revision::text FROM robotelos_engine_runs WHERE run_id = $1`, second); got != "2" {
		t.Errorf("the named run was revised once: %s", got)
	}
	if got := w.str(`SELECT plan_revision::text FROM robotelos_engine_runs WHERE run_id = $1`, first); got != "1" {
		t.Errorf("the other run was not revised: %s", got)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND run_id = $1`, first); got != 1 {
		t.Errorf("the question of the other goal is still open: %d", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, first); got != "RUNNING" {
		t.Errorf("the other run is %s, want RUNNING", got)
	}
}

// The same through the conversation: the person changes the second ride while two are open; the chooser picks it; the first is untouched.
func TestAChangeInTheConversationIsAboutTheGoalTheChooserPicks(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, JustATaxi, OnFootInstead)
	w.interp.On(secondRide, InterpretWork).On("The second ride: I will walk instead", InterpretAmend)
	w.chooser.On("The second ride: I will walk instead", "g2")
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askToGo, "yes or no")
	w.eventually("the first approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	c.say(secondRide, "yes or no")
	w.eventually("both approvals to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 2
	})
	first := w.str(`SELECT run_id FROM robotelos_engine_runs ORDER BY created_at ASC LIMIT 1`)
	second := w.str(`SELECT run_id FROM robotelos_engine_runs ORDER BY created_at DESC LIMIT 1`)

	c.say("The second ride: I will walk instead", "")
	w.eventually("the second goal to be achieved", func() bool {
		return w.str(`SELECT g.status FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id WHERE r.run_id = $1`, second) == "ACHIEVED"
	})
	if got := w.str(`SELECT plan_revision::text FROM robotelos_engine_runs WHERE run_id = $1`, first); got != "1" {
		t.Errorf("the first run was revised: %s", got)
	}
	if asked := w.chooser.Asked(); len(asked) != 2 || asked[0].Act != interaction.ActAmendWork {
		t.Errorf("the chooser was not asked twice, for the change: %+v", asked)
	}
}

// A change that names none of the goals is asked about: no command, and both plans stay as they were.
func TestAChangeThatNamesNoGoalIsAskedAbout(t *testing.T) {
	w, c, _, _ := twoRidesIn(t)
	w.interp.On("Make it a bit later", InterpretAmend)
	c.say("Make it a bit later", "Which one do you mean?")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands for a change that names no goal", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE plan_revision <> 1`); n != 0 {
		t.Errorf("%d plans were revised", n)
	}
}

// What came of a wish about one of several pieces of work is counted, in a word from a closed set; neither the words nor a run id is an attribute.
func TestTheResolutionOfAWishIsCounted(t *testing.T) {
	w, _, o := replanWorld(t, JustATaxi, JustATaxi)
	w.agent.Telemetry = o.Providers
	w.interp.On(secondRide, InterpretWork).On("Forget the first ride", InterpretCancel).On("Forget it", InterpretCancel)
	w.chooser.On("Forget the first ride", "g1")
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askToGo, "yes or no")
	w.eventually("the first approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	c.say(secondRide, "yes or no")
	w.eventually("both approvals to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 2
	})

	c.say("Forget it", "Which one do you mean?")
	c.say("Forget the first ride", "Stopped")
	if n := o.Count("robotelos.agent.work_resolutions", "robotelos.outcome", "asked"); n != 1 {
		t.Errorf("the wish that named none was asked about once: %d", n)
	}
	if n := o.Count("robotelos.agent.work_resolutions", "robotelos.outcome", "chosen"); n != 1 {
		t.Errorf("the wish that was resolved to one goal: %d", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("attributes with unbounded values: %v", bad)
	}
}

// A yes with two approvals open approves neither: the person is asked which, and nothing is sent. So it is when the model names none, and
// when it takes the first of the list.
func TestAYesWithTwoApprovalsOpenIsAskedAbout(t *testing.T) {
	for _, picks := range []string{interaction.None, FirstInList} {
		t.Run(picks, func(t *testing.T) { yesIsAskedAbout(t, picks) })
	}
}

func yesIsAskedAbout(t *testing.T, picks string) {
	t.Helper()
	w, c, _, _ := twoRidesIn(t)
	w.interp.On("Yes please", InterpretApprove)
	w.chooser.On("Yes please", picks)
	c.say("Yes please", "Which one do you mean?")
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`); got != 2 {
		t.Errorf("%d approvals are open, want both", got)
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("a taxi was sent for a yes that named none: %d", inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands were recorded", n)
	}
}

// A yes that names the ride it is for approves that one only.
func TestAYesThatNamesTheRideApprovesThatOneOnly(t *testing.T) {
	w, c, first, second := twoRidesIn(t)
	w.interp.On("Yes to the second ride", InterpretApprove)
	w.chooser.On("Yes to the second ride", "g2")
	c.say("Yes to the second ride", "")
	w.eventually("the second goal to be achieved", func() bool {
		return w.str(`SELECT g.status FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id WHERE r.run_id = $1`, second) == "ACHIEVED"
	})
	if _, inv := w.taxi.Counts(); inv != 1 {
		t.Errorf("%d taxi calls, want exactly 1", inv)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND run_id = $1`, first); got != 1 {
		t.Errorf("the question of the other ride was closed: %d open", got)
	}
	if asked := w.chooser.Asked(); len(asked) != 2 || asked[0].Act != interaction.ActApprove || len(asked[0].Candidates) != 2 {
		t.Errorf("the chooser was asked in both orders, about both rides: %+v", asked)
	}
}

// A change of values is the starter's to make, and with two goals open it names the goal.
func TestAChangeOfValuesIsTheStartersAndNamesTheGoal(t *testing.T) {
	w, first, _ := twoRides(t)
	account, conversation := w.ids()
	changes := map[string]json.RawMessage{"by_taxi.time": json.RawMessage(`"19:30"`)}
	if _, err := engine.ChangeValues(w.ctx, w.appDB(), engine.ChangeRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_v0", Changes: changes, By: w.starter()}); !errors.Is(err, engine.ErrAmbiguous) {
		t.Errorf("a change that names no goal while two are open: %v", err)
	}
	if _, err := engine.ChangeValues(w.ctx, w.appDB(), engine.ChangeRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_v1", Changes: changes, By: "someone-else", RunID: first}); !errors.Is(err, engine.ErrNotYourWork) {
		t.Errorf("a change by another person: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'CHANGE'`); n != 0 {
		t.Fatalf("%d commands were recorded for refused changes", n)
	}
	rec, err := engine.ChangeValues(w.ctx, w.appDB(), engine.ChangeRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_v2", Changes: changes, By: w.starter(), RunID: first})
	if err != nil || !rec.Created || rec.RunID != first {
		t.Errorf("the starter's change of the named goal: %+v %v", rec, err)
	}
}
