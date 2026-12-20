// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// simulation is one call in which everything goes wrong at random times: a media server whose requests take effect late
// or lose their answer, a record that fails, hangs or loses its answer, people who change their mind, and a controller
// that stops, removes and asks again, or keeps the assistant with an authority that says no, fails, hangs or is late. It judges from outside: by the resources of the media server and the frames on its
// transports. Nothing of the package is asked whether it was right.
type simulation struct {
	t      *testing.T
	late   time.Duration // how long after its time to be sent a command can take effect
	record *spyRecord
	server *simulatedServer

	mu         sync.Mutex
	random     *rand.Rand
	calm       bool                 // no new faults
	started    []string             // activations, in the order of their requests
	closed     map[string]time.Time // when an activation was stopped, lost a consent or lost its audio
	ends       map[string]time.Time // the last end of each permission that the session was told
	silent     time.Time            // since when the owner has no lease, or zero
	violations []string
	seen       map[string]int // what happened, to show that the simulation reaches it
}

var errSimulated = errors.New("simulated fault")

// simulatedServer is the media server with one call. Two owners that know nothing of each other can use it.
type simulatedServer struct {
	// hidden is how long the members of the call do not show an assistant after its attach to anybody else. Zero is right.
	hidden time.Duration

	mu       sync.Mutex
	present  map[string]*simulation // whose resource it is
	attached map[string]time.Time
	heard    map[string]bool // each assistant that had a frame
	speaker  string          // the one that had the last frame
}

func newSimulatedServer(hidden time.Duration) *simulatedServer {
	return &simulatedServer{hidden: hidden, present: map[string]*simulation{}, attached: map[string]time.Time{}, heard: map[string]bool{}}
}

// of returns the resources of one owner.
func (m *simulatedServer) of(s *simulation) (names []string) {
	for name, owner := range m.present {
		if owner == s {
			names = append(names, name)
		}
	}
	return names
}

// speaks notes a frame. It reports whether two assistants are heard: one that was heard before another one is heard again.
func (m *simulatedServer) speaks(activation string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	again := m.heard[activation] && m.speaker != activation
	m.heard[activation], m.speaker = true, activation
	return again
}

func (s *simulation) chance(percent int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.calm && s.random.IntN(100) < percent
}

func (s *simulation) pause(most time.Duration) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Duration(s.random.Int64N(int64(most)))
}

func (s *simulation) saw(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[what]++
}

func (s *simulation) violation(format string, args ...any) {
	s.violations = append(s.violations, fmt.Sprintf(format, args...))
}

// request sends one command. Its effect comes at once, or after the answer was lost, at the latest just before the time
// to send it and s.late have passed. A command can also get lost.
func (s *simulation) request(ctx context.Context, name string, effect func()) error {
	before, bounded := ctx.Deadline()
	if !bounded {
		s.t.Errorf("%s has no limit", name)
		return errSimulated
	}
	switch {
	case s.chance(8):
		s.saw(name + " lost")
	case s.chance(25):
		s.saw(name + " late")
		time.AfterFunc(s.pause(time.Until(before)+s.late), effect)
	case s.chance(10):
		s.saw(name + " without an answer")
		effect()
	default:
		time.Sleep(s.pause(50 * time.Millisecond))
		effect()
		return nil
	}
	if s.chance(50) {
		<-ctx.Done()
		return ctx.Err()
	}
	return errSimulated
}

func (s *simulation) create(ctx context.Context, id string) error {
	if s.chance(8) {
		s.saw("create refused")
		return simulatedRefusal{errSimulated}
	}
	return s.request(ctx, "create", func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		s.server.present[id] = s
		if own := s.server.of(s); len(own) > 1 {
			s.violation("two assistants of one owner exist: %v", own)
		}
	})
}

type simulatedRefusal struct{ error }

func (simulatedRefusal) NotCreated() bool { return true }

// Attach has no effect that is judged: a resource that exists counts as an assistant. The looks see it.
func (s *simulation) Attach(ctx context.Context, _, id string) error {
	return s.request(ctx, "attach", func() {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		if _, again := s.server.attached[id]; s.server.present[id] != nil && !again {
			s.server.attached[id] = time.Now()
		}
	})
}

