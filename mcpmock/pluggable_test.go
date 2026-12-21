// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The interfaces of the seams are satisfied by the types that provide them.
var (
	_ AnswerStore    = (*EventFixtures)(nil)
	_ EffectObserver = (*EventFixtures)(nil)
	_ ToolValidator  = (*EventFixtures)(nil)
	_ AnswerStore    = (*memoryAnswers)(nil)
)

// forced is an answer a fakeStore gives instead of asking its inner store.
type forced struct {
	answer StoredAnswer
	result ClaimResult
}

// fakeStore is a Fixtures that is also an AnswerStore, an EffectObserver and a ToolValidator. It answers from its
// table, keeps the answers in a memory store, records every call of a seam and fails a seam when told to.
type fakeStore struct {
	*MemoryFixtures
	inner AnswerStore

	mu                                                    sync.Mutex
	lookups, claims                                       int
	dropped                                               []string
	observed                                              []string
	validated                                             []string
	lookupErr, claimErr, dropErr, observeErr, validateErr error
	lookupForced, claimForced                             *forced
}

func newFakeStore(f *MemoryFixtures) *fakeStore {
	return &fakeStore{MemoryFixtures: f, inner: newMemoryAnswers()}
}

func (f *fakeStore) set(change func(*fakeStore)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeStore) Lookup(ctx context.Context, c Call, canonicalInput string) (StoredAnswer, ClaimResult, error) {
	f.mu.Lock()
	f.lookups++
	err, force := f.lookupErr, f.lookupForced
	f.mu.Unlock()
	switch {
	case err != nil:
		return StoredAnswer{}, 0, err
	case force != nil:
		return force.answer, force.result, nil
	}
	return f.inner.Lookup(ctx, c, canonicalInput)
}

func (f *fakeStore) Claim(ctx context.Context, c Call, canonicalInput string, a StoredAnswer) (StoredAnswer, ClaimResult, error) {
	f.mu.Lock()
	f.claims++
	err, force := f.claimErr, f.claimForced
	f.mu.Unlock()
	switch {
	case err != nil:
		return StoredAnswer{}, 0, err
	case force != nil:
		return force.answer, force.result, nil
	}
	return f.inner.Claim(ctx, c, canonicalInput, a)
}

func (f *fakeStore) Dropped(ctx context.Context, key string) error {
	f.mu.Lock()
	f.dropped = append(f.dropped, key)
	err := f.dropErr
	f.mu.Unlock()
	if innerErr := f.inner.Dropped(ctx, key); innerErr != nil {
		return innerErr
	}
	return err
}

func (f *fakeStore) ObserveEffect(_ context.Context, c Call) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.observed = append(f.observed, c.Tool)
	return f.observeErr
}

func (f *fakeStore) ValidateTools(tools []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.validated = slices.Clone(tools)
	return f.validateErr
}

// snapshot returns the recorded calls of the seams.
func (f *fakeStore) snapshot() (lookups, claims int, dropped, observed []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lookups, f.claims, slices.Clone(f.dropped), slices.Clone(f.observed)
}

var storeTools = []string{"book_table", "lookup"}

// storeServer serves a fakeStore with a LostAnswer fixture of book_table for {"party":2} and a Result fixture of
// lookup over /mcp of FixtureHandler.
func storeServer(t *testing.T) (*mcp.ClientSession, *fakeStore, *Counts) {
	t.Helper()
	store := newFakeStore(fixtures(t, func(f *MemoryFixtures) error {
		if err := f.Add("book_table", json.RawMessage(`{"party":2}`), Fixture{Behavior: LostAnswer, Text: "booked #1"}); err != nil {
			return err
		}
		return f.Add("lookup", nil, Fixture{Behavior: Result, Text: "found"})
	}))
	handler, counts, err := FixtureHandler(store, storeTools)
	if err != nil {
		t.Fatal(err)
	}
	return connect(t, handler), store, counts
}

