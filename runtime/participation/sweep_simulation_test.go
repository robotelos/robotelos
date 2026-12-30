// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/participation"
)

var errSimulated = errors.New("simulated fault")

// simulated is one run in virtual time: owners that invite and die, two sweepers of which one dies too, people who invite again
// later, and calls whose rows vanish while the search for leftovers looks. The media server delays, loses and doubles commands, and the database fails and hangs.
type simulated struct {
	*world
	mu     sync.Mutex
	random *rand.Rand
	calm   bool // nothing fails any more
	dead   map[string]bool
	calls  map[string]participationstore.Key // of each resource
	owners map[participationstore.Key][]*Call
	audio  map[string][]voice.Transport // of each call, whatever the account
	seen   map[string]int
	// vanished are the calls whose rows were deleted while their assistant was live, as after a restore of the database.
	vanished map[participationstore.Key]bool
	// everStored is every resource name that was ever in a row, also in rows that vanished.
	everStored map[string]bool
}

func (s *simulated) chance(percent int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.calm && s.random.IntN(100) < percent
}

// upTo is a random time shorter than most.
func (s *simulated) upTo(most time.Duration) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Duration(s.random.Int64N(int64(max(most, 1))))
}

func (s *simulated) saw(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[what]++
}

// process is a name that everything below ctx carries, as the requests of one process do.
func (s *simulated) process(name string) context.Context {
	return context.WithValue(s.t.Context(), processName{}, name)
}

func nameOf(ctx context.Context) string { name, _ := ctx.Value(processName{}).(string); return name }

// dies ends a process without a warning: nothing more arrives from it. What it has sent goes on.
func (s *simulated) dies(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dead[name] = true
}

func (s *simulated) isDead(ctx context.Context) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dead[nameOf(ctx)]
}

// spared is the process of the call that nobody may touch: for it nothing fails.
const spared = "spared"

func (s *simulated) database(ctx context.Context, _ string) error {
	switch {
	case s.isDead(ctx):
		return errSimulated
	case nameOf(ctx) == spared:
		return nil
	case s.chance(4):
		s.saw("the database fails")
		return errSimulated
	case s.chance(3):
		s.saw("the database hangs")
		return hold(ctx)
	case s.chance(20):
		time.Sleep(s.upTo(300 * time.Millisecond))
	}
	return nil
}

// mediaServer keeps its promise: a create takes effect before the time to send it and the settle time have passed.
func (s *simulated) mediaServer(ctx context.Context, op, _ string) fate {
	if nameOf(ctx) == spared {
		return fate{}
	}
	before, bounded := ctx.Deadline()
	if !bounded {
		s.t.Errorf("%s has no limit", op)
	}
	most := time.Until(before) + s.store.timing.Settle - time.Millisecond
	switch {
	case s.isDead(ctx): // it never sent this
		return fate{lost: true}
	case s.chance(10):
		s.saw(op + " lost")
		return fate{lost: true}
	case s.chance(20):
		s.saw(op + " late")
		return fate{late: 1 + s.upTo(most)}
	case s.chance(11):
		s.saw(op + " without an answer")
		return fate{silent: true}
	case s.chance(12):
		s.saw(op + " twice")
		return fate{late: s.upTo(most / 2), again: 1 + s.upTo(most/2)}
	}
	return fate{}
}

// assistants wants at most one assistant of ours in each call. It runs under the lock of the media server.
func (s *simulated) assistants(present map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	there := map[participationstore.Key]string{}
	for resource, is := range present {
		key, ours := s.calls[resource]
		if !is || !ours || s.vanished[key] { // the assistant of a call that was set back stays until the search removes it
			continue
		}
		if other := there[key]; other != "" {
			s.t.Errorf("after %v two assistants are in %s: %s and %s", time.Since(s.started), key.Call, other, resource)
		}
		there[key] = resource
	}
}

// ear takes every frame that a guard lets pass.
type ear struct{ voice.Transport }

func (ear) Play([]int16) error { return nil }

