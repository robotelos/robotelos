//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Read state per person, shared by their devices, and notifications that are no longer needed (ADR 0053, robotelos/robotelos#595). On
// the real composition: protocol server, PostgreSQL conversations and ledger, engine, notifier.

// stateOf is the state and reason of the notification of one message.
func (w *world) stateOf(eventID string) string {
	w.t.Helper()
	return w.str(`SELECT COALESCE(string_agg(state || ':' || COALESCE(reason, ''), ','), '') FROM robotelos_notifications WHERE event_id = $1`, eventID)
}

// RS1: two messages about unrelated things arrive in the person's quiet hours and are held. On the laptop the person reads the first
// and leaves. When the quiet hours end, the one they read is not notified and the other is; the phone shows the same read state.
func TestRS1_WhatThePersonReadOnOneDeviceIsNotNotifiedAndTheOtherShowsIt(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.rules("dst_wa", quietNow(600))
	conv := w.offline()
	permit := w.agentSays(conv, "evt_permit", "The permit was approved.")
	parcel := w.agentSays(conv, "evt_parcel", "Your parcel arrives between 14:00 and 16:00.")
	for _, ev := range []string{permit, parcel} {
		if err := n.Plan(w.ctx, alice.Account, conv, ev, []string{alice.ID}); err != nil {
			t.Fatal(err)
		}
	}
	w.tick(n)
	if got := w.noteStates(); got != "PENDING:held:quiet,PENDING:held:quiet" {
		t.Fatalf("notifications %s, want both held", got)
	}

	laptop := w.attach(alice, conv)
	if err := laptop.MarkRead(w.ctx, permit); err != nil {
		t.Fatal(err)
	}
	_ = laptop.Close(w.ctx)
	w.eventually("the laptop to have left", func() bool {
		l, err := w.engPres.Listeners(w.ctx, alice.Account, conv)
		return err == nil && len(l) == 0
	})

	// The quiet hours end. The message that was read is decided first, so that a send of the other cannot fold it into its notification.
	w.release("dst_wa")
	w.exec(`UPDATE robotelos_notifications SET next_attempt_at = now() + interval '1 hour' WHERE event_id = $1`, parcel)
	w.eventually("the read message to be decided", func() bool {
		w.tick(n)
		return !strings.HasPrefix(w.stateOf(permit), "PENDING")
	})
	w.exec(`UPDATE robotelos_notifications SET next_attempt_at = now() WHERE event_id = $1`, parcel)
	w.eventually("both notifications to be decided", func() bool {
		w.tick(n)
		return w.count(`SELECT count(*) FROM robotelos_notifications WHERE state IN ('SENT', 'SUPPRESSED')`) == 2
	})
	if got := w.stateOf(permit); got != "SUPPRESSED:read" {
		t.Errorf("the message read on the laptop: %s, want suppressed as read", got)
	}
	if got := w.stateOf(parcel); got != "SENT:" {
		t.Errorf("the message not read: %s, want sent", got)
	}
	if ch.Physical() != 1 || ch.Seen()[0].EventID != parcel {
		t.Errorf("delivered %d: %+v, want only the unread message", ch.Physical(), ch.Seen())
	}

	phone := w.attach(alice, conv).Projection()
	if phone.ReadUpTo != permit {
		t.Errorf("the phone reads up to %q, want %q", phone.ReadUpTo, permit)
	}
	for _, m := range phone.Messages {
		if want := m.EventID == parcel; m.Unread != want {
			t.Errorf("on the phone %q unread %v, want %v", m.Text, m.Unread, want)
		}
	}
}