func TestFixtureHandlerUsesTheAnswerStoreOfTheFixtures(t *testing.T) {
	session, store, counts := storeServer(t)
	ctx := context.Background()

	res, err := session.CallTool(ctx, keyed("book_table", party2, "k-1"))
	lostError(t, res, err)
	answers(t, session, keyed("book_table", party2, "k-1"), "booked #1")
	if got := counts.Effects("book_table"); got != 1 {
		t.Fatalf("effects = %d, want 1", got)
	}
	lookups, claims, dropped, observed := store.snapshot()
	if lookups != 2 || claims != 1 || !slices.Equal(dropped, []string{"k-1"}) {
		t.Fatalf("lookups %d claims %d dropped %v, want 2, 1 and [k-1]", lookups, claims, dropped)
	}
	if !slices.Equal(observed, []string{"book_table"}) {
		t.Fatalf("observed %v, want the one effect", observed)
	}
}

func TestAnswerStoreElectsTheOwner(t *testing.T) {
	session, store, counts := storeServer(t)
	// Another server owns the key: the store answers Replay with the answer it holds, and this server applies nothing.
	store.set(func(f *fakeStore) {
		f.claimForced = &forced{answer: StoredAnswer{Tool: "book_table", Input: `{"party":2}`, Text: "booked elsewhere"}, result: Replay}
	})
	answers(t, session, keyed("book_table", party2, "k-1"), "booked elsewhere")
	if got := counts.Effects("book_table"); got != 0 {
		t.Fatalf("effects = %d, want 0", got)
	}
	if _, _, dropped, _ := store.snapshot(); len(dropped) != 0 {
		t.Fatalf("dropped %v by a call that did not own the key", dropped)
	}
}

func TestAnswerStoreMismatchIsTheReusedKeyError(t *testing.T) {
	session, store, counts := storeServer(t)
	ctx := context.Background()
	store.set(func(f *fakeStore) { f.claimForced = &forced{result: Mismatch} })
	res, err := session.CallTool(ctx, keyed("book_table", party2, "k-1"))
	protocolError(t, res, err, "idempotency_key_reused_with_other_input")

	store.set(func(f *fakeStore) { f.claimForced, f.lookupForced = nil, &forced{result: Mismatch} })
	res, err = session.CallTool(ctx, keyed("lookup", nil, "k-2"))
	protocolError(t, res, err, "idempotency_key_reused_with_other_input")
	if got := counts.Effects("book_table") + counts.Effects("lookup"); got != 0 {
		t.Fatalf("effects = %d, want 0", got)
	}
}

func TestAnswerStoreErrorIsAProtocolError(t *testing.T) {
	session, store, counts := storeServer(t)
	ctx := context.Background()
	store.set(func(f *fakeStore) { f.lookupErr = errors.New("lookup down") })
	res, err := session.CallTool(ctx, keyed("lookup", nil, "k-1"))
	protocolError(t, res, err, "lookup down")

	store.set(func(f *fakeStore) { f.lookupErr, f.claimErr = nil, errors.New("claim down") })
	res, err = session.CallTool(ctx, keyed("book_table", party2, "k-2"))
	protocolError(t, res, err, "claim down")

	// A store that answers with a result its method cannot give fails the call too.
	store.set(func(f *fakeStore) { f.claimErr, f.claimForced = nil, &forced{result: NotStored} })
	res, err = session.CallTool(ctx, keyed("book_table", party2, "k-3"))
	protocolError(t, res, err, "answer_store_failed")
	store.set(func(f *fakeStore) { f.claimForced, f.lookupForced = nil, &forced{result: Owner} })
	res, err = session.CallTool(ctx, keyed("lookup", nil, "k-4"))
	protocolError(t, res, err, "answer_store_failed")

	if got := counts.Effects("book_table") + counts.Effects("lookup"); got != 0 {
		t.Fatalf("effects = %d, want 0", got)
	}
	if _, _, dropped, _ := store.snapshot(); len(dropped) != 0 {
		t.Fatalf("dropped %v, but no call owned a key", dropped)
	}
}

