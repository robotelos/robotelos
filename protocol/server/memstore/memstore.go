// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package memstore is the in-memory store.Store. It is the reference
// implementation and the default; nothing survives a restart. Each conversation
// has its own lock, so transactions on different conversations run in parallel.
package memstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

type slot struct{ typ, key string }

// conv is one conversation. All fields are guarded by mu.
type conv struct {
	mu      sync.RWMutex
	events  []store.StoredEvent
	ids     map[string]int // event id to its index in events
	members map[string]store.Member
	latest  map[slot]int // index in events of the newest event of a state slot
	pending map[string]store.PendingApproval
	changed chan struct{} // closed and replaced whenever events are appended
	endsAt  time.Time     // the end of the segment; zero for none
	account string        // the home account, set at Create and never changed
}

func newConv() *conv {
	return &conv{
		ids:     map[string]int{},
		members: map[string]store.Member{},
		latest:  map[slot]int{},
		pending: map[string]store.PendingApproval{},
		changed: make(chan struct{}),
	}
}

func (c *conv) signal() {
	close(c.changed)
	c.changed = make(chan struct{})
}

// Store is an in-memory store.Store.
type Store struct {
	mu    sync.RWMutex
	convs map[string]*conv

	rmu      sync.RWMutex
	receipts map[receiptKey]store.ReceiptRecord // keyed by account: a create receipt has no conversation

	// createMu serializes Create, so that two retries of one create_conversation
	// cannot both create a conversation.
	createMu sync.Mutex
	// primaries are the primary conversations of assistant instances, by account and instance; guarded by createMu.
	primaries map[primaryKey]string

	// The turn queue. A turn queued in a transaction becomes visible at commit.
	tmu      sync.Mutex
	turns    map[string]*turn
	turnSeq  uint64
	turnWake chan struct{}

	// segmentCap is how long a new conversation lives before its segment ends; zero for ever.
	segmentCap time.Duration
}

type primaryKey struct {
	account string
	inst    store.Instance
}

type turn struct {
	store.Turn
	seq        uint64
	status     string // ENQUEUED, CLAIMED, DONE
	leaseUntil time.Time
	releases   int // how often a claim was given back before the agent started
}

// New returns an empty store.
func New() *Store {
	return &Store{
		convs:     map[string]*conv{},
		receipts:  map[receiptKey]store.ReceiptRecord{},
		primaries: map[primaryKey]string{},
		turns:     map[string]*turn{},
		turnWake:  make(chan struct{}),
	}
}

// WithSegmentCap makes every conversation created from now on end its segment after d
// (ADR 0004). Zero, the default, means conversations never end.
func (s *Store) WithSegmentCap(d time.Duration) *Store {
	s.segmentCap = d
	return s
}

var _ store.Store = (*Store)(nil)

// receiptKey is a receipt's key in the account it was saved in.
type receiptKey struct {
	account string
	store.ReceiptKey
}

func (s *Store) get(id string) *conv {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.convs[id]
}

// reach returns the conversation if the scope in ctx may reach it (store.Reach).
func (s *Store) reach(ctx context.Context, id string) (*conv, error) {
	var c *conv
	if _, err := store.Reach(ctx, func() (string, error) {
		if c = s.get(id); c == nil {
			return "", store.ErrNotFound
		}
		return c.account, nil
	}); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Store) lookup(account string, key store.ReceiptKey) (store.ReceiptRecord, bool) {
	s.rmu.RLock()
	defer s.rmu.RUnlock()
	rec, ok := s.receipts[receiptKey{account, key}]
	return rec, ok
}

func (s *Store) saveReceipts(account string, staged []stagedReceipt) {
	if len(staged) == 0 {
		return
	}
	s.rmu.Lock()
	for _, r := range staged {
		s.receipts[receiptKey{account, r.key}] = r.rec
	}
	s.rmu.Unlock()
}

