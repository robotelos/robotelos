// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package storetest is the conformance suite for store.Store. Run it from the
// test of every implementation:
//
//	func TestConformance(t *testing.T) {
//		storetest.Run(t, func() store.Store { return mystore.New() })
//	}
package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// Factory returns a new, empty store for one test.
type Factory func() store.Store

var idCounter atomic.Int64

func ev(conv, typ, sender string, stateKey *string, content any) protocol.Event {
	raw, err := json.Marshal(content)
	if err != nil {
		panic(err)
	}
	return protocol.Event{
		EventID:        fmt.Sprintf("evt_%d", idCounter.Add(1)),
		ConversationID: conv,
		Type:           typ,
		Sender:         sender,
		CreatedAt:      "2026-01-01T00:00:00Z",
		Content:        raw,
		StateKey:       stateKey,
	}
}

func participant(conv, id, kind, role, membership string) protocol.Event {
	return ev(conv, protocol.TypeParticipant, "par_owner", new(id),
		protocol.ParticipantContent{Kind: kind, Role: role, Membership: membership, Display: id, Verification: "authenticated"})
}

func message(conv, sender, text string) protocol.Event {
	return ev(conv, protocol.TypeMessage, sender, nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}})
}

// Account is the account the suite creates its conversations under. A store that
// separates tenants needs one; the others ignore it.
const Account = "acct_test"

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(store.WithAccount(t.Context(), Account), 15*time.Second)
	t.Cleanup(cancel)
	return c
}

// Seed creates a conversation with an owner and an agent.
func Seed(t *testing.T, s store.Store, id string) {
	t.Helper()
	key := store.ReceiptKey{Sender: "par_owner", CommandID: "create-" + id}
	existing, err := s.Create(ctx(t), key, id, func(tx store.Tx) error {
		_, err := tx.Append("par_owner", key.CommandID, []protocol.Event{
			ev(id, protocol.TypeConversation, "par_owner", new(""), protocol.ConversationContent{Kind: "direct", ConversationVersion: 1, HomeAccount: "acct"}),
			participant(id, "par_owner", "member", "owner", "join"),
			participant(id, "par_agent", "agent", "participant", "join"),
		})
		return err
	})
	if err != nil || existing != nil {
		t.Fatalf("seed %s: %v %v", id, existing, err)
	}
}

// Run runs the whole suite.
func Run(t *testing.T, newStore Factory) {
	t.Helper()
	cases := []struct {
		name string
		fn   func(*testing.T, store.Store)
	}{
		{"create, append and read", testCreateAppendRead},
		{"unknown conversation", testUnknownConversation},
		{"a conversation is reached only from its home account", testAccountScope},
		{"a failed transaction leaves nothing behind", testRollback},
		{"a duplicate event id is rejected atomically", testDuplicateEventID},
		{"receipts become visible with the transaction", testReceipts},
		{"create is idempotent under a race", testCreateRace},
		{"concurrent updates keep the sequence contiguous", testConcurrentUpdates},
		{"readers never see uncommitted or rolled-back state", testNoDirtyReads},
		{"the reads of one view come from one snapshot", testOneSnapshot},
		{"wait wakes on append and honors the context", testWait},
		{"membership follows participant events", testMembership},
		{"state keeps the newest event per slot", testState},
		{"timeline tail and the older marker", testTimelineTail},
		{"an event is found by id in its own conversation only", testEventLookup},
		{"heard markers: the latest per sender, in sequence order", testHeardMarkers},
		{"heard markers of a message: every marker of every sender, in sequence order", testHeardMarkersOf},
		{"heard markers up to a sequence: every marker, in sequence order", testHeardMarkersUpTo},
		{"pending approvals are transactional", testPending},
		{"a queued turn is claimed once and completed by its owner", testTurnLifecycle},
		{"a turn queued by a rolled-back transaction does not exist", testTurnQueuedInRollback},
		{"queueing the same turn twice queues it once", testTurnIdempotentEnqueue},
		{"concurrent claimers never get the same turn", testTurnExclusiveClaims},
		{"an expired lease makes a turn claimable again", testTurnLeaseExpiry},
		{"a turn keeps its run id, also when claimed again after a lease expiry", testTurnRunID},
		{"a released turn is queued again without counting an attempt", testTurnReleaseDoesNotCountAnAttempt},
		{"a turn has a budget of releases", testTurnReleaseBudget},
		{"a rolled-back completion leaves the turn claimed", testTurnRolledBackCompletion},
		{"turns are claimed oldest first", testTurnOrder},
		{"the turn wake channel closes after a queueing commit", testTurnWake},
		{"an assistant's conversation is created once under a race", testPrimaryRace},
		{"every assistant instance has a conversation of its own", testPrimaryPerInstance},
		{"a failed create leaves no assistant's conversation", testPrimaryRollback},
		{"a stale assistant's conversation is replaced once", testPrimaryReplace},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { c.fn(t, newStore()) })
	}
}

