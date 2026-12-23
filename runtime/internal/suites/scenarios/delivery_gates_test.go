//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"fmt"
	"github.com/robotelos/robotelos/protocol/server/store"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/notify"
)

// Delivery gates (epic #592, M6). Whether a notification may go now is decided when it is claimed, on the database clock, by the rules of
// the person's destination. The rules name no kind of message: the scenarios use messages about different things on purpose.

// rules sets the rules of a destination, as they are when it is registered.
func (w *world) rules(destination, set string) {
	w.t.Helper()
	if _, err := w.admin.Exec(`UPDATE robotelos_notification_destinations SET `+set+` WHERE destination_id = $1`, destination); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) noteStates() string {
	w.t.Helper()
	return w.str(`SELECT COALESCE(string_agg(state || ':' || COALESCE(reason, ''), ',' ORDER BY event_id, destination_id), '') FROM robotelos_notifications`)
}

// release ends what held the notifications of a destination, as time does: the rules are lifted and what was held is due now.
func (w *world) release(destination string) {
	w.t.Helper()
	w.rules(destination, `quiet_from = NULL, quiet_until = NULL`)
	if _, err := w.admin.Exec(`UPDATE robotelos_notifications SET next_attempt_at = now(), dispatched_at = dispatched_at - interval '1 day' WHERE (state = 'PENDING' AND (reason LIKE 'held:%' OR reason LIKE 'wait:%')) OR dispatched_at IS NOT NULL`); err != nil {
		w.t.Fatal(err)
	}
}

// quietNow is a quiet window that contains the moment and ends in the given seconds, in the zone of the destination.
func quietNow(endsInSeconds int) string {
	return `zone = 'Europe/Berlin', quiet_from = ((now() AT TIME ZONE 'Europe/Berlin')::time - interval '1 hour'),
	        quiet_until = ((now() AT TIME ZONE 'Europe/Berlin')::time + make_interval(secs => ` + itoa(endsInSeconds) + `))`
}

func itoa(n int) string { return fmt.Sprint(n) }

// D1: in the quiet hours of the person the notification is held, not dropped, and goes once when they end.
func TestD1_QuietHoursHoldANotificationAndItGoesWhenTheyEnd(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.rules("dst_wa", quietNow(600))
	conv := w.offline()
	if err := n.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, "evt_1", "The permit was approved"), []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	if res, err := n.Tick(w.ctx); err != nil || res.Held != 1 || res.Sent != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := w.noteStates(); got != "PENDING:held:quiet" {
		t.Fatalf("a notification in quiet hours is %s, want it held", got)
	}
	if got := w.count(`SELECT attempts FROM robotelos_notifications`); got != 0 {
		t.Errorf("a hold counted %d attempts", got)
	}
	if ch.Calls() != 0 {
		t.Fatalf("the provider was asked %d times in quiet hours", ch.Calls())
	}
	w.release("dst_wa")
	w.notified(n, notify.StateSent)
	if ch.Physical() != 1 {
		t.Errorf("%d delivered after the quiet hours, want 1", ch.Physical())
	}
}

// D1: a window that passes midnight is a window as well, and another person's destination is not held by it.
func TestD1_AWindowThatPassesMidnightHoldsAndAnotherDestinationIsFree(t *testing.T) {
	w := newWorld(t)
	chA, chB := &FakeChannel{}, &FakeChannel{}
	n := w.notifier(chA)
	n.Channels["telegram"] = chB
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.destination("dst_tg", alice.Account, alice.ID, "telegram", true)
	// from an hour ago to two hours ago: the window is the whole day but the last hour
	w.rules("dst_wa", `zone = 'UTC', quiet_from = ((now() AT TIME ZONE 'UTC')::time - interval '1 hour'), quiet_until = ((now() AT TIME ZONE 'UTC')::time - interval '2 hours')`)
	conv := w.offline()
	if err := n.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, "evt_1", "Your table is ready"), []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	w.tick(n)
	w.tick(n)
	if chA.Calls() != 0 || chB.Physical() != 1 {
		t.Fatalf("the held destination was asked %d times and the free one delivered %d", chA.Calls(), chB.Physical())
	}
}

