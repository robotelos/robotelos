//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// A spoken yes approves only a question the person heard in full (robotelos/robotelos#522): the voice client marks how much of the
// question was played and whether the person spoke before its end, and only the whole question, not cut and not spoken over, lets a
// spoken yes approve. Otherwise the question is asked again in full, twice at most, and then the person is told that nothing was approved.

// spokenApproval starts the ride on a voice connection of the starter, waits until its approval is open, and returns the question.
func spokenApproval(t *testing.T) (*world, *robotelos.Conversation, client.Message) {
	t.Helper()
	w, _ := approvalWorld(t, RideAfterTable)
	w.interp.On("yes", InterpretApprove)
	w.start(w.engine("engine-1", engine.Hooks{}))

	voice := telephoneScenarioClient(t, w, alice, "voice")
	conv, err := voice.Start(w.ctx, "concierge", "Spoken work")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, askRide); err != nil {
		t.Fatal(err)
	}
	q := nextQuestion(t, w, conv)
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if got := w.starter(); got != alice.ID {
		t.Fatalf("the run's starter = %q, want %q: a yes from anybody else is refused anyway, the test would prove nothing", got, alice.ID)
	}
	return w, conv, q
}

// nextQuestion reads the conversation up to the next agent message that asks for an approval.
func nextQuestion(t *testing.T, w *world, conv *robotelos.Conversation) client.Message {
	t.Helper()
	for {
		m, err := conv.Next(w.ctx)
		if err != nil {
			t.Fatalf("waiting for a question that asks for an approval: %v", err)
		}
		if !m.Mine && m.AsksApproval {
			return m
		}
	}
}

// heardAs is what the voice client says the person heard of a question: all of it, not cut, and nobody spoke before its end, changed by f.
func heardAs(q client.Message, f func(*protocol.HeardContent)) protocol.HeardContent {
	ms := protocol.HeardTotalCapMs(q.Text)
	h := protocol.HeardContent{PlayedMs: ms, TotalMs: ms, HeardText: q.Text, Method: protocol.HeardMethodEstimate, SpokeBeforeEnd: protocol.SpokeNo}
	if f != nil {
		f(&h)
	}
	return h
}

func (w *world) approveCommands() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'APPROVE'`)
}

// stillWaits checks, after long enough for a yes that was taken to resolve the approval and send the taxi, that nothing was approved.
func (w *world) stillWaits(why string) {
	w.t.Helper()
	time.Sleep(1200 * time.Millisecond)
	if got := w.approvalStatus(); got != "OPEN/" {
		w.t.Errorf("%s: the approval is %s, want OPEN/", why, got)
	}
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		w.t.Errorf("%s: the taxi was called: %d, %d", why, r, inv)
	}
	if n := w.approveCommands(); n != 0 {
		w.t.Errorf("%s: %d approvals were recorded", why, n)
	}
}

// A spoken yes after the whole question, heard to its end without the person speaking, approves the step: the taxi is sent once.
func TestASpokenYesToAQuestionHeardInFullApproves(t *testing.T) {
	w, conv, q := spokenApproval(t)
	if err := conv.MarkHeard(w.ctx, q.EventID, heardAs(q, nil)); err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the spoken yes to send the taxi", func() bool {
		_, inv := w.taxi.Counts()
		return inv == 1
	})
	time.Sleep(500 * time.Millisecond)
	if _, inv := w.taxi.Counts(); inv != 1 {
		t.Errorf("the taxi was sent %d times, want once", inv)
	}
	if n := w.narr.CallsWithKind(narrator.KindApprovalAskedAgain); n != 0 {
		t.Errorf("a question heard in full was asked again %d times", n)
	}
}

// A spoken yes approves only a question the person heard. The starter says "yes" on a voice connection while the approval is open, and
// nothing says the question was heard: the approval stays open, the step is not sent, and the whole question is asked again.
func TestASpokenYesToAnUnheardQuestionApprovesNothing(t *testing.T) {
	w, conv, q := spokenApproval(t)

	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	again := nextQuestion(t, w, conv)
	if again.EventID == q.EventID || !again.AsksApproval {
		t.Fatalf("the question asked again: %+v", again)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message'
		AND (event::jsonb)->'content'->'parts'->0->>'text' = 'yes' AND (event::jsonb)->'content'->>'modality' = 'voice'`); n != 1 {
		t.Fatalf("the yes is not a spoken message (modality voice): %d", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.heard'`); n != 0 {
		t.Fatalf("%d heard markers exist: the test is about a question nobody proved was heard", n)
	}
	w.eventually("the interpreter to be told of the taxi approval at the yes", func() bool {
		told := w.interp.OpenApprovals()
		return len(told) >= 2 && len(told[len(told)-1]) > 0 && strings.Contains(told[len(told)-1][0], "taxi")
	})
	w.stillWaits("a yes to a question that was not heard")
}

