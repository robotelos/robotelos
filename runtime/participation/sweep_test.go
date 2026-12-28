// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

// sweepConfig has the lab values of the design. The lease, the command and the settle time of the store in memory are those of the lab.
func sweepConfig(p *provider, l *logs) SweepConfig {
	return SweepConfig{
		Owner: "sweeper", Installation: "test", Provider: "media", Inventory: p, Renew: 2 * time.Second, Every: time.Second, Parallel: 8,
		Attempt: 20 * time.Second, RetryFirst: time.Second, RetryMost: 30 * time.Second, Metrics: &metricsRecorder{},
		Log: slog.New(slog.NewTextHandler(l, nil)),
	}
}

// sweep starts a sweeper. stop ends its context and wants that Run returns in the time of two requests.
func (w *world) sweep(ctx context.Context, changes ...func(*SweepConfig)) (stop func()) {
	w.t.Helper()
	if w.started.IsZero() {
		w.started = time.Now()
	}
	config := sweepConfig(w.provider, w.logs)
	config.Metrics = w.metrics
	for _, change := range changes {
		change(&config)
	}
	sweeper, err := newSweeper(config, w.store, w.store, rand.New(rand.NewPCG(1, 2)))
	if err != nil {
		w.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	ran := make(chan error, 1)
	go func() { ran <- sweeper.Run(ctx) }()
	synctest.Wait()
	return func() {
		w.t.Helper()
		cancel()
		select {
		case err := <-ran:
			w.ok("run", err)
		case <-time.After(2*requestLimit + time.Second):
			w.t.Fatal("Run does not return after the end of its context")
		}
	}
}

func places(n int) func(*SweepConfig) { return func(c *SweepConfig) { c.Parallel = n } }

func callNumber(n int) participationstore.Key {
	return participationstore.Key{Account: testKey.Account, Call: fmt.Sprintf("call-0000000000-%03d", n), Generation: 1}
}

// leave is a call whose owner stopped with an active assistant that settles after this time.
func (w *world) leave(key participationstore.Key, settles time.Duration) (resource string) {
	resource = fmt.Sprintf("rbt-test-%s-%d", key.Call, len(key.Account))
	w.store.edit(func() {
		c := w.store.callOf(key)
		c.owner, c.epoch, c.leaseUntil = "earlier", 1, time.Now().Add(-time.Second)
		c.rows = append(c.rows, &row{
			created: time.Now(),
			ID:      "old", OwnerEpoch: 1, Provider: "media", Resource: resource, State: participationstore.StateActive,
			Wanted: participationstore.Present, Observed: participationstore.Present, PermissionUntil: time.Now().Add(time.Hour),
			SettleAfter: time.Now().Add(settles),
		})
	})
	w.provider.set(resource, true)
	return resource
}

// onlyReserved takes back that a command was begun for the one that was left.
func (w *world) onlyReserved() {
	w.store.edit(func() {
		r := w.store.rows[0]
		r.State, r.Observed, r.SettleAfter = participationstore.StateReserved, participationstore.None, time.Time{}
	})
}

// left is what is stored of a call.
func (w *world) left(key participationstore.Key) (owner string, r row) {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	c := w.store.callOf(key)
	return c.owner, *c.rows[0]
}

// cleaned wants that the activation has ended, that its assistant is gone, and that nobody owns the call.
func (w *world) cleaned(key participationstore.Key) {
	w.t.Helper()
	owner, r := w.left(key)
	if r.State != participationstore.StateEnded || owner != "" || w.provider.has(r.Resource) {
		w.t.Fatalf("after %v the activation is %s, the owner of the call is %q and the assistant is in the call: %t; the log: %s",
			time.Since(w.started), r.State, owner, w.provider.has(r.Resource), w.logs)
	}
}

func (w *world) isClosing(key participationstore.Key) {
	w.t.Helper()
	if _, r := w.left(key); r.State != participationstore.StateClosing {
		w.t.Fatalf("after %v the activation is %s, want closing", time.Since(w.started), r.State)
	}
}

// onlyAsked wants that the media server was asked for nothing but these resources.
func (w *world) onlyAsked(resources ...string) {
	w.t.Helper()
	for _, c := range w.provider.asked("") {
		if !slices.Contains(resources, c.id) {
			w.t.Errorf("%s of %s: it belongs to somebody else", c.op, c.id)
		}
	}
}

func (w *world) stepsSoFar() []string {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	return slices.Clone(w.store.steps)
}

func (w *world) claimsAt() (at []time.Duration) {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	for _, c := range w.store.claims {
		at = append(at, c.Sub(w.started))
	}
	return at
}

type plan = func(ctx context.Context, op, id string) fate

// firstOnly gives the first n commands with this name this fate, and leaves the others to next.
func firstOnly(n int, op string, f fate, next plan) plan {
	var mu sync.Mutex
	return func(ctx context.Context, asked, id string) fate {
		mu.Lock()
		defer mu.Unlock()
		if asked == op && n > 0 {
			n--
			return f
		}
		if next != nil {
			return next(ctx, asked, id)
		}
		return fate{}
	}
}

func nothingArrives(context.Context, string, string) fate { return fate{lost: true} }

func hold(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }

func TestASweeperNeedsACompleteConfiguration(t *testing.T) {
	virtual(t, func(w *world) {
		good := sweepConfig(w.provider, w.logs)
		random := rand.New(rand.NewPCG(1, 2))
		longest := good
		longest.Owner = strings.Repeat("é", 101)
		for name, config := range map[string]SweepConfig{"the lab values": good, "the longest owner": longest} {
			if _, err := newSweeper(config, w.store, w.store, random); err != nil {
				w.t.Fatalf("%s: %v", name, err)
			}
		}
		for name, change := range map[string]func(*SweepConfig){
			"no installation":            func(c *SweepConfig) { c.Installation = "" },
			"installation with dash":     func(c *SweepConfig) { c.Installation = "te-st" },
			"no owner":                   func(c *SweepConfig) { c.Owner = "" },
			"an owner that is too long":  func(c *SweepConfig) { c.Owner = strings.Repeat("o", 102) },
			"no provider":                func(c *SweepConfig) { c.Provider = "" },
			"a long provider":            func(c *SweepConfig) { c.Provider = strings.Repeat("p", 65) },
			"an owner that is no text":   func(c *SweepConfig) { c.Owner = "a\xff" },
			"an owner with a NUL":        func(c *SweepConfig) { c.Owner = "a\x00b" },
			"a provider that is no text": func(c *SweepConfig) { c.Provider = "a\xff" },
			"a provider with a NUL":      func(c *SweepConfig) { c.Provider = "a\x00b" },
			"no inventory":               func(c *SweepConfig) { c.Inventory = nil },
			"no time to renew":           func(c *SweepConfig) { c.Renew = 0 },
			"no time between two looks":  func(c *SweepConfig) { c.Every = 0 },
			"nothing at once":            func(c *SweepConfig) { c.Parallel = 0 },
			"more than the finder finds": func(c *SweepConfig) { c.Parallel = participationstore.MostStranded + 1 },
			// The store waits up to 11 s after a restore, and one request takes up to 5 s.
			"an attempt that a restore outlasts": func(c *SweepConfig) { c.Attempt = 16 * time.Second },
			"no first pause":                     func(c *SweepConfig) { c.RetryFirst = 0 },
			"the first pause is the longest":     func(c *SweepConfig) { c.RetryMost = c.RetryFirst - 1 },
			"a pause that the tables refuse":     func(c *SweepConfig) { c.RetryMost = time.Hour + 1 },
			"no log":                             func(c *SweepConfig) { c.Log = nil },
			"no metrics":                         func(c *SweepConfig) { c.Metrics = nil },
		} {
			bad := good
			change(&bad)
			if s, err := newSweeper(bad, w.store, w.store, random); s != nil || err == nil {
				w.t.Errorf("%s was accepted", name)
			}
		}
		noStore, noFinder := good, good
		noStore.Finder, noFinder.Store = &participationstore.Finder{}, &participationstore.Store{}
		for name, bad := range map[string]SweepConfig{"no store": noStore, "no finder": noFinder} {
			if s, err := NewSweeper(bad); s != nil || !errors.Is(err, participationstore.ErrInvalid) {
				w.t.Errorf("%s: %v", name, err)
			}
		}
	})
}

func TestASweeperRunsOnce(t *testing.T) {
	virtual(t, func(w *world) {
		s, err := newSweeper(sweepConfig(w.provider, w.logs), w.store, w.store, rand.New(rand.NewPCG(1, 2)))
		w.ok("new sweeper", err)
		ctx, cancel := context.WithCancel(w.t.Context())
		cancel()
		w.ok("run", s.Run(ctx))
		if err := s.Run(ctx); !errors.Is(err, participationstore.ErrInvalid) {
			w.t.Fatalf("the second run: %v", err)
		}
	})
}

// Nobody invites and nobody owns the call. The assistant settles at second 3.
func TestAStrandedCallIsCleanedUpAndGivenBack(t *testing.T) {
	for name, c := range map[string]struct {
		plan plan
		by   time.Duration
	}{
		"nothing fails":                        {nil, 3 * time.Second},
		"the removal is late":                  {firstOnly(1, "remove", fate{late: 2 * time.Second}, nil), 3 * time.Second},
		"the removal is later than its caller": {firstOnly(1, "remove", fate{late: 7 * time.Second}, nil), 6 * time.Second},
		"the removal is lost":                  {firstOnly(1, "remove", fate{lost: true}, nil), 6 * time.Second},
		"two removals are lost":                {firstOnly(2, "remove", fate{lost: true}, nil), 12 * time.Second},
		"the answer to the removal is lost":    {firstOnly(1, "remove", fate{silent: true}, nil), 6 * time.Second},
		"the removal takes effect twice":       {firstOnly(1, "remove", fate{again: 4 * time.Second}, nil), 3 * time.Second},
		"the look is late":                     {firstOnly(1, "exists", fate{late: 4 * time.Second}, nil), 7 * time.Second},
		"the look is lost":                     {firstOnly(1, "exists", fate{lost: true}, nil), 10 * time.Second},
		"the answer to the look is lost":       {firstOnly(1, "exists", fate{silent: true}, nil), 10 * time.Second},
		"the look is doubled":                  {firstOnly(1, "exists", fate{again: time.Second}, nil), 3 * time.Second},
		"the first answers are lost": {
			firstOnly(2, "remove", fate{silent: true}, firstOnly(1, "exists", fate{silent: true}, nil)), 18 * time.Second,
		},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.provider.set("person", true)
				w.provider.set("rbt-test-other", true)
				resource := w.leave(testKey, 3*time.Second)
				w.provider.plan = c.plan
				stop := w.sweep(w.t.Context())
				w.at(3*time.Second - 1)
				w.isClosing(testKey) // an absence proves nothing yet
				w.at(c.by)
				w.cleaned(testKey)
				w.onlyAsked(resource)
				if !w.provider.has("person") || !w.provider.has("rbt-test-other") {
					w.t.Error("somebody else is gone")
				}
				if _, r := w.left(testKey); r.checks != 1 {
					w.t.Errorf("%d checks, want one", r.checks)
				}
				w.at(time.Minute)
				if claims := w.claimsAt(); len(claims) != 1 {
					w.t.Errorf("claims at %v, want one", claims)
				}
				stop()
			})
		})
	}
}