func testCreateAppendRead(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_a")
	err := s.Update(ctx(t), "conv_a", func(tx store.Tx) error {
		out, err := tx.Append("par_owner", "cmd-1", []protocol.Event{message("conv_a", "par_owner", "hello"), message("conv_a", "par_agent", "hi")})
		if err != nil {
			return err
		}
		if out[0].Seq != 4 || out[1].Seq != 5 {
			t.Errorf("sequences after the 3 seeded events: %d, %d", out[0].Seq, out[1].Seq)
		}
		if tx.Head() != 5 {
			t.Errorf("a transaction must see its own writes: head %d", tx.Head())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.View(ctx(t), "conv_a", func(r store.Reader) error {
		if r.Head() != 5 {
			t.Errorf("head %d, want 5", r.Head())
		}
		got := r.Range(2, 2)
		if len(got) != 2 || got[0].Seq != 3 || got[1].Seq != 4 {
			t.Errorf("range(2,2) = %+v", got)
		}
		if got[1].Origin != "par_owner" || got[1].CommandID != "cmd-1" {
			t.Errorf("origin and command id are kept: %+v", got[1])
		}
		if msgs := r.Messages(r.Head()); len(msgs) != 2 {
			t.Errorf("messages: %d", len(msgs))
		}
		if msgs := r.Messages(4); len(msgs) != 1 {
			t.Errorf("messages up to 4: %d", len(msgs))
		}
		if !r.HasEvent(got[0].Event.EventID) || r.HasEvent("evt_nope") {
			t.Error("HasEvent")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func testUnknownConversation(t *testing.T, s store.Store) {
	t.Helper()
	if err := s.Update(ctx(t), "nope", func(store.Tx) error { return nil }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("update: %v", err)
	}
	if err := s.View(ctx(t), "nope", func(store.Reader) error { return nil }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("view: %v", err)
	}
	if err := s.Wait(ctx(t), "nope", 0); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("wait: %v", err)
	}
}

func testRollback(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_r")
	key := store.ReceiptKey{Sender: "par_owner", ConversationID: "conv_r", CommandID: "c1"}
	boom := errors.New("boom")
	err := s.Update(ctx(t), "conv_r", func(tx store.Tx) error {
		if _, err := tx.Append("par_owner", "c1", []protocol.Event{
			message("conv_r", "par_owner", "never"),
			participant("conv_r", "par_intruder", "member", "participant", "join"),
		}); err != nil {
			return err
		}
		tx.PutReceipt(key, store.ReceiptRecord{Digest: "d"})
		tx.PutPending(store.PendingApproval{ObligationID: "obl_x"})
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("want the function's error, got %v", err)
	}
	_ = s.View(ctx(t), "conv_r", func(r store.Reader) error {
		if r.Head() != 3 {
			t.Errorf("rolled-back events are visible: head %d", r.Head())
		}
		if _, ok := r.Member("par_intruder"); ok {
			t.Error("rolled-back membership is visible")
		}
		return nil
	})
	if _, ok, _ := s.Receipt(ctx(t), key); ok {
		t.Error("a rolled-back receipt is visible")
	}
	_ = s.Update(ctx(t), "conv_r", func(tx store.Tx) error {
		if _, ok := tx.TakePending("obl_x"); ok {
			t.Error("a rolled-back pending approval is visible")
		}
		return nil
	})
	// The next transaction continues the sequence without a gap.
	_ = s.Update(ctx(t), "conv_r", func(tx store.Tx) error {
		out, err := tx.Append("par_owner", "c2", []protocol.Event{message("conv_r", "par_owner", "after")})
		if err != nil || out[0].Seq != 4 {
			t.Errorf("sequence after a rollback: %+v, %v", out, err)
		}
		return err
	})
}

func testDuplicateEventID(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_d")
	dup := message("conv_d", "par_owner", "x")
	err := s.Update(ctx(t), "conv_d", func(tx store.Tx) error {
		if _, err := tx.Append("o", "c", []protocol.Event{dup}); err != nil {
			return err
		}
		_, err := tx.Append("o", "c", []protocol.Event{dup})
		return err
	})
	if err == nil {
		t.Fatal("a duplicate event id must be an error")
	}
	_ = s.View(ctx(t), "conv_d", func(r store.Reader) error {
		if r.Head() != 3 {
			t.Errorf("head %d after a failed transaction, want 3", r.Head())
		}
		return nil
	})
}

func testReceipts(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_p")
	key := store.ReceiptKey{Sender: "par_owner", ConversationID: "conv_p", CommandID: "c1"}
	rec := store.ReceiptRecord{Digest: "sha256:1", Receipt: protocol.Receipt{ReceiptID: "rcp_1", Disposition: protocol.Accepted}}
	err := s.Update(ctx(t), "conv_p", func(tx store.Tx) error {
		if _, ok := tx.Receipt(key); ok {
			t.Error("no receipt yet")
		}
		tx.PutReceipt(key, rec)
		_, err := tx.Append("par_owner", "c1", []protocol.Event{message("conv_p", "par_owner", "once")})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Receipt(ctx(t), key)
	if err != nil || !ok || got.Digest != rec.Digest || got.Receipt.ReceiptID != rec.Receipt.ReceiptID {
		t.Fatalf("receipt: %+v %v %v", got, ok, err)
	}
	// A later transaction (a retry) finds it.
	_ = s.Update(ctx(t), "conv_p", func(tx store.Tx) error {
		if r, ok := tx.Receipt(key); !ok || r.Receipt.ReceiptID != rec.Receipt.ReceiptID {
			t.Errorf("the retry must find the receipt: %+v %v", r, ok)
		}
		return nil
	})
	if _, ok, _ := s.Receipt(ctx(t), store.ReceiptKey{Sender: "someone_else", ConversationID: "conv_p", CommandID: "c1"}); ok {
		t.Error("receipts are scoped by sender")
	}
}

func testCreateRace(t *testing.T, s store.Store) {
	t.Helper()
	key := store.ReceiptKey{Sender: "par_owner", CommandID: "one-create"}
	const n = 30
	var created, existing atomic.Int32
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			id := fmt.Sprintf("conv_race_%d", i)
			ex, err := s.Create(store.WithAccount(context.Background(), Account), key, id, func(tx store.Tx) error {
				if _, err := tx.Append("par_owner", key.CommandID, []protocol.Event{
					ev(id, protocol.TypeConversation, "par_owner", new(""), protocol.ConversationContent{Kind: "direct"}),
				}); err != nil {
					return err
				}
				tx.PutReceipt(key, store.ReceiptRecord{Digest: "d", Receipt: protocol.Receipt{ConversationID: id, ReceiptID: "rcp_" + id}})
				return nil
			})
			switch {
			case err != nil:
				t.Errorf("create: %v", err)
			case ex != nil:
				existing.Add(1)
			default:
				created.Add(1)
			}
		})
	}
	wg.Wait()
	if created.Load() != 1 || existing.Load() != n-1 {
		t.Fatalf("created %d, found existing %d; want 1 and %d", created.Load(), existing.Load(), n-1)
	}
	found := 0
	for i := range n {
		if s.View(ctx(t), fmt.Sprintf("conv_race_%d", i), func(store.Reader) error { return nil }) == nil {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("%d conversations exist, want exactly 1", found)
	}
	// The receipt is visible, and the conversation it names exists.
	rec, ok, _ := s.Receipt(ctx(t), key)
	if !ok {
		t.Fatal("no receipt after create")
	}
	if err := s.View(ctx(t), rec.Receipt.ConversationID, func(store.Reader) error { return nil }); err != nil {
		t.Fatalf("the receipt names a conversation that does not exist: %v", err)
	}
}

func testConcurrentUpdates(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_c")
	const writers, each = 8, 25
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range each {
				err := s.Update(store.WithAccount(context.Background(), Account), "conv_c", func(tx store.Tx) error {
					_, err := tx.Append("par_owner", fmt.Sprintf("w%d-%d", w, i), []protocol.Event{message("conv_c", "par_owner", "x")})
					return err
				})
				if err != nil {
					t.Errorf("update: %v", err)
					return
				}
			}
		})
	}
	wg.Wait()
	_ = s.View(ctx(t), "conv_c", func(r store.Reader) error {
		want := uint64(3 + writers*each)
		if r.Head() != want {
			t.Fatalf("head %d, want %d", r.Head(), want)
		}
		all := r.Range(0, 10000)
		for i, e := range all {
			if e.Seq != uint64(i)+1 {
				t.Fatalf("event %d has sequence %d: the sequence is not contiguous", i, e.Seq)
			}
		}
		return nil
	})
}

func testNoDirtyReads(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_v")
	stop := make(chan struct{})
	var bad atomic.Int32
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = s.View(store.WithAccount(context.Background(), Account), "conv_v", func(r store.Reader) error {
					if r.Head() != 3 {
						bad.Add(1)
					}
					if _, ok := r.Member("par_ghost"); ok {
						bad.Add(1)
					}
					return nil
				})
			}
		})
	}
	for range 200 {
		_ = s.Update(ctx(t), "conv_v", func(tx store.Tx) error {
			if _, err := tx.Append("o", "c", []protocol.Event{participant("conv_v", "par_ghost", "member", "participant", "join"), message("conv_v", "o", "x")}); err != nil {
				return err
			}
			return errors.New("rolled back on purpose")
		})
	}
	close(stop)
	wg.Wait()
	if bad.Load() != 0 {
		t.Fatalf("a reader saw uncommitted state %d times", bad.Load())
	}
}