// Members is a look at the call, in which two people are.
func (s *simulation) Members(ctx context.Context, _ string) ([]string, error) {
	switch {
	case s.chance(4):
		s.saw("a look fails")
		return nil, errSimulated
	case s.chance(3):
		s.saw("a look hangs")
		<-ctx.Done()
		return nil, ctx.Err()
	}
	time.Sleep(s.pause(50 * time.Millisecond))
	s.server.mu.Lock()
	members := []string{"person a", "person-rbt-b"}
	for id, since := range s.server.attached {
		if s.server.present[id] == s || time.Since(since) >= s.server.hidden {
			members = append(members, id)
		}
	}
	s.server.mu.Unlock()
	time.Sleep(s.pause(50 * time.Millisecond))
	return members, nil
}

func (s *simulation) Remove(ctx context.Context, id string) error {
	return s.request(ctx, "remove", func() {
		s.server.mu.Lock()
		defer s.server.mu.Unlock()
		delete(s.server.present, id)
		delete(s.server.attached, id)
	})
}

func (s *simulation) Exists(_ context.Context, id string) (bool, error) {
	if s.chance(10) {
		return false, errSimulated
	}
	s.server.mu.Lock()
	defer s.server.mu.Unlock()
	return s.server.present[id] != nil, nil
}

// fault is a step of the record that fails or hangs.
func (s *simulation) fault(ctx context.Context, _ string) error {
	if s.chance(4) {
		s.saw("the record fails")
		return errSimulated
	}
	if s.chance(4) {
		s.saw("the record hangs")
		<-ctx.Done()
		return ctx.Err()
	}
	if s.chance(20) {
		time.Sleep(s.pause(300 * time.Millisecond))
	}
	return nil
}

// line is the transport of one activation. A frame passes it under the lock of the session.
type line struct {
	testAudio
	s  *simulation
	id string
}

func (l *line) Play([]int16) error {
	l.s.mu.Lock()
	defer l.s.mu.Unlock()
	l.s.seen["frame"]++
	if l.s.server.speaks(l.id) {
		l.s.violation("two assistants are heard, one of them is %s", l.id)
	}
	if _, closed := l.s.closed[l.id]; closed {
		l.s.violation("a frame passed after the end of %s", l.id)
	}
	now := time.Now()
	if !now.Before(l.s.ends[l.id]) {
		l.s.violation("a frame passed without a permission of %s", l.id)
	}
	if !l.s.silent.IsZero() && l.s.silent.Before(now) { // another goroutine can have begun it at this very moment
		l.s.violation("a frame passed without the lease of the owner of %s", l.id)
	}
	return nil
}

// noLeaseSince notes since when the owner has no lease. Zero means that it has one.
func (s *simulation) noLeaseSince(at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.silent = at
}

// watchedRecord notes the ends of the permissions, and that nobody renews one that has ended.
type watchedRecord struct {
	*spyRecord
	s *simulation
}

func (r watchedRecord) Reserve(ctx context.Context, e Entry) (Stored, error) {
	stored, err := r.spyRecord.Reserve(ctx, e)
	if err == nil && stored.Fresh {
		r.s.mu.Lock()
		defer r.s.mu.Unlock()
		r.s.ends[e.ID] = stored.PermissionUntil
	}
	return stored, err
}

func (r watchedRecord) RenewPermission(ctx context.Context, id string, permission time.Duration) (time.Time, error) {
	r.s.mu.Lock()
	now := time.Now()
	// At the very moment of the end a renewal can have been faster.
	if closed, is := r.s.closed[id]; is && closed.Before(now) || r.s.ends[id].Before(now) {
		r.s.violation("a renewal after the end of %s", id)
	}
	r.s.mu.Unlock()
	end, err := r.spyRecord.RenewPermission(ctx, id, permission)
	if err == nil {
		r.s.mu.Lock()
		defer r.s.mu.Unlock()
		r.s.seen["renewed"]++
		if end.After(r.s.ends[id]) {
			r.s.ends[id] = end
		}
	}
	return end, err
}

// authority answers a renewal.
func (s *simulation) authority(ctx context.Context, _ Request) error {
	switch {
	case s.chance(10):
		s.saw("the authority says no")
		return ErrDenied
	case s.chance(11):
		s.saw("the authority fails")
		return errSimulated
	case s.chance(12):
		s.saw("the authority hangs")
		<-ctx.Done()
		return ctx.Err()
	case s.chance(13):
		s.saw("the authority is late")
		time.Sleep(s.pause(20 * time.Second))
	default:
		time.Sleep(s.pause(200 * time.Millisecond))
	}
	return nil
}

