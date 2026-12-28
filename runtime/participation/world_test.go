// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

var testKey = participationstore.Key{Account: "account-secret", Call: "call-0000000000-one", Generation: 1}

func testScope(key participationstore.Key) participation.Scope {
	return participation.Scope{
		Call: key.Call, Agent: "agent", Audience: "both people",
		Owner: participation.Subject{Tenant: key.Account, Principal: "principal-secret"},
		Other: participation.Subject{Tenant: "tenant-secret", Principal: "other-secret"},
	}
}

func entry(id string) participation.Entry {
	return participation.Entry{
		ID: id, ResourceID: "rbt-test-" + id, Scope: testScope(testKey), Grant: "grant-secret", ConsentRevision: 2, Permission: time.Hour,
	}
}

// noSecret looks for what is in no error and no log.
func noSecret(t *testing.T, what, text string) {
	t.Helper()
	for _, secret := range []string{"account-secret", "principal-secret", "tenant-secret", "other-secret", "grant-secret"} {
		if strings.Contains(text, secret) {
			t.Errorf("%s names %q: %s", what, secret, text)
		}
	}
}

// provider is a media server with the resources of everybody.
type provider struct {
	mu                 sync.Mutex
	present            map[string]bool
	bridges            map[string]string // the bridge that a resource is in
	touched            []string
	onRemove, onExists func(ctx context.Context) error
	// plan decides what becomes of a command. Without one, each takes effect and is answered at once.
	plan func(ctx context.Context, op, id string) fate
	// onCreate sees what is present, under the lock, each time a create takes effect.
	onCreate func(present map[string]bool)
	journal  []command
}

// command is one request, at its arrival.
type command struct {
	at     time.Time
	op, id string
}

// fate is what becomes of one command at the media server. The caller has no part in it: its context ends only its wait.
type fate struct {
	lost   bool          // it never takes effect, and nobody answers
	late   time.Duration // it takes effect so long after its arrival
	again  time.Duration // when more than zero, it takes effect a second time so long after the first
	silent bool          // it takes effect, and the answer is lost
}

// request is one command, whose effect runs under the lock.
func (p *provider) request(ctx context.Context, op, id string, effect func()) error {
	p.mu.Lock()
	p.journal = append(p.journal, command{time.Now(), op, id})
	plan := p.plan
	p.mu.Unlock()
	var f fate
	if plan != nil {
		f = plan(ctx, op, id)
	}
	run := func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		effect()
	}
	answered := make(chan struct{})
	switch {
	case f.lost:
	case f.late > 0:
		time.AfterFunc(f.late, func() { run(); close(answered) })
	default:
		run()
		close(answered)
	}
	if f.again > 0 {
		time.AfterFunc(f.late+f.again, run)
	}
	var answer <-chan struct{} = answered
	if f.silent {
		answer = nil
	}
	select {
	case <-answer:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *provider) create(ctx context.Context, id string) error {
	return p.request(ctx, "create", id, func() {
		p.present[id] = true
		if p.onCreate != nil {
			p.onCreate(p.present)
		}
	})
}

func (p *provider) Attach(ctx context.Context, bridge, id string) error {
	return p.request(ctx, "attach", id, func() {
		if p.present[id] {
			p.bridges[id] = bridge
		}
	})
}

// Members is a look at a bridge. It touches no resource, so the journal names none.
func (p *provider) Members(ctx context.Context, bridge string) ([]string, error) {
	found := make(chan []string, 2) // a command can take effect twice
	if err := p.request(ctx, "look", "", func() {
		var names []string
		for id, in := range p.bridges {
			if in == bridge {
				names = append(names, id)
			}
		}
		found <- names
	}); err != nil {
		return nil, err
	}
	return <-found, nil
}

// List is a look at every resource. It touches none, so the journal names none.
func (p *provider) List(ctx context.Context, prefix string) ([]string, error) {
	found := make(chan []string, 2) // a command can take effect twice
	if err := p.request(ctx, "list", "", func() {
		names := []string{}
		for id, is := range p.present {
			if is && strings.HasPrefix(id, prefix) {
				names = append(names, id)
			}
		}
		slices.Sort(names)
		found <- names
	}); err != nil {
		return nil, err
	}
	return <-found, nil
}