func TestObserverErrorFailsTheCallWithoutAnEffect(t *testing.T) {
	session, store, counts := storeServer(t)
	ctx := context.Background()
	store.set(func(f *fakeStore) { f.observeErr = errors.New("observer down") })

	res, err := session.CallTool(ctx, call("lookup", nil))
	protocolError(t, res, err, "observer down")
	if got := counts.Effects("lookup"); got != 0 {
		t.Fatalf("lookup effects = %d, want 0", got)
	}

	// The owner of a lost answer fails with the protocol error; its claim stays and the key is dropped.
	res, err = session.CallTool(ctx, keyed("book_table", party2, "k-1"))
	protocolError(t, res, err, "observer down")
	if got := counts.Effects("book_table"); got != 0 {
		t.Fatalf("book_table effects = %d, want 0", got)
	}
	if _, claims, dropped, _ := store.snapshot(); claims != 1 || !slices.Equal(dropped, []string{"k-1"}) {
		t.Fatalf("claims %d dropped %v, want 1 and [k-1]", claims, dropped)
	}

	// A repeat replays the stored answer and applies nothing.
	store.set(func(f *fakeStore) { f.observeErr = nil })
	answers(t, session, keyed("book_table", party2, "k-1"), "booked #1")
	if got := counts.Effects("book_table"); got != 0 {
		t.Fatalf("book_table effects after the repeat = %d, want 0", got)
	}
	if got := counts.Calls("book_table"); got != 2 {
		t.Fatalf("book_table calls = %d, want 2", got)
	}
}

func TestDroppedErrorKeepsTheAppliedEffect(t *testing.T) {
	session, store, counts := storeServer(t)
	ctx := context.Background()
	store.set(func(f *fakeStore) { f.dropErr = errors.New("drop down") })

	// The effect was applied and counted, so the owner's answer is lost as the fixture says, not turned into a
	// protocol error that would claim nothing happened.
	res, err := session.CallTool(ctx, keyed("book_table", party2, "k-1"))
	lostError(t, res, err)
	if got := counts.Effects("book_table"); got != 1 {
		t.Fatalf("effects = %d, want 1", got)
	}

	// Where the owner fails anyway, the protocol error carries both failures.
	store.set(func(f *fakeStore) { f.observeErr = errors.New("observer down") })
	res, err = session.CallTool(ctx, keyed("book_table", party2, "k-2"))
	protocolError(t, res, err, "observer down")
	protocolError(t, res, err, "drop down")
	if got := counts.Effects("book_table"); got != 1 {
		t.Fatalf("effects = %d, want still 1", got)
	}
	if _, _, dropped, _ := store.snapshot(); !slices.Equal(dropped, []string{"k-1", "k-2"}) {
		t.Fatalf("dropped %v, want [k-1 k-2]", dropped)
	}
}

func TestToolValidatorErrorRefusesConstruction(t *testing.T) {
	store := newFakeStore(NewMemoryFixtures())
	store.set(func(f *fakeStore) { f.validateErr = errors.New("tools refused") })
	if _, _, err := FixtureHandler(store, storeTools); err == nil || !strings.Contains(err.Error(), "tools refused") {
		t.Fatalf("FixtureHandler = %v, want the validator's error", err)
	}
	if _, err := NewServerWith(store, storeTools); err == nil || !strings.Contains(err.Error(), "tools refused") {
		t.Fatalf("NewServerWith = %v, want the validator's error", err)
	}
}