// Nothing was ever asked of the media server for it, so there is nothing to wait for and nothing to look at.
func TestAnActivationThatWasOnlyReservedEndsAtOnce(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.onlyReserved()
		stop := w.sweep(w.t.Context())
		w.cleaned(testKey)
		if len(w.provider.asked("exists")) != 0 {
			w.t.Error("the media server was asked for a proof")
		}
		stop()
	})
}

// The create of the dead owner was still on its way. It takes effect before the settle time, as the settle time promises.
func TestACreateThatComesBeforeTheSettleTimeIsRemoved(t *testing.T) {
	for name, f := range map[string]fate{"late": {late: 2 * time.Second}, "twice": {again: 2900 * time.Millisecond}} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				resource := w.leave(testKey, 3*time.Second)
				w.provider.set(resource, false)
				w.provider.plan = firstOnly(1, "create", f, nil)
				dead, dies := context.WithCancel(w.t.Context())
				dies()
				_ = w.provider.create(dead, resource)
				stop := w.sweep(w.t.Context())
				w.at(2950 * time.Millisecond)
				w.isClosing(testKey)
				if !w.provider.has(resource) {
					w.t.Fatal("the test did not prepare what it names")
				}
				w.at(4 * time.Second)
				w.cleaned(testKey)
				stop()
			})
		})
	}
}

