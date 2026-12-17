// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// simulation is one call in which everything goes wrong at random times: a media server whose requests take effect late
// or lose their answer, a record that fails, hangs or loses its answer, people who change their mind, and a controller
// that stops, removes and asks again. It judges from outside: by the resources of the media server and the frames on its
// transports. Nothing of the package is asked whether it was right.
type simulation struct {
	t      *testing.T
	late   time.Duration // how long after its time to be sent a command can take effect
	record *spyRecord

	mu         sync.Mutex
	random     *rand.Rand
	calm       bool            // no new faults
	present    map[string]bool // the resources of the media server
	attached   map[string]bool
	started    []string        // activations, in the order of their requests
	closed     map[string]bool // activations that were stopped, or lost a consent, at a moment that has passed
	violations []string
	seen       map[string]int // what happened, to show that the simulation reaches it
}

var errSimulated = errors.New("simulated fault")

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
		s.present[id] = true
		if len(s.present) > 1 {
			s.violation("two assistants exist: %v", s.present)
		}
	})
}

type simulatedRefusal struct{ error }

func (simulatedRefusal) NotCreated() bool { return true }

func (s *simulation) Attach(ctx context.Context, _, id string) error {
	return s.request(ctx, "attach", func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.present[id] {
			s.attached[id] = true
		}
	})
}

func (s *simulation) Remove(ctx context.Context, id string) error {
	return s.request(ctx, "remove", func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.present, id)
		delete(s.attached, id)
	})
}

func (s *simulation) Exists(_ context.Context, id string) (bool, error) {
	if s.chance(10) {
		return false, errSimulated
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.present[id], nil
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
	if l.s.closed[l.id] {
		l.s.violation("a frame passed after the end of %s", l.id)
	}
	return nil
}

// close notes that no frame may pass any more. The caller has just ended the activation.
func (s *simulation) close(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed[id] = true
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
			if _, err := a.AttachMedia(s.t.Context(), "bridge", s); err == nil {
				s.saw("assistant in the call")
				time.Sleep(s.pause(3 * time.Second))
			}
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

// disturb takes back a consent, or the lease of the owner, at random times.
func (s *simulation) disturb(session *Session, scope Scope, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			s.record.silent.Store(false)
			return
		case <-time.After(200*time.Millisecond + s.pause(8*time.Second)):
		}
		if s.chance(30) {
			s.record.silent.Store(true)
			time.Sleep(s.pause(100 * time.Millisecond))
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

// simulate runs one call with three controllers. late is the time after which the media server really is settled; the
// record believes testTiming.
func simulate(t *testing.T, seed uint64, late time.Duration) *simulation {
	t.Helper()
	s := &simulation{
		t: t, late: late, random: rand.New(rand.NewPCG(seed, 1)), record: &spyRecord{Memory: newMemory(t), journal: &journal{}},
		present: map[string]bool{}, attached: map[string]bool{}, closed: map[string]bool{}, seen: map[string]int{},
	}
	s.record.before, s.record.after = s.fault, s.fault
	scope := binding()
	session, err := New(t.Context(), scope, s.record, "lab", 20*time.Second, 1000)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var people, controllers sync.WaitGroup
	people.Go(func() { s.disturb(session, scope, stop) })
	for c := range 3 {
		controllers.Go(func() {
			for n := range 12 {
				s.visit(session, scope, fmt.Sprintf("%d-%d", c, n))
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
	time.Sleep(testTiming.Command + late)
	s.mu.Lock()
	if len(s.present) > 0 {
		s.violation("left behind: %v", s.present)
	}
	s.mu.Unlock()
	s.visit(session, scope, "last")
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.started) == 0 || s.started[len(s.started)-1] != "last" {
		s.violation("the call is not free at the end")
	}
	return s
}

// TestNoSecondAssistantWhateverFails runs many calls in which everything can fail, and then the same calls with a media
// server that settles later than the record believes. The second part shows that the simulation finds a second assistant.
func TestNoSecondAssistantWhateverFails(t *testing.T) {
	t.Parallel()
	const calls = 100
	seen := map[string]int{}
	for seed := range uint64(calls) {
		synctest.Test(t, func(t *testing.T) {
			s := simulate(t, seed, testTiming.Settle)
			if len(s.violations) > 0 {
				t.Errorf("call %d: %q", seed, s.violations)
			}
			for what, n := range s.seen {
				seen[what] += n
			}
		})
	}
	t.Log(seen)
	for _, what := range []string{
		"assistant in the call", "removed", "frame", "stop", "the record fails", "the record hangs", "create refused",
		"create late", "create lost", "create without an answer", "attach late", "attach lost", "attach without an answer",
		"remove late", "remove lost", "remove without an answer", "a request that nobody can repeat",
	} {
		if seen[what] == 0 {
			t.Errorf("no call reached: %s", what)
		}
	}
	found := 0
	for seed := range uint64(calls) {
		synctest.Test(t, func(t *testing.T) {
			if len(simulate(t, seed, 10*testTiming.Settle).violations) > 0 {
				found++
			}
		})
	}
	if found == 0 {
		t.Error("a media server that settles too late was not found")
	}
	t.Logf("%d of %d calls found the media server that settles too late", found, calls)
}
