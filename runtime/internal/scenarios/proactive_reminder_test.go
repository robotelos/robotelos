//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/proactive"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

// The proactive scenarios (ROBOTELOS-AGENT-E2E-SCENARIOS.md, part 3). Nobody sends a message in
// them: a reminder that a run created earlier falls due, and the system tells the person. The
// person is offline when it does, and finds the message when a client attaches again.

// reminderOf creates a reminder as the engine does, through the capability provider and a call
// with a fixed idempotency key, and returns its id. at is a local time of the zone UTC.
func (w *world) reminderOf(account, conversation, key, text string, at time.Time) string {
	w.t.Helper()
	p, err := capabilities.NewReminders(pgtest.OpenDB(w.t, w.sch.Engine, 2), "UTC")
	if err != nil {
		w.t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]string{"text": text, "at": at.UTC().Format("2006-01-02T15:04:05")})
	out, err := p.Invoke(w.ctx, engine.Call{AccountID: account, ConversationID: conversation, IdempotencyKey: key, Capability: capabilities.ReminderCreate, Input: in})
	if err != nil {
		w.t.Fatal(err)
	}
	var r struct {
		ID string `json:"reminder_id"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		w.t.Fatal(err)
	}
	return r.ID
}

// delivery is the proactive delivery of the reminders, as the engine role runs it.
func (w *world) delivery() *proactive.Reminders {
	return &proactive.Reminders{DB: pgtest.OpenDB(w.t, w.sch.Engine, 4), Conversations: w.conv}
}

// offline starts a conversation with the concierge, then leaves it: the client is closed and the
// conversation has no listener. It returns the conversation id.
func (w *world) offline() string {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Reminders")
	if err != nil {
		w.t.Fatal(err)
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

// attach is a client that connects now, as the person's phone does when it wakes: a new
// connection to the same server, then the conversation opened from its start.
func (w *world) attach(principal server.Principal, conversation string) *robotelos.Conversation {
	w.t.Helper()
	a, b := transport.Pipe()
	go func() { _ = w.srv.Serve(w.ctx, b, principal) }()
	c, err := robotelos.FromConn(w.ctx, a, "phone", robotelos.WithKind("text"))
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Open(w.ctx, conversation)
	if err != nil {
		w.t.Fatal(err)
	}
	return conv
}

// said is the messages of the agent that a client reads after it attached: the history the server
// sends with the snapshot, in order.
func (w *world) said(conv *robotelos.Conversation) []string {
	w.t.Helper()
	var out []string
	for _, m := range conv.Projection().Messages {
		if !m.Mine {
			out = append(out, m.Text)
		}
	}
	return out
}

func (w *world) reminderMessages(conversation string) int {
	return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE conversation_id = $1 AND event_id LIKE 'reminder:%'`, conversation)
}

// P1: nobody is connected when the reminder falls due; the message is stored, and the client that
// attaches later reads it once.
func TestP1_ADueReminderReachesAPersonWhoIsNotConnected(t *testing.T) {
	w := newWorld(t)
	conv := w.offline()
	w.reminderOf(alice.Account, conv, "k1", "Call Anna", time.Now().Add(-time.Minute))

	res, err := w.delivery().Tick(w.ctx)
	if err != nil || res.Delivered != 1 {
		t.Fatalf("tick: %+v, %v", res, err)
	}
	if n := w.reminderMessages(conv); n != 1 {
		t.Fatalf("the conversation holds %d reminder messages, want 1", n)
	}
	if got := w.said(w.attach(alice, conv)); len(got) != 1 || got[0] != "Call Anna" {
		t.Errorf("the client that attached reads %q, want one message %q", got, "Call Anna")
	}
}

// P2: a reminder that is not due is not told, and one without a conversation is never told.
func TestP2_ANotYetDueReminderIsNotTold(t *testing.T) {
	w := newWorld(t)
	conv := w.offline()
	w.reminderOf(alice.Account, conv, "later", "Not yet", time.Now().Add(time.Hour))
	w.reminderOf(alice.Account, "", "nowhere", "No place", time.Now().Add(-time.Minute))
	if res, err := w.delivery().Tick(w.ctx); err != nil || res.Delivered != 0 || res.Refused != 0 {
		t.Fatalf("tick: %+v, %v", res, err)
	}
	if n := w.reminderMessages(conv); n != 0 {
		t.Errorf("%d messages, want none", n)
	}
}

// P3: a repeated tick, and ticks of two processes at once, tell the person once.
func TestP3_TheMessageIsStoredOnceWhoeverDeliversAndHoweverOften(t *testing.T) {
	w := newWorld(t)
	conv := w.offline()
	w.reminderOf(alice.Account, conv, "k1", "Call Anna", time.Now().Add(-time.Minute))
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.delivery().Tick(w.ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if res, err := w.delivery().Tick(w.ctx); err != nil || res.Delivered != 0 {
		t.Errorf("a later tick: %+v, %v", res, err)
	}
	if n := w.reminderMessages(conv); n != 1 {
		t.Errorf("%d messages, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_reminders WHERE delivered_at IS NOT NULL`); n != 1 {
		t.Errorf("%d reminders marked delivered, want 1", n)
	}
}

// P4: the process stopped after it appended the message and before it marked the reminder. The
// next tick marks it and appends nothing.
func TestP4_ACrashAfterTheMessageBeforeTheMarkAppendsNothingTwice(t *testing.T) {
	w := newWorld(t)
	conv := w.offline()
	id := w.reminderOf(alice.Account, conv, "k1", "Call Anna", time.Now().Add(-time.Minute))
	d := w.delivery()
	if _, err := d.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	// The mark is lost, as if the process had died between the two steps.
	w.count(`WITH u AS (UPDATE robotelos_reminders SET delivered_at = NULL WHERE reminder_id = $1 RETURNING 1) SELECT count(*) FROM u`, id)
	if res, err := d.Tick(w.ctx); err != nil || res.Delivered != 1 {
		t.Fatalf("tick after the crash: %+v, %v", res, err)
	}
	if n := w.reminderMessages(conv); n != 1 {
		t.Errorf("%d messages, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_reminders WHERE delivered_at IS NOT NULL`); n != 1 {
		t.Errorf("the reminder is not marked again: %d", n)
	}
}

// P5: a reminder whose conversation belongs to another account, or is gone, is refused and
// marked; it posts nothing and does not hold back the reminders behind it.
func TestP5_AForeignOrMissingConversationIsRefusedAndHoldsNothingBack(t *testing.T) {
	w := newWorld(t)
	conv := w.offline()
	w.reminderOf("acct_2", conv, "foreign", "Not for you", time.Now().Add(-2*time.Minute))
	w.reminderOf(alice.Account, "conv_gone", "gone", "Nowhere", time.Now().Add(-90*time.Second))
	w.reminderOf(alice.Account, conv, "mine", "Call Anna", time.Now().Add(-time.Minute))
	res, err := w.delivery().Tick(w.ctx)
	if err != nil || res.Delivered != 1 || res.Refused != 2 {
		t.Fatalf("tick: %+v, %v", res, err)
	}
	if got := w.said(w.attach(alice, conv)); len(got) != 1 || got[0] != "Call Anna" {
		t.Errorf("the person reads %q, want only their own reminder", got)
	}
}