// The settle time of this media server is wrong: the create takes effect after it. The sweep does not see that. What stays is silent,
// because the gate of its owner has closed. Only a sweep that lists the resources by their prefix finds it, and that is not built.
func TestACreateThatComesAfterTheSettleTimeStaysSilent(t *testing.T) {
	virtual(t, func(w *world) {
		ctx, dies := context.WithCancel(w.t.Context())
		w.own(ctx)
		w.active("one")
		dead := w.call
		w.provider.set("rbt-test-one", false)
		time.AfterFunc(12*time.Second, func() { w.provider.set("rbt-test-one", true) }) // it settles at second 10
		dies()
		stop := w.sweep(w.t.Context())
		w.at(11 * time.Second)
		w.state("one", "ended absent")
		w.own(w.t.Context()) // the next seconds count from here
		w.active("two")
		w.at(2 * time.Second)
		if !w.provider.has("rbt-test-one") {
			w.t.Fatal("the test did not prepare what it names")
		}
		for second := 3; second < 60; second++ {
			w.at(time.Duration(second) * time.Second)
			if dead.AudioAllowed(time.Now()) || !w.call.AudioAllowed(time.Now()) {
				w.t.Fatal("the second assistant is not the only one that is heard")
			}
		}
		if !w.provider.has("rbt-test-one") {
			w.t.Error("the late resource was removed: the design says that it stays")
		}
		stop()
	})
}

// A try takes 20 s, and the pause starts at its end. The lease of the try runs up to 6 s longer, which stretches the first pauses. A
// look comes up to 1.1 s after the call is due.
func TestAMediaServerThatDoesNotAnswerIsAskedForEverWithGrowingPauses(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.provider.plan = nothingArrives
		stop := w.sweep(w.t.Context())
		w.at(30 * time.Minute)
		w.isClosing(testKey)
		claims := w.claimsAt()
		if len(claims) < 33 {
			w.t.Fatalf("%d tries in half an hour: the sweep gave up", len(claims))
		}
		for i := range claims[1:] {
			want := min(30*time.Second, time.Second<<min(i, 10))
			got := claims[i+1] - claims[i] - 20*time.Second
			if got < want || got > max(want, 6*time.Second)+1100*time.Millisecond {
				w.t.Errorf("pause %d is %v, want %v", i+1, got, want)
			}
		}
		// The media server comes back while the call waits. Then it is clean after the longest pause.
		for len(w.claimsAt()) == len(claims) {
			time.Sleep(time.Second)
		}
		time.Sleep(21 * time.Second)
		w.provider.mu.Lock()
		w.provider.plan = nil
		w.provider.mu.Unlock()
		w.isClosing(testKey)
		time.Sleep(31 * time.Second)
		synctest.Wait()
		w.cleaned(testKey)
		stop()
	})
}

// The pause is stored while the media server has not answered: a sweeper that dies in the middle has written it.
func TestATryIsCountedBeforeTheMediaServerAnswers(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.provider.plan = nothingArrives
		stop := w.sweep(w.t.Context())
		if _, r := w.left(testKey); r.checks != 1 || !r.nextCheck.Equal(w.started.Add(time.Second)) {
			w.t.Errorf("%d checks, the next one after %v", r.checks, r.nextCheck.Sub(w.started))
		}
		stop()
	})
}

// late is a hook: the operation reaches the database so long after it was asked, whatever its context says.
func late(lateOp string, by time.Duration) hook {
	return func(_ context.Context, op string) error {
		if op == lateOp {
			time.Sleep(by)
		}
		return nil
	}
}

// The database is slow with the count of the try. Until it has answered, the cleanup does not begin, so every try is counted, also one
// that has nothing to wait for.
func TestNothingIsRemovedBeforeTheTryIsCounted(t *testing.T) {
	for name, reserved := range map[string]bool{"an active assistant": false, "only reserved": true} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.leave(testKey, 0)
				if reserved {
					w.onlyReserved()
				}
				w.store.setBefore(late("start check", 2*time.Second))
				stop := w.sweep(w.t.Context())
				w.at(2*time.Second - 1)
				if claims := w.claimsAt(); len(claims) != 1 {
					w.t.Fatalf("claims at %v: the test did not prepare what it names", claims)
				}
				w.onlyAsked()
				w.isClosing(testKey)
				w.at(2 * time.Second)
				w.cleaned(testKey)
				if _, r := w.left(testKey); r.checks != 1 {
					w.t.Errorf("%d checks, want one", r.checks)
				}
				stop()
			})
		})
	}
}

