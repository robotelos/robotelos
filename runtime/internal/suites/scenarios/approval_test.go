//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

// RideAfterTable books a table, and then a taxi that the person has to say yes to.
const RideAfterTable = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table, then a taxi"},
  "steps":[{"key":"table","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
           {"key":"ride","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"},"dependsOn":["table"]}]}`

// TwoRides asks for a taxi from either of two companies: the first is tried, and if the person
// says no to it, the second.
const TwoRides = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A taxi at 18:30"},
  "steps":[{"key":"first_ride","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"}},
           {"key":"second_ride","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"}}],
  "alternatives":[{"key":"ride","branches":["first_ride","second_ride"]}]}`

const askRide = "Book a table for two at 19:00 and a taxi at 18:30"

// withApproval is the restaurant catalog with a taxi that waits for the person's yes.
func withApproval(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := RestaurantRegistry().List()
	for i := range defs {
		if defs[i].ID == "taxi.book" {
			defs[i].Approval = taskplanner.AskAlways
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func approvalWorld(t *testing.T, plan string) (*world, *obstest.Observer) {
	t.Helper()
	o := obstest.New(t)
	w := plannerWorld(t, plan)
	w.catalog = withApproval(t)
	w.interp.On(askRide, InterpretWork)
	w.telemetry = o.Providers
	return w, o
}

// ids returns the account and the conversation of the only run.
func (w *world) ids() (account, conversation string) {
	w.t.Helper()
	return w.str(`SELECT account_id FROM robotelos_engine_runs`), w.str(`SELECT conversation_id FROM robotelos_engine_runs`)
}

// starter is the principal that started the run: the only one whose yes, change or stop is taken.
func (w *world) starter() string {
	w.t.Helper()
	return w.str(`SELECT coalesce((request::jsonb)->'origin'->>'Subject', '') FROM robotelos_engine_runs`)
}

// decide is the starter's yes or no, as the application records it.
func (w *world) decide(decision, message string) error {
	w.t.Helper()
	return w.decideAs(w.starter(), decision, message)
}

// decideAs is a yes or a no from the given participant of the conversation.
func (w *world) decideAs(by, decision, message string) error {
	w.t.Helper()
	account, conversation := w.ids()
	db := w.appDB()
	ap, err := engine.OpenApproval(w.ctx, db, account, conversation)
	if err != nil {
		w.t.Fatal(err)
	}
	if ap == nil {
		return engine.ErrNothingToApprove
	}
	_, err = engine.RequestApproval(w.ctx, db, engine.ApprovalDecision{
		AccountID: account, ConversationID: conversation, TriggerEventID: message, Decision: decision, WaitID: ap.ID, By: by,
	})
	return err
}

func (w *world) approvalStatus() string {
	return w.str(`SELECT status || '/' || resolution FROM robotelos_engine_waits WHERE kind = 'APPROVAL' ORDER BY created_at DESC LIMIT 1`)
}

// Nothing of the step is sent while the person has not said yes, and what comes before it is done.
func TestAStepThatNeedsApprovalIsAskedForAndNothingIsSentUntilTheYes(t *testing.T) {
	w, o := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask(askRide, "yes or no")

	if last := said[len(said)-1]; !strings.Contains(last, "Shall I") {
		t.Errorf("the person is asked: %q", said)
	}
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	time.Sleep(1200 * time.Millisecond) // long enough for a taxi that was sent too early
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("the table before it was reserved: %d", n)
	}
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Errorf("the taxi must not be called before the yes: %d, %d", r, inv)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs`); got != "RUNNING" {
		t.Errorf("the run waits, it does not end: %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'conversation.post' AND op_key LIKE 'r/approval/%'`); n != 1 {
		t.Errorf("the question is one report: %d", n)
	}
	if n := o.Count("robotelos.waits", "robotelos.kind", "approval", "robotelos.state", "opened"); n != 1 {
		t.Errorf("the approval is counted: %d", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("an attribute of a metric is not on the list: %v", bad)
	}
	if leaks := o.Leaks("Book a table", "taxi at 18:30"); len(leaks) != 0 {
		t.Errorf("what a person said is in the telemetry: %v", leaks)
	}
}

func TestAYesLetsTheStepGoOnAndTheGoalIsAchieved(t *testing.T) {
	w, o := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askRide, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })

	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, inv := w.taxi.Counts(); r != 1 || inv != 1 {
		t.Errorf("the taxi was booked once: %d, %d", r, inv)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ACHIEVED" {
		t.Errorf("goal %s", got)
	}
	if got := w.approvalStatus(); got != "RESOLVED/APPROVED" {
		t.Errorf("the approval is resolved as approved: %s", got)
	}
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands`); got != "APPLIED/APPROVED" {
		t.Errorf("the command was applied: %s", got)
	}
	if n := o.Count("robotelos.waits", "robotelos.kind", "approval", "robotelos.state", "resolved"); n != 1 {
		t.Errorf("the approval is counted as resolved: %d", n)
	}
	// The same yes again is the same yes: it changes nothing and books nothing.
	if err := w.decide("APPROVE", "evt_yes"); err != nil && !errors.Is(err, engine.ErrNothingToApprove) {
		t.Errorf("a repeated delivery is not an error: %v", err)
	}
	if r, _ := w.taxi.Counts(); r != 1 {
		t.Errorf("one taxi: %d", r)
	}
}

// A no is the person's decision, not a failure: nothing is sent, the work ends as stopped by them,
// and they are told what was done and what was not.
func TestANoEndsTheWorkWithoutSendingTheStepAndSaysSo(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askRide, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })

	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Errorf("the taxi was never called: %d, %d", r, inv)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got != "ABANDONED" {
		t.Errorf("the goal is given up: %s", got)
	}
	if got := w.approvalStatus(); got != "RESOLVED/REJECTED" {
		t.Errorf("the approval is resolved as rejected: %s", got)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%you said no%'`); n != 1 {
		t.Errorf("the person is told once that the step was not done as they said no: %d", n)
	}
}