func TestEventFixturesForwardTheSeamsOfTheirBase(t *testing.T) {
	base := newFakeStore(eventBase(t))
	ef, err := NewEventFixtures(base, []Event{{Name: "cancelled", Tool: "book_table", AfterCalls: 1, Flips: "lookup_booking", To: cancelled}})
	if err != nil {
		t.Fatal(err)
	}

	// The base validates first: its refusal leaves the events unbound.
	base.set(func(f *fakeStore) { f.validateErr = errors.New("base refused") })
	if _, err := HandlerWith(ef, eventTools); err == nil || !strings.Contains(err.Error(), "base refused") {
		t.Fatalf("HandlerWith = %v, want the base's refusal", err)
	}
	base.set(func(f *fakeStore) { f.validateErr = nil })
	handler, counts, err := FixtureHandler(ef, eventTools)
	if err != nil {
		t.Fatalf("binding after the base accepted: %v", err)
	}
	session := connect(t, handler)
	ctx := context.Background()

	// The base observes first: its error fails the call, and the event does not count it.
	base.set(func(f *fakeStore) { f.observeErr = errors.New("base observer down") })
	res, err := session.CallTool(ctx, call("book_table", party2))
	protocolError(t, res, err, "base observer down")
	base.set(func(f *fakeStore) { f.observeErr = nil })
	answers(t, session, call("lookup_booking", id1), "confirmed")
	answers(t, session, call("book_table", party2), "booked")
	answers(t, session, call("lookup_booking", id1), "cancelled")
	if got := counts.Effects("book_table"); got != 1 {
		t.Fatalf("book_table effects = %d, want 1", got)
	}

	// The base keeps the lost answers.
	res, err = session.CallTool(ctx, keyed("reserve", party2, "k-1"))
	lostError(t, res, err)
	answers(t, session, keyed("reserve", party2, "k-1"), "reserved")
	_, claims, dropped, observed := base.snapshot()
	if claims != 1 || !slices.Equal(dropped, []string{"k-1"}) {
		t.Fatalf("base claims %d dropped %v, want 1 and [k-1]", claims, dropped)
	}
	if want := []string{"book_table", "lookup_booking", "book_table", "lookup_booking", "reserve"}; !slices.Equal(observed, want) {
		t.Fatalf("base observed %v, want %v", observed, want)
	}
}

func TestEventFixturesOverAPlainBaseKeepTheirOwnAnswers(t *testing.T) {
	ef, err := NewEventFixtures(eventBase(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	session := connect(t, mustHandler(t, ef, eventTools))
	ctx := context.Background()
	res, err := session.CallTool(ctx, keyed("reserve", party2, "k-1"))
	lostError(t, res, err)
	answers(t, session, keyed("reserve", party2, "k-1"), "reserved")
	res, err = session.CallTool(ctx, keyed("reserve", party3, "k-1"))
	protocolError(t, res, err, "idempotency_key_reused_with_other_input")
}

func TestMemoryAnswersWaitForTheOwnerAndHonourTheContext(t *testing.T) {
	m := newMemoryAnswers()
	c := Call{Tool: "book_table", Input: json.RawMessage(`{"party":2}`), Key: "k-1"}
	in := `{"party":2}`
	if _, r, err := m.Lookup(context.Background(), c, in); err != nil || r != NotStored {
		t.Fatalf("Lookup of a new key = %v %v, want NotStored", r, err)
	}
	if _, r, err := m.Claim(context.Background(), c, in, StoredAnswer{Tool: c.Tool, Input: in, Text: "booked"}); err != nil || r != Owner {
		t.Fatalf("first Claim = %v %v, want Owner", r, err)
	}
	// A waiter stops with its context while the owner is not done.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := m.Lookup(ctx, c, in); !errors.Is(err, context.Canceled) {
		t.Fatalf("Lookup with a cancelled context = %v, want context.Canceled", err)
	}
	if _, _, err := m.Claim(ctx, c, in, StoredAnswer{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Claim with a cancelled context = %v, want context.Canceled", err)
	}
	if _, r, err := m.Lookup(ctx, Call{Tool: "other", Key: "k-1"}, in); err != nil || r != Mismatch {
		t.Fatalf("Lookup with another tool = %v %v, want Mismatch without waiting", r, err)
	}
	done := make(chan StoredAnswer)
	go func() {
		a, _, _ := m.Claim(context.Background(), c, in, StoredAnswer{Tool: c.Tool, Input: in, Text: "other"})
		done <- a
	}()
	if err := m.Dropped(context.Background(), "k-1"); err != nil {
		t.Fatal(err)
	}
	if a := <-done; a.Text != "booked" {
		t.Fatalf("waiter got %q, want the owner's answer", a.Text)
	}
	if err := m.Dropped(context.Background(), "k-1"); err != nil {
		t.Fatalf("second Dropped = %v, want nil", err)
	}
	if err := m.Dropped(context.Background(), "unknown"); err == nil {
		t.Fatal("Dropped of an unknown key accepted")
	}
}