// testOneSnapshot: a membership that changes with every event is, in every view, the one that the
// event at the head of that view gave.
func testOneSnapshot(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_os") // the head is 3, where par_agent has joined
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if err := s.View(store.WithAccount(context.Background(), Account), "conv_os", func(r store.Reader) error {
					head := r.Head()
					want := "join"
					if head%2 == 0 {
						want = "leave"
					}
					m, _ := r.Member("par_agent")
					all := r.Members()["par_agent"]
					last := r.Range(head-1, 10)
					if m.Membership != want || all.Membership != want || len(last) != 1 || last[0].Seq != head {
						return fmt.Errorf("at head %d, want %s: member %s, members %s, %d events from the head on", head, want, m.Membership, all.Membership, len(last))
					}
					return nil
				}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	for i := range 200 {
		membership := "leave"
		if i%2 == 1 {
			membership = "join"
		}
		if err := s.Update(ctx(t), "conv_os", func(tx store.Tx) error {
			_, err := tx.Append("o", "c", []protocol.Event{participant("conv_os", "par_agent", "agent", "participant", membership)})
			return err
		}); err != nil {
			t.Error(err)
			break
		}
	}
	close(stop)
	wg.Wait()
}

func testWait(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_w")
	// Already past the point: returns at once.
	if err := s.Wait(ctx(t), "conv_w", 2); err != nil {
		t.Fatalf("wait below head: %v", err)
	}
	// Nothing new: honors the context.
	short, cancel := context.WithTimeout(store.WithAccount(t.Context(), Account), 80*time.Millisecond)
	defer cancel()
	if err := s.Wait(short, "conv_w", 3); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait at head must end with the context, got %v", err)
	}
	// An append wakes it.
	done := make(chan error, 1)
	go func() { done <- s.Wait(ctx(t), "conv_w", 3) }()
	time.Sleep(50 * time.Millisecond)
	_ = s.Update(ctx(t), "conv_w", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{message("conv_w", "o", "wake")})
		return err
	})
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("wait: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an append did not wake the waiter")
	}
}