// listen wants that at most one assistant is heard in each call, at each moment, also when two accounts are in it.
func (s *simulated) listen(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(50 * time.Millisecond):
		}
		now := time.Now()
		s.mu.Lock()
		for key, owners := range s.owners {
			heard := 0
			for _, c := range owners {
				if c.AudioAllowed(now) {
					heard++
				}
			}
			if heard > 1 {
				s.t.Errorf("after %v %d assistants are heard in %s", now.Sub(s.started), heard, key.Call)
			}
			s.seen["heard"] += heard
		}
		for call, assistants := range s.audio {
			frames := 0
			for _, audio := range assistants {
				if audio.Play(nil) == nil {
					frames++
				}
			}
			if frames > 1 {
				s.t.Errorf("after %v %d assistants speak in %s", now.Sub(s.started), frames, call)
			}
			s.seen["a frame"] += frames
		}
		s.mu.Unlock()
	}
}

// invites owns the call under the name of a process and brings an assistant in, as a session does. It gives up like a controller does.
func (s *simulated) invites(ctx context.Context, key participationstore.Key) (*Call, *participation.Activation) {
	config := testConfig(nameOf(ctx), s.provider, s.told, s.logs)
	config.Key = key
	call, err := own(ctx, config, s.store)
	if err != nil {
		return nil, nil
	}
	s.mu.Lock()
	s.owners[key] = append(s.owners[key], call)
	s.mu.Unlock()
	scope := testScope(key)
	session, err := participation.New(ctx, scope, call, "test", 24*time.Hour, 8) // nobody renews it here, so it outlasts the longest wait of a guest
	if err != nil {
		s.t.Error(err)
		return call, nil
	}
	a, _, err := session.Reserve(scope.Owner, participation.Request{
		ID: nameOf(ctx), Scope: scope, Grant: "grant-secret", ConsentRevision: consent(s.t, session, scope),
	})
	if err != nil {
		return call, nil
	}
	s.mu.Lock()
	s.calls[a.ResourceID()] = key
	s.mu.Unlock()
	limited, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if a.ConfirmAnnouncement() != nil || a.AllocateResource(limited, s.provider, s.provider.create) != nil {
		return call, nil
	}
	if _, err := a.AttachMedia(limited, key.Call, s.provider); err != nil { // both accounts of a call are in the same bridge
		if errors.Is(err, participation.ErrOtherAssistant) {
			s.saw("refused next to the assistant of another account")
		}
		return call, nil
	}
	s.mu.Lock()
	s.audio[key.Call] = append(s.audio[key.Call], a.GuardAudio(ear{}))
	s.mu.Unlock()
	s.saw("an assistant in the call")
	return call, a
}

// owner invites, and its process dies at a random moment of that or later.
func (s *simulated) owner(key participationstore.Key) {
	name := fmt.Sprintf("owner %s-%d", key.Call, len(key.Account))
	ctx, cancel := context.WithCancel(s.process(name))
	time.AfterFunc(s.upTo(15*time.Second), func() { s.dies(name); cancel() })
	s.invites(ctx, key)
	<-ctx.Done()
}

// guest invites again and again until the call takes an assistant, and then takes it out and gives the call back.
func (s *simulated) guest(key participationstore.Key) {
	time.Sleep(s.upTo(40 * time.Second))
	for n, give := 0, time.Now().Add(3*time.Hour); ; n++ {
		if time.Now().After(give) {
			s.t.Errorf("the guest of %s was not let in within 3 hours; the log: %s", key.Call, s.logs)
			return
		}
		ctx, cancel := context.WithCancel(s.process(fmt.Sprintf("guest %d", n)))
		call, a := s.invites(ctx, key)
		if a != nil {
			s.saw("invited again")
			time.Sleep(s.upTo(5 * time.Second))
			limited, stop := context.WithTimeout(ctx, time.Minute)
			err := a.Remove(limited, s.provider)
			if err == nil {
				err = call.Release(limited)
			}
			stop()
			if err == nil {
				cancel()
				return
			}
		}
		cancel() // what is left is for the sweep
		time.Sleep(time.Second + s.upTo(3*time.Second))
	}
}