// Receipt implements store.Store. A conversation-scoped receipt is found through
// the conversation, as the scope may reach it; a create_conversation receipt
// needs the account in the context.
func (s *Store) Receipt(ctx context.Context, key store.ReceiptKey) (store.ReceiptRecord, bool, error) {
	if err := ctx.Err(); err != nil {
		return store.ReceiptRecord{}, false, err
	}
	if key.ConversationID == "" {
		account := store.AccountFrom(ctx)
		if account == "" {
			return store.ReceiptRecord{}, false, store.ErrNoAccount
		}
		rec, ok := s.lookup(account, key)
		return rec, ok, nil
	}
	c, err := s.reach(ctx, key.ConversationID)
	if errors.Is(err, store.ErrNotFound) {
		return store.ReceiptRecord{}, false, nil
	}
	if err != nil {
		return store.ReceiptRecord{}, false, err
	}
	rec, ok := s.lookup(c.account, key)
	return rec, ok, nil
}

// View implements store.Store.
func (s *Store) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c, err := s.reach(ctx, id)
	if err != nil {
		return err
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return fn(reader{c: c, s: s})
}

// Wait implements store.Store.
func (s *Store) Wait(ctx context.Context, id string, after uint64) error {
	c, err := s.reach(ctx, id)
	if err != nil {
		return err
	}
	for {
		c.mu.RLock()
		head, changed := uint64(len(c.events)), c.changed
		c.mu.RUnlock()
		if head > after {
			return nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Update implements store.Store.
func (s *Store) Update(ctx context.Context, id string, fn func(store.Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c, err := s.reach(ctx, id)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &tx{reader: reader{c: c, s: s}, s: s, startLen: len(c.events)}
	if err := t.run(fn); err != nil {
		return err
	}
	s.saveReceipts(c.account, t.receipts)
	s.commitTurns(t.turns)
	if len(c.events) > t.startLen {
		c.signal()
	}
	return nil
}

// Create implements store.Store. The conversation belongs to the account in the
// context, and an id that exists, in any account, is not created again.
func (s *Store) Create(ctx context.Context, key store.ReceiptKey, id string, fn func(store.Tx) error) (*store.ReceiptRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	account := store.AccountFrom(ctx)
	if account == "" {
		return nil, store.ErrNoAccount
	}
	s.createMu.Lock()
	defer s.createMu.Unlock()
	if rec, ok := s.lookup(account, key); ok {
		return &rec, nil
	}
	return nil, s.createLocked(account, id, fn)
}

// CreatePrimary implements store.Primaries.
func (s *Store) CreatePrimary(ctx context.Context, inst store.Instance, id string, fn func(store.Tx) error) (string, bool, error) {
	return s.primary(ctx, inst, "", id, fn)
}

// ReplacePrimary implements store.Primaries.
func (s *Store) ReplacePrimary(ctx context.Context, inst store.Instance, stale, id string, fn func(store.Tx) error) (string, bool, error) {
	return s.primary(ctx, inst, stale, id, fn)
}

// primary returns inst's primary conversation, or creates id as it when there is none, it no longer exists (deleted by retention), or
// it is stale.
func (s *Store) primary(ctx context.Context, inst store.Instance, stale, id string, fn func(store.Tx) error) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	account := store.AccountFrom(ctx)
	if account == "" {
		return "", false, store.ErrNoAccount
	}
	s.createMu.Lock()
	defer s.createMu.Unlock()
	k := primaryKey{account: account, inst: inst}
	if primary, ok := s.primaries[k]; ok && s.get(primary) != nil && (stale == "" || primary != stale) {
		return primary, false, nil
	}
	if err := s.createLocked(account, id, fn); err != nil {
		return "", false, err
	}
	s.primaries[k] = id
	return id, true, nil
}

// createLocked creates conversation id in account and runs fn on it; the caller holds createMu.
func (s *Store) createLocked(account, id string, fn func(store.Tx) error) error {
	if s.get(id) != nil {
		return fmt.Errorf("memstore: conversation %q already exists", id)
	}
	c := newConv()
	c.account = account
	if s.segmentCap > 0 {
		c.endsAt = time.Now().Add(s.segmentCap)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &tx{reader: reader{c: c, s: s}, s: s}
	if err := t.run(fn); err != nil {
		return err
	}
	// Register the conversation before its receipt becomes visible, so that a
	// client that has the receipt can always find the conversation.
	s.mu.Lock()
	s.convs[id] = c
	s.mu.Unlock()
	s.saveReceipts(account, t.receipts)
	s.commitTurns(t.turns)
	return nil
}

// commitTurns makes the turns queued by a committed transaction claimable.
func (s *Store) commitTurns(staged []store.Turn) {
	if len(staged) == 0 {
		return
	}
	s.tmu.Lock()
	for _, t := range staged {
		dup := false
		for _, o := range s.turns {
			if o.ConversationID == t.ConversationID && o.TriggerEventID == t.TriggerEventID && o.Kind == t.Kind {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		s.turnSeq++
		t.QueuedAt = time.Now()
		s.turns[t.ID] = &turn{Turn: t, seq: s.turnSeq, status: "ENQUEUED"}
	}
	close(s.turnWake)
	s.turnWake = make(chan struct{})
	s.tmu.Unlock()
}

// TurnStats implements store.StatsReader.
func (s *Store) TurnStats(_ context.Context) (store.TurnStats, error) {
	s.tmu.Lock()
	defer s.tmu.Unlock()
	now := time.Now()
	var st store.TurnStats
	for _, t := range s.turns {
		switch {
		case t.status == "ENQUEUED" || (t.status == "CLAIMED" && now.After(t.leaseUntil)):
			st.Queued++
			if age := now.Sub(t.QueuedAt); age > st.OldestQueued {
				st.OldestQueued = age
			}
		case t.status == "CLAIMED":
			st.Running++
		}
	}
	return st, nil
}

// TurnWake implements store.Store.
func (s *Store) TurnWake() <-chan struct{} {
	s.tmu.Lock()
	defer s.tmu.Unlock()
	return s.turnWake
}

// ClaimTurn implements store.Store.
func (s *Store) ClaimTurn(ctx context.Context, owner string, lease time.Duration) (*store.Turn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.tmu.Lock()
	defer s.tmu.Unlock()
	now := time.Now()
	var best *turn
	for _, t := range s.turns {
		claimable := t.status == "ENQUEUED" || (t.status == "CLAIMED" && now.After(t.leaseUntil))
		if claimable && (best == nil || t.seq < best.seq) {
			best = t
		}
	}
	if best == nil {
		return nil, nil
	}
	best.status, best.Owner, best.leaseUntil = "CLAIMED", owner, now.Add(lease)
	best.Attempts++
	out := best.Turn
	return &out, nil
}

// ExtendLease implements store.Store.
func (s *Store) ExtendLease(ctx context.Context, conversationID, turnID, owner string, lease time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.tmu.Lock()
	defer s.tmu.Unlock()
	t, ok := s.turns[turnID]
	if !ok || t.ConversationID != conversationID || t.status != "CLAIMED" || t.Owner != owner {
		return store.ErrLeaseLost
	}
	t.leaseUntil = time.Now().Add(lease)
	return nil
}

// reader is read access to a conv. The caller holds the conv's lock.
type reader struct {
	c *conv
	s *Store
}

var _ store.ReceiptReader = reader{}

func (r reader) Receipt(key store.ReceiptKey) (store.ReceiptRecord, bool) {
	return r.s.lookup(r.c.account, key)
}

func (r reader) Head() uint64 { return uint64(len(r.c.events)) }

// SegmentEnded implements store.Reader.
func (r reader) SegmentEnded() bool { return !r.c.endsAt.IsZero() && !time.Now().Before(r.c.endsAt) }

func (r reader) Member(id string) (store.Member, bool) {
	m, ok := r.c.members[id]
	return m, ok
}

func (r reader) Members() map[string]store.Member {
	out := make(map[string]store.Member, len(r.c.members))
	maps.Copy(out, r.c.members)
	return out
}

func (r reader) HasEvent(id string) bool {
	_, ok := r.c.ids[id]
	return ok
}

func (r reader) Event(id string) (store.StoredEvent, bool) {
	i, ok := r.c.ids[id]
	if !ok {
		return store.StoredEvent{}, false
	}
	return r.c.events[i], true
}

func (r reader) HeardMarkers(messageID string) []store.StoredEvent {
	return store.LatestPerSender(r.HeardMarkersOf(messageID))
}

func (r reader) HeardMarkersOf(messageID string) []store.StoredEvent {
	var all []store.StoredEvent
	for _, st := range r.c.events {
		if store.IsHeardMarkerOf(st.Event, messageID) {
			all = append(all, st)
		}
	}
	return all
}

// HeardMarkersUpTo implements store.Reader in one pass over the events up to upTo.
func (r reader) HeardMarkersUpTo(upTo uint64) []store.StoredEvent {
	var all []store.StoredEvent
	for _, st := range r.c.events {
		if st.Seq > upTo {
			break
		}
		if st.Event.Type == protocol.TypeHeard {
			all = append(all, st)
		}
	}
	return all
}

func (r reader) Range(after uint64, limit int) []store.StoredEvent {
	n := uint64(len(r.c.events))
	if limit <= 0 || after >= n {
		return nil
	}
	end := min(n, after+uint64(limit))
	return slices.Clone(r.c.events[after:end])
}

func (r reader) State() []store.StoredEvent {
	idx := make([]int, 0, len(r.c.latest))
	for _, i := range r.c.latest {
		idx = append(idx, i)
	}
	slices.Sort(idx)
	out := make([]store.StoredEvent, 0, len(idx))
	for _, i := range idx {
		out = append(out, r.c.events[i])
	}
	return out
}

func (r reader) Latest(typ, key string) (store.StoredEvent, bool) {
	i, ok := r.c.latest[slot{typ, key}]
	if !ok {
		return store.StoredEvent{}, false
	}
	return r.c.events[i], true
}

func (r reader) TimelineTail(n int) ([]store.StoredEvent, uint64) {
	var picked []int
	older := false
	for i, v := range slices.Backward(r.c.events) {
		if v.Event.IsState() {
			continue
		}
		if len(picked) == n {
			older = true
			break
		}
		picked = append(picked, i)
	}
	out := make([]store.StoredEvent, 0, len(picked))
	for _, p := range slices.Backward(picked) {
		out = append(out, r.c.events[p])
	}
	if older && len(out) > 0 {
		return out, out[0].Seq
	}
	return out, 0
}

func (r reader) Messages(upTo uint64) []protocol.Event {
	var out []protocol.Event
	for i := 0; i < len(r.c.events) && uint64(i) < upTo; i++ {
		if r.c.events[i].Event.Type == protocol.TypeMessage {
			out = append(out, r.c.events[i].Event)
		}
	}
	return out
}

type stagedReceipt struct {
	key store.ReceiptKey
	rec store.ReceiptRecord
}

// tx mutates the conv in place, under its write lock, and keeps an undo log so
// that a failed function leaves nothing behind. Readers cannot see the
// uncommitted state because the write lock excludes them.
type tx struct {
	reader
	s        *Store
	startLen int
	undo     []func()
	receipts []stagedReceipt
	turns    []store.Turn
}

var _ store.Tx = (*tx)(nil)

func (t *tx) run(fn func(store.Tx) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			t.rollback()
			panic(r)
		}
	}()
	if err = fn(t); err != nil {
		t.rollback()
	}
	return err
}

func (t *tx) rollback() {
	for _, v := range slices.Backward(t.undo) {
		v()
	}
	t.c.events = t.c.events[:t.startLen]
	t.undo, t.receipts, t.turns = nil, nil, nil
}

func (t *tx) Append(origin, commandID string, events []protocol.Event) ([]store.StoredEvent, error) {
	c := t.c
	// Validate everything first so that a bad event leaves nothing half-appended.
	seen := map[string]struct{}{}
	for _, e := range events {
		if e.EventID == "" {
			return nil, errors.New("memstore: event without event_id")
		}
		if _, dup := c.ids[e.EventID]; dup {
			return nil, fmt.Errorf("memstore: duplicate event_id %q", e.EventID)
		}
		if _, dup := seen[e.EventID]; dup {
			return nil, fmt.Errorf("memstore: duplicate event_id %q", e.EventID)
		}
		seen[e.EventID] = struct{}{}
	}
	out := make([]store.StoredEvent, 0, len(events))
	for _, e := range events {
		st := store.StoredEvent{Seq: uint64(len(c.events)) + 1, Event: e, Origin: origin, CommandID: commandID}
		idx := len(c.events)
		c.events = append(c.events, st)
		c.ids[e.EventID] = idx
		t.undo = append(t.undo, func() { delete(c.ids, e.EventID) })
		if e.StateKey != nil {
			k := slot{e.Type, *e.StateKey}
			prev, had := c.latest[k]
			c.latest[k] = idx
			t.undo = append(t.undo, func() {
				if had {
					c.latest[k] = prev
				} else {
					delete(c.latest, k)
				}
			})
			if e.Type == protocol.TypeParticipant {
				t.applyParticipant(*e.StateKey, e.Content)
			}
		}
		out = append(out, st)
	}
	return out, nil
}

func (t *tx) applyParticipant(id string, content json.RawMessage) {
	var pc protocol.ParticipantContent
	if json.Unmarshal(content, &pc) != nil {
		return
	}
	m := store.Member{Kind: pc.Kind, Role: pc.Role, Membership: pc.Membership, Owner: pc.Owner}
	if pc.Agent != nil {
		m.AgentID = pc.Agent.AgentID
	}
	prev, had := t.c.members[id]
	t.c.members[id] = m
	t.undo = append(t.undo, func() {
		if had {
			t.c.members[id] = prev
		} else {
			delete(t.c.members, id)
		}
	})
}

func (t *tx) Receipt(key store.ReceiptKey) (store.ReceiptRecord, bool) {
	return t.s.lookup(t.c.account, key)
}

func (t *tx) PutReceipt(key store.ReceiptKey, rec store.ReceiptRecord) {
	t.receipts = append(t.receipts, stagedReceipt{key, rec})
}

func (t *tx) PutPending(p store.PendingApproval) {
	prev, had := t.c.pending[p.ObligationID]
	t.c.pending[p.ObligationID] = p
	t.undo = append(t.undo, func() {
		if had {
			t.c.pending[p.ObligationID] = prev
		} else {
			delete(t.c.pending, p.ObligationID)
		}
	})
}

func (t *tx) TakePending(id string) (store.PendingApproval, bool) {
	p, ok := t.c.pending[id]
	if !ok {
		return store.PendingApproval{}, false
	}
	delete(t.c.pending, id)
	t.undo = append(t.undo, func() { t.c.pending[id] = p })
	return p, true
}

// EnqueueTurn implements store.Tx: the turn is claimable after the commit.
func (t *tx) EnqueueTurn(turn store.Turn) { t.turns = append(t.turns, turn) }

// CompleteTurn implements store.Tx. The turn is marked done at once (and put back
// if the transaction rolls back), so no other worker can take it meanwhile.
func (t *tx) CompleteTurn(turnID, owner string) error {
	t.s.tmu.Lock()
	defer t.s.tmu.Unlock()
	tn, ok := t.s.turns[turnID]
	if !ok || tn.status != "CLAIMED" || tn.Owner != owner {
		return store.ErrLeaseLost
	}
	tn.status = "DONE"
	t.undo = append(t.undo, func() {
		t.s.tmu.Lock()
		tn.status = "CLAIMED"
		t.s.tmu.Unlock()
	})
	return nil
}

// ReleaseTurn implements store.Store.
func (s *Store) ReleaseTurn(ctx context.Context, conversationID, turnID, owner string, maxReleases int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.tmu.Lock()
	defer s.tmu.Unlock()
	t, ok := s.turns[turnID]
	if !ok || t.ConversationID != conversationID || t.status != "CLAIMED" || t.Owner != owner {
		return store.ErrLeaseLost
	}
	if t.releases >= maxReleases {
		return store.ErrReleaseBudgetSpent
	}
	t.status, t.Owner, t.leaseUntil = "ENQUEUED", "", time.Time{}
	t.Attempts--
	t.releases++
	return nil
}

// EnqueuedTurns returns the turns that are queued and not yet claimed, without claiming them: a test looks at what a
// message caused while the server runs no worker.
func (s *Store) EnqueuedTurns() []store.Turn {
	s.tmu.Lock()
	defer s.tmu.Unlock()
	var out []store.Turn
	for _, t := range s.turns {
		if t.status == "ENQUEUED" {
			out = append(out, t.Turn)
		}
	}
	return out
}