// The lease is good for 5 s. A count without an answer takes half of them, so the cleanup and the first renewal are in time.
func TestACountWithoutAnAnswerLeavesTimeForTheCleanup(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 4*time.Second)
		w.store.setBefore(hangs("start check"))
		stop := w.sweep(w.t.Context())
		w.at(2500*time.Millisecond - 1)
		w.onlyAsked()
		w.at(2500 * time.Millisecond)
		if n := len(w.provider.asked("remove")); n != 1 {
			w.t.Errorf("%d removals after the count was given up, want one", n)
		}
		w.at(4 * time.Second)
		w.cleaned(testKey)
		if claims := w.claimsAt(); len(claims) != 1 {
			w.t.Errorf("claims at %v, want one", claims)
		}
		if n := strings.Count(w.logs.String(), "has not stored its next try"); n != 1 {
			w.t.Errorf("the count that failed was logged %d times: %s", n, w.logs)
		}
		stop()
	})
}

// The process is frozen while it counts the try. When it goes on, its lease has ended, and nothing is removed under it.
func TestACountThatOutlastsTheLeaseRemovesNothing(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.store.setBefore(late("start check", 5*time.Second)) // the lease less its margin
		stop := w.sweep(w.t.Context())
		w.at(5 * time.Second)
		w.store.setBefore(nil)
		w.onlyAsked()
		w.isClosing(testKey)
		w.at(8 * time.Second) // the lease in the database ends at second 6
		w.cleaned(testKey)
		if claims := w.claimsAt(); len(claims) != 2 {
			w.t.Errorf("claims at %v, want two", claims)
		}
		stop()
	})
}

// The process ends while it counts the try. Nothing is begun any more.
func TestTheEndOfTheContextDuringTheCountRemovesNothing(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.store.setBefore(hangs("start check"))
		stop := w.sweep(w.t.Context())
		w.at(time.Second)
		stop()
		w.onlyAsked()
		w.isClosing(testKey)
	})
}

// The answer of the finder is old: another sweeper has cleaned the call up and given it back before this one claims it. The claim finds
// nothing open, so it only raises the epoch.
func TestAClaimAfterAnotherSweeperHasCleanedUpFindsNothing(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.store.setBefore(func(ctx context.Context, op string) error {
			if op == "claim" && nameOf(ctx) == "late" {
				time.Sleep(time.Second)
			}
			return nil
		})
		stopLate := w.sweep(context.WithValue(w.t.Context(), processName{}, "late"))
		stop := w.sweep(w.t.Context())
		w.cleaned(testKey)
		_, before := w.left(testKey)
		asked := len(w.provider.asked(""))
		if claims := w.claimsAt(); len(claims) != 1 || asked == 0 {
			w.t.Fatalf("claims at %v and %d commands: the test did not prepare what it names", claims, asked)
		}
		w.at(20 * time.Second)
		stop()
		stopLate()
		if claims := w.claimsAt(); w.store.epoch != 3 || len(claims) != 2 {
			w.t.Fatalf("epoch %d, claims at %v: the test did not prepare what it names", w.store.epoch, claims)
		}
		w.cleaned(testKey)
		if n := len(w.provider.asked("")); n != asked {
			w.t.Errorf("%d commands after the call was clean", n-asked)
		}
		if _, after := w.left(testKey); after != before {
			w.t.Errorf("the activation was changed from %+v to %+v", before, after)
		}
	})
}

// There are 21 calls and places for four, and the media server never answers for one call. Nobody waits for the next look.
func TestOneHangingCallDoesNotStopTheOthers(t *testing.T) {
	virtual(t, func(w *world) {
		hanging := w.leave(callNumber(0), 0)
		for n := range 20 {
			w.leave(callNumber(n+1), 0)
		}
		w.provider.plan = func(_ context.Context, _, id string) fate { return fate{lost: id == hanging} }
		var mu sync.Mutex
		running, most := 0, 0
		count := func(by int) {
			mu.Lock()
			defer mu.Unlock()
			running += by
			most = max(most, running)
		}
		w.provider.onRemove = func(context.Context) error {
			count(1)
			time.Sleep(10 * time.Millisecond)
			count(-1)
			return nil
		}
		stop := w.sweep(w.t.Context(), places(4))
		w.at(800 * time.Millisecond) // the next look by time comes after 900 ms
		for n := range 20 {
			w.cleaned(callNumber(n + 1))
		}
		w.isClosing(callNumber(0))
		if most != 4 {
			w.t.Errorf("%d at once, want 4", most)
		}
		if claims := w.claimsAt(); len(claims) != 21 {
			w.t.Errorf("%d claims for 21 calls", len(claims))
		}
		stop()
	})
}

func TestTheSweepLeavesWhatIsNotItsOwn(t *testing.T) {
	virtual(t, func(w *world) {
		w.provider.set("person", true)
		live, otherInstallation, otherServer := callNumber(1), callNumber(2), callNumber(3)
		for _, key := range []participationstore.Key{live, otherInstallation, otherServer} {
			w.leave(key, 0)
		}
		w.store.edit(func() {
			w.store.calls[live].leaseUntil = time.Now().Add(time.Hour)
			w.store.calls[otherInstallation].rows[0].Resource = "rbt-test2-one"
			w.store.calls[otherServer].rows[0].Provider = "elsewhere"
		})
		stop := w.sweep(w.t.Context())
		w.at(time.Minute)
		w.onlyAsked()
		if claims := w.claimsAt(); len(claims) != 0 {
			w.t.Errorf("claims at %v", claims)
		}
		stop()
	})
}