// doomed owns a call, brings an assistant in, and then its rows vanish while the assistant is live, as after a restore of the
// database. Nothing but the search for leftovers knows the assistant afterwards.
func (s *simulated) doomed(key participationstore.Key) {
	name := "doomed " + key.Call
	ctx, cancel := context.WithCancel(s.process(name))
	defer cancel()
	call, a := s.invites(ctx, key)
	if call == nil || a == nil {
		return
	}
	time.Sleep(s.upTo(10 * time.Second))
	var rows []string
	live := false
	s.store.edit(func() {
		for _, r := range s.store.callOf(key).rows {
			rows = append(rows, r.Resource)
			live = live || r.State != participationstore.StateEnded && r.State != participationstore.StateWrittenOff && s.provider.has(r.Resource)
		}
		delete(s.store.calls, key)
	})
	s.mu.Lock()
	for _, resource := range rows {
		s.everStored[resource] = true
	}
	s.vanished[key] = true
	s.mu.Unlock()
	if live {
		s.saw("rows vanished while an assistant was live")
	}
	time.Sleep(s.upTo(10 * time.Second))
}

// watched is the media server of the search. It checks each removal against the database at the moment it is sent.
type watched struct {
	*provider
	s *simulated
}

func (m watched) Remove(ctx context.Context, id string) error {
	open := false
	m.s.store.edit(func() {
		for _, c := range m.s.store.calls {
			for _, r := range c.rows {
				open = open || r.Resource == id && r.State != participationstore.StateEnded && r.State != participationstore.StateWrittenOff
			}
		}
	})
	m.s.mu.Lock()
	vanished := m.s.everStored[id]
	m.s.mu.Unlock()
	switch {
	case open:
		m.s.t.Errorf("the search removes %s, which has an open row", id)
	case vanished:
		m.s.saw("removed by the search")
	default:
		// The media server keeps its promise, so the sweep never counts a resource as gone while it is present. Only the calls that were
		// set back have resources that nobody else removes.
		m.s.t.Errorf("the search removes %s of a call that was not set back, so the sweep counted it as gone too early", id)
	}
	return m.provider.Remove(ctx, id)
}

// leftovers lists the resources with our prefix that are present, except the one that nobody may touch.
func (s *simulated) leftovers(kept string) (names []string) {
	s.provider.mu.Lock()
	defer s.provider.mu.Unlock()
	for resource, is := range s.provider.present {
		if is && resource != kept && strings.HasPrefix(resource, "rbt-test-") {
			names = append(names, resource)
		}
	}
	return names
}

// settled reports whether every activation has ended and nobody owns a call but the one that is spared.
func (s *simulated) settled(live participationstore.Key) bool {
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	for key, c := range s.store.calls {
		if key != live && (c.running() || len(c.open()) > 0) {
			return false
		}
	}
	return true
}