// D4: at most n per period: what comes over the limit is held, and when there is room it goes as one notification that covers what was held.
func TestD4_AFrequencyLimitHoldsTheRestAndSendsOneDigest(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.rules("dst_wa", `max_per_period = 1, period_seconds = 600`)
	conv := w.offline()
	for i, text := range []string{"The price dropped", "The shoe is back in stock", "The status of the permit changed"} {
		if err := n.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, []string{"evt_1", "evt_2", "evt_3"}[i], text), []string{alice.ID}); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		w.tick(n)
	}
	if ch.Physical() != 1 {
		t.Fatalf("%d delivered inside the period, want 1", ch.Physical())
	}
	if got := w.noteStates(); got != "SENT:,PENDING:held:limit,PENDING:held:limit" {
		t.Fatalf("states %s", got)
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_notifications SET dispatched_at = dispatched_at - interval '1 hour' WHERE state = 'SENT'; UPDATE robotelos_notifications SET next_attempt_at = now() WHERE state = 'PENDING'`); err != nil {
		t.Fatal(err)
	}
	w.eventually("the digest", func() bool {
		w.tick(n)
		return ch.Physical() == 2
	})
	w.tick(n)
	if ch.Physical() != 2 {
		t.Errorf("%d delivered in all, want the first and one digest", ch.Physical())
	}
	if sent, digested := w.count(`SELECT count(*) FROM robotelos_notifications WHERE state = 'SENT'`), w.count(`SELECT count(*) FROM robotelos_notifications WHERE state = 'SUPPRESSED' AND reason = 'digested'`); sent != 2 || digested != 1 {
		t.Errorf("%d sent and %d digested, want 2 and 1: %s", sent, digested, w.noteStates())
	}
}

// fallbackWorld has two channels of alice: a preferred one and one that comes after.
func fallbackWorld(t *testing.T, first *FakeChannel) (*world, *notify.Notifications, *FakeChannel, string) {
	w := newWorld(t)
	second := &FakeChannel{}
	n := w.notifier(first)
	n.Channels["sms"] = second
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.destination("dst_sms", alice.Account, alice.ID, "sms", true)
	w.rules("dst_sms", `priority = 1`)
	conv := w.offline()
	if err := n.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, "evt_1", "The refund arrived"), []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	return w, n, second, conv
}

func (w *world) tickUntil(n *notify.Notifications, want string) {
	w.t.Helper()
	w.eventually("the states "+want, func() bool { w.tick(n); return w.noteStates() == want })
}

// D3: the preferred channel delivered: the next one is not needed.
func TestD3_ANextChannelIsNotUsedWhenThePreferredOneDelivered(t *testing.T) {
	first := &FakeChannel{}
	w, n, second, _ := fallbackWorld(t, first)
	w.tickUntil(n, "SUPPRESSED:delivered_elsewhere,SENT:")
	if first.Physical() != 1 || second.Calls() != 0 {
		t.Errorf("preferred delivered %d, next asked %d times", first.Physical(), second.Calls())
	}
}

// D3: the preferred channel certainly failed: the next one delivers, once.
func TestD3_ANextChannelDeliversWhenThePreferredOneFailed(t *testing.T) {
	first := &FakeChannel{Script: []string{rejectBefore, rejectBefore, rejectBefore}}
	w, n, second, _ := fallbackWorld(t, first)
	w.tickUntil(n, "SENT:,FAILED:attempts")
	if first.Physical() != 0 || second.Physical() != 1 {
		t.Errorf("preferred delivered %d, next delivered %d", first.Physical(), second.Physical())
	}
}

// D3: the preferred channel's answer was lost and it cannot say whether it delivered: the next one does not go, so that nothing is
// delivered twice.
func TestD3_AnAmbiguousPreferredChannelDoesNotLetTheNextOneDeliverTwice(t *testing.T) {
	first := &FakeChannel{Script: []string{timeoutAfterAccept}, NoLookup: true}
	w, n, second, _ := fallbackWorld(t, first)
	w.tickUntil(n, "SUPPRESSED:delivered_elsewhere,UNKNOWN:no_evidence")
	if first.Physical() != 1 || second.Calls() != 0 {
		t.Errorf("preferred delivered %d, next asked %d times", first.Physical(), second.Calls())
	}
}

// D7: the person withdrew their consent while the notification was held: it is refused when it is due, and nothing is sent.
func TestD7_AConsentRevokedWhileANotificationIsHeldIsHonoured(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.rules("dst_wa", quietNow(600))
	conv := w.offline()
	if err := n.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, "evt_1", "The price dropped"), []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	w.tick(n)
	if _, err := w.admin.Exec(`UPDATE robotelos_notification_destinations SET revoked_at = now() WHERE destination_id = 'dst_wa'`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_notifications SET next_attempt_at = now()`); err != nil {
		t.Fatal(err)
	}
	w.tickUntil(n, "REFUSED:destination")
	time.Sleep(200 * time.Millisecond)
	if ch.Calls() != 0 {
		t.Errorf("the provider was asked %d times after the consent was revoked", ch.Calls())
	}
}