// keep keeps a until it is gone. When the context of the first Keep ends without a proof, another one goes on.
func (s *simulation) keep(a *Activation) <-chan struct{} {
	config := KeepConfig{Authority: s.authority, Inventory: s, Renew: 3 * time.Second, RemoveLimit: time.Second + s.pause(20*time.Second)}
	ctx, stop := context.WithCancel(s.t.Context())
	if s.chance(20) {
		time.AfterFunc(s.pause(20*time.Second), func() { stop(); s.saw("the context of keep ended") })
	}
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		defer stop()
		for err := Keep(ctx, a, config); err != nil; err = Keep(s.t.Context(), a, config) {
			s.saw("keep gave up")
			if !errors.Is(err, ErrCleanupUnconfirmed) {
				s.t.Errorf("keep: %v", err)
				return
			}
		}
		s.saw("kept until it was gone")
	}()
	return gone
}

// close notes that no frame may pass any more. The caller has just ended the activation.
func (s *simulation) close(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, closed := s.closed[id]; !closed {
		s.closed[id] = time.Now()
	}
}

// visit asks for one assistant, uses it and takes it out. It gives up like a controller does, and comes back.
func (s *simulation) visit(session *Session, scope Scope, id string) {
	// Both agree. Another goroutine may take it back at any time.
	revision := allowBoth(s.t, session, scope)
	var a *Activation
	for tried := false; a == nil; tried = true {
		var err error
		a, _, err = session.Reserve(scope.Owner, Request{ID: id, Scope: scope, Grant: "grant", ConsentRevision: revision})
		if errors.Is(err, ErrDenied) || errors.Is(err, ErrBusy) {
			// The session refuses the request now. The record may hold it from the last try, and then its owner has to end it.
			if tried {
				s.forget(id)
			}
			return
		}
		if err != nil { // the record may have stored it, so ask again with the same ID
			time.Sleep(s.pause(time.Second))
		}
	}
	s.mu.Lock()
	s.started = append(s.started, id)
	s.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		audio := a.GuardAudio(&line{s: s, id: id})
		for heard := false; a.State() != Ended; {
			err := audio.Play(nil)
			if heard = heard || err == nil; heard && err != nil {
				s.close(id) // it was open and is closed, so it stays closed
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if s.chance(5) {
		time.AfterFunc(s.pause(3*time.Second), func() { a.Stop(); s.close(id); s.saw("stop") })
	}
	if s.chance(10) {
		time.AfterFunc(s.pause(5*time.Second), func() {
			session.mu.Lock()
			defer session.mu.Unlock()
			a.timer.Stop() // as late as the next renewal, or for ever
			s.saw("a late timer")
		})
	}
	var gone <-chan struct{}
	stay := 3 * time.Second
	if s.chance(50) {
		gone, stay = s.keep(a), 30*time.Second
	}
	bounded := func(use func(ctx context.Context)) {
		ctx, cancel := context.WithTimeout(s.t.Context(), time.Second+s.pause(20*time.Second))
		defer cancel()
		start := time.Now()
		use(ctx)
		if limit, _ := ctx.Deadline(); time.Since(limit) > time.Second { // the simulated steps are slow, too
			s.mu.Lock()
			s.violation("a removal returned %s after the end of its context of %s", time.Since(limit), limit.Sub(start))
			s.mu.Unlock()
		}
	}
	if a.ConfirmAnnouncement() == nil {
		if a.AllocateResource(s.t.Context(), s, s.create) == nil {
			_, err := a.AttachMedia(s.t.Context(), "bridge", s)
			if err == nil {
				s.saw("assistant in the call")
				time.Sleep(s.pause(stay))
			}
			if errors.Is(err, ErrOtherAssistant) {
				s.saw("refused next to another assistant")
			}
		}
	}
	if gone != nil {
		a.Stop()
		s.close(id)
		<-gone
		if a.State() != Ended {
			s.t.Errorf("keep returned for %s, which is %s", id, a.State())
		}
	}
	for a.State() != Ended {
		bounded(func(ctx context.Context) {
			if err := a.Remove(ctx, s); err == nil {
				s.saw("removed")
			}
		})
		time.Sleep(s.pause(500 * time.Millisecond))
	}
	<-done
}

// forget ends a request for which nothing was sent, as the owner of the record.
func (s *simulation) forget(id string) {
	s.saw("a request that nobody can repeat")
	err := errors.Join(s.record.Memory.Close(s.t.Context(), id), s.record.Memory.ConfirmGone(s.t.Context(), id, nil))
	if err != nil && !errors.Is(err, ErrRefused) { // refused: it was never stored
		s.t.Errorf("forget: %v", err)
	}
}

// disturb takes back a consent, or the lease of the owner, at random times that are at most so far apart.
func (s *simulation) disturb(session *Session, scope Scope, most time.Duration, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			s.record.silent.Store(false)
			return
		case <-time.After(200*time.Millisecond + s.pause(most)):
		}
		if s.chance(30) {
			s.record.silent.Store(true)
			s.noLeaseSince(time.Now())
			time.Sleep(s.pause(100 * time.Millisecond))
			s.noLeaseSince(time.Time{})
			s.record.silent.Store(false)
			continue
		}
		s.mu.Lock()
		started := s.started
		s.mu.Unlock()
		person := scope.Owner
		if s.chance(50) {
			person = scope.Other
		}
		if _, err := session.Consent(person, false); err != nil {
			s.t.Error(err)
		}
		for _, id := range started {
			s.close(id)
		}
	}
}