// join puts somebody into a bridge whom no tested process knows.
func (p *provider) join(bridge, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.present[id], p.bridges[id] = true, bridge
}

// asked returns the commands with this name, or all of them.
func (p *provider) asked(op string) (found []command) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.journal {
		if op == "" || c.op == op {
			found = append(found, c)
		}
	}
	return found
}

func newProvider() *provider {
	return &provider{present: map[string]bool{}, bridges: map[string]string{}}
}

func (p *provider) set(id string, present bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.present[id] = present
	if !present {
		delete(p.bridges, id)
	}
}

func (p *provider) has(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.present[id]
}

func (p *provider) removals() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.touched)
}

func (p *provider) Remove(ctx context.Context, id string) error {
	p.mu.Lock()
	p.touched = append(p.touched, id)
	p.mu.Unlock()
	if p.onRemove != nil {
		if err := p.onRemove(ctx); err != nil {
			return err
		}
	}
	return p.request(ctx, "remove", id, func() {
		p.present[id] = false
		delete(p.bridges, id)
	})
}

func (p *provider) Exists(ctx context.Context, id string) (bool, error) {
	if p.onExists != nil {
		if err := p.onExists(ctx); err != nil {
			return false, err
		}
	}
	present := make(chan bool, 2) // a command can take effect twice
	if err := p.request(ctx, "exists", id, func() { present <- p.present[id] }); err != nil {
		return false, err
	}
	return <-present, nil
}

// consent of both people.
func consent(t *testing.T, session *participation.Session, scope participation.Scope) uint64 {
	t.Helper()
	var revision uint64
	for _, person := range []participation.Subject{scope.Owner, scope.Other} {
		var err error
		if revision, err = session.Consent(person, true); err != nil {
			t.Fatal(err)
		}
	}
	return revision
}

// told keeps what Dismissed was told.
type told struct {
	mu  sync.Mutex
	ids []string
	at  []time.Time
}

func (d *told) dismissed(id string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.ids, d.at = append(d.ids, id), append(d.at, time.Now())
}

func (d *told) all() ([]string, []time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.ids), slices.Clone(d.at)
}

func (d *told) times() int {
	ids, _ := d.all()
	return len(ids)
}

type logs struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (l *logs) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func testConfig(owner string, p *provider, d *told, l *logs) Config {
	return Config{
		Key: testKey, Owner: owner, Installation: "test", Provider: "media", Inventory: p, Renew: 2 * time.Second,
		Dismissed: d.dismissed, Log: slog.New(slog.NewTextHandler(l, nil)),
	}
}

// world is a call on a fake store in virtual time. The call starts at second zero, with a renewal every 2 seconds, a lease of 6 and a
// margin of 1: audio is allowed for 5 seconds after the start of the last good renewal.
type world struct {
	t        *testing.T
	store    *fakeStore
	provider *provider
	told     *told
	logs     *logs
	metrics  *metricsRecorder
	started  time.Time
	call     *Call
}

// virtual runs test in virtual time with a call that nobody owns yet. The bubble of synctest does not end before every goroutine has.
func virtual(t *testing.T, test func(w *world)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := &world{t: t, store: newFakeStore(), provider: newProvider(), told: &told{}, logs: &logs{}, metrics: &metricsRecorder{}}
		test(w)
		noSecret(t, "the log", w.logs.String())
	})
}

// owned runs test with a call that this process owns.
func owned(t *testing.T, test func(w *world)) {
	t.Helper()
	virtual(t, func(w *world) {
		w.own(w.t.Context())
		test(w)
	})
}

func (w *world) own(ctx context.Context) {
	w.t.Helper()
	w.started = time.Now()
	call, err := own(ctx, testConfig("me", w.provider, w.told, w.logs), w.store)
	if err != nil {
		w.t.Fatal(err)
	}
	w.call = call
	synctest.Wait()
}