func TestTheSameCallInTwoAccountsIsCleanedUpInEach(t *testing.T) {
	virtual(t, func(w *world) {
		other := testKey
		other.Account = "account-secret-two"
		one, two := w.leave(testKey, 0), w.leave(other, 3*time.Second)
		stop := w.sweep(w.t.Context())
		w.at(2 * time.Second)
		w.cleaned(testKey)
		w.isClosing(other)
		w.at(3 * time.Second)
		w.cleaned(other)
		w.onlyAsked(one, two)
		stop()
	})
}

// Every claim fails, and more calls wait than there are places. Nothing got better, so the next look waits for its time.
func TestFailingClaimsDoNotHurryTheSweep(t *testing.T) {
	virtual(t, func(w *world) {
		for n := range 100 {
			w.leave(callNumber(n), 0)
		}
		var mu sync.Mutex
		tries := map[participationstore.Key][]time.Time{}
		w.store.beforeCall = func(_ context.Context, key participationstore.Key, op string) error {
			if op != "claim" {
				return nil
			}
			mu.Lock()
			defer mu.Unlock()
			tries[key] = append(tries[key], time.Now())
			return errDatabase
		}
		stop := w.sweep(w.t.Context())
		w.at(time.Minute)
		looks, claims := w.store.count("find"), 0
		if looks < 54 || looks > 68 {
			w.t.Errorf("%d looks in a minute, want one each second", looks)
		}
		mu.Lock()
		defer mu.Unlock()
		for key, at := range tries {
			claims += len(at)
			for i := range at[1:] {
				if pause := at[i+1].Sub(at[i]); pause < time.Second {
					w.t.Errorf("%s was tried again after %v", key.Call, pause)
				}
			}
		}
		if claims == 0 || claims > 8*looks { // the goroutines of the sweep do not run before stop
			w.t.Errorf("%d claims for %d looks and 8 places", claims, looks)
		}
		stop()
	})
}

// The calls at the head of the list cannot be claimed, and they are as many as there are places.
func TestFailingCallsDoNotStarveTheOthers(t *testing.T) {
	virtual(t, func(w *world) {
		for n := range 4 {
			w.leave(callNumber(n), 0)
		}
		last := callNumber(4)
		w.leave(last, 0)
		w.store.beforeCall = func(_ context.Context, key participationstore.Key, op string) error {
			if op == "claim" && key != last {
				return errDatabase
			}
			return nil
		}
		stop := w.sweep(w.t.Context(), places(4), func(c *SweepConfig) { c.RetryFirst = 5 * time.Second })
		w.at(3 * time.Second)
		w.cleaned(last)
		stop()
	})
}

// unclaimable makes every claim fail but the one of this call, and returns the times of the claims that failed.
func (w *world) unclaimable(but participationstore.Key) (failed func() []time.Duration) {
	var mu sync.Mutex
	var at []time.Duration
	begin := time.Now()
	w.store.beforeCall = func(_ context.Context, key participationstore.Key, op string) error {
		if op != "claim" || key == but {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		at = append(at, time.Since(begin))
		return errDatabase
	}
	return func() []time.Duration {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(at)
	}
}

// There are five times as many calls that nobody can claim as there are places, and all of them are older. The pause of each one
// grows, so they leave places free.
func TestManyFailingCallsDoNotStarveAYoungerOne(t *testing.T) {
	virtual(t, func(w *world) {
		for n := range 40 {
			w.leave(callNumber(n), 0)
		}
		time.Sleep(time.Second)
		last := callNumber(40)
		w.leave(last, 0)
		failed := w.unclaimable(last)
		stop := w.sweep(w.t.Context())
		w.at(30 * time.Second)
		w.cleaned(last)
		w.at(10 * time.Minute)
		stop()
		if looks := w.store.count("find"); looks < 540 || looks > 670 {
			w.t.Errorf("%d looks in ten minutes, want one each second", looks)
		}
		claims := failed()
		each, late := map[int]int{}, 0
		for _, at := range claims {
			each[int(at.Seconds())]++
			if at > 5*time.Minute {
				late++
			}
		}
		for second, n := range each {
			if n > 2*8 { // two looks can come in one second
				w.t.Errorf("%d claims in second %d", n, second)
			}
		}
		// Each of the 40 is tried every 30 s and a look later, for ever.
		if late < 40*300/32 || late > 40*300/30+40 {
			w.t.Errorf("%d claims in the last five minutes", late)
		}
	})
}

// How many failing calls leave a place for a younger one depends on the time of a claim that fails. With the lab values it is about 240
// when it fails at once, and about 50 when it gets no answer for 5 s. Beyond that the younger call has to be lucky.
func TestHowLongFailingClaimsDelayAYoungerCall(t *testing.T) {
	for name, c := range map[string]struct {
		failing int
		hangs   bool
		within  time.Duration
	}{
		"200 that fail at once":     {200, false, 3 * time.Second},
		"40 without an answer":      {40, true, 3 * time.Second},
		"100 without an answer":     {100, true, 10 * time.Minute},
		"400 that fail at once too": {400, false, 10 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				for n := range c.failing {
					w.leave(callNumber(n), 0)
				}
				last := callNumber(c.failing)
				w.store.beforeCall = func(ctx context.Context, key participationstore.Key, op string) error {
					if op != "claim" || key == last {
						return nil
					}
					if c.hangs {
						<-ctx.Done()
					}
					return errDatabase
				}
				stop := w.sweep(w.t.Context())
				w.at(5 * time.Minute) // the pauses have grown
				w.leave(last, 0)
				w.at(5*time.Minute + c.within)
				w.cleaned(last)
				stop()
			})
		})
	}
}

