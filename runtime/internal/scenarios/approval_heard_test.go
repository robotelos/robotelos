//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// spokenApproval starts the ride on a voice connection of the starter and waits until its approval is open.
func spokenApproval(t *testing.T) (*world, *robotelos.Conversation) {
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
	awaitTelephonyApproval(t, w, conv.Next)
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if got := w.starter(); got != alice.ID {
		t.Fatalf("the run's starter = %q, want %q: a yes from anybody else is refused anyway, the test would prove nothing", got, alice.ID)
	}
	return w, conv
}

// A spoken yes approves only a question the person heard. The starter says "yes" on a voice
// connection while the approval is open, and nothing says the question was heard: the approval stays
// open and the step is not sent (robotelos/robotelos#522). Until heard markers prove it, no spoken yes
// approves, and the person is told so.
func TestASpokenYesToAnUnheardQuestionApprovesNothing(t *testing.T) {
	w, conv := spokenApproval(t)

	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the spoken yes to be recorded", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.message'
			AND (event::jsonb)->'content'->'parts'->0->>'text' = 'yes'`) == 1
	})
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
	w.eventually("the narrator to be told that a spoken yes approves nothing", func() bool {
		return w.narr.CallsWithKind(narrator.KindSpokenYesRefused) > 0
	})
	time.Sleep(1200 * time.Millisecond) // long enough for a yes that was taken to resolve the approval and send the taxi

	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("a yes to a question that was not heard resolved the approval: %s, want OPEN/", got)
	}
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Errorf("the taxi was called on a yes to a question that was not heard: %d, %d", r, inv)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'APPROVE'`); n != 0 {
		t.Errorf("%d approvals were recorded for a spoken yes", n)
	}
}

// A spoken no is still taken: saying no never sends anything.
func TestASpokenNoStillDeclines(t *testing.T) {
	w, conv := spokenApproval(t)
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
	if w.narr.CallsWithKind(narrator.KindSpokenYesRefused) != 0 {
		t.Error("a spoken no was told that nothing was approved")
	}
}

// After a spoken yes was refused, the same person's typed yes approves the step.
func TestATypedYesAfterARefusedSpokenYesApproves(t *testing.T) {
	w, conv := spokenApproval(t)
	if err := conv.Send(w.ctx, "yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the narrator to be told that a spoken yes approves nothing", func() bool {
		return w.narr.CallsWithKind(narrator.KindSpokenYesRefused) > 0
	})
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

// With two approvals open, a spoken yes approves neither and the person is not asked which: which one would not matter, as a spoken
// yes approves none.
func TestASpokenYesWithTwoApprovalsOpenApprovesNoneAndAsksNothing(t *testing.T) {
	w, _, _ := replanWorld(t, JustATaxi, JustATaxi)
	w.interp.On(secondRide, InterpretWork)
	w.interp.On("Yes please", InterpretApprove)
	w.chooser.On("Yes please", "g2") // were the chooser asked, it would pick the second ride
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

	c.say("Yes please", "")
	w.eventually("the narrator to be told that a spoken yes approves nothing", func() bool {
		return w.narr.CallsWithKind(narrator.KindSpokenYesRefused) > 0
	})
	time.Sleep(1200 * time.Millisecond) // long enough for a taxi that was sent on the yes
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`); got != 2 {
		t.Errorf("%d approvals are open, want both", got)
	}
	if _, inv := w.taxi.Counts(); inv != 0 {
		t.Errorf("a taxi was sent for a spoken yes: %d", inv)
	}
	if asked := w.chooser.Asked(); len(asked) != 0 {
		t.Errorf("the chooser was asked about a spoken yes: %+v", asked)
	}
	if n := w.narr.CallsWithKind(narrator.KindWhichWork); n != 0 {
		t.Errorf("the person was asked which work a spoken yes is about: %d", n)
	}
}