func simulateSweep(t *testing.T, seed uint64) map[string]int {
	t.Helper()
	s := &simulated{
		random: rand.New(rand.NewPCG(seed, 1)), dead: map[string]bool{}, calls: map[string]participationstore.Key{},
		owners: map[participationstore.Key][]*Call{}, audio: map[string][]voice.Transport{}, seen: map[string]int{},
		vanished: map[participationstore.Key]bool{}, everStored: map[string]bool{},
	}
	virtual(t, func(w *world) {
		s.world, w.started = w, time.Now()
		w.provider.plan, w.provider.onCreate = s.mediaServer, s.assistants
		w.store.setBefore(s.database)
		w.store.setAfter(func(ctx context.Context, op string) error {
			if nameOf(ctx) != spared && op != "find" && s.chance(3) {
				s.saw("the answer of the database is lost")
				return errSimulated
			}
			return nil
		})
		w.provider.join(callNumber(0).Call, "person")
		w.provider.join(callNumber(1).Call, "person-rbt-test-1")
		w.provider.set("rbt-test2-other", true)

		live := callNumber(0)
		stopLive := make(chan struct{})
		var background, people sync.WaitGroup
		_, kept := s.invites(s.process(spared), live)
		if kept == nil {
			w.t.Fatal("the test did not prepare what it names")
		}
		background.Go(func() { s.listen(stopLive) })
		stopOne := w.sweep(s.process("sweeper one"), places(1+int(seed%4)))
		stopTwo := w.sweep(s.process("sweeper two"), places(2))
		_, stopSearch := w.search(s.process("search"), func(c *LeftoversConfig) { c.Media = watched{w.provider, s} })
		time.AfterFunc(s.upTo(40*time.Second), func() { s.dies("sweeper one") })
		for n := range 1 + int(seed%5) {
			key := callNumber(n/2 + 1)
			key.Account += []string{"", "-two"}[n%2] // the same call in two accounts
			people.Go(func() { s.owner(key) })
			people.Go(func() { s.guest(key) })
		}
		for n := range 1 + int(seed%3) {
			people.Go(func() { s.doomed(callNumber(20 + n)) })
		}
		people.Wait()
		s.mu.Lock()
		s.calm = true
		s.mu.Unlock()
		// The longest pause, an attempt and the lease of the last owner.
		for deadline := time.Now().Add(2 * time.Minute); !s.settled(live); time.Sleep(time.Second) {
			if time.Now().After(deadline) {
				w.t.Errorf("not everything has ended: %s", w.logs)
				break
			}
		}
		// The search needs two looks, about 10 s apart, after the last rows vanished.
		for deadline := time.Now().Add(time.Minute); len(s.leftovers(kept.ResourceID())) > 0; time.Sleep(time.Second) {
			if time.Now().After(deadline) {
				break
			}
		}
		time.Sleep(2 * requestLimit) // a removal can still be on its way
		synctest.Wait()

		// Only names that the database knows were touched, and what is live or not ours is still there.
		stored := map[string]bool{}
		w.store.edit(func() {
			for _, c := range w.store.calls {
				for _, r := range c.rows {
					stored[r.Resource] = true
				}
			}
		})
		s.mu.Lock()
		maps.Copy(stored, s.everStored)
		s.mu.Unlock()
		w.provider.mu.Lock()
		for _, c := range w.provider.journal {
			if c.op != "look" && c.op != "list" && !stored[c.id] || (c.op == "remove" && c.id == kept.ResourceID()) {
				w.t.Errorf("%s of %s", c.op, c.id)
			}
		}
		for resource, is := range w.provider.present {
			if wanted := resource == kept.ResourceID() || !strings.HasPrefix(resource, "rbt-test-"); is != wanted {
				w.t.Errorf("%s is present: %t", resource, is)
			}
		}
		w.provider.mu.Unlock()
		if kept.State() != participation.Active {
			w.t.Errorf("the assistant that nobody may touch is %s", kept.State())
		}
		close(stopLive)
		stopOne()
		stopTwo()
		stopSearch()
		background.Wait()
	})
	return s.seen
}

// TestNoSecondAssistantWhileTheSweepCleansUp runs many calls in which everything can fail, and calls whose rows vanish while their
// assistant is live. The search must remove those, and never an assistant with an open row. The goroutines share the random source, so
// a seed does not repeat a run exactly.
func TestNoSecondAssistantWhileTheSweepCleansUp(t *testing.T) {
	t.Parallel()
	const runs = 30
	seen := map[string]int{}
	for seed := range uint64(runs) {
		for what, n := range simulateSweep(t, seed) {
			seen[what] += n
		}
		if t.Failed() {
			t.Fatalf("in run %d", seed)
		}
	}
	t.Log(seen)
	for _, what := range []string{
		"an assistant in the call", "invited again", "heard", "a frame", "the database fails", "the database hangs",
		"the answer of the database is lost", "rows vanished while an assistant was live", "removed by the search", "refused next to the assistant of another account",
		"look lost", "look late", "look without an answer", "look twice",
		"create lost", "create late", "create without an answer", "create twice",
		"remove lost", "remove late", "remove without an answer", "remove twice",
		"exists lost", "exists late", "exists without an answer", "exists twice",
	} {
		if seen[what] == 0 {
			t.Errorf("no run reached: %s", what)
		}
	}
}
