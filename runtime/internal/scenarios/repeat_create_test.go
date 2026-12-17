//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A wish said again arrives as new work in the same conversation. When the planner writes the same booking again, with the same or another
// step key, the engine does not book a second time on its own: it asks the person, in the narrator's words, whether they want it again
// (robotelos#56). A yes books again under a new key, a no ends the work and says that it was done already.

const (
	bookTableAgain = "I would like a table for two at 19:00, please"
	// askedAgain is what the scripted narrator says for a repeat question, and declinedAgain for a no to it.
	askedAgain    = "already done earlier"
	declinedAgain = "so I did not do it again"
)

// reserveTableProposal is ReserveProposal with the step key reserve_table instead of reserve: the same capability and the same input.
func reserveTableProposal(t *testing.T) string {
	t.Helper()
	const from, to = `"key": "reserve",`, `"key": "reserve_table",`
	if strings.Count(ReserveProposal, from) != 1 {
		t.Fatalf("ReserveProposal does not hold the step key %s exactly once", from)
	}
	return strings.Replace(ReserveProposal, from, to, 1)
}

// bookedOnce books a table in a first turn of a conversation, with the planner answering first and then each of later in turn, and returns
// the conversation after the first run completed.
func bookedOnce(t *testing.T, owner, first string, later ...string) (*world, *talk) {
	t.Helper()
	w := newWorld(t, first)
	w.appendAnswers(later...)
	w.interp.On(bookTableAgain, InterpretWork)
	w.start(w.engine(owner, engine.Hooks{}))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	w.eventually("the first run to complete", func() bool { return w.runs("COMPLETED") == 1 })
	return w, c
}

func (w *world) runs(status string) int {
	return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = $1`, status)
}

func (w *world) bookingOps() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`)
}

// The same booking with another step key is asked about, and nothing is booked while the person has not answered.
func TestARepeatedWishWithAnotherStepKeyIsAskedAboutAndWaits(t *testing.T) {
	w, c := bookedOnce(t, "engine-repeat-ask", reserveTableProposal(t), ReserveProposal)
	said := c.say(bookTableAgain, askedAgain)
	if last := said[len(said)-1]; !strings.Contains(last, "yes or no") {
		t.Errorf("the person is asked for a yes or a no: %q", said)
	}
	w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	time.Sleep(1200 * time.Millisecond) // long enough for a booking that was sent too early
	if n, calls := w.rest.Counts(); n != 1 || calls != 1 {
		t.Errorf("%d reservations (%d calls) while the person was asked, want 1 (1)", n, calls)
	}
	if n := w.bookingOps(); n != 1 {
		t.Errorf("%d booking operations, want 1: the repeat is not written while it waits", n)
	}
	if n := w.runs("RUNNING"); n != 1 {
		t.Errorf("%d runs wait, want 1", n)
	}
}