// If the person says no to the first choice, the second asks for its own yes.
func TestANoToTheFirstChoiceLetsTheSecondOneAskForItsOwnYes(t *testing.T) {
	w, _ := approvalWorld(t, TwoRides)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askRide, "yes or no")
	w.eventually("the first approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	first := w.str(`SELECT node_key FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`)

	if err := w.decide("REJECT", "evt_no"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the second approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' AND node_key <> '`+first+`'`) == 1
	})
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Fatalf("still nothing sent: %d", inv)
	}
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, _ := w.taxi.Counts(); r != 1 {
		t.Errorf("one taxi, from the second choice: %d", r)
	}
}

// An approval that is not answered lapses; the step is not sent, and the person is told.
func TestAnApprovalThatIsNotAnsweredLapsesAndNothingIsSent(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.approvalTTL = 400 * time.Millisecond
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askRide, "yes or no")
	w.eventually("the run to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); got != "EXPIRED" {
		t.Errorf("the approval lapsed: %s", got)
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("nothing was sent: %d", inv)
	}
	if err := w.decide("APPROVE", "evt_late"); !errors.Is(err, engine.ErrNothingToApprove) {
		t.Errorf("a late yes finds nothing to approve: %v", err)
	}
}

// A yes is for one conversation: it cannot approve what another conversation was asked, and the
// engine refuses a command that names an approval of another run.
func TestAYesOfAnotherConversationApprovesNothing(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askRide, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	account, _ := w.ids()
	ap, err := engine.OpenApproval(w.ctx, w.appDB(), account, w.str(`SELECT conversation_id FROM robotelos_engine_runs`))
	if err != nil || ap == nil {
		t.Fatalf("%v %v", ap, err)
	}

	if other, err := engine.OpenApproval(w.ctx, w.appDB(), account, "conv_somebody_else"); err != nil || other != nil {
		t.Errorf("another conversation has no approval to answer: %v %v", other, err)
	}
	_, err = engine.RequestApproval(w.ctx, w.appDB(), engine.ApprovalDecision{
		AccountID: account, ConversationID: "conv_somebody_else", TriggerEventID: "evt_x", Decision: "APPROVE", WaitID: ap.ID,
	})
	if !errors.Is(err, engine.ErrNothingToApprove) {
		t.Errorf("the application refuses to approve what the conversation was not asked: %v", err)
	}
	other := "acct_somebody_else"
	_, err = engine.RequestApproval(w.ctx, w.appDB(), engine.ApprovalDecision{
		AccountID: other, ConversationID: w.str(`SELECT conversation_id FROM robotelos_engine_runs`), TriggerEventID: "evt_y", Decision: "APPROVE", WaitID: ap.ID,
	})
	if !errors.Is(err, engine.ErrNothingToApprove) {
		t.Errorf("nor can another account: %v", err)
	}
	time.Sleep(800 * time.Millisecond)
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("nothing was sent: %d", inv)
	}
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("the approval is still open: %s", got)
	}
}

// What the person said yes to must be what is sent: an approval that was given for another step
// or another input is no approval. The step is asked about again, as it is now.
func TestAYesForAnotherFingerprintIsNotAYesForThisStep(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askRide, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_waits SET fingerprint = 'sha256:somethingelse' WHERE kind = 'APPROVAL'`); err != nil {
		t.Fatal(err)
	}
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the approval to be superseded and the step asked again", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'SUPERSEDED'`) == 1 && w.approvalStatus() == "OPEN/"
	})
	time.Sleep(800 * time.Millisecond)
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("a yes for something else sends nothing: %d", inv)
	}
}