func testMembership(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_m")
	_ = s.View(ctx(t), "conv_m", func(r store.Reader) error {
		o, ok := r.Member("par_owner")
		if !ok || o.Role != "owner" || o.Membership != "join" || o.Kind != "member" {
			t.Errorf("owner: %+v %v", o, ok)
		}
		a, _ := r.Member("par_agent")
		if a.Kind != "agent" {
			t.Errorf("agent: %+v", a)
		}
		if _, ok := r.Member("nobody"); ok {
			t.Error("unknown member")
		}
		if len(r.Members()) != 2 {
			t.Errorf("members: %d", len(r.Members()))
		}
		return nil
	})
	_ = s.Update(ctx(t), "conv_m", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{participant("conv_m", "par_owner", "member", "owner", "leave")})
		if m, _ := tx.Member("par_owner"); m.Membership != "leave" {
			t.Errorf("membership after leave: %+v", m)
		}
		return err
	})
}

func testState(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_s")
	obl := new("obl_1")
	for v := 1; v <= 3; v++ {
		_ = s.Update(ctx(t), "conv_s", func(tx store.Tx) error {
			_, err := tx.Append("o", "c", []protocol.Event{
				ev("conv_s", protocol.TypeObligation, "par_agent", obl, protocol.ObligationContent{Version: v}),
				message("conv_s", "o", "between"),
			})
			return err
		})
	}
	_ = s.View(ctx(t), "conv_s", func(r store.Reader) error {
		st := r.State()
		if len(st) != 4 { // conversation, two participants, one obligation
			t.Fatalf("state slots: %d, want 4", len(st))
		}
		for i := 1; i < len(st); i++ {
			if st[i].Seq <= st[i-1].Seq {
				t.Error("state must be in sequence order")
			}
		}
		latest, ok := r.Latest(protocol.TypeObligation, "obl_1")
		var oc protocol.ObligationContent
		_ = json.Unmarshal(latest.Event.Content, &oc)
		if !ok || oc.Version != 3 {
			t.Errorf("latest obligation: %+v %v", oc, ok)
		}
		if _, ok := r.Latest(protocol.TypeObligation, "obl_2"); ok {
			t.Error("unknown slot")
		}
		return nil
	})
}

func testTimelineTail(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_t")
	_ = s.Update(ctx(t), "conv_t", func(tx store.Tx) error {
		var evs []protocol.Event
		for i := range 10 {
			evs = append(evs, message("conv_t", "o", fmt.Sprintf("m%d", i)))
		}
		_, err := tx.Append("o", "c", evs)
		return err
	})
	_ = s.View(ctx(t), "conv_t", func(r store.Reader) error {
		tail, older := r.TimelineTail(4)
		if len(tail) != 4 || older != tail[0].Seq || tail[3].Seq != r.Head() {
			t.Errorf("tail(4): %d events, older %d", len(tail), older)
		}
		all, older := r.TimelineTail(50)
		if len(all) != 10 || older != 0 {
			t.Errorf("tail(50): %d events, older %d (state events are not timeline)", len(all), older)
		}
		return nil
	})
}

// heard builds a robotelos.heard event related to target by the annotation relation.
func heard(conv, sender, target string, playedMs int) protocol.Event {
	e := ev(conv, protocol.TypeHeard, sender, nil, protocol.HeardContent{PlayedMs: playedMs, TotalMs: 1000, Method: protocol.HeardMethodEstimate})
	e.Relations = []protocol.Relation{{EventID: target, RelType: protocol.RelAnnotation}}
	return e
}