// A yes books again, also when the planner wrote the same step key, so that the key of the provider is not what makes the second booking:
// the question's id at the end of its key does. Three yeses are three bookings.
func TestAYesToARepeatedWishBooksAgainWhateverTheStepKey(t *testing.T) {
	for name, plan := range map[string]func(*testing.T) string{
		"another step key":  func(*testing.T) string { return ReserveProposal },
		"the same step key": reserveTableProposal,
	} {
		t.Run(name, func(t *testing.T) {
			first := reserveTableProposal(t)
			again := plan(t)
			w, c := bookedOnce(t, "engine-repeat-yes", first, again, again)
			for i := 2; i <= 3; i++ {
				c.say(bookTableAgain, askedAgain)
				w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
				if err := w.decide("APPROVE", fmt.Sprintf("evt_yes_%d", i)); err != nil {
					t.Fatal(err)
				}
				c.hear("Done:")
				w.eventually("the run to complete", func() bool { return w.runs("COMPLETED") == i })
				if n, _ := w.rest.Counts(); n != i {
					t.Fatalf("%d reservations after %d yes, want %d", n, i-1, i)
				}
			}
			if n := w.count(`SELECT count(DISTINCT idempotency_key) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); n != 3 {
				t.Errorf("%d distinct keys for three bookings, want 3", n)
			}
		})
	}
}

// A no ends the work: nothing is booked again, the run is cancelled as the person decided, and they are told that it was done already.
func TestANoToARepeatedWishEndsTheWorkAndSaysItWasDoneAlready(t *testing.T) {
	w, c := bookedOnce(t, "engine-repeat-no", reserveTableProposal(t), ReserveProposal)
	c.say(bookTableAgain, askedAgain)
	w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	c.hear(declinedAgain)
	w.eventually("the second run to end", func() bool { return w.runs("CANCELLED") == 1 })
	if n, calls := w.rest.Counts(); n != 1 || calls != 1 {
		t.Errorf("%d reservations (%d calls), want 1 (1)", n, calls)
	}
	if n := w.bookingOps(); n != 1 {
		t.Errorf("%d booking operations, want 1", n)
	}
	report := w.str(`SELECT input::text FROM robotelos_engine_operations WHERE op_key LIKE 'r/stop/declined%'`)
	if !strings.Contains(report, `"already_done":true`) || !strings.Contains(report, `"reason":"DECLINED"`) {
		t.Errorf("the stop report does not say that it was declined and done already: %s", report)
	}
}

// Another input is another booking: it is not asked about.
func TestARepeatedWishWithAnotherInputIsNotAskedAbout(t *testing.T) {
	other := strings.Replace(ReserveProposal, `"party_size": 2`, `"party_size": 3`, 1)
	if other == ReserveProposal {
		t.Fatal("the control needs another input")
	}
	w, c := bookedOnce(t, "engine-repeat-other-input", ReserveProposal, other)
	c.say(bookTableAgain, "Done:")
	if n, _ := w.rest.Counts(); n != 2 {
		t.Errorf("%d reservations, want 2", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
		t.Errorf("%d questions, want none", n)
	}
}

// A crash right after the question was decided does not ask twice: the engine that takes over finds the open question and sends nothing.
func TestARepeatQuestionIsAskedOnceAcrossACrash(t *testing.T) {
	w := newWorld(t, reserveTableProposal(t))
	w.appendAnswers(ReserveProposal)
	w.interp.On(bookTableAgain, InterpretWork)
	first := w.start(w.engine("engine-repeat-crash-a", crashAt("r/approval/", false)))
	c := w.converse()
	c.say("Book a table for two at 19:00", "Done:")
	if err := c.conv.Send(w.ctx, bookTableAgain); err != nil {
		t.Fatal(err)
	}
	w.crashed(first)
	w.start(w.engine("engine-repeat-crash-b", engine.Hooks{}))
	c.hear(askedAgain)
	time.Sleep(800 * time.Millisecond)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 1 {
		t.Errorf("%d questions, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/approval/%'`); n != 1 {
		t.Errorf("%d question reports, want 1", n)
	}
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations, want 1", n)
	}
}

// repeatQuestionPosted checks that the one open approval of the conversation is the repeat question that was posted last, flagged as asking
// for an approval (robotelos/robotelos#522), so that a yes to it can be shown to follow it heard; it returns the question's event id.
func (w *world) repeatQuestionPosted(account, conversation string) string {
	w.t.Helper()
	open, err := engine.OpenApprovals(w.ctx, w.appDB(), account, conversation)
	if err != nil || len(open) != 1 {
		w.t.Fatalf("open approvals: %+v, %v", open, err)
	}
	if !strings.Contains(string(open[0].Payload), `"repeat":true`) {
		w.t.Fatalf("the open approval is not a repeat question: %s", open[0].Payload)
	}
	posted := w.str(`SELECT event_id FROM robotelos_conversation_events WHERE conversation_id = $1 AND event_type = 'robotelos.message'
		AND (event::jsonb)->'content'->>'asks_approval' = 'true' ORDER BY seq DESC LIMIT 1`, conversation)
	if open[0].QuestionEventID == "" || open[0].QuestionEventID != posted {
		w.t.Fatalf("the repeat question names the event %q, the question posted is %q", open[0].QuestionEventID, posted)
	}
	return posted
}

// A spoken yes to a repeat question that nothing shows was heard in full approves nothing (robotelos/robotelos#522): the question is asked
// again, and asked again it still says that the booking was done before; nothing is booked a second time.
func TestAnUnheardSpokenYesToARepeatQuestionAsksAgainThatItWasDone(t *testing.T) {
	w := newWorld(t, reserveTableProposal(t), ReserveProposal)
	w.interp.On(bookTableAgain, InterpretWork).On("yes", InterpretApprove)
	w.start(w.engine("engine-repeat-spoken", engine.Hooks{}))
	voice := telephoneScenarioClient(t, w, alice, "voice")
	conv, err := voice.Start(w.ctx, "concierge", "Spoken dinner")
	if err != nil {
		t.Fatal(err)
	}
	c := &talk{w: w, conv: conv}
	c.say("Book a table for two at 19:00", "Done:")
	w.eventually("the first run to complete", func() bool { return w.runs("COMPLETED") == 1 })
	c.say(bookTableAgain, askedAgain)
	w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	q := w.repeatQuestionPosted(w.str(`SELECT account_id FROM robotelos_engine_runs LIMIT 1`), conv.ID())

	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	again := nextQuestion(t, w, conv)
	if again.EventID == q {
		t.Fatalf("the repeat question was not asked again: %+v", again)
	}
	if !strings.Contains(again.Text, askedAgain) {
		t.Errorf("the repeat question asked again does not say that it was done before: %q", again.Text)
	}
	repeat := false
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindApprovalAskedAgain {
				repeat, _ = f.Data["repeat"].(bool)
			}
		}
	}
	if !repeat {
		t.Error(`the question asked again does not carry "repeat": the narrator cannot say that it was done before`)
	}
	time.Sleep(1200 * time.Millisecond) // long enough for a booking that the unheard yes sent
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("the repeat question is %s, want OPEN/", got)
	}
	if n, calls := w.rest.Counts(); n != 1 || calls != 1 {
		t.Errorf("%d reservations (%d calls) after an unheard yes, want 1 (1)", n, calls)
	}
	if n := w.bookingOps(); n != 1 {
		t.Errorf("%d booking operations, want 1", n)
	}
	if n := w.approveCommands(); n != 0 {
		t.Errorf("%d approvals were recorded for an unheard yes", n)
	}
}