// The pauses are over before the next look, so the old calls want every place again each time. Only the random order lets the younger
// one have a place.
func TestTheOrderOfTheFinderDoesNotDecideWhoIsTried(t *testing.T) {
	virtual(t, func(w *world) {
		for n := range 40 {
			w.leave(callNumber(n), 0)
		}
		time.Sleep(time.Second)
		last := callNumber(40)
		w.leave(last, 0)
		w.unclaimable(last)
		stop := w.sweep(w.t.Context(), func(c *SweepConfig) { c.RetryFirst, c.RetryMost = 500*time.Millisecond, 500*time.Millisecond })
		w.at(2 * time.Minute)
		w.cleaned(last)
		stop()
	})
}

// failing is the schedule for one call whose claims fail, with the pauses of the lab.
func failing() (*round, participationstore.Key) {
	s := &Sweeper{config: SweepConfig{RetryFirst: time.Second, RetryMost: 30 * time.Second}}
	return &round{Sweeper: s, visiting: map[participationstore.Key]struct{}{}, held: map[participationstore.Key]heldBack{}}, testKey
}

func TestTheHoldOfACallGrowsUntilItIsClaimedOrNotFoundAnyMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, key := failing()
		wants := func(what string, seconds ...int) {
			t.Helper()
			for _, s := range seconds {
				r.note(event{key: key, ended: true, holdBack: true})
				if got := time.Until(r.held[key].until); got != time.Duration(s)*time.Second {
					t.Errorf("%s: held for %v, want %ds", what, got, s)
				}
			}
		}
		wants("claims that fail", 1, 2, 4, 8, 16, 30, 30)
		r.note(event{key: key})
		wants("after a claim", 1, 2, 4)
		time.Sleep(30 * time.Second)
		r.found([]participationstore.Key{key})
		time.Sleep(30 * time.Second)
		r.found(nil)
		wants("found 30 s ago", 8)
		time.Sleep(30*time.Second + 1)
		r.found(nil)
		if len(r.held) != 0 {
			t.Errorf("a call that is not found any more is kept: %v", r.held)
		}
	})
}

func TestTheLooksComeAboutEverySecondAndNotInStep(t *testing.T) {
	virtual(t, func(w *world) {
		stop := w.sweep(w.t.Context())
		w.at(time.Minute)
		stop()
		gaps := map[time.Duration]bool{}
		for i := range max(0, len(w.store.finds)-1) {
			gap := w.store.finds[i+1].Sub(w.store.finds[i])
			gaps[gap] = true
			if gap < 900*time.Millisecond || gap > 1100*time.Millisecond {
				w.t.Errorf("a look %v after the last one", gap)
			}
		}
		if len(gaps) < 30 {
			w.t.Errorf("%d different pauses: two processes would run in step", len(gaps))
		}
	})
}

func TestADatabaseThatIsAwayIsReportedOnce(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.store.setBefore(fails("find"))
		stop := w.sweep(w.t.Context())
		w.at(30 * time.Second)
		w.alarms(1)
		if w.provider.removals() != 0 {
			w.t.Error("something was removed without a claim")
		}
		w.store.setBefore(nil)
		w.at(32 * time.Second)
		w.cleaned(testKey)
		if n := strings.Count(w.logs.String(), "finds calls again"); n != 1 {
			w.t.Errorf("the end was reported %d times: %s", n, w.logs)
		}
		stop()
	})
}

func TestALookWithoutAnAnswerIsBounded(t *testing.T) {
	virtual(t, func(w *world) {
		w.store.setBefore(hangs("find"))
		stop := w.sweep(w.t.Context())
		w.at(requestLimit)
		w.store.setBefore(nil)
		w.leave(testKey, 0)
		w.at(requestLimit + 1200*time.Millisecond)
		w.cleaned(testKey)
		stop()
	})
}

func TestAnotherProcessThatWasFasterIsNoFailure(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.store.setBefore(func(_ context.Context, op string) error {
			if op == "claim" {
				w.store.edit(func() { w.store.owner, w.store.leaseUntil = "another", time.Now().Add(time.Hour) })
			}
			return nil
		})
		stop := w.sweep(w.t.Context())
		w.at(10 * time.Second)
		if claims := w.claimsAt(); w.logs.String() != "" || w.provider.removals() != 0 || len(claims) != 1 {
			w.t.Errorf("claims at %v, %d removals, the log: %s", claims, w.provider.removals(), w.logs)
		}
		stop()
	})
}

// There is one place. The call that has it goes to another process, which the sweeper sees at its next renewal. It does not wait for
// the end of the attempt.
func TestACallThatAnotherProcessTookGivesItsPlaceFree(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.provider.plan = nothingArrives
		stop := w.sweep(w.t.Context(), places(1))
		w.at(time.Second)
		w.store.edit(func() { w.store.owner, w.store.epoch, w.store.leaseUntil = "another", 7, time.Now().Add(time.Hour) })
		w.leave(callNumber(1), 0)
		w.at(4 * time.Second)
		if owner, _ := w.left(callNumber(1)); !strings.HasPrefix(owner, "sweeper/") {
			w.t.Errorf("the owner of the next call is %q: the place is still taken", owner)
		}
		if text := w.logs.String(); strings.Contains(text, "a try of the sweep") || strings.Contains(text, "has not stored") {
			w.t.Errorf("the call of another process is reported as a try that failed: %s", text)
		}
		if owner, r := w.left(testKey); owner != "another" || r.checks != 1 {
			w.t.Errorf("the owner is %q after %d checks", owner, r.checks)
		}
		stop()
	})
}

