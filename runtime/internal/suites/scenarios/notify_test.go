//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/notify"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// FakeChannel is a messaging provider (WhatsApp, a push service) as the scenarios need it. It is not a mock of
// our code: it behaves as a provider does, including the ways a provider fails. Each Send follows the next step of
// Script, and Accept when the script is spent.
//
//	Accept             the provider takes it and answers.
//	RejectBefore       the provider certainly did not take it (ErrNotSent).
//	TimeoutAfterAccept the provider took it and the answer was lost: Robotelos sees only an error.
//	TimeoutBeforeAccept the answer was lost and the provider never took it: the same error.
//
// Dedupe says whether the provider honours the key; a provider that does not would send twice if Robotelos did. Lookup
// answers from what was accepted, or says that it cannot (NoLookup). Physical counts what reached the phone.
type FakeChannel struct {
	mu       sync.Mutex
	Script   []string
	Dedupe   bool
	NoLookup bool
	accepted map[string]string // key -> receipt
	physical int
	calls    int
	seen     []notify.Notification
}

const (
	accept              = "accept"
	rejectBefore        = "reject_before"
	timeoutAfterAccept  = "timeout_after_accept"
	timeoutBeforeAccept = "timeout_before_accept"
)

var _ notify.Channel = (*FakeChannel)(nil)

func (f *FakeChannel) Send(_ context.Context, n notify.Notification) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.seen = append(f.seen, n)
	step := accept
	if len(f.Script) > 0 {
		step, f.Script = f.Script[0], f.Script[1:]
	}
	if f.accepted == nil {
		f.accepted = map[string]string{}
	}
	take := func() string {
		if r, ok := f.accepted[n.Key]; ok && f.Dedupe {
			return r
		}
		f.physical++
		r := fmt.Sprintf("wamid.%d", f.physical)
		f.accepted[n.Key] = r
		return r
	}
	switch step {
	case rejectBefore:
		return "", notify.ErrNotSent
	case timeoutAfterAccept:
		take()
		return "", errors.New("timeout waiting for the provider")
	case timeoutBeforeAccept:
		return "", errors.New("timeout waiting for the provider")
	}
	return take(), nil
}

func (f *FakeChannel) Lookup(_ context.Context, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.NoLookup {
		return "", false, notify.ErrNoLookup
	}
	r, ok := f.accepted[key]
	return r, ok, nil
}

// Seen is what the provider was given, in order.
func (f *FakeChannel) Seen() []notify.Notification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]notify.Notification(nil), f.seen...)
}

func (f *FakeChannel) Physical() int { f.mu.Lock(); defer f.mu.Unlock(); return f.physical }
func (f *FakeChannel) Calls() int    { f.mu.Lock(); defer f.mu.Unlock(); return f.calls }

// destination registers where alice may be reached, opted in.
func (w *world) destination(id, account, principal, channel string, optedIn bool) {
	w.t.Helper()
	q := `INSERT INTO robotelos_notification_destinations (destination_id, account_id, principal_id, channel, address, opted_in_at)
	      VALUES ($1, $2, $3, $4, '+4915100000000', ` + map[bool]string{true: "now()", false: "NULL"}[optedIn] + `)`
	if _, err := w.admin.Exec(q, id, account, principal, channel); err != nil {
		w.t.Fatal(err)
	}
}

// notifier is the sending of notifications with the given channel, as the engine role runs it; the delivery of the
// reminders plans the notifications with it. Backoff and lease are short so that the scenarios need not wait.
func (w *world) notifier(ch notify.Channel) *notify.Notifications {
	w.t.Helper()
	n := &notify.Notifications{
		DB: pgtest.OpenDB(w.t, w.sch.Engine, 4), Presence: w.engPres, Channels: map[string]notify.Channel{"whatsapp": ch},
		Backoff: time.Millisecond, Lease: 50 * time.Millisecond, MaxAttempts: 3,
		// What the person read, on any device, and questions no longer open are not notified (ADR 0053).
		Reads: notify.ConversationReads{Store: w.conv}, Questions: engine.Questions{DB: pgtest.OpenDB(w.t, w.sch.Engine, 2)},
	}
	return n
}

func (w *world) notifState() string {
	w.t.Helper()
	return w.str(`SELECT COALESCE(string_agg(state, ',' ORDER BY notification_id), '') FROM robotelos_notifications`)
}

// notified ticks the notifier until the notifications are in one of the given states, or fails.
func (w *world) notified(n *notify.Notifications, states ...string) {
	w.t.Helper()
	w.eventually("the notification to reach "+strings.Join(states, " or "), func() bool {
		if _, err := n.Tick(w.ctx); err != nil {
			w.t.Fatal(err)
		}
		got := w.notifState()
		for _, s := range states {
			if got == s {
				return true
			}
		}
		return false
	})
}