// D3: the preferred channel is held (quiet hours): the next one waits for it and does not deliver in its place.
func TestD3_ANextChannelWaitsForAPreferredChannelThatIsHeld(t *testing.T) {
	first := &FakeChannel{}
	w, n, second, _ := fallbackWorld(t, first)
	w.rules("dst_wa", quietNow(600))
	for range 3 {
		w.tick(n)
	}
	if first.Calls() != 0 || second.Calls() != 0 {
		t.Fatalf("preferred asked %d, next asked %d times while the preferred is held", first.Calls(), second.Calls())
	}
	w.release("dst_wa")
	w.tickUntil(n, "SUPPRESSED:delivered_elsewhere,SENT:")
	if first.Physical() != 1 || second.Calls() != 0 {
		t.Errorf("preferred delivered %d, next asked %d times", first.Physical(), second.Calls())
	}
}

// revoker withdraws the consent at the moment that the notifier looks whether somebody is connected: after the claim, before the send.
type revoker struct {
	store.Presence
	w *world
}

func (r revoker) Listeners(ctx context.Context, account, conversation string) ([]store.Listener, error) {
	if _, err := r.w.admin.Exec(`UPDATE robotelos_notification_destinations SET revoked_at = now() WHERE destination_id = 'dst_wa'`); err != nil {
		r.w.t.Fatal(err)
	}
	return r.Presence.Listeners(ctx, account, conversation)
}

// D7: consent revoked after the notification was claimed and before it is sent: nothing is sent.
func TestD7_AConsentRevokedAfterTheClaimIsSeenBeforeTheSend(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	n.Presence = revoker{Presence: w.engPres, w: w}
	w.told(n, "The price dropped")
	w.tickUntil(n, "REFUSED:destination")
	if ch.Calls() != 0 {
		t.Errorf("the provider was asked %d times after the consent was revoked", ch.Calls())
	}
}