// RS2: the agent asks for a yes in the person's quiet hours; the question is held. Answered on the laptop, or lapsed, the question is no
// longer open, so it is not notified when the quiet hours end. A result is never stale: it still reaches an offline person.
func TestRS2_AQuestionThatIsNoLongerOpenIsNotNotified(t *testing.T) {
	for _, c := range []struct {
		name  string
		ttl   time.Duration
		close func(w *world)
		want  string
	}{
		{"still open", time.Hour, func(w *world) {
			// The person reads, on the laptop, up to their own request, the line before the question. Reading starts nothing: no run,
			// no message (ADR 0053 decision 5), and the question after it stays unread.
			laptop := w.attach(alice, w.str(`SELECT conversation_id FROM robotelos_engine_runs`))
			var mine string
			for _, m := range laptop.Projection().Messages {
				if m.Mine {
					mine = m.EventID
				}
			}
			runs, lines := w.count(`SELECT count(*) FROM robotelos_engine_runs`), len(laptop.Projection().Messages)
			if err := laptop.MarkRead(w.ctx, mine); err != nil {
				w.t.Fatal(err)
			}
			_ = laptop.Close(w.ctx)
			w.eventually("the laptop to have left", func() bool {
				l, err := w.engPres.Listeners(w.ctx, alice.Account, w.str(`SELECT conversation_id FROM robotelos_engine_runs`))
				return err == nil && len(l) == 0
			})
			time.Sleep(300 * time.Millisecond)
			if got := w.count(`SELECT count(*) FROM robotelos_engine_runs`); got != runs {
				w.t.Errorf("reading started work: %d runs, want %d", got, runs)
			}
			if got := len(w.attach(alice, w.str(`SELECT conversation_id FROM robotelos_engine_runs`)).Projection().Messages); got != lines {
				w.t.Errorf("reading made the agent say something: %d lines, want %d", got, lines)
			}
		}, "SENT:"},
		{"answered on the laptop", time.Hour, func(w *world) {
			if err := w.decide("APPROVE", "evt_yes"); err != nil {
				w.t.Fatal(err)
			}
			w.eventually("the engine to take the yes", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 0
			})
		}, "SUPPRESSED:stale"},
		{"lapsed", 700 * time.Millisecond, func(w *world) {
			w.eventually("the approval to lapse", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND (status <> 'OPEN' OR expires_at <= now())`) == 1
			})
		}, "SUPPRESSED:stale"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, _ := approvalWorld(t, RideAfterTable)
			w.approvalTTL = c.ttl
			w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
			w.rules("dst_wa", quietNow(600))
			ch := &FakeChannel{}
			n := w.notifier(ch)
			w.afterReport = n.Plan
			w.leaveAfterAck(askRide)
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.eventually("the question to be held", func() bool {
				w.tick(n)
				return w.count(`SELECT count(*) FROM robotelos_notifications WHERE reason = 'held:quiet'`) == 1
			})
			question := w.str(`SELECT event_id FROM robotelos_notifications`)
			c.close(w)
			// The quiet hours end. What the closing led to waits a moment, so that the question is decided on its own and not folded into
			// the notification of a later message.
			w.release("dst_wa")
			w.exec(`UPDATE robotelos_notifications SET next_attempt_at = now() + interval '1 hour' WHERE event_id <> $1 AND state = 'PENDING'`, question)
			w.eventually("the question's notification to be decided", func() bool {
				w.tick(n)
				return !strings.HasPrefix(w.stateOf(question), "PENDING")
			})
			if got := w.stateOf(question); got != c.want {
				t.Errorf("the question: %s, want %s", got, c.want)
			}
			if c.want != "SENT:" {
				for _, got := range ch.Seen() {
					if got.EventID == question {
						t.Errorf("the closed question reached the channel: %+v", got)
					}
				}
				// What the closing led to (the result, or that nothing was done) is a message of its own, and is notified.
				w.eventually("the message after the question to reach the person", func() bool {
					w.exec(`UPDATE robotelos_notifications SET next_attempt_at = now() WHERE state = 'PENDING'`)
					w.tick(n)
					return w.count(`SELECT count(*) FROM robotelos_notifications WHERE event_id <> $1 AND state = 'SENT'`, question) >= 1
				})
			}
		})
	}
}

// failingReads and failingQuestions cannot answer.
type failingReads struct{}

func (failingReads) HasRead(context.Context, string, string, string, string) (bool, error) {
	return false, errors.New("read state unavailable")
}

type failingQuestions struct{}

func (failingQuestions) Closed(context.Context, string, string, string) (bool, error) {
	return false, errors.New("questions unavailable")
}

// RS3: when what the person read or what is still asked cannot be known, the notification is sent, once: one interruption too many
// rather than one lost, and never a row left waiting.
func TestRS3_ANotificationIsSentWhenItsChecksCannotAnswer(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	n.Reads, n.Questions = failingReads{}, failingQuestions{}
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	conv := w.offline()
	ev := w.agentSays(conv, "evt_invoice", "The invoice for March is ready.")
	if err := n.Plan(w.ctx, alice.Account, conv, ev, []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	w.eventually("the notification to be sent", func() bool {
		w.tick(n)
		return w.stateOf(ev) == "SENT:"
	})
	w.tick(n)
	if ch.Physical() != 1 {
		t.Errorf("delivered %d, want 1", ch.Physical())
	}
}