// simulate runs one call with one owner. late is the time after which the media server really is settled; the
// record believes testTiming. The goroutines share the random source, so a seed does not repeat a call exactly.
func simulate(t *testing.T, seed uint64, late time.Duration) *simulation {
	t.Helper()
	s := newSimulation(t, rand.NewPCG(seed, 1), late, newSimulatedServer(0))
	s.run("", seed%2 == 1)
	return s
}

// result is what was found until now. A timer of the simulation can still run after the last visit.
func (s *simulation) result() (violations []string, seen map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.violations), maps.Clone(s.seen)
}

func newSimulation(t *testing.T, seed rand.Source, late time.Duration, server *simulatedServer) *simulation {
	t.Helper()
	s := &simulation{
		t: t, late: late, random: rand.New(seed), record: &spyRecord{Memory: newMemory(t), journal: &journal{}}, server: server,
		closed: map[string]time.Time{}, ends: map[string]time.Time{}, seen: map[string]int{},
	}
	s.record.before, s.record.after = s.fault, s.fault
	return s
}

// own starts the session of this owner.
func (s *simulation) own() (*Session, Scope) {
	s.t.Helper()
	scope := binding()
	session, err := New(s.t.Context(), scope, watchedRecord{s.record, s}, "lab", 10*time.Second, 1000)
	if err != nil {
		s.t.Fatal(err)
	}
	return session, scope
}

// run is one owner with three controllers. Its activations begin with this name. When it is quiet, the people leave the assistant the
// time for some renewals.
func (s *simulation) run(name string, quiet bool) {
	s.t.Helper()
	session, scope := s.own()
	stop := make(chan struct{})
	var people, controllers sync.WaitGroup
	apart := 8 * time.Second
	if quiet {
		apart = 40 * time.Second
	}
	people.Go(func() { s.disturb(session, scope, apart, stop) })
	for c := range 3 {
		controllers.Go(func() {
			for n := range 12 {
				s.visit(session, scope, fmt.Sprintf("%s%d-%d", name, c, n))
				time.Sleep(s.pause(4 * time.Second))
			}
		})
	}
	controllers.Wait()
	close(stop)
	people.Wait()

	// Whatever happened: nobody is left, and the call is free.
	s.mu.Lock()
	s.calm = true
	s.mu.Unlock()
	time.Sleep(testTiming.Command + s.late)
	s.mu.Lock()
	s.server.mu.Lock()
	if left := s.server.of(s); len(left) > 0 {
		s.violation("left behind: %v", left)
	}
	s.server.mu.Unlock()
	s.mu.Unlock()
	s.visit(session, scope, name+"last")
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.started) == 0 || s.started[len(s.started)-1] != name+"last" {
		s.violation("the call is not free at the end")
	}
}