// The call is clean, and the database does not take it back. The visit ends, and its lease runs out.
func TestAReleaseThatFailsEndsTheVisit(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.store.setBefore(fails("release", "postpone"))
		stop := w.sweep(w.t.Context())
		if owner, r := w.left(testKey); r.State != participationstore.StateEnded || owner == "" || w.store.count("end") != 1 {
			w.t.Fatalf("the activation is %s and the owner %q", r.State, owner)
		}
		if text := w.logs.String(); strings.Contains(text, "not cleaned") || !strings.Contains(text, "not confirmed as given back") {
			w.t.Errorf("the activation has ended, and the log says: %s", text)
		}
		w.at(30 * time.Second)
		if claims, renewals := w.claimsAt(), w.store.count("renew"); renewals != 0 || len(claims) != 1 {
			w.t.Errorf("%d renewals and claims at %v after the visit", renewals, claims)
		}
		stop()
	})
}

// The database does not write the pause. The cleanup goes on all the same.
func TestATryThatIsNotCountedCleansUp(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 3*time.Second)
		w.store.setBefore(fails("start check"))
		stop := w.sweep(w.t.Context())
		w.at(3 * time.Second)
		w.cleaned(testKey)
		stop()
	})
}

// The database does not write the pause, so this process itself waits before it tries the call again.
func TestAPauseThatIsNotStoredIsKeptInMemory(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.provider.plan = nothingArrives
		w.store.setBefore(fails("start check", "postpone"))
		stop := w.sweep(w.t.Context(), func(c *SweepConfig) { c.RetryFirst = 15 * time.Second })
		w.at(2 * time.Minute)
		claims := w.claimsAt()
		if len(claims) < 3 {
			w.t.Fatalf("claims at %v", claims)
		}
		for i := range claims[1:] {
			if pause := claims[i+1] - claims[i] - 20*time.Second; pause < 15*time.Second {
				w.t.Errorf("the call was claimed again %v after the end of a try", pause)
			}
		}
		stop()
	})
}

// The signal comes when nothing is left that this Call would remove.
func TestACallSaysWhenItHasNothingLeftToRemove(t *testing.T) {
	isTidy := func(w *world) bool {
		select {
		case <-w.call.tidy:
			return true
		default:
			return false
		}
	}
	owned(t, func(w *world) {
		if !isTidy(w) {
			w.t.Error("nothing is open")
		}
		w.at(10 * time.Second) // the renewals say it again
	})
	for name, change := range map[string]func(*row){
		"written off":          func(r *row) { r.State = participationstore.StateWrittenOff },
		"another media server": func(r *row) { r.Provider = "elsewhere" },
		"another installation": func(r *row) { r.Resource = "rbt-test2-one" },
	} {
		virtual(t, func(w *world) {
			w.leave(testKey, 0)
			w.store.edit(func() { change(w.store.rows[0]) })
			w.own(w.t.Context())
			if !isTidy(w) {
				w.t.Errorf("%s: this Call would remove it", name)
			}
		})
	}
	virtual(t, func(w *world) {
		w.leave(testKey, 3*time.Second)
		w.own(w.t.Context())
		w.at(3*time.Second - 1)
		if isTidy(w) {
			w.t.Error("a leftover has not settled")
		}
		w.at(3 * time.Second)
		if !isTidy(w) {
			w.t.Error("the leftover is gone")
		}
	})
}

// Run returns in every phase of a visit. Nothing of it is left: the bubble of synctest does not end before every goroutine has.
func TestTheEndOfTheContextEndsTheSweepInEachPhase(t *testing.T) {
	store := func(op string) func(*world) { return func(w *world) { w.store.setBefore(hangs(op)) } }
	removes := func(w *world) { w.provider.onRemove = hold }
	for name, c := range map[string]struct {
		prepare func(w *world)
		at      time.Duration
	}{
		"between two looks":           {func(w *world) { w.store.edit(func() { w.store.rows[0].State = "ended" }) }, 1500 * time.Millisecond},
		"a look for calls":            {store("find"), time.Second},
		"a claim":                     {store("claim"), time.Second},
		"the count of the try":        {store("start check"), time.Second},
		"a removal":                   {removes, time.Second},
		"the wish for absence":        {store("close"), time.Second},
		"the settle time":             {func(*world) {}, time.Second},
		"a renewal":                   {store("renew"), 2500 * time.Millisecond},
		"a look at the media server":  {func(w *world) { w.provider.onExists = hold }, 4 * time.Second},
		"the end of the activation":   {store("end"), 4 * time.Second},
		"giving the call back":        {store("release"), 4 * time.Second},
		"the pause after a failure":   {func(w *world) { removes(w); store("postpone")(w) }, 21 * time.Second},
		"the time after a failed try": {removes, 22 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.leave(testKey, 3*time.Second)
				c.prepare(w)
				stop := w.sweep(w.t.Context())
				if w.store.count("find") == 0 && name != "a look for calls" {
					w.t.Fatal("the sweep does not run")
				}
				w.at(c.at)
				stop()
				steps := w.stepsSoFar()
				time.Sleep(time.Minute)
				if after := w.stepsSoFar(); len(after) != len(steps) {
					w.t.Errorf("after the end: %q", after[len(steps):])
				}
			})
		})
	}
}

// The context ends when the call is clean already. The visit gives it back all the same.
func TestTheEndOfTheContextGivesACleanCallBack(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.store.setBefore(late("release", 3*time.Second))
		stop := w.sweep(w.t.Context())
		w.at(time.Second)
		if owner, r := w.left(testKey); r.State != participationstore.StateEnded || owner == "" {
			w.t.Fatalf("the activation is %s and the owner %q: the test did not prepare what it names", r.State, owner)
		}
		stop()
		w.cleaned(testKey)
	})
}

