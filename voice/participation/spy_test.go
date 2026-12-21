// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testTiming needs virtual time.
var testTiming = Timing{Command: 5 * time.Second, Settle: 5 * time.Second}

func newMemory(tb testing.TB) *Memory {
	tb.Helper()
	memory, err := NewMemory(testTiming)
	if err != nil {
		tb.Fatal(err)
	}
	return memory
}

// journal is the order of everything that was asked of the record and of the provider.
type journal struct {
	mu    sync.Mutex
	steps []string
}

func (j *journal) add(step string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.steps = append(j.steps, step)
}

func (j *journal) all() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Clone(j.steps)
}

func (j *journal) count(step string) int {
	n := 0
	for _, s := range j.all() {
		if s == step {
			n++
		}
	}
	return n
}

// spyRecord is a Memory that writes down each step. before runs in front of a step, and its error means that the step was
// not stored. after runs behind it, and its error means that the answer was lost.
type spyRecord struct {
	*Memory
	*journal
	before, after func(ctx context.Context, step string) error
	permit        func(Permit) Permit
	stored        func(Stored) Stored       // changes the answer to a request
	renewed       func(time.Time) time.Time // changes the end of a renewed permission
	silent        atomic.Bool
	generous      atomic.Bool // the record allows each frame, so the session alone has to say no
	asked         atomic.Int64
}

func (r *spyRecord) step(ctx context.Context, name string, store func() error) error {
	r.add(name)
	if r.before != nil {
		if err := r.before(ctx, name); err != nil {
			return err
		}
	}
	if err := store(); err != nil {
		return err
	}
	if r.after != nil {
		return r.after(ctx, name)
	}
	return nil
}

func (r *spyRecord) Reserve(ctx context.Context, e Entry) (Stored, error) {
	var stored Stored
	err := r.step(ctx, "reserve", func() (err error) { stored, err = r.Memory.Reserve(ctx, e); return err })
	if err != nil {
		return Stored{}, err
	}
	if r.stored != nil {
		stored = r.stored(stored)
	}
	return stored, nil
}

func (r *spyRecord) RenewPermission(ctx context.Context, id string, permission time.Duration) (time.Time, error) {
	var end time.Time
	err := r.step(ctx, "renew", func() (err error) { end, err = r.Memory.RenewPermission(ctx, id, permission); return err })
	if err != nil {
		return time.Time{}, err
	}
	if r.renewed != nil {
		end = r.renewed(end)
	}
	return end, nil
}

func (r *spyRecord) Begin(ctx context.Context, id string, op Operation) (Permit, error) {
	var permit Permit
	err := r.step(ctx, "begin "+string(op), func() (err error) { permit, err = r.Memory.Begin(ctx, id, op); return err })
	if err != nil {
		return Permit{}, err
	}
	if r.permit != nil {
		permit = r.permit(permit)
	}
	return permit, nil
}

func (r *spyRecord) Finish(ctx context.Context, id string, op Operation, outcome Outcome) error {
	return r.step(ctx, "finish "+string(op)+" "+string(outcome), func() error { return r.Memory.Finish(ctx, id, op, outcome) })
}

func (r *spyRecord) Activate(ctx context.Context, id string) error {
	return r.step(ctx, "activate", func() error { return r.Memory.Activate(ctx, id) })
}

func (r *spyRecord) Close(ctx context.Context, id string) error {
	return r.step(ctx, "close", func() error { return r.Memory.Close(ctx, id) })
}

func (r *spyRecord) ConfirmGone(ctx context.Context, id string, exists func(context.Context) (bool, error)) error {
	return r.step(ctx, "confirm", func() error { return r.Memory.ConfirmGone(ctx, id, exists) })
}

func (r *spyRecord) AudioAllowed(now time.Time) bool {
	r.asked.Add(1)
	return !r.silent.Load() && (r.generous.Load() || r.Memory.AudioAllowed(now))
}

// spyServer holds the resources of a media server with one call.
type spyServer struct {
	lock      sync.Mutex
	present   map[string]bool
	bridge    map[string]bool // who is in the call, people too
	removedAt time.Time
}

// spyProvider is the way of one session to a media server.
type spyProvider struct {
	*journal
	*spyServer
	onCreate, onAttach, onRemove func(ctx context.Context) error
	onLook                       func(ctx context.Context) error // before the answer is put together
	ineffective                  bool                            // an attach is answered and changes nothing
}

func newSpyProvider(j *journal) *spyProvider {
	return &spyProvider{journal: j, spyServer: &spyServer{present: map[string]bool{}, bridge: map[string]bool{}}}
}

// join puts somebody into the call whom the tested session does not know.
func (p *spyProvider) join(id string) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.present[id], p.bridge[id] = true, true
}

func (p *spyProvider) inBridge() []string {
	p.lock.Lock()
	defer p.lock.Unlock()
	return slices.Sorted(maps.Keys(p.bridge))
}

func (p *spyProvider) set(id string, present bool) {
	p.lock.Lock()
	defer p.lock.Unlock()
	p.present[id] = present
	if !present {
		delete(p.bridge, id)
		p.removedAt = time.Now()
	}
}