// Each way a question was not heard in full asks it again and approves nothing.
func TestASpokenYesToAQuestionNotHeardInFullAsksItAgain(t *testing.T) {
	for name, f := range map[string]func(*protocol.HeardContent){
		"the person spoke before its end": func(h *protocol.HeardContent) { h.SpokeBeforeEnd = protocol.SpokeYes },
		"whether they spoke is not known": func(h *protocol.HeardContent) { h.SpokeBeforeEnd = protocol.SpokeUnknown },
		"the playback was cut":            func(h *protocol.HeardContent) { h.Interrupted = true },
		"only its start was heard": func(h *protocol.HeardContent) {
			h.HeardText = strings.Join(strings.Fields(h.HeardText)[:2], " ")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, conv, q := spokenApproval(t)
			if err := conv.MarkHeard(w.ctx, q.EventID, heardAs(q, f)); err != nil {
				t.Fatal(err)
			}
			if err := conv.Send(w.ctx, "yes"); err != nil {
				t.Fatal(err)
			}
			if again := nextQuestion(t, w, conv); again.EventID == q.EventID {
				t.Fatalf("the question was not asked again: %+v", again)
			}
			w.stillWaits(name)
		})
	}
}

// The question is asked again twice at most; the third spoken yes that does not follow a question heard in full is told that nothing was
// approved. A yes to the first question, heard after it was asked again, does not count: the newest question asked before the yes does.
func TestAQuestionIsAskedAgainTwiceThenNothingIsApproved(t *testing.T) {
	w, conv, q := spokenApproval(t)
	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	first := nextQuestion(t, w, conv)
	// The first question heard in full, but only after it was asked again: the yes is about the newest one.
	if err := conv.MarkHeard(w.ctx, q.EventID, heardAs(q, nil)); err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	second := nextQuestion(t, w, conv)
	if second.EventID == first.EventID || second.EventID == q.EventID {
		t.Fatalf("the question asked again a second time reuses an id: %s", second.EventID)
	}
	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the person to be told that nothing was approved", func() bool {
		return w.narr.CallsWithKind(narrator.KindSpokenYesGaveUp) > 0
	})
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message'
		AND (event::jsonb)->'content'->>'asks_approval' = 'true'`); n != 3 {
		t.Errorf("%d questions, want the question and two more", n)
	}
	w.stillWaits("three yeses to questions not heard in full")
}

// A spoken no is still taken: saying no never sends anything.
func TestASpokenNoStillDeclines(t *testing.T) {
	w, conv, _ := spokenApproval(t)
	w.interp.On("no", InterpretReject)
	if err := conv.Send(w.ctx, "no"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to be declined", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Errorf("the taxi was called after a no: %d, %d", r, inv)
	}
	if w.narr.CallsWithKind(narrator.KindApprovalAskedAgain) != 0 {
		t.Error("a spoken no was asked again")
	}
}

// After a spoken yes approved nothing, the same person's typed yes approves the step.
func TestATypedYesAfterAnUnheardSpokenYesApproves(t *testing.T) {
	w, conv, _ := spokenApproval(t)
	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	nextQuestion(t, w, conv)
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Fatalf("the spoken yes resolved the approval: %s", got)
	}

	w.interp.On("yes, go ahead", InterpretApprove)
	typed := telephoneScenarioClient(t, w, alice, "text")
	same, err := typed.Open(w.ctx, conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	if err := same.Send(w.ctx, "yes, go ahead"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the typed yes to send the taxi", func() bool {
		_, inv := w.taxi.Counts()
		return inv == 1
	})
}

// With two approvals open, a spoken yes that names neither is asked about, as a typed one is: nothing is checked, nothing is asked again
// and nothing is approved. Once the chooser picks one, its question must have been heard in full.
func TestASpokenYesWithTwoApprovalsOpen(t *testing.T) {
	twoRides := func(t *testing.T, pick string) (*world, *talk) {
		t.Helper()
		w, _, _ := replanWorld(t, JustATaxi, JustATaxi)
		w.interp.On(secondRide, InterpretWork)
		w.interp.On("Yes please", InterpretApprove)
		if pick != "" {
			w.chooser.On("Yes please", pick)
		}
		w.start(w.engine("engine-1", engine.Hooks{}))
		voice := telephoneScenarioClient(t, w, alice, "voice")
		conv, err := voice.Start(w.ctx, "concierge", "Two rides")
		if err != nil {
			t.Fatal(err)
		}
		c := &talk{w: w, conv: conv}
		c.say(askToGo, "yes or no")
		w.eventually("the first approval to be open", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
		})
		c.say(secondRide, "yes or no")
		w.eventually("both approvals to be open", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 2
		})
		return w, c
	}
	nothingSent := func(t *testing.T, w *world) {
		t.Helper()
		time.Sleep(1200 * time.Millisecond) // long enough for a taxi that was sent on the yes
		if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`); got != 2 {
			t.Errorf("%d approvals are open, want both", got)
		}
		if _, inv := w.taxi.Counts(); inv != 0 {
			t.Errorf("a taxi was sent for a spoken yes: %d", inv)
		}
		if n := w.approveCommands(); n != 0 {
			t.Errorf("%d approvals were recorded", n)
		}
	}
	t.Run("the chooser picks none", func(t *testing.T) {
		w, c := twoRides(t, "")
		c.say("Yes please", "")
		w.eventually("the person to be asked which", func() bool { return w.narr.CallsWithKind(narrator.KindWhichWork) > 0 })
		nothingSent(t, w)
		if n := w.narr.CallsWithKind(narrator.KindApprovalAskedAgain); n != 0 {
			t.Errorf("a question was asked again before the person said which: %d", n)
		}
	})
	t.Run("the chooser picks one that was not heard", func(t *testing.T) {
		w, c := twoRides(t, "g2")
		c.say("Yes please", "")
		w.eventually("the picked question to be asked again", func() bool { return w.narr.CallsWithKind(narrator.KindApprovalAskedAgain) > 0 })
		nothingSent(t, w)
		if n := w.narr.CallsWithKind(narrator.KindWhichWork); n != 0 {
			t.Errorf("the person was asked which work, though the chooser picked one: %d", n)
		}
	})
	t.Run("the chooser picks one that was heard in full", func(t *testing.T) {
		w, c := twoRides(t, "g2")
		// The second ride's question, the newest that asks for an approval, heard to its end without the person speaking.
		q := client.Message{
			EventID: w.str(`SELECT event_id FROM robotelos_conversation_events WHERE event_type = 'robotelos.message'
				AND (event::jsonb)->'content'->>'asks_approval' = 'true' ORDER BY seq DESC LIMIT 1`),
			Text: w.str(`SELECT (event::jsonb)->'content'->'parts'->0->>'text' FROM robotelos_conversation_events WHERE event_type = 'robotelos.message'
				AND (event::jsonb)->'content'->>'asks_approval' = 'true' ORDER BY seq DESC LIMIT 1`),
		}
		second := w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN' ORDER BY created_at DESC, wait_id DESC LIMIT 1`)
		if err := c.conv.MarkHeard(w.ctx, q.EventID, heardAs(q, nil)); err != nil {
			t.Fatal(err)
		}
		if err := c.conv.Send(w.ctx, "Yes please"); err != nil {
			t.Fatal(err)
		}
		w.eventually("the picked approval to be recorded", func() bool { return w.approveCommands() == 1 })
		if got := w.str(`SELECT subject FROM robotelos_engine_commands WHERE kind = 'APPROVE'`); got != second {
			t.Errorf("the yes approved %s, want the second ride's approval %s", got, second)
		}
		w.eventually("the second ride to be sent", func() bool { _, inv := w.taxi.Counts(); return inv == 1 })
		if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`); got != 1 {
			t.Errorf("%d approvals are open, want the first ride's", got)
		}
		if n := w.narr.CallsWithKind(narrator.KindApprovalAskedAgain); n != 0 {
			t.Errorf("a question heard in full was asked again: %d", n)
		}
	})
}