func testEventLookup(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_ea")
	Seed(t, s, "conv_eb")
	msg := message("conv_ea", "par_agent", "hello")
	other := message("conv_eb", "par_agent", "elsewhere")
	if err := s.Update(ctx(t), "conv_ea", func(tx store.Tx) error { _, err := tx.Append("o", "c", []protocol.Event{msg}); return err }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx(t), "conv_eb", func(tx store.Tx) error { _, err := tx.Append("o", "c", []protocol.Event{other}); return err }); err != nil {
		t.Fatal(err)
	}
	err := s.View(ctx(t), "conv_ea", func(r store.Reader) error {
		got, ok := r.Event(msg.EventID)
		if !ok || got.Seq != 4 || got.Event.EventID != msg.EventID || string(got.Event.Content) != string(msg.Content) || got.Origin != "o" || got.CommandID != "c" {
			t.Errorf("Event(%s) = %+v, %v", msg.EventID, got, ok)
		}
		if _, ok := r.Event(other.EventID); ok {
			t.Error("an event of another conversation must not be found")
		}
		if _, ok := r.Event("evt_nope"); ok {
			t.Error("an unknown event must not be found")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A transaction sees the event it appended itself.
	err = s.Update(ctx(t), "conv_ea", func(tx store.Tx) error {
		n := message("conv_ea", "par_agent", "second")
		if _, err := tx.Append("o", "c2", []protocol.Event{n}); err != nil {
			return err
		}
		if got, ok := tx.Event(n.EventID); !ok || got.Seq != 5 {
			t.Errorf("a transaction must see its own write: %+v, %v", got, ok)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func testHeardMarkers(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_h")
	a, b := message("conv_h", "par_agent", "first"), message("conv_h", "par_agent", "second")
	m1, m2 := heard("conv_h", "par_owner", a.EventID, 100), heard("conv_h", "par_owner", a.EventID, 300)
	m3 := heard("conv_h", "par_other", a.EventID, 200)
	mb := heard("conv_h", "par_owner", b.EventID, 50)
	// Not markers of a: the wrong type with the annotation relation, the right type with another relation,
	// and the right type without any relation.
	wrongType := ev("conv_h", protocol.TypeMessage, "par_owner", nil, protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("x")}})
	wrongType.Relations = []protocol.Relation{{EventID: a.EventID, RelType: protocol.RelAnnotation}}
	wrongRel := heard("conv_h", "par_owner", a.EventID, 999)
	wrongRel.Relations[0].RelType = protocol.RelReply
	noRel := heard("conv_h", "par_owner", a.EventID, 998)
	noRel.Relations = nil
	err := s.Update(ctx(t), "conv_h", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{a, b, m1, m3, mb, wrongType, wrongRel, noRel, m2})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.View(ctx(t), "conv_h", func(r store.Reader) error {
		got := r.HeardMarkers(a.EventID)
		// The latest marker per sender, in sequence order: par_other (m3) came before par_owner's last (m2).
		if len(got) != 2 || got[0].Event.EventID != m3.EventID || got[1].Event.EventID != m2.EventID || got[0].Seq >= got[1].Seq {
			t.Fatalf("markers of a: %+v", got)
		}
		if got := r.HeardMarkers(b.EventID); len(got) != 1 || got[0].Event.EventID != mb.EventID {
			t.Errorf("markers of b: %+v", got)
		}
		if got := r.HeardMarkers("evt_nope"); len(got) != 0 {
			t.Errorf("markers of an unknown message: %+v", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A marker of another conversation that names the same event id is not counted.
	Seed(t, s, "conv_h2")
	err = s.Update(ctx(t), "conv_h2", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{heard("conv_h2", "par_owner", a.EventID, 1)})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.View(ctx(t), "conv_h", func(r store.Reader) error {
		if got := r.HeardMarkers(a.EventID); len(got) != 2 {
			t.Errorf("markers of another conversation leaked: %+v", got)
		}
		return nil
	})
}

// HeardMarkersOf keeps every marker, so a later marker with played_ms 0 does not hide an earlier
// one of the same sender with played_ms above 0 (ADR 0038 M4, M8).
func testHeardMarkersOf(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_ho")
	a, b := message("conv_ho", "par_agent", "first"), message("conv_ho", "par_agent", "second")
	played, silent := heard("conv_ho", "par_owner", a.EventID, 400), heard("conv_ho", "par_owner", a.EventID, 0)
	other := heard("conv_ho", "par_other", a.EventID, 200)
	mb := heard("conv_ho", "par_owner", b.EventID, 50)
	wrongRel := heard("conv_ho", "par_owner", a.EventID, 999)
	wrongRel.Relations[0].RelType = protocol.RelReply
	err := s.Update(ctx(t), "conv_ho", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{a, b, played, mb, other, wrongRel, silent})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// A marker of another conversation that names the same event id is not counted.
	Seed(t, s, "conv_ho2")
	err = s.Update(ctx(t), "conv_ho2", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{heard("conv_ho2", "par_owner", a.EventID, 1)})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.View(ctx(t), "conv_ho", func(r store.Reader) error {
		got := r.HeardMarkersOf(a.EventID)
		want := []string{played.EventID, other.EventID, silent.EventID}
		if len(got) != len(want) {
			t.Fatalf("markers of a: %+v, want %v", got, want)
		}
		for i, st := range got {
			if st.Event.EventID != want[i] || (i > 0 && got[i-1].Seq >= st.Seq) {
				t.Fatalf("markers of a, at %d: %+v, want %v in sequence order", i, got, want)
			}
		}
		var hc protocol.HeardContent
		if err := json.Unmarshal(got[0].Event.Content, &hc); err != nil || hc.PlayedMs != 400 {
			t.Errorf("the first marker lost its content: %+v (%v)", hc, err)
		}
		if got := r.HeardMarkersOf(b.EventID); len(got) != 1 || got[0].Event.EventID != mb.EventID {
			t.Errorf("markers of b: %+v", got)
		}
		if got := r.HeardMarkersOf("evt_nope"); len(got) != 0 {
			t.Errorf("markers of an unknown message: %+v", got)
		}
		// HeardMarkers keeps its reduction: the latest of every sender.
		if got := r.HeardMarkers(a.EventID); len(got) != 2 || got[0].Event.EventID != other.EventID || got[1].Event.EventID != silent.EventID {
			t.Errorf("HeardMarkers changed: %+v", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// HeardMarkersUpTo returns every robotelos.heard event of the conversation up to a sequence, of every
// message and every sender, in sequence order (ADR 0038 A8). It is one read for the model note.
func testHeardMarkersUpTo(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_hu")
	a, b := message("conv_hu", "par_agent", "first"), message("conv_hu", "par_agent", "second")
	m1, m2 := heard("conv_hu", "par_owner", a.EventID, 400), heard("conv_hu", "par_other", b.EventID, 200)
	noRel := heard("conv_hu", "par_owner", a.EventID, 300)
	noRel.Relations = nil
	late := heard("conv_hu", "par_owner", a.EventID, 0)
	var stored []store.StoredEvent
	err := s.Update(ctx(t), "conv_hu", func(tx store.Tx) error {
		var err error
		stored, err = tx.Append("o", "c", []protocol.Event{a, m1, b, m2, noRel, late})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// A marker of another conversation is not counted.
	Seed(t, s, "conv_hu2")
	err = s.Update(ctx(t), "conv_hu2", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{heard("conv_hu2", "par_owner", a.EventID, 1)})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(got []store.StoredEvent) []string {
		out := make([]string, 0, len(got))
		for i, st := range got {
			if i > 0 && got[i-1].Seq >= st.Seq {
				t.Errorf("not in sequence order: %+v", got)
			}
			out = append(out, st.Event.EventID)
		}
		return out
	}
	noRelSeq := stored[4].Seq
	err = s.View(ctx(t), "conv_hu", func(r store.Reader) error {
		for _, c := range []struct {
			upTo uint64
			want []string
		}{
			{^uint64(0), []string{m1.EventID, m2.EventID, noRel.EventID, late.EventID}},
			{r.Head(), []string{m1.EventID, m2.EventID, noRel.EventID, late.EventID}},
			{noRelSeq, []string{m1.EventID, m2.EventID, noRel.EventID}}, // the bound is inclusive
			{noRelSeq - 1, []string{m1.EventID, m2.EventID}},
			{stored[0].Seq, []string{}},
			{0, []string{}},
		} {
			got := ids(r.HeardMarkersUpTo(c.upTo))
			if !slices.Equal(got, c.want) {
				t.Errorf("up to %d: %v, want %v", c.upTo, got, c.want)
			}
		}
		all := r.HeardMarkersUpTo(r.Head())
		var hc protocol.HeardContent
		if len(all) == 0 || json.Unmarshal(all[0].Event.Content, &hc) != nil || hc.PlayedMs != 400 ||
			all[0].Event.Sender != "par_owner" || len(all[0].Event.Relations) != 1 || all[0].Event.Relations[0].EventID != a.EventID {
			t.Errorf("the first marker lost its content, sender or relation: %+v", all)
		}
		// Messages is unchanged: no marker among the messages.
		if got := r.Messages(r.Head()); len(got) < 2 || got[len(got)-1].EventID != b.EventID {
			t.Errorf("messages changed: %+v", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func testPending(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_q")
	p := store.PendingApproval{
		ObligationID: "obl_q", ParticipantID: "par_agent", AgentID: "mock", HistoryUpTo: 4,
		Request: protocol.ApprovalRequest{CapabilityID: "run", Summary: "s"},
	}
	if err := s.Update(ctx(t), "conv_q", func(tx store.Tx) error { tx.PutPending(p); return nil }); err != nil {
		t.Fatal(err)
	}
	var got store.PendingApproval
	_ = s.Update(ctx(t), "conv_q", func(tx store.Tx) error {
		var ok bool
		got, ok = tx.TakePending("obl_q")
		if !ok {
			t.Error("pending approval not found")
		}
		return errors.New("rolled back: the take must be undone")
	})
	if got.ObligationID != "obl_q" || got.HistoryUpTo != 4 || got.Request.CapabilityID != "run" {
		t.Fatalf("pending: %+v", got)
	}
	_ = s.Update(ctx(t), "conv_q", func(tx store.Tx) error {
		if _, ok := tx.TakePending("obl_q"); !ok {
			t.Error("a rolled-back take must leave the pending approval in place")
		}
		if _, ok := tx.TakePending("obl_q"); ok {
			t.Error("a pending approval can be taken once")
		}
		return nil
	})
}

func turn(conv, trigger string, kind store.TurnKind) store.Turn {
	return store.Turn{
		ID: fmt.Sprintf("trn_%d", idCounter.Add(1)), ConversationID: conv, Kind: kind,
		ParticipantID: "par_agent", AgentID: "mock", TriggerEventID: trigger, HistoryUpTo: 3,
	}
}

func enqueue(t *testing.T, s store.Store, tn store.Turn) {
	t.Helper()
	if err := s.Update(ctx(t), tn.ConversationID, func(tx store.Tx) error { tx.EnqueueTurn(tn); return nil }); err != nil {
		t.Fatal(err)
	}
}

func complete(s store.Store, convID, turnID, owner string) error {
	return s.Update(store.WithAccount(context.Background(), Account), convID, func(tx store.Tx) error { return tx.CompleteTurn(turnID, owner) })
}

func testTurnLifecycle(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_t1")
	if got, err := s.ClaimTurn(ctx(t), "w1", time.Minute); err != nil || got != nil {
		t.Fatalf("an empty queue gives nothing: %+v %v", got, err)
	}
	tn := turn("conv_t1", "evt_a", store.TurnReply)
	tn.Resume = &store.ResumeData{Request: protocol.ApprovalRequest{CapabilityID: "run"}, Approved: true, AnswerEventID: "evt_b"}
	enqueue(t, s, tn)

	got, err := s.ClaimTurn(ctx(t), "w1", time.Minute)
	if err != nil || got == nil {
		t.Fatalf("claim: %+v %v", got, err)
	}
	if got.ID != tn.ID || got.Owner != "w1" || got.Attempts != 1 || got.HistoryUpTo != 3 || got.TriggerEventID != "evt_a" ||
		got.Resume == nil || got.Resume.AnswerEventID != "evt_b" || got.Resume.Request.CapabilityID != "run" {
		t.Fatalf("the claimed turn lost data: %+v", got)
	}
	if again, _ := s.ClaimTurn(ctx(t), "w2", time.Minute); again != nil {
		t.Fatalf("a claimed turn must not be claimed again: %+v", again)
	}
	if err := complete(s, "conv_t1", tn.ID, "w2"); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("a worker that does not own the turn must not complete it: %v", err)
	}
	if err := complete(s, "conv_t1", tn.ID, "w1"); err != nil {
		t.Fatalf("the owner completes it: %v", err)
	}
	if err := complete(s, "conv_t1", tn.ID, "w1"); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("a done turn cannot be completed again: %v", err)
	}
	if again, _ := s.ClaimTurn(ctx(t), "w1", time.Minute); again != nil {
		t.Fatalf("a done turn is not claimable: %+v", again)
	}
}

func testTurnQueuedInRollback(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_t2")
	_ = s.Update(ctx(t), "conv_t2", func(tx store.Tx) error {
		tx.EnqueueTurn(turn("conv_t2", "evt_x", store.TurnReply))
		return errors.New("rolled back on purpose")
	})
	if got, _ := s.ClaimTurn(ctx(t), "w1", time.Minute); got != nil {
		t.Fatalf("a turn from a rolled-back transaction must not exist: %+v", got)
	}

	// Nor is a turn claimable while its transaction is still open.
	inside := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = s.Update(store.WithAccount(context.Background(), Account), "conv_t2", func(tx store.Tx) error {
			tx.EnqueueTurn(turn("conv_t2", "evt_y", store.TurnReply))
			close(inside)
			<-release
			return nil
		})
	}()
	<-inside
	if got, _ := s.ClaimTurn(ctx(t), "w1", time.Minute); got != nil {
		t.Fatalf("an uncommitted turn must not be claimable: %+v", got)
	}
	close(release)
	<-done
	if got, _ := s.ClaimTurn(ctx(t), "w1", time.Minute); got == nil || got.TriggerEventID != "evt_y" {
		t.Fatalf("after the commit the turn is claimable: %+v", got)
	}
}

func testTurnIdempotentEnqueue(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_t3")
	enqueue(t, s, turn("conv_t3", "evt_same", store.TurnReply))
	enqueue(t, s, turn("conv_t3", "evt_same", store.TurnReply)) // a retried command
	enqueue(t, s, turn("conv_t3", "evt_same", store.TurnResume))
	n := 0
	for {
		got, err := s.ClaimTurn(ctx(t), "w1", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if got == nil {
			break
		}
		n++
	}
	if n != 2 {
		t.Fatalf("%d turns were queued, want 2 (one reply, one resume)", n)
	}
}

func testTurnExclusiveClaims(t *testing.T, s store.Store) {
	t.Helper()
	for _, id := range []string{"conv_e1", "conv_e2", "conv_e3"} {
		Seed(t, s, id)
	}
	const total = 30
	for i := range total {
		enqueue(t, s, turn([]string{"conv_e1", "conv_e2", "conv_e3"}[i%3], fmt.Sprintf("evt_%d", i), store.TurnReply))
	}
	var mu sync.Mutex
	claimed := map[string]int{}
	var wg sync.WaitGroup
	for w := range 8 {
		wg.Go(func() {
			for {
				got, err := s.ClaimTurn(context.Background(), fmt.Sprintf("w%d", w), time.Minute)
				if err != nil {
					t.Errorf("claim: %v", err)
					return
				}
				if got == nil {
					return
				}
				mu.Lock()
				claimed[got.ID]++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(claimed) != total {
		t.Fatalf("%d turns were claimed, want %d", len(claimed), total)
	}
	for id, n := range claimed {
		if n != 1 {
			t.Fatalf("turn %s was claimed %d times", id, n)
		}
	}
}

func testTurnLeaseExpiry(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_l")
	tn := turn("conv_l", "evt_l", store.TurnReply)
	enqueue(t, s, tn)
	first, err := s.ClaimTurn(ctx(t), "dead-worker", 150*time.Millisecond)
	if err != nil || first == nil {
		t.Fatalf("claim: %+v %v", first, err)
	}
	if got, _ := s.ClaimTurn(ctx(t), "w2", time.Minute); got != nil {
		t.Fatalf("a live lease protects the turn: %+v", got)
	}
	time.Sleep(300 * time.Millisecond) // the lease expires: the worker is presumed dead
	second, err := s.ClaimTurn(ctx(t), "w2", time.Minute)
	if err != nil || second == nil || second.ID != tn.ID || second.Owner != "w2" || second.Attempts != 2 {
		t.Fatalf("an expired turn is claimed again, with the attempt counted: %+v %v", second, err)
	}
	if err := s.ExtendLease(ctx(t), tn.ConversationID, tn.ID, "dead-worker", time.Minute); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("the old owner cannot extend: %v", err)
	}
	if err := s.ExtendLease(ctx(t), tn.ConversationID, tn.ID, "w2", time.Minute); err != nil {
		t.Fatalf("the new owner can extend: %v", err)
	}
	if err := complete(s, "conv_l", tn.ID, "dead-worker"); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("the old owner cannot complete: %v", err)
	}
	if err := complete(s, "conv_l", tn.ID, "w2"); err != nil {
		t.Fatalf("the new owner completes: %v", err)
	}
}

func testTurnRunID(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_rid")
	tn := turn("conv_rid", "evt_rid", store.TurnReply)
	tn.RunID = "run-1"
	enqueue(t, s, tn)
	plain := turn("conv_rid", "evt_rid_none", store.TurnResume)
	enqueue(t, s, plain)
	first, err := s.ClaimTurn(ctx(t), "dead-worker", 150*time.Millisecond)
	if err != nil || first == nil || first.ID != tn.ID || first.RunID != "run-1" {
		t.Fatalf("the claimed turn lost its run id: %+v %v", first, err)
	}
	other, err := s.ClaimTurn(ctx(t), "w1", time.Minute)
	if err != nil || other == nil || other.ID != plain.ID || other.RunID != "" {
		t.Fatalf("a turn queued without a run id has none: %+v %v", other, err)
	}
	time.Sleep(300 * time.Millisecond) // the lease expires: the worker is presumed dead
	second, err := s.ClaimTurn(ctx(t), "w2", time.Minute)
	if err != nil || second == nil || second.ID != tn.ID || second.Owner != "w2" || second.Attempts != 2 || second.RunID != "run-1" {
		t.Fatalf("the turn claimed again keeps its run id: %+v %v", second, err)
	}
}

func testTurnRolledBackCompletion(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_rc")
	tn := turn("conv_rc", "evt_rc", store.TurnReply)
	enqueue(t, s, tn)
	if got, _ := s.ClaimTurn(ctx(t), "w1", time.Minute); got == nil {
		t.Fatal("claim")
	}
	err := s.Update(ctx(t), "conv_rc", func(tx store.Tx) error {
		if err := tx.CompleteTurn(tn.ID, "w1"); err != nil {
			return err
		}
		return errors.New("the result could not be committed")
	})
	if err == nil {
		t.Fatal("the transaction should have failed")
	}
	if err := complete(s, "conv_rc", tn.ID, "w1"); err != nil {
		t.Fatalf("after a rolled-back completion the worker still owns the turn: %v", err)
	}
}

func testTurnOrder(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_o")
	for i := range 5 {
		enqueue(t, s, turn("conv_o", fmt.Sprintf("evt_o%d", i), store.TurnReply))
		time.Sleep(3 * time.Millisecond)
	}
	for i := range 5 {
		got, err := s.ClaimTurn(ctx(t), "w", time.Minute)
		if err != nil || got == nil || got.TriggerEventID != fmt.Sprintf("evt_o%d", i) {
			t.Fatalf("claim %d: %+v %v", i, got, err)
		}
	}
}

func testTurnWake(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_w2")
	wake := s.TurnWake()
	select {
	case <-wake:
		t.Fatal("the wake channel must not be closed before anything was queued")
	default:
	}
	enqueue(t, s, turn("conv_w2", "evt_w", store.TurnReply))
	select {
	case <-wake:
	case <-time.After(5 * time.Second):
		t.Fatal("queueing a turn must close the wake channel")
	}
}

// A worker that cannot start a turn because of an infrastructure error gives the claim
// back. The turn is queued again at once, and the claim does not count as an attempt, so
// database outages cannot use up the attempts that protect against a turn that always fails.
func testTurnReleaseDoesNotCountAnAttempt(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_r")
	tn := turn("conv_r", "evt_r", store.TurnReply)
	enqueue(t, s, tn)
	first, err := s.ClaimTurn(ctx(t), "w1", time.Minute)
	if err != nil || first == nil {
		t.Fatalf("claim: %+v %v", first, err)
	}
	if err := s.ReleaseTurn(ctx(t), tn.ConversationID, tn.ID, "other", 10); !errors.Is(err, store.ErrLeaseLost) {
		t.Fatalf("a worker that does not own the turn cannot release it: %v", err)
	}
	if err := s.ReleaseTurn(ctx(t), tn.ConversationID, tn.ID, "w1", 10); err != nil {
		t.Fatalf("release: %v", err)
	}
	again, err := s.ClaimTurn(ctx(t), "w2", time.Minute)
	if err != nil || again == nil || again.ID != tn.ID {
		t.Fatalf("a released turn is claimable at once: %+v %v", again, err)
	}
	if again.Attempts != 1 {
		t.Fatalf("the released claim must not count: attempts = %d, want 1", again.Attempts)
	}
}

// A turn has a budget of releases as well as its attempts. A worker that keeps failing
// before the agent starts must not hold the turn forever: once the budget is spent the
// release is refused, and the claim is left to expire, which counts as an attempt.
func testTurnReleaseBudget(t *testing.T, s store.Store) {
	t.Helper()
	Seed(t, s, "conv_b")
	tn := turn("conv_b", "evt_b", store.TurnReply)
	enqueue(t, s, tn)
	const budget = 2
	for i := range budget {
		if got, err := s.ClaimTurn(ctx(t), "w1", time.Minute); err != nil || got == nil {
			t.Fatalf("claim %d: %+v %v", i, got, err)
		}
		if err := s.ReleaseTurn(ctx(t), tn.ConversationID, tn.ID, "w1", budget); err != nil {
			t.Fatalf("release %d within the budget: %v", i, err)
		}
	}
	if got, err := s.ClaimTurn(ctx(t), "w1", time.Minute); err != nil || got == nil {
		t.Fatalf("claim after the budget: %+v %v", got, err)
	}
	if err := s.ReleaseTurn(ctx(t), tn.ConversationID, tn.ID, "w1", budget); !errors.Is(err, store.ErrReleaseBudgetSpent) {
		t.Fatalf("a release past the budget must be refused, got %v", err)
	}
	if err := s.ExtendLease(ctx(t), tn.ConversationID, tn.ID, "w1", time.Minute); err != nil {
		t.Fatalf("the refused release must leave the claim in place: %v", err)
	}
}