func (p *spyProvider) has(id string) bool {
	p.lock.Lock()
	defer p.lock.Unlock()
	return p.present[id]
}

func (p *spyProvider) create(ctx context.Context, id string) error {
	p.add("> create")
	if p.onCreate != nil {
		if err := p.onCreate(ctx); err != nil {
			return err
		}
	}
	p.set(id, true)
	return nil
}

func (p *spyProvider) Attach(ctx context.Context, _, id string) error {
	p.add("> attach")
	if p.onAttach != nil {
		if err := p.onAttach(ctx); err != nil {
			return err
		}
	}
	p.lock.Lock()
	defer p.lock.Unlock()
	if p.present[id] && !p.ineffective {
		p.bridge[id] = true
	}
	return nil
}

func (p *spyProvider) Members(ctx context.Context, _ string) ([]string, error) {
	p.add("> look")
	if p.onLook != nil {
		if err := p.onLook(ctx); err != nil {
			return nil, err
		}
	}
	return p.inBridge(), nil
}

func (p *spyProvider) Remove(ctx context.Context, id string) error {
	p.add("> remove")
	if p.onRemove != nil {
		if err := p.onRemove(ctx); err != nil {
			return err
		}
	}
	p.set(id, false)
	return nil
}

func (p *spyProvider) Exists(_ context.Context, id string) (bool, error) {
	p.add("> exists")
	return p.has(id), nil
}

// recorded is a session on a spy record with one provider. Both people agreed.
type recorded struct {
	*journal
	t        *testing.T
	session  *Session
	record   *spyRecord
	provider *spyProvider
	req      Request
}

func newRecorded(t *testing.T) *recorded {
	t.Helper()
	return newRecordedOn(t, &spyRecord{Memory: newMemory(t), journal: &journal{}})
}

func newRecordedOn(t *testing.T, record *spyRecord) *recorded {
	t.Helper()
	scope := binding()
	s, err := New(t.Context(), scope, record, "lab", time.Minute, 4)
	if err != nil {
		t.Fatal(err)
	}
	return &recorded{
		journal: record.journal, t: t, session: s, record: record,
		provider: newSpyProvider(record.journal),
		req:      Request{ID: "first", Scope: scope, Grant: "grant", ConsentRevision: allowBoth(t, s, scope)},
	}
}

func (r *recorded) reserve() *Activation {
	r.t.Helper()
	a, fresh, err := r.session.Reserve(r.req.Scope.Owner, r.req)
	if err != nil || !fresh {
		r.t.Fatalf("reserve: fresh=%t err=%v", fresh, err)
	}
	if err := a.ConfirmAnnouncement(); err != nil {
		r.t.Fatal(err)
	}
	return a
}

func (r *recorded) allocate(a *Activation) error {
	return a.AllocateResource(r.t.Context(), r.provider, r.provider.create)
}

func (r *recorded) attach(a *Activation) error {
	media, err := a.AttachMedia(r.t.Context(), "bridge", r.provider)
	if (media == nil) == (err == nil) {
		r.t.Errorf("attach: media=%v err=%v", media, err)
	}
	return err
}

// bringIn creates and attaches. An error of the first ends it.
func (r *recorded) bringIn(a *Activation) error {
	if err := r.allocate(a); err != nil {
		return err
	}
	return r.attach(a)
}

func (r *recorded) open() *Activation {
	r.t.Helper()
	a := r.reserve()
	if err := r.bringIn(a); err != nil {
		r.t.Fatal(err)
	}
	return a
}

// nextIs asks for another activation.
func (r *recorded) nextIs(want error) {
	r.t.Helper()
	next := r.req
	next.ID, next.ConsentRevision = "next", allowBoth(r.t, r.session, r.req.Scope)
	_, fresh, err := r.session.Reserve(r.req.Scope.Owner, next)
	if !errors.Is(err, want) || fresh != (want == nil) {
		r.t.Fatalf("the next activation: fresh=%t err=%v, want %v", fresh, err, want)
	}
}

// gone wants the activation to be ended and its resource away.
func (r *recorded) gone(a *Activation) {
	r.t.Helper()
	if a.State() != Ended || r.provider.has(a.ResourceID()) {
		r.t.Fatalf("state=%s present=%t steps=%q", a.State(), r.provider.has(a.ResourceID()), r.all())
	}
}

// stillHeld wants the resource away and the reservation to stay.
func (r *recorded) stillHeld(a *Activation) {
	r.t.Helper()
	if a.State() != Closing || r.provider.has(a.ResourceID()) {
		r.t.Fatalf("state=%s present=%t steps=%q", a.State(), r.provider.has(a.ResourceID()), r.all())
	}
	if err := a.withAudio(func() error { r.t.Error("audio after the end"); return nil }); !errors.Is(err, ErrStale) {
		r.t.Fatal(err)
	}
	r.nextIs(ErrBusy)
}

// openMedia opens the gate without a resource, for tests of the gate alone.
func openMedia(a *Activation) (context.Context, error) {
	a.session.mu.Lock()
	defer a.session.mu.Unlock()
	return a.openMedia()
}