// The person changes their mind while the approval is open: the work is stopped, the approval is
// closed, and the step is never sent.
func TestStoppingTheWorkClosesTheApprovalThatWaits(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.interp.On("Forget it", InterpretCancel)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askRide, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	c.say("Forget it", "Stopped")
	w.eventually("the run to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); got != "CANCELLED" {
		t.Errorf("the approval is closed: %s", got)
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("the taxi was never called: %d", inv)
	}
}

// The process dies after the question was recorded and before it was sent: the next one sends it,
// the person is asked once, and there is one approval.
func TestTheQuestionForAnApprovalIsAskedOnceWhateverHappensToTheProcess(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	a := w.start(w.engine("engine-A", crashAt("r/approval/", false)))
	c := w.converse()
	c.say(askRide, "On it")
	w.crashed(a)
	w.start(w.engine("engine-B", engine.Hooks{}))
	c.hear("yes or no")
	time.Sleep(700 * time.Millisecond)
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message' AND event::text LIKE '%Shall I%'`); n != 1 {
		t.Errorf("the person is asked once: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 1 {
		t.Errorf("one approval: %d", n)
	}
}

// The person answers in the conversation, in their own words: the interpreter finds the yes, the
// agent records it, and the step goes on. The agent says nothing of its own: what comes next is the
// result, in the engine's report.
func TestAPersonsYesInTheConversationLetsTheStepGoOn(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.interp.On("yes, go ahead", InterpretApprove)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askRide, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	c.say("yes, go ahead", "Done")
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, inv := w.taxi.Counts(); r != 1 || inv != 1 {
		t.Errorf("the taxi was booked once: %d, %d", r, inv)
	}
	told := w.interp.OpenApprovals()
	if len(told) < 2 || len(told[len(told)-1]) == 0 || !strings.Contains(told[len(told)-1][0], "taxi") {
		t.Errorf("the interpreter was told what the person is asked to approve: %v", told)
	}
}

func TestAPersonsNoInTheConversationEndsTheWorkAndTheyAreToldOnce(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.interp.On("no, don't", InterpretReject)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askRide, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	c.say("no, don't", "you said no")
	w.eventually("the run to be cancelled", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("nothing was sent: %d", inv)
	}
	if n := w.saidTimes(nil, "you said no"); n != 1 {
		t.Errorf("the person is told once: %d", n)
	}
}

// A yes where nothing waits for one is not an approval of anything.
func TestAYesWhereNothingWaitsForOneApprovesNothing(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.interp.On("yes", InterpretApprove)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("yes", "")
	time.Sleep(600 * time.Millisecond)
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
		t.Errorf("no command: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 0 {
		t.Errorf("no work: %d", n)
	}
}

// A run acts with the authority of the person who started it. Another participant of the conversation cannot make it go on
// (a yes), change it (a replan) or stop it (an abandon): their words are their own request, and the run stays as it was.
func TestAnotherParticipantCannotApproveChangeOrStopTheWorkOfTheStarter(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askRide, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	starter := w.starter()
	if starter == "" {
		t.Fatal("the run has no starter: the test would prove nothing")
	}
	account, conversation := w.ids()
	db := w.appDB()
	const other = "par_somebody-else"

	if err := w.decideAs(other, "APPROVE", "evt_other_yes"); !errors.Is(err, engine.ErrNotYourWork) {
		t.Fatalf("a yes from another participant = %v, want ErrNotYourWork", err)
	}
	if _, err := engine.RequestReplan(w.ctx, db, engine.ReplanRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_other_change", Words: "make it a bus", By: other}); !errors.Is(err, engine.ErrNotYourWork) {
		t.Fatalf("a change from another participant = %v, want ErrNotYourWork", err)
	}
	if _, err := engine.RequestAbandon(w.ctx, db, engine.AbandonRequest{AccountID: account, ConversationID: conversation, TriggerEventID: "evt_other_stop", Reason: "forget it", By: other}); !errors.Is(err, engine.ErrNothingToCancel) && !errors.Is(err, engine.ErrNotYourWork) {
		t.Fatalf("a stop from another participant = %v, want it refused", err)
	}
	// Nothing was recorded for the run, the approval is still open and the taxi was not called.
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE status = 'PENDING'`); n != 0 {
		t.Fatalf("pending commands = %d, want 0: nothing of theirs was recorded", n)
	}
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Fatalf("approval = %s, want it still open", got)
	}
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Fatalf("the taxi was called: %d, %d", r, inv)
	}
	// Without a sender nothing is taken either: a caller that forgot to say who is asking is refused, not trusted.
	if err := w.decideAs("", "APPROVE", "evt_nobody"); !errors.Is(err, engine.ErrNotYourWork) {
		t.Fatalf("a yes from nobody = %v, want ErrNotYourWork", err)
	}
	// The starter's own yes is taken.
	if err := w.decideAs(starter, "APPROVE", "evt_starter_yes"); err != nil {
		t.Fatalf("the starter's yes: %v", err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
}