// offline starts a conversation with the concierge, then leaves it: the client is closed and the conversation has no
// listener. It returns the conversation id.
func (w *world) offline() string {
	w.t.Helper()
	conv, err := w.client.Start(w.ctx, "concierge", "Updates")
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

// agentSays appends a message of the agent to the conversation, as a report of a run does, and returns its event id.
func (w *world) agentSays(conversation, eventID, text string) string {
	w.t.Helper()
	err := w.conv.Update(store.WithAccount(w.ctx, alice.Account), conversation, func(tx store.Tx) error {
		var agent string
		for id, m := range tx.Members() {
			if m.Kind == "agent" && m.Membership == "join" {
				agent = id
			}
		}
		content, _ := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}, Agent: &protocol.AgentRef{AgentID: "concierge"}})
		_, err := tx.Append("", "", []protocol.Event{{EventID: eventID, ConversationID: conversation, Type: protocol.TypeMessage, Sender: agent,
			CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Content: content}})
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return eventID
}

// said is the messages of the agent that a client reads after it attached: the history sent with the snapshot.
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

// attach is a client that connects now, as the person's phone does when it wakes.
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

// told: alice is not connected, a destination is registered, and the agent has said something she has not read. The
// notification is planned as the report of a run does it.
func (w *world) told(n *notify.Notifications, text string) (conv, event string) {
	w.t.Helper()
	conv = w.offline()
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	event = w.agentSays(conv, "evt_1", text)
	if err := n.Plan(w.ctx, alice.Account, conv, event, []string{alice.ID}); err != nil {
		w.t.Fatal(err)
	}
	return conv, event
}

// tick is one pass of the notifier.
func (w *world) tick(n *notify.Notifications) {
	w.t.Helper()
	if _, err := n.Tick(w.ctx); err != nil {
		w.t.Fatal(err)
	}
}

// N1: nobody is connected: the person is told on WhatsApp, once, with the name of the message and none of its text.
func TestN1_AnOfflinePersonIsNotifiedOnTheirChannelWithoutTheText(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	conv, event := w.told(n, "Call Anna about the diagnosis")
	w.notified(n, notify.StateSent)
	if ch.Physical() != 1 || ch.Calls() != 1 {
		t.Fatalf("the provider got %d calls and delivered %d, want 1 and 1", ch.Calls(), ch.Physical())
	}
	got := ch.seen[0]
	if got.Template != notify.TemplateUpdate || got.ConversationID != conv || got.EventID != event || got.Address == "" {
		t.Errorf("notification %+v", got)
	}
	if strings.Contains(fmt.Sprintf("%+v", got), "diagnosis") {
		t.Errorf("the text of the message reached the channel: %+v", got)
	}
	if w.str(`SELECT receipt FROM robotelos_notifications`) != "wamid.1" {
		t.Error("the receipt of the provider is not kept")
	}
	if got := w.said(w.attach(alice, conv)); len(got) != 1 || got[0] != "Call Anna about the diagnosis" {
		t.Errorf("the client that attached reads %q", got)
	}
}

// N2: somebody is connected: they read the message, and no notification goes out.
func TestN2_AConnectedPersonIsNotNotified(t *testing.T) {
	w := newWorld(t)
	conv, err := w.client.Start(w.ctx, "concierge", "Updates") // stays connected
	if err != nil {
		t.Fatal(err)
	}
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	event := w.agentSays(conv.ID(), "evt_1", "Call Anna")
	if err := n.Plan(w.ctx, alice.Account, conv.ID(), event, []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	w.notified(n, notify.StateSuppressed)
	if ch.Calls() != 0 {
		t.Errorf("%d calls to the provider, want none", ch.Calls())
	}
}

// N3: nobody to notify: a destination that was never opted in, one of another account, and one revoked after the plan.
func TestN3_ADestinationThatIsNotOptedInRevokedOrForeignIsNeverSent(t *testing.T) {
	w := newWorld(t)
	conv := w.offline()
	w.destination("dst_none", alice.Account, alice.ID, "whatsapp", false)
	w.destination("dst_foreign", "acct_2", alice.ID, "whatsapp", true)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	if err := n.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, "evt_1", "Call Anna"), []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_notifications`); got != 0 {
		t.Fatalf("%d notifications planned for destinations that may not be used", got)
	}
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	if err := n.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, "evt_2", "Second"), []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_notification_destinations SET revoked_at = now() WHERE destination_id = 'dst_wa'`); err != nil {
		t.Fatal(err)
	}
	w.notified(n, notify.StateRefused)
	if ch.Calls() != 0 {
		t.Errorf("%d calls to the provider, want none", ch.Calls())
	}
}

