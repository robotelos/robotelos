//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/proactive"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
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
	seen     []proactive.Notification
}

const (
	accept              = "accept"
	rejectBefore        = "reject_before"
	timeoutAfterAccept  = "timeout_after_accept"
	timeoutBeforeAccept = "timeout_before_accept"
)

var _ proactive.Channel = (*FakeChannel)(nil)

func (f *FakeChannel) Send(_ context.Context, n proactive.Notification) (string, error) {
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
		return "", proactive.ErrNotSent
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
		return "", false, proactive.ErrNoLookup
	}
	r, ok := f.accepted[key]
	return r, ok, nil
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
func (w *world) notifier(ch proactive.Channel) (*proactive.Reminders, *proactive.Notifications) {
	w.t.Helper()
	n := &proactive.Notifications{
		DB: pgtest.OpenDB(w.t, w.sch.Engine, 4), Presence: w.engPres, Channels: map[string]proactive.Channel{"whatsapp": ch},
		Backoff: time.Millisecond, Lease: 50 * time.Millisecond, MaxAttempts: 3,
	}
	r := w.delivery()
	r.Notify = n
	return r, n
}

func (w *world) notifState() string {
	w.t.Helper()
	return w.str(`SELECT COALESCE(string_agg(state, ',' ORDER BY notification_id), '') FROM robotelos_notifications`)
}

// notified ticks the notifier until the notifications are in one of the given states, or fails.
func (w *world) notified(n *proactive.Notifications, states ...string) {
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

// dueReminderOffline: alice is not connected, a destination is registered, and a reminder is due.
func (w *world) dueReminderOffline(text string) (conv string) {
	w.t.Helper()
	conv = w.offline()
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.reminderOf(alice.Account, conv, "k1", text, time.Now().Add(-time.Minute))
	return conv
}

// N1: nobody is connected: the person is told on WhatsApp, once, with the name of the message and none of its text.
func TestN1_AnOfflinePersonIsNotifiedOnTheirChannelWithoutTheText(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	conv := w.dueReminderOffline("Call Anna about the diagnosis")
	r, n := w.notifier(ch)
	if _, err := r.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	w.notified(n, proactive.StateSent)
	if ch.Physical() != 1 || ch.Calls() != 1 {
		t.Fatalf("the provider got %d calls and delivered %d, want 1 and 1", ch.Calls(), ch.Physical())
	}
	got := ch.seen[0]
	if got.Template != proactive.TemplateUpdate || got.ConversationID != conv || !strings.HasPrefix(got.EventID, proactive.EventPrefix) || got.Address == "" {
		t.Errorf("notification %+v", got)
	}
	if strings.Contains(fmt.Sprintf("%+v", got), "diagnosis") {
		t.Errorf("the text of the message reached the channel: %+v", got)
	}
	if w.str(`SELECT receipt FROM robotelos_notifications`) != "wamid.1" {
		t.Error("the receipt of the provider is not kept")
	}
}

// N2: somebody is connected: they read the message, and no notification goes out.
func TestN2_AConnectedPersonIsNotNotified(t *testing.T) {
	w := newWorld(t)
	conv, err := w.client.Start(w.ctx, "concierge", "Reminders") // stays connected
	if err != nil {
		t.Fatal(err)
	}
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.reminderOf(alice.Account, conv.ID(), "k1", "Call Anna", time.Now().Add(-time.Minute))
	ch := &FakeChannel{}
	r, n := w.notifier(ch)
	if _, err := r.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	w.notified(n, proactive.StateSuppressed)
	if ch.Calls() != 0 {
		t.Errorf("%d calls to the provider, want none", ch.Calls())
	}
}

// N3: nobody to notify: no destination, one that was never opted in, one of another account, and one revoked after the
// plan. None sends.
func TestN3_ADestinationThatIsNotOptedInRevokedOrForeignIsNeverSent(t *testing.T) {
	w := newWorld(t)
	conv := w.offline()
	w.destination("dst_none", alice.Account, alice.ID, "whatsapp", false)
	w.destination("dst_foreign", "acct_2", alice.ID, "whatsapp", true)
	w.reminderOf(alice.Account, conv, "k1", "Call Anna", time.Now().Add(-time.Minute))
	ch := &FakeChannel{}
	r, n := w.notifier(ch)
	if _, err := r.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_notifications`); got != 0 {
		t.Fatalf("%d notifications planned for destinations that may not be used", got)
	}
	// Opted in and planned, then revoked before the send.
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.reminderOf(alice.Account, conv, "k2", "Second", time.Now().Add(-time.Minute))
	if _, err := r.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	if got := w.count(`SELECT count(*) FROM robotelos_notifications WHERE state = 'PENDING'`); got != 1 {
		t.Fatalf("%d pending, want 1", got)
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_notification_destinations SET revoked_at = now() WHERE destination_id = 'dst_wa'`); err != nil {
		t.Fatal(err)
	}
	w.notified(n, proactive.StateRefused)
	if ch.Calls() != 0 {
		t.Errorf("%d calls to the provider, want none", ch.Calls())
	}
}