// The process ends in the middle of a try. The pause counts from here, for the sweeper of another process.
func TestTheEndOfTheContextStoresThePauseAgain(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 0)
		w.provider.plan = nothingArrives
		stop := w.sweep(w.t.Context())
		w.at(10 * time.Second)
		stop()
		if _, r := w.left(testKey); r.checks != 1 || !r.nextCheck.Equal(w.started.Add(11*time.Second)) {
			w.t.Errorf("%d checks, the next one after %v, want 11s", r.checks, r.nextCheck.Sub(w.started))
		}
	})
}

// The database is away for longer than the lease, and the owner of a live assistant and a sweeper come back to it in either order.
func TestALiveOwnerAndASweeperAfterAnOutageOfTheDatabase(t *testing.T) {
	for name, c := range map[string]struct {
		owner, sweeper time.Duration // when the database answers each of them again
		sweeperFirst   bool
	}{
		"the owner claims first":   {7 * time.Second, 9 * time.Second, false}, // it tries at second 8
		"the sweeper claims first": {7500 * time.Millisecond, 6100 * time.Millisecond, true},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				begin := time.Now()
				w.store.setBefore(func(ctx context.Context, _ string) error {
					back := c.owner
					if nameOf(ctx) == "sweeper" {
						back = c.sweeper
					}
					if now := time.Since(begin); now > time.Second && now < back {
						return errDatabase
					}
					return nil
				})
				stop := w.sweep(context.WithValue(w.t.Context(), processName{}, "sweeper"))
				w.own(w.t.Context())
				w.active("one")
				first := w.call
				w.at(5*time.Second - 1)
				w.audio(true)
				w.at(5 * time.Second) // the lease less its margin
				w.audio(false)
				w.at(8 * time.Second) // both have asked the database, and the assistant has not settled
				w.state("one", "closing absent")
				w.isDone(c.sweeperFirst)
				if owner, _ := w.left(testKey); strings.HasPrefix(owner, "sweeper/") != c.sweeperFirst {
					w.t.Fatalf("the owner is %q: the test did not prepare what it names", owner)
				}
				if w.store.epoch != 2 {
					w.t.Errorf("epoch %d: the call was taken more than once", w.store.epoch)
				}
				if c.sweeperFirst {
					// Nobody comes in while the old assistant is not proven gone.
					_, err := own(w.t.Context(), testConfig("next", w.provider, w.told, w.logs), w.store)
					w.refused("own", err, participationstore.ErrOwned)
				} else {
					if w.told.times() == 0 {
						w.t.Error("the session was not told")
					}
					w.reserveRefused("two", participation.ErrBusy)
					w.remove("one") // the session was told, and takes its assistant out
				}
				w.at(11 * time.Second) // it settles at second 10
				w.state("one", "ended absent")
				if w.provider.has("rbt-test-one") {
					w.t.Fatal("the old assistant is still in the call")
				}
				if c.sweeperFirst {
					w.own(w.t.Context())
				}
				w.active("two")
				for second := 12; second < 40; second++ {
					w.at(time.Duration(second) * time.Second)
					w.audio(true)
					if w.call != first && first.AudioAllowed(time.Now()) {
						w.t.Fatal("the first owner is heard beside the second")
					}
				}
				w.state("two", "active present")
				w.alarms(1) // the sweep could not look for calls
				stop()
			})
		})
	}
}

type processName struct{}

// A sweeper freezes after its claim and the count of its try, and before it sends the removal, and it wakes up long after its lease. Another one has cleaned up
// by then, and somebody has invited again.
func TestASweeperThatWakesUpDisturbsNobody(t *testing.T) {
	virtual(t, func(w *world) {
		wakes := time.Now().Add(40 * time.Second)
		var claimed atomic.Bool
		w.store.setBefore(func(ctx context.Context, op string) error {
			if ctx.Value(processName{}) == nil || !claimed.Load() || op == "start check" {
				if op == "claim" && ctx.Value(processName{}) != nil {
					claimed.Store(true)
				}
				return nil
			}
			time.Sleep(time.Until(wakes)) // a frozen process does not see the end of its context either
			return nil
		})
		w.provider.onRemove = func(ctx context.Context) error {
			if ctx.Value(processName{}) != nil {
				time.Sleep(time.Until(wakes))
			}
			return nil
		}
		old := w.leave(testKey, 3*time.Second)
		stopFrozen := w.sweep(context.WithValue(w.t.Context(), processName{}, "frozen"))
		if owner, _ := w.left(testKey); !strings.HasPrefix(owner, "sweeper/") || len(w.provider.asked("")) != 0 {
			w.t.Fatal("the test did not prepare what it names")
		}
		stop := w.sweep(w.t.Context())
		w.at(8 * time.Second) // the lease of the frozen one ends at second 6
		w.cleaned(testKey)
		w.own(w.t.Context())
		w.active("new")
		epoch, removals := w.store.epoch, len(w.provider.asked("remove"))

		time.Sleep(time.Until(wakes) + 10*time.Second)
		synctest.Wait()
		if len(w.provider.asked("remove")) == removals {
			w.t.Fatal("the frozen sweeper did not send its removal")
		}
		w.onlyAsked(old)
		w.state("new", "active present")
		w.audio(true)
		w.isDone(false)
		if w.store.epoch != epoch {
			w.t.Error("the call was taken from its new owner")
		}
		stop()
		stopFrozen()
	})
}

// Somebody invites as soon as the call is free, and the sweep stands in nobody's way.
func TestAfterTheSweepAnybodyCanInvite(t *testing.T) {
	virtual(t, func(w *world) {
		w.leave(testKey, 3*time.Second)
		stop := w.sweep(w.t.Context())
		w.at(3 * time.Second)
		w.own(w.t.Context())
		w.active("new")
		w.at(20 * time.Second)
		w.audio(true)
		w.refused("release", w.call.Release(w.t.Context()), participation.ErrBusy)
		stop()
	})
}
