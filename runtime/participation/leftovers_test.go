// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
)

// leftoversConfig has the lab values of the design: a look about every 10 s, and 5 s between two looks.
func leftoversConfig(w *world) LeftoversConfig {
	return LeftoversConfig{
		Finder: w.store, Media: w.provider, Installation: "test", Every: 10 * time.Second, Settle: 5 * time.Second, Parallel: 2,
		Metrics: w.metrics,
		Log:     slog.New(slog.NewTextHandler(w.logs, nil)),
	}
}

// search starts a search at second zero. stop ends its context and wants that Run returns at once, with nothing of it left.
func (w *world) search(ctx context.Context, changes ...func(*LeftoversConfig)) (l *Leftovers, stop func()) {
	w.t.Helper()
	if w.started.IsZero() {
		w.started = time.Now()
	}
	config := leftoversConfig(w)
	for _, change := range changes {
		change(&config)
	}
	l, err := newLeftovers(config, rand.New(rand.NewPCG(1, 2)))
	if err != nil {
		w.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(ctx)
	ran := make(chan error, 1)
	go func() { ran <- l.Run(ctx) }()
	synctest.Wait()
	return l, func() {
		w.t.Helper()
		cancel()
		synctest.Wait()
		select {
		case err := <-ran:
			w.ok("run", err)
		default:
			w.t.Fatal("Run does not return at the end of its context")
		}
	}
}

// withLeftover is a media server with a leftover of ours, a person, a name of a person that contains our prefix, an assistant of another
// installation, and our live assistant, whose activation is open.
func (w *world) withLeftover() {
	w.provider.set("rbt-test-old", true)
	w.provider.join("bridge", "person")
	w.provider.join("bridge", "person-rbt-test-1")
	w.provider.set("rbt-test2-other", true)
	w.provider.set("rbt-testx", true)
	w.store.plant(callNumber(7), "rbt-test-live")
	w.provider.set("rbt-test-live", true)
}

// untouched wants that only the leftover was removed.
func (w *world) untouched() {
	w.t.Helper()
	for _, c := range w.provider.asked("remove") {
		if c.id != "rbt-test-old" {
			w.t.Errorf("removed %s", c.id)
		}
	}
	for _, name := range []string{"person", "person-rbt-test-1", "rbt-test2-other", "rbt-testx", "rbt-test-live"} {
		if !w.provider.has(name) {
			w.t.Errorf("%s is gone", name)
		}
	}
}

func isClosed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// Rules a, b and c: the second look, at least 5 s after the first, removes; the first never does.
func TestALeftoverIsRemovedAtTheSecondLook(t *testing.T) {
	virtual(t, func(w *world) {
		t := w.t
		w.withLeftover()
		l, stop := w.search(t.Context())
		defer stop()
		w.at(8 * time.Second)
		if !w.provider.has("rbt-test-old") || isClosed(l.Searched()) {
			t.Fatal("the first look removed something, or the search ended after one look")
		}
		if !strings.Contains(w.logs.String(), "resource=rbt-test-old") {
			t.Errorf("the first sight is not logged: %s", w.logs)
		}
		w.at(12 * time.Second)
		if w.provider.has("rbt-test-old") || !isClosed(l.Searched()) {
			t.Fatalf("after the second look the leftover is there: %t, searched: %t", w.provider.has("rbt-test-old"), isClosed(l.Searched()))
		}
		w.at(40 * time.Second)
		w.untouched()
		if n := len(w.provider.asked("remove")); n != 1 {
			t.Errorf("%d removals", n)
		}
		if !strings.Contains(w.logs.String(), "a leftover is gone") {
			t.Errorf("the end is not logged: %s", w.logs)
		}
		// Rule e: only our names are asked for, never a person's.
		w.store.edit(func() {
			for _, names := range w.store.asked {
				for _, name := range names {
					if !strings.HasPrefix(name, "rbt-test-") {
						t.Errorf("asked for %s", name)
					}
				}
			}
		})
	})
}

// noisy is a media server that also lists names that do not have the prefix.
type noisy struct{ *provider }

func (n noisy) List(ctx context.Context, prefix string) ([]string, error) {
	names, err := n.provider.List(ctx, prefix)
	return append(names, "person", "rbt-test2-other", "rbt-testx", "rbt-test-old"), err
}

// Rule e: a name without the exact prefix is never asked for or removed, also when the Lister returns it.
func TestANameWithoutThePrefixIsNeverTouched(t *testing.T) {
	virtual(t, func(w *world) {
		t := w.t
		w.withLeftover()
		_, stop := w.search(t.Context(), func(c *LeftoversConfig) { c.Media = noisy{w.provider} })
		w.at(40 * time.Second)
		stop()
		w.untouched()
		w.store.edit(func() {
			for _, names := range w.store.asked {
				if slices.ContainsFunc(names, func(n string) bool { return !strings.HasPrefix(n, "rbt-test-") }) {
					t.Errorf("asked for %q", names)
				}
				if len(slices.Compact(slices.Sorted(slices.Values(names)))) != len(names) {
					t.Errorf("asked twice for one name: %q", names)
				}
			}
		})
	})
}

// Rule d: a failed look forgets, so the removal needs two more good looks.
func TestAFailedLookRemovesNothingAndForgets(t *testing.T) {
	for name, fault := range map[string]func(w *world){
		"the database fails": func(w *world) { w.store.setBefore(fails("in use")) },
		"the database hangs": func(w *world) { w.store.setBefore(hangs("in use")) },
		"the media server hangs": func(w *world) {
			w.provider.plan = func(_ context.Context, op, _ string) fate { return fate{lost: op == "list"} }
		},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				t := w.t
				w.withLeftover()
				l, stop := w.search(t.Context())
				defer stop()
				w.at(8 * time.Second)
				w.provider.mu.Lock()
				fault(w)
				w.provider.mu.Unlock()
				w.at(17 * time.Second) // the second look, which fails, has ended
				w.provider.mu.Lock()
				w.provider.plan = nil
				w.provider.mu.Unlock()
				w.store.setBefore(nil)
				w.at(26 * time.Second) // the third look has found the leftover again
				if !w.provider.has("rbt-test-old") || isClosed(l.Searched()) {
					t.Fatalf("there: %t, searched: %t: %s", w.provider.has("rbt-test-old"), isClosed(l.Searched()), w.logs)
				}
				w.at(50 * time.Second)
				if w.provider.has("rbt-test-old") || !isClosed(l.Searched()) {
					t.Fatalf("after two more good looks the leftover is there: %t, searched: %t", w.provider.has("rbt-test-old"), isClosed(l.Searched()))
				}
				w.untouched()
				text := w.logs.String()
				if strings.Count(text, "cannot look") != 1 || strings.Count(text, "looks again") != 1 {
					t.Errorf("the failure and the recovery are not logged once each: %s", text)
				}
			})
		})
	}
}