// simulateTwo runs one call with two owners that know nothing of each other, because the database lost a row. Each has its own record,
// and only the looks at the call keep their assistants apart. They are asked for an assistant at nearly the same moment, again and
// again. It returns the violations and what was seen.
func simulateTwo(t *testing.T, seed uint64, hidden time.Duration) ([]string, map[string]int) {
	t.Helper()
	server := newSimulatedServer(hidden)
	var owners [2]*simulation
	var running sync.WaitGroup
	for i := range owners {
		s := newSimulation(t, rand.NewPCG(seed, uint64(2+i)), testTiming.Settle, server)
		owners[i] = s
		session, scope := s.own()
		running.Go(func() {
			for n := range 10 {
				time.Sleep(s.pause(500 * time.Millisecond))
				s.visit(session, scope, fmt.Sprintf("owner %d: %d", i, n))
				time.Sleep(time.Until(time.Now().Truncate(time.Minute).Add(time.Minute))) // the next round begins for both
			}
		})
	}
	running.Wait()
	violations, seen := owners[0].result()
	others, saw := owners[1].result()
	for what, n := range saw {
		seen[what] += n
	}
	return append(violations, others...), seen
}

// TestNoSecondAssistantWhateverFails runs many calls in which everything can fail, and then the same calls with a media
// server that settles later than the record believes. The second part shows that the simulation finds a second assistant.
func TestNoSecondAssistantWhateverFails(t *testing.T) {
	t.Parallel()
	const calls = 100
	seen := map[string]int{}
	for seed := range uint64(calls) {
		synctest.Test(t, func(t *testing.T) {
			violations, saw := simulate(t, seed, testTiming.Settle).result()
			if len(violations) > 0 {
				t.Errorf("call %d: %q", seed, violations)
			}
			for what, n := range saw {
				seen[what] += n
			}
		})
	}
	t.Log(seen)
	for _, what := range []string{
		"assistant in the call", "removed", "frame", "stop", "the record fails", "the record hangs", "create refused",
		"create late", "create lost", "create without an answer", "attach late", "attach lost", "attach without an answer",
		"remove late", "remove lost", "remove without an answer", "a request that nobody can repeat",
		"renewed", "kept until it was gone", "keep gave up", "the context of keep ended", "a late timer",
		"the authority says no", "the authority fails", "the authority hangs", "the authority is late",
		"a look fails", "a look hangs",
	} {
		if seen[what] == 0 {
			t.Errorf("no call reached: %s", what)
		}
	}
	found := 0
	for seed := range uint64(calls) {
		synctest.Test(t, func(t *testing.T) {
			if violations, _ := simulate(t, seed, 10*testTiming.Settle).result(); len(violations) > 0 {
				found++
			}
		})
	}
	if found == 0 {
		t.Error("a media server that settles too late was not found")
	}
	t.Logf("%d of %d calls found the media server that settles too late", found, calls)
}

// TestNeverTwoAssistantsAreHeardWhenTheRecordIsLost runs many calls with two owners, and then the same calls with a media server that
// shows a new assistant too late. The second part shows that the simulation finds two assistants that are heard.
func TestNeverTwoAssistantsAreHeardWhenTheRecordIsLost(t *testing.T) {
	t.Parallel()
	const calls = 100
	seen := map[string]int{}
	for seed := range uint64(calls) {
		synctest.Test(t, func(t *testing.T) {
			violations, saw := simulateTwo(t, seed, 0)
			if len(violations) > 0 {
				t.Errorf("call %d: %q", seed, violations)
			}
			for what, n := range saw {
				seen[what] += n
			}
		})
	}
	t.Log(seen)
	for _, what := range []string{"assistant in the call", "refused next to another assistant", "frame", "a look fails", "a look hangs", "attach late"} {
		if seen[what] == 0 {
			t.Errorf("no call reached: %s", what)
		}
	}
	found := 0
	for seed := range uint64(calls) {
		synctest.Test(t, func(t *testing.T) {
			violations, _ := simulateTwo(t, seed, time.Second)
			if slices.ContainsFunc(violations, func(v string) bool { return strings.HasPrefix(v, "two assistants are heard") }) {
				found++
			}
		})
	}
	if found == 0 {
		t.Error("a media server that shows an assistant too late was not found")
	}
	t.Logf("%d of %d calls found the media server that shows an assistant too late", found, calls)
}