// at waits for a moment after the start of the call.
func (w *world) at(d time.Duration) {
	w.t.Helper()
	if time.Since(w.started) > d {
		w.t.Fatalf("%v have passed already, want %v", time.Since(w.started), d)
	}
	time.Sleep(d - time.Since(w.started))
	synctest.Wait()
}

func (w *world) ok(what string, err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatalf("%s: %v", what, err)
	}
}

// refused wants this error, with nothing about a person in it.
func (w *world) refused(what string, err, want error) {
	w.t.Helper()
	if !errors.Is(err, want) {
		w.t.Fatalf("%s after %v: %v, want %v", what, time.Since(w.started), err, want)
	}
	noSecret(w.t, what, err.Error())
}

func (w *world) reserve(id string) {
	w.t.Helper()
	stored, err := w.call.Reserve(w.t.Context(), entry(id))
	if err != nil || !stored.Fresh {
		w.t.Fatalf("reserve %s: %+v, %v", id, stored, err)
	}
}

// reserveRefused wants that another assistant does not come in.
func (w *world) reserveRefused(id string, want error) {
	w.t.Helper()
	_, err := w.call.Reserve(w.t.Context(), entry(id))
	w.refused("reserve "+id, err, want)
}

func (w *world) command(id string, op participation.Operation) {
	w.t.Helper()
	_, err := w.call.Begin(w.t.Context(), id, op)
	w.ok("begin", err)
	w.ok("finish", w.call.Finish(w.t.Context(), id, op, participation.Present))
}

// active brings an assistant in.
func (w *world) active(id string) {
	w.t.Helper()
	w.reserve(id)
	w.command(id, participation.Create)
	w.provider.set("rbt-test-"+id, true)
	w.command(id, participation.Attach)
	w.ok("activate", w.call.Activate(w.t.Context(), id))
	w.audio(true)
}

func (w *world) audio(want bool) {
	w.t.Helper()
	if got := w.call.AudioAllowed(time.Now()); got != want {
		w.t.Fatalf("after %v audio is allowed: %t, want %t", time.Since(w.started), got, want)
	}
}

// state wants this state and wish of an activation in the database.
func (w *world) state(id, want string) {
	w.t.Helper()
	if got := w.store.state(id); got != want {
		w.t.Fatalf("after %v %s is %q, want %q; the log: %s", time.Since(w.started), id, got, want, w.logs)
	}
}

func (w *world) toldTimes(want int) {
	w.t.Helper()
	if ids, at := w.told.all(); len(ids) != want {
		w.t.Fatalf("after %v told %q at %v, want %d times", time.Since(w.started), ids, at, want)
	}
}

// remove takes an assistant out as the session does.
func (w *world) remove(id string) {
	w.t.Helper()
	w.ok("remove", participation.RemoveResource(w.t.Context(), w.call, id, "rbt-test-"+id, w.provider))
}

func (w *world) isDone(want bool) {
	w.t.Helper()
	done := false
	select {
	case <-w.call.Done():
		done = true
	default:
	}
	if done != want {
		w.t.Fatalf("after %v the call is done: %t, want %t", time.Since(w.started), done, want)
	}
}

// noGoroutine wants that nothing of the call runs any more.
func (w *world) noGoroutine() {
	w.t.Helper()
	synctest.Wait()
	select {
	case <-w.call.stopped:
	default:
		w.t.Fatal("a goroutine of the call still runs")
	}
}

// earlier is an activation that another owner left behind. It settles at second 3.
func (w *world) earlier(media, resource, state string) {
	w.store.rows = append(w.store.rows, &row{
		ID: "old", OwnerEpoch: 1, Provider: media, Resource: resource, State: state, Wanted: participationstore.Present,
		Observed: participationstore.Present, PermissionUntil: time.Now().Add(time.Hour), SettleAfter: time.Now().Add(3 * time.Second),
	})
	w.store.owner, w.store.epoch, w.store.leaseUntil = "earlier", 1, time.Now().Add(-time.Second)
	w.provider.set(resource, true)
}