// Rule a: a resource that is made between the list and the question has its row, and it is not in the list. With the order turned
// round it would be in the list and not in the answer: a false sighting.
func TestAResourceMadeBetweenTheListAndTheQuestionIsNoLeftover(t *testing.T) {
	virtual(t, func(w *world) {
		t := w.t
		made := false
		w.store.setAfter(func(_ context.Context, op string) error {
			if op == "in use" && !made {
				made = true
				w.store.plant(callNumber(8), "rbt-test-late") // the row first, as an owner does
				w.provider.set("rbt-test-late", true)
			}
			return nil
		})
		_, stop := w.search(t.Context())
		w.at(40 * time.Second)
		stop()
		if !made || !w.provider.has("rbt-test-late") || strings.Contains(w.logs.String(), "rbt-test-late") {
			t.Fatalf("made: %t, there: %t: %s", made, w.provider.has("rbt-test-late"), w.logs)
		}
	})
}

// A removal that fails is tried again at the next look; it counts as gone only when a list does not show it.
func TestARemovalThatFailsIsTriedAgain(t *testing.T) {
	virtual(t, func(w *world) {
		t := w.t
		w.withLeftover()
		failures := 0
		w.provider.onRemove = func(context.Context) error {
			if failures < 2 {
				failures++
				return errors.New("the media server refuses")
			}
			return nil
		}
		l, stop := w.search(t.Context())
		defer stop()
		w.at(12 * time.Second)
		if !w.provider.has("rbt-test-old") || !isClosed(l.Searched()) || strings.Contains(w.logs.String(), "is gone") {
			t.Fatal("a failed removal counted as done, or held the search open")
		}
		w.at(50 * time.Second)
		if w.provider.has("rbt-test-old") || len(w.provider.asked("remove")) != 1 || failures != 2 {
			t.Fatalf("there: %t, removals that arrived: %d, failures %d", w.provider.has("rbt-test-old"), len(w.provider.asked("remove")), failures)
		}
		if strings.Count(w.logs.String(), "was not removed") != 2 || !strings.Contains(w.logs.String(), "is gone") {
			t.Errorf("the log: %s", w.logs)
		}
		w.untouched()
	})
}

// Two searches at once do no harm: a second removal of the same name finds nothing.
func TestTwoSearchesAtOnce(t *testing.T) {
	virtual(t, func(w *world) {
		t := w.t
		w.withLeftover()
		_, stopOne := w.search(t.Context())
		_, stopTwo := w.search(t.Context())
		w.at(40 * time.Second)
		stopOne()
		stopTwo()
		if w.provider.has("rbt-test-old") {
			t.Fatal("the leftover is there")
		}
		w.untouched()
	})
}