// D5: a reply on the channel belongs to the conversation that it answers: by the key that the provider quotes, else by the last
// notification to the address; two conversations make it ambiguous, a stranger belongs to none, and a revoked consent is not a speaker.
func TestD5_AReplyOnAChannelReachesTheConversationItAnswers(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	n := w.notifier(ch)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	c1, err := w.client.Start(w.ctx, "concierge", "Table")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := w.client.Start(w.ctx, "concierge", "Price")
	if err != nil {
		t.Fatal(err)
	}
	conv1, conv2 := c1.ID(), c2.ID()
	_ = c1.Close(w.ctx)
	_ = c2.Close(w.ctx)
	_ = w.client.Close()
	w.eventually("no listener", func() bool {
		a, e1 := w.engPres.Listeners(w.ctx, alice.Account, conv1)
		b, e2 := w.engPres.Listeners(w.ctx, alice.Account, conv2)
		return e1 == nil && e2 == nil && len(a) == 0 && len(b) == 0
	})
	if err := n.Plan(w.ctx, alice.Account, conv1, w.agentSays(conv1, "evt_1", "Shall I book the table?"), []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	w.notified(n, notify.StateSent)
	address := "+4915100000000"

	got, err := n.Correlate(w.ctx, "whatsapp", address, "")
	if err != nil || got.Conversation != conv1 || got.Principal != alice.ID || got.Account != alice.Account || got.Event != "evt_1" {
		t.Fatalf("%+v %v", got, err)
	}
	// What the reply says reaches the goal that asked: the person says it in the conversation it was correlated to.
	if said := w.said(w.attach(alice, got.Conversation)); len(said) != 1 || said[0] != "Shall I book the table?" {
		t.Errorf("the conversation of the reply holds %q", said)
	}
	if _, err := n.Correlate(w.ctx, "whatsapp", "+49000", ""); err != notify.ErrNoCorrelation {
		t.Errorf("a stranger: %v", err)
	}
	if _, err := n.Correlate(w.ctx, "sms", address, ""); err != notify.ErrNoCorrelation {
		t.Errorf("another channel: %v", err)
	}

	// A second conversation told to the same address: a reply that does not say which is not guessed; one that quotes is.
	if err := n.Plan(w.ctx, alice.Account, conv2, w.agentSays(conv2, "evt_2", "The price dropped"), []string{alice.ID}); err != nil {
		t.Fatal(err)
	}
	w.eventually("both sent", func() bool {
		w.tick(n)
		return w.count(`SELECT count(*) FROM robotelos_notifications WHERE state = 'SENT'`) == 2
	})
	if _, err := n.Correlate(w.ctx, "whatsapp", address, ""); err != notify.ErrAmbiguousReply {
		t.Fatalf("two conversations: %v", err)
	}
	got, err = n.Correlate(w.ctx, "whatsapp", address, notify.NotificationKey("evt_2", "dst_wa"))
	if err != nil || got.Conversation != conv2 {
		t.Fatalf("a quoted reply: %+v %v", got, err)
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_notification_destinations SET revoked_at = now()`); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Correlate(w.ctx, "whatsapp", address, notify.NotificationKey("evt_2", "dst_wa")); err != notify.ErrNoCorrelation {
		t.Errorf("a revoked consent still speaks: %v", err)
	}
}

// D4: two notifiers working at once on one destination do not exceed its limit, and neither fails on the other.
func TestD4_TwoNotifiersDoNotExceedTheLimitOfOneDestination(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{}
	a, b := w.notifier(ch), w.notifier(ch)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.rules("dst_wa", `max_per_period = 3, period_seconds = 600`)
	conv := w.offline()
	for i := range 24 {
		id := fmt.Sprintf("evt_%d", i)
		if err := a.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, id, "Something changed"), []string{alice.ID}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for _, n := range []*notify.Notifications{a, b, a, b, a, b, a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 12 {
				if _, err := n.Tick(w.ctx); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	if ch.Physical() != 3 {
		t.Fatalf("%d delivered with a limit of 3: %s", ch.Physical(), w.noteStates())
	}
}

// D4: a send that fails covers nothing: what was held is not folded into it, and goes on its own.
func TestD4_AFailedSendDoesNotSwallowWhatWasHeld(t *testing.T) {
	w := newWorld(t)
	ch := &FakeChannel{Script: []string{accept, rejectBefore, rejectBefore, rejectBefore}}
	n := w.notifier(ch)
	w.destination("dst_wa", alice.Account, alice.ID, "whatsapp", true)
	w.rules("dst_wa", `max_per_period = 1, period_seconds = 600`)
	conv := w.offline()
	for _, id := range []string{"evt_1", "evt_2", "evt_3"} {
		if err := n.Plan(w.ctx, alice.Account, conv, w.agentSays(conv, id, "Something changed"), []string{alice.ID}); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		w.tick(n)
	}
	if _, err := w.admin.Exec(`UPDATE robotelos_notifications SET dispatched_at = dispatched_at - interval '1 hour' WHERE state = 'SENT'; UPDATE robotelos_notifications SET next_attempt_at = now() WHERE state = 'PENDING'`); err != nil {
		t.Fatal(err)
	}
	w.eventually("the covering send to fail", func() bool {
		w.tick(n)
		return w.count(`SELECT count(*) FROM robotelos_notifications WHERE state = 'FAILED'`) == 1
	})
	if got := w.count(`SELECT count(*) FROM robotelos_notifications WHERE reason = 'digested'`); got != 0 {
		t.Fatalf("%d held notifications were folded into a send that failed: %s", got, w.noteStates())
	}
	if got := w.count(`SELECT count(*) FROM robotelos_notifications WHERE state = 'PENDING'`); got != 1 {
		t.Errorf("%d are still waiting, want the one that was held: %s", got, w.noteStates())
	}
}

// D3: channels of equal priority are all used: an order exists only between different priorities.
func TestD3_ChannelsOfEqualPriorityAreAllUsed(t *testing.T) {
	first := &FakeChannel{}
	w, n, second, _ := fallbackWorld(t, first)
	w.rules("dst_sms", `priority = 0`)
	w.tickUntil(n, "SENT:,SENT:")
	if first.Physical() != 1 || second.Physical() != 1 {
		t.Errorf("delivered %d and %d, want 1 and 1", first.Physical(), second.Physical())
	}
}