// A step marked to run after a refusal (robotelos/robotelos#49) that repeats a step of an earlier run is asked about all the same, after
// the refusal; a no ends the run and nothing is sent: not the step, and not the earlier one again.
func TestAMarkedRepeatStepIsAskedAboutAfterARefusalAndANoSendsNothing(t *testing.T) {
	w := newWorld(t, JustATaxi, tripNoEdge)
	w.interp.On("A taxi at 18:30", InterpretWork).On(tripTurn, InterpretWork)
	p := &evidenceRestaurantByParty{Restaurant: w.rest, refuse: map[int]bool{2: true}}
	w.providers = map[string]engine.Provider{"restaurant.reserve": p, "taxi.book": w.taxi}
	// The engine crashes at the progress line of the second run, before its first step, so that its plan can be marked by hand as
	// markedTrip does; the first run is let through.
	var armed atomic.Bool
	var once sync.Once
	a := w.start(w.engine("engine-repeat-marked-a", engine.Hooks{AfterIntent: func(key string) error {
		var err error
		if armed.Load() && strings.HasPrefix(key, "p/") {
			once.Do(func() { err = engine.ErrCrash })
		}
		return err
	}}))
	c := w.converse()
	c.say("A taxi at 18:30", "Done:")
	w.eventually("the first run to complete", func() bool { return w.runs("COMPLETED") == 1 })
	if _, inv := w.taxi.Counts(); inv != 1 {
		t.Fatalf("the first taxi was sent %d times, want once", inv)
	}
	armed.Store(true)
	if err := c.conv.Send(w.ctx, tripTurn); err != nil {
		t.Fatal(err)
	}
	w.crashed(a)
	second := w.str(`SELECT run_id FROM robotelos_engine_runs WHERE status <> 'COMPLETED'`)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND op_key LIKE 'c/%'`, second); n != 0 {
		t.Fatalf("a step was made before the plan was marked: %d", n)
	}
	var raw string
	if err := w.admin.QueryRowContext(w.ctx, `SELECT plan::text FROM robotelos_engine_runs WHERE run_id = $1`, second).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var plan taskplanner.Plan
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		t.Fatal(err)
	}
	plan, err := plan.WithStepAfterRefusal("taxi")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_runs SET plan = $1::json WHERE run_id = $2`, string(mustJSON(t, plan)), second); err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-repeat-marked-b", engine.Hooks{}))
	c.hear(askedAgain)
	w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if got := w.codeOf("reserve"); got != "FAILED/NOT_APPLIED" {
		t.Errorf("the table was refused with evidence before the question: %s", got)
	}
	w.repeatQuestionPosted(w.str(`SELECT account_id FROM robotelos_engine_runs WHERE run_id = $1`, second), c.conv.ID())
	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	c.hear(declinedAgain)
	w.eventually("the second run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE run_id = $1 AND status IN ('RUNNING', 'WAITING')`, second) == 0
	})
	if _, inv := w.taxi.Counts(); inv != 1 {
		t.Errorf("the taxi was sent %d times, want only by the first run", inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND capability = 'taxi.book'`, second); n != 0 {
		t.Errorf("%d taxi operations in the second run, want none", n)
	}
	if p.seen(p.invoked, 2) != 1 {
		t.Errorf("the refused table was sent %d times, want once", p.seen(p.invoked, 2))
	}
	d := w.stopData()
	if done, _ := d["already_done"].(bool); d == nil || d["reason"] != "DECLINED" || !done {
		t.Errorf("the report says that the person said no to what was done before: %v", d)
	}
}

// A repeat question of a run without a starter (robotelos/robotelos#410) is answered by nobody: nothing is approved and nothing is booked
// a second time.
func TestARepeatQuestionOfARunWithoutAStarterSendsNothing(t *testing.T) {
	w := newWorld(t, reserveTableProposal(t), ReserveProposal)
	w.start(w.engine("engine-repeat-starterless", engine.Hooks{}))
	conv, first := w.submitWithoutStarter("Book a table for two at 19:00")
	w.eventually("the first run to complete", func() bool { return w.runs("COMPLETED") == 1 })
	run, created, err := engine.Submit(w.ctx, w.appDB(), engine.Request{
		AccountID: "acct_1", ConversationID: conv, TriggerEventID: "evt_nobody_again", AgentID: "concierge", Text: bookTableAgain,
	})
	if err != nil || !created || run == first {
		t.Fatalf("submit the same booking again without a starter: %s %v %v", run, created, err)
	}
	w.eventually("the repeat question to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	ap, err := engine.OpenApproval(w.ctx, w.appDB(), "acct_1", conv)
	if err != nil || ap == nil || ap.RunID != run {
		t.Fatalf("the open repeat question: %+v %v", ap, err)
	}
	w.eventually("the repeat question to be posted", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE conversation_id = $1 AND event_type = 'robotelos.message'
			AND (event::jsonb)->'content'->>'asks_approval' = 'true'`, conv) == 1
	})
	w.repeatQuestionPosted("acct_1", conv)
	for _, by := range []string{"", "par_alice", "par_bob"} {
		if _, err := engine.RequestApproval(w.ctx, w.appDB(), engine.ApprovalDecision{
			AccountID: "acct_1", ConversationID: conv, TriggerEventID: "evt_yes_" + by, Decision: "APPROVE", WaitID: ap.ID, By: by,
		}); !errors.Is(err, engine.ErrNotYourWork) {
			t.Errorf("a yes by %q = %v, want ErrNotYourWork", by, err)
		}
	}
	time.Sleep(1200 * time.Millisecond) // long enough for a booking that was sent anyway
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("%d commands were recorded, want none", n)
	}
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("the repeat question is %s, want OPEN/", got)
	}
	if n, calls := w.rest.Counts(); n != 1 || calls != 1 {
		t.Errorf("%d reservations (%d calls), want 1 (1)", n, calls)
	}
	if n := w.bookingOps(); n != 1 {
		t.Errorf("%d booking operations, want 1", n)
	}
}

// A no to a repeated branch of a set of alternatives fails the set: the next branch is not tried, because the first was done already.
func TestANoToARepeatedBranchDoesNotTryTheNextBranch(t *testing.T) {
	w, pk, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant { return &pickyRestaurant{Restaurant: r} })
	w.appendAnswers(TableForTwoOrThree)
	w.start(w.engine("engine-repeat-alt", engine.Hooks{}))
	c := w.converse()
	c.say(askTable, "Done:")
	w.eventually("the first run to complete", func() bool { return w.runs("COMPLETED") == 1 })
	c.say(askTable, askedAgain)
	w.eventually("the repeat question to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	c.hear(declinedAgain)
	w.eventually("the second run to end", func() bool { return w.runs("CANCELLED") == 1 })
	if pk.askedFor(2) != 1 || pk.askedFor(3) != 0 {
		t.Errorf("the table for two was asked for %d times and the one for three %d times, want 1 and 0", pk.askedFor(2), pk.askedFor(3))
	}
}