// Run returns at the end of its context in each phase of a look, and nothing of it is left.
func TestTheSearchEndsInEachPhase(t *testing.T) {
	for name, hold := range map[string]func(w *world, held chan<- struct{}){
		"between two looks": func(*world, chan<- struct{}) {},
		"in the list": func(w *world, held chan<- struct{}) {
			w.provider.plan = func(_ context.Context, op, _ string) fate {
				if op == "list" {
					held <- struct{}{}
				}
				return fate{lost: op == "list"}
			}
		},
		"in the question": func(w *world, held chan<- struct{}) {
			w.store.setBefore(func(ctx context.Context, op string) error {
				if op == "in use" {
					held <- struct{}{}
				}
				return hangs("in use")(ctx, op)
			})
		},
		"in a removal": func(w *world, held chan<- struct{}) {
			w.provider.plan = func(_ context.Context, op, _ string) fate {
				if op == "remove" {
					held <- struct{}{}
				}
				return fate{lost: op == "remove"}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				t := w.t
				w.withLeftover()
				held := make(chan struct{}, 10)
				hold(w, held)
				_, stop := w.search(t.Context())
				if name != "between two looks" {
					select {
					case <-held:
					case <-time.After(time.Minute):
						t.Fatal("the test did not prepare what it names")
					}
				} else {
					w.at(5 * time.Second)
				}
				stop()
			})
		})
	}
}

func TestTheSearchSaysWhenItHasLookedTwice(t *testing.T) {
	virtual(t, func(w *world) {
		t := w.t
		l, stop := w.search(t.Context())
		defer stop()
		w.at(8 * time.Second)
		if isClosed(l.Searched()) {
			t.Fatal("searched after one look")
		}
		w.at(12 * time.Second)
		if !isClosed(l.Searched()) {
			t.Fatal("not searched after two looks without leftovers")
		}
	})
}

func TestTheSearchNeedsEachValueAndRunsOnce(t *testing.T) {
	virtual(t, func(w *world) {
		t := w.t
		for name, change := range map[string]func(*LeftoversConfig){
			"no finder":                   func(c *LeftoversConfig) { c.Finder = nil },
			"no media server":             func(c *LeftoversConfig) { c.Media = nil },
			"no log":                      func(c *LeftoversConfig) { c.Log = nil },
			"no metrics":                  func(c *LeftoversConfig) { c.Metrics = nil },
			"no installation":             func(c *LeftoversConfig) { c.Installation = "" },
			"an installation with a dash": func(c *LeftoversConfig) { c.Installation = "a-b" },
			"no time between two looks":   func(c *LeftoversConfig) { c.Every = 0 },
			"no settle time":              func(c *LeftoversConfig) { c.Settle = 0 },
			"looks closer than settle":    func(c *LeftoversConfig) { c.Settle = 9*time.Second + 1 },
			"no removal at once":          func(c *LeftoversConfig) { c.Parallel = 0 },
			"too many at once":            func(c *LeftoversConfig) { c.Parallel = participationstore.MostStranded + 1 },
		} {
			c := leftoversConfig(w)
			change(&c)
			if l, err := NewLeftovers(c); l != nil || err == nil {
				t.Errorf("%s: %v, %v", name, l, err)
			}
		}
		c := leftoversConfig(w)
		c.Settle = 9 * time.Second
		l, err := NewLeftovers(c)
		if err != nil {
			t.Fatalf("the shortest time between two looks equals the settle time: %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		ran := make(chan error, 1)
		go func() { ran <- l.Run(ctx) }()
		synctest.Wait()
		if err := l.Run(ctx); !errors.Is(err, participationstore.ErrInvalid) {
			t.Errorf("a second Run: %v", err)
		}
		cancel()
		w.ok("run", <-ran)
	})
}

// Searched stays open when the context ends during the removals of the second good look, before each leftover was tried.
func TestTheSearchIsNotDoneWhenItsContextEndsDuringTheRemovals(t *testing.T) {
	virtual(t, func(w *world) {
		t := w.t
		w.provider.set("rbt-test-a", true)
		w.provider.set("rbt-test-b", true)
		held := make(chan struct{}, 4)
		w.provider.plan = func(_ context.Context, op, _ string) fate {
			if op == "remove" {
				held <- struct{}{}
			}
			return fate{lost: op == "remove"} // the first removal hangs, so the second one waits for a place
		}
		l, stop := w.search(t.Context(), func(c *LeftoversConfig) { c.Parallel = 1 })
		select {
		case <-held:
		case <-time.After(time.Minute):
			t.Fatal("the test did not prepare what it names")
		}
		w.at(time.Since(w.started) + time.Second) // within requestLimit
		stop()
		if isClosed(l.Searched()) {
			t.Fatal("searched, although the second leftover was not tried")
		}
		if n := len(w.provider.asked("remove")); n != 1 {
			t.Errorf("%d removals arrived, want only the first", n)
		}
	})
}

// The limits of the number of removals at once are themselves allowed.
func TestTheSearchTakesTheLimitsOfTheRemovalsAtOnce(t *testing.T) {
	virtual(t, func(w *world) {
		for _, parallel := range []int{1, participationstore.MostStranded} {
			c := leftoversConfig(w)
			c.Parallel = parallel
			if _, err := NewLeftovers(c); err != nil {
				t.Errorf("%d at once: %v", parallel, err)
			}
		}
	})
}