// N4: the provider refuses twice, then takes it: one delivery in three attempts. A provider that is down for good ends in FAILED.
func TestN4_ATransientRefusalIsRetriedAndANeverEndingOneFails(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{rejectBefore, rejectBefore}}
	n := w.notifier(ch)
	w.told(n, "Call Anna")
	w.notified(n, notify.StateSent)
	if ch.Physical() != 1 || ch.Calls() != 3 || w.count(`SELECT attempts FROM robotelos_notifications`) != 3 {
		t.Errorf("calls %d, delivered %d, want 3 and 1", ch.Calls(), ch.Physical())
	}

	w2 := newWorld(t)
	down := &FakeChannel{Script: []string{rejectBefore, rejectBefore, rejectBefore, rejectBefore}}
	n2 := w2.notifier(down)
	w2.told(n2, "Call Anna")
	w2.notified(n2, notify.StateFailed)
	if down.Calls() != 3 || down.Physical() != 0 {
		t.Errorf("calls %d, delivered %d, want 3 and 0 (MaxAttempts)", down.Calls(), down.Physical())
	}
}

// N5: the answer is lost after the provider took the message: UNKNOWN, then SENT by its own evidence, never sent again.
func TestN5_ALostAnswerAfterAcceptIsResolvedByEvidenceAndNotSentAgain(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{timeoutAfterAccept}} // Dedupe is false: a second send would reach the phone twice
	n := w.notifier(ch)
	w.told(n, "Call Anna")
	w.tick(n)
	if got := w.notifState(); got != notify.StateUnknown {
		t.Fatalf("state %s after the lost answer, want UNKNOWN", got)
	}
	w.notified(n, notify.StateSent)
	if ch.Physical() != 1 || ch.Calls() != 1 {
		t.Errorf("calls %d, delivered %d, want 1 and 1", ch.Calls(), ch.Physical())
	}
}

// N6: the answer is lost and the provider never took it: sent again only after the evidence says so.
func TestN6_ALostAnswerBeforeAcceptIsSentAgainOnlyAfterTheEvidenceSaysNo(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{timeoutBeforeAccept}}
	n := w.notifier(ch)
	w.told(n, "Call Anna")
	w.notified(n, notify.StateSent)
	if ch.Physical() != 1 || ch.Calls() != 2 {
		t.Errorf("calls %d, delivered %d, want 2 and 1", ch.Calls(), ch.Physical())
	}
}

// N7: a provider that cannot say what it did: UNKNOWN stays, observable, and nothing is sent blind.
func TestN7_AProviderWithoutEvidenceLeavesTheNotificationUnknownAndSendsNothingMore(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{timeoutAfterAccept}, NoLookup: true}
	n := w.notifier(ch)
	w.told(n, "Call Anna")
	for range 6 {
		w.tick(n)
		time.Sleep(30 * time.Millisecond)
	}
	if got := w.notifState(); got != notify.StateUnknown {
		t.Errorf("state %s, want UNKNOWN", got)
	}
	if ch.Calls() != 1 || ch.Physical() != 1 {
		t.Errorf("calls %d, delivered %d, want 1 and 1", ch.Calls(), ch.Physical())
	}
	if w.str(`SELECT reason FROM robotelos_notifications`) != "no_evidence" {
		t.Error("the reason of the ambiguity is not recorded")
	}
}

// N8: four workers, many ticks and a repeated plan, on a provider that does not dedupe: it delivers once.
func TestN8_ConcurrentWorkersDeliverOnce(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	n.Lease = time.Minute // the workers are slow at times, not dead: with a short lease one takes over a send that is still on its way
	conv, event := w.told(n, "Call Anna")
	for range 3 {
		if err := n.Plan(w.ctx, alice.Account, conv, event, []string{alice.ID}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 5 {
				if _, err := n.Tick(w.ctx); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if ch.Physical() != 1 || w.count(`SELECT count(*) FROM robotelos_notifications`) != 1 {
		t.Errorf("delivered %d, intents %d, want 1 and 1", ch.Physical(), w.count(`SELECT count(*) FROM robotelos_notifications`))
	}
}

// N9: the process died after it stored the intent to send. If the provider had taken the message, it is not sent again.
func TestN9_ACrashAfterTheIntentWasStoredNeverSendsTwice(t *testing.T) {
	for _, tc := range []struct {
		name     string
		accepted bool
	}{{"the provider had taken it", true}, {"the provider had not", false}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			ch := &FakeChannel{}
			n := w.notifier(ch)
			w.told(n, "Call Anna")
			id := w.str(`SELECT notification_id FROM robotelos_notifications`)
			if tc.accepted {
				if _, err := ch.Send(w.ctx, notify.Notification{Key: id}); err != nil {
					t.Fatal(err)
				}
			}
			before := ch.Calls()
			if _, err := w.admin.Exec(`UPDATE robotelos_notifications SET state = 'DISPATCHING', attempts = 1, updated_at = now() - interval '1 hour'`); err != nil {
				t.Fatal(err)
			}
			w.notified(n, notify.StateSent)
			if ch.Physical() != 1 {
				t.Errorf("delivered %d, want 1", ch.Physical())
			}
			if sends := ch.Calls() - before; (tc.accepted && sends != 0) || (!tc.accepted && sends != 1) {
				t.Errorf("%d sends after the crash", sends)
			}
		})
	}
}
