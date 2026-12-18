//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/proactive"
)

// These scenarios have nothing to do with reminders. The person asked for something, left, and the agent has to reach
// them later: with the result of the work, and with a question that only they can answer. The source of the message is
// the report of a run; the notification of it is the same as for any other message.

// leaveAfterAck sends the request in a new conversation, waits until the agent has answered it, and leaves: the
// client is closed and the conversation has no listener. Nothing of the work has started, because no engine runs yet.
func (w *world) leaveAfterAck(text string) (conversation string) {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := conv.Send(w.ctx, text); err != nil {
		w.t.Fatal(err)
	}
	for {
		m, err := conv.Next(w.ctx)
		if err != nil {
			w.t.Fatal(err)
		}
		if !m.Mine {
			break
		}
	}
	id := conv.ID()
	_ = conv.Close(w.ctx)
	_ = w.client.Close()
	w.eventually("the conversation to have no listener", func() bool {
		l, err := w.engPres.Listeners(w.ctx, alice.Account, id)
		return err == nil && len(l) == 0
	})
	return id
}

// G1: the work finishes after the person left. The result is stored once, they are notified once without its text, and
// the client that attaches later reads it.
func TestG1_TheResultOfWorkThatFinishesAfterThePersonLeftIsNotifiedOnce(t *testing.T) {
	w := newWorld(t, ReserveProposal)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	ch := &FakeChannel{}
	_, n := w.notifier(ch)
	w.afterReport = n.Plan
	conv := w.leaveAfterAck("Book a table for two at 19:00")

	w.start(w.engine("engine-1", engine.Hooks{}))
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	w.notified(n, proactive.StateSent)

	if ch.Physical() != 1 || ch.Calls() != 1 {
		t.Fatalf("the provider got %d calls and delivered %d, want 1 and 1", ch.Calls(), ch.Physical())
	}
	if got := ch.seen[0]; got.ConversationID != conv || strings.HasPrefix(got.EventID, proactive.EventPrefix) || strings.Contains(strings.ToLower(got.EventID+got.Key), "done") {
		t.Errorf("notification %+v", got)
	}
	said := w.said(w.attach(alice, conv))
	if len(said) < 2 || !strings.Contains(said[len(said)-1], "Done:") {
		t.Errorf("the client that attached reads %q, want the result last", said)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE conversation_id = $1 AND event::text LIKE '%Done:%'`, conv); n != 1 {
		t.Errorf("the conversation holds %d results, want 1", n)
	}
}

// G2: the work needs the person's yes while they are away. The question reaches them as a notification; the yes comes
// from a client that attaches later, and the work goes on and finishes. The notification of the question is not repeated
// when the result comes; the result is a second, distinct notification.
func TestG2_AQuestionThatNeedsTheirYesReachesAnOfflinePersonAndTheYesFromANewClientWorks(t *testing.T) {
	w, _ := approvalWorld(t, RideAfterTable)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	ch := &FakeChannel{}
	_, n := w.notifier(ch)
	w.afterReport = n.Plan
	conv := w.leaveAfterAck(askRide)

	w.start(w.engine("engine-1", engine.Hooks{}))
	w.eventually("the approval to be open", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	w.notified(n, proactive.StateSent)
	if ch.Physical() != 1 {
		t.Fatalf("delivered %d notifications for the question, want 1", ch.Physical())
	}
	if r, inv := w.taxi.Counts(); r != 0 || inv != 0 {
		t.Errorf("nothing is sent before the yes: %d, %d", r, inv)
	}

	// The person's phone wakes up, shows the question, and they say yes.
	view := w.attach(alice, conv)
	if got := w.said(view); !strings.Contains(got[len(got)-1], "Shall I") {
		t.Fatalf("the client reads %q, want the question last", got)
	}
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if r, _ := w.taxi.Counts(); r != 1 {
		t.Errorf("the taxi was booked %d times, want 1", r)
	}
	// The person was connected through the phone when the result came: it is read, not notified.
	if got := w.count(`SELECT count(*) FROM robotelos_notifications`); got != 2 {
		t.Fatalf("%d notifications in all, want the question and the result", got)
	}
	w.eventually("the second notification to be decided", func() bool {
		_, err := n.Tick(w.ctx)
		return err == nil && w.count(`SELECT count(*) FROM robotelos_notifications WHERE state IN ('SENT', 'SUPPRESSED')`) == 2
	})
	if ch.Physical() > 2 {
		t.Errorf("delivered %d, want at most the question and the result", ch.Physical())
	}
}