// N4: the provider refuses twice, then takes it: one delivery, three attempts. A provider that is down for good ends in FAILED.
func TestN4_ATransientRefusalIsRetriedAndANeverEndingOneFails(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{rejectBefore, rejectBefore}}
	w.dueReminderOffline("Call Anna")
	r, n := w.notifier(ch)
	if _, err := r.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	w.notified(n, proactive.StateSent)
	if ch.Physical() != 1 || ch.Calls() != 3 || w.count(`SELECT attempts FROM robotelos_notifications`) != 3 {
		t.Errorf("calls %d, delivered %d, want 3 and 1", ch.Calls(), ch.Physical())
	}

	w2 := newWorld(t)
	down := &FakeChannel{Script: []string{rejectBefore, rejectBefore, rejectBefore, rejectBefore}}
	w2.dueReminderOffline("Call Anna")
	r2, n2 := w2.notifier(down)
	if _, err := r2.Tick(w2.ctx); err != nil {
		t.Fatal(err)
	}
	w2.notified(n2, proactive.StateFailed)
	if down.Calls() != 3 || down.Physical() != 0 {
		t.Errorf("calls %d, delivered %d, want 3 and 0 (MaxAttempts)", down.Calls(), down.Physical())
	}
}

// N5: the answer of the provider is lost after it took the message: UNKNOWN, then SENT by its own evidence. It is not
// sent again, even though this provider would send twice.
func TestN5_ALostAnswerAfterAcceptIsResolvedByEvidenceAndNotSentAgain(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{timeoutAfterAccept}} // Dedupe is false: a second send would reach the phone twice
	w.dueReminderOffline("Call Anna")
	r, n := w.notifier(ch)
	if _, err := r.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	if got := w.notifState(); got != proactive.StateUnknown {
		t.Fatalf("state %s after the lost answer, want UNKNOWN", got)
	}
	w.notified(n, proactive.StateSent)
	if ch.Physical() != 1 || ch.Calls() != 1 {
		t.Errorf("calls %d, delivered %d, want 1 and 1", ch.Calls(), ch.Physical())
	}
}

// N6: the answer is lost and the provider never took it: the evidence says so, and only then is it sent again.
func TestN6_ALostAnswerBeforeAcceptIsSentAgainOnlyAfterTheEvidenceSaysNo(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{timeoutBeforeAccept}}
	w.dueReminderOffline("Call Anna")
	r, n := w.notifier(ch)
	if _, err := r.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	w.notified(n, proactive.StateSent)
	if ch.Physical() != 1 || ch.Calls() != 2 {
		t.Errorf("calls %d, delivered %d, want 2 and 1", ch.Calls(), ch.Physical())
	}
}

// N7: a provider that cannot say what it did: the notification stays UNKNOWN, observable, and is never sent blind.
func TestN7_AProviderWithoutEvidenceLeavesTheNotificationUnknownAndSendsNothingMore(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{timeoutAfterAccept}, NoLookup: true}
	w.dueReminderOffline("Call Anna")
	r, n := w.notifier(ch)
	if _, err := r.Tick(w.ctx); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		if _, err := n.Tick(w.ctx); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if got := w.notifState(); got != proactive.StateUnknown {
		t.Errorf("state %s, want UNKNOWN", got)
	}
	if ch.Calls() != 1 || ch.Physical() != 1 {
		t.Errorf("calls %d, delivered %d, want 1 and 1", ch.Calls(), ch.Physical())
	}
	if w.str(`SELECT reason FROM robotelos_notifications`) != "no_evidence" {
		t.Error("the reason of the ambiguity is not recorded")
	}
}

// N8: four workers and many ticks on a provider that does not dedupe: it delivers once.
func TestN8_ConcurrentWorkersDeliverOnce(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	w.dueReminderOffline("Call Anna")
	r, n := w.notifier(ch)
	for range 3 {
		if _, err := r.Tick(w.ctx); err != nil { // the plan is repeated too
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

// N9: the process died after it stored the intent to send. If the provider had taken the message, it is not sent
// again; if not, it is sent once.
func TestN9_ACrashAfterTheIntentWasStoredNeverSendsTwice(t *testing.T) {
	for _, tc := range []struct {
		name     string
		accepted bool
	}{{"the provider had taken it", true}, {"the provider had not", false}} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			ch := &FakeChannel{}
			w.dueReminderOffline("Call Anna")
			r, n := w.notifier(ch)
			if _, err := r.Tick(w.ctx); err != nil {
				t.Fatal(err)
			}
			id := w.str(`SELECT notification_id FROM robotelos_notifications`)
			if tc.accepted {
				if _, err := ch.Send(w.ctx, proactive.Notification{Key: id}); err != nil {
					t.Fatal(err)
				}
			}
			before := ch.Calls()
			if _, err := w.admin.Exec(`UPDATE robotelos_notifications SET state = 'DISPATCHING', attempts = 1, updated_at = now() - interval '1 hour'`); err != nil {
				t.Fatal(err)
			}
			w.notified(n, proactive.StateSent)
			if ch.Physical() != 1 {
				t.Errorf("delivered %d, want 1", ch.Physical())
			}
			if sends := ch.Calls() - before; (tc.accepted && sends != 0) || (!tc.accepted && sends != 1) {
				t.Errorf("%d sends after the crash", sends)
			}
		})
	}
}
