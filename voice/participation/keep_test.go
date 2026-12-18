// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"
)

// The values agreed for the lab.
const (
	permitted   = 10 * time.Second
	renewEach   = 3 * time.Second
	removeLimit = 30 * time.Second
)

// keeping is a session in virtual time whose assistant is kept.
type keeping struct {
	*recorded
	started time.Time
	ask     func(ctx context.Context) error // the authority, which says yes when it is nil
	asked   atomic.Int64
}

// kept runs test with a session whose permission is 10 seconds long.
func kept(t *testing.T, test func(k *keeping)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		k := &keeping{recorded: newRecorded(t), started: time.Now()}
		k.session.permission = permitted
		test(k)
	})
}

func (k *keeping) config() KeepConfig {
	return KeepConfig{
		Authority: func(ctx context.Context, req Request) error {
			k.asked.Add(1)
			if req != k.req {
				k.t.Errorf("the authority is asked for %+v", req)
			}
			if k.ask != nil {
				return k.ask(ctx)
			}
			return nil
		},
		Inventory: k.provider, Renew: renewEach, RemoveLimit: removeLimit,
	}
}

func (k *keeping) keep(ctx context.Context, a *Activation) <-chan error {
	done := make(chan error, 1)
	go func() { done <- Keep(ctx, a, k.config()) }()
	return done
}

// at waits until this time has passed since the start, and until everything at that moment has happened.
func (k *keeping) at(after time.Duration) {
	k.t.Helper()
	wait := after - time.Since(k.started)
	if wait < 0 {
		k.t.Fatalf("%v is over", after)
	}
	time.Sleep(wait)
	synctest.Wait()
}

func (k *keeping) audio(a *Activation, want bool) {
	k.t.Helper()
	passed := false
	err := a.withAudio(func() error { passed = true; return nil })
	if passed != want || (err == nil) != want || (a.Lifetime().Err() == nil) != want {
		k.t.Fatalf("after %v: passed=%t err=%v lifetime=%v, want audio=%t", time.Since(k.started), passed, err, a.Lifetime().Err(), want)
	}
}

// openUntil wants the lifetime to end exactly then, without any frame before. The timer has to end it: a frame would end it by itself.
func (k *keeping) openUntil(a *Activation, end time.Duration) {
	k.t.Helper()
	k.at(end - 1)
	if a.Lifetime().Err() != nil {
		k.t.Fatalf("ended before %v", end)
	}
	k.at(end)
	if a.Lifetime().Err() == nil {
		k.t.Fatalf("no end at %v without a frame", end)
	}
	k.audio(a, false)
}

// leaves wants Keep to return with the assistant proven gone, and the place in the call free.
func (k *keeping) leaves(a *Activation, done <-chan error) {
	k.t.Helper()
	if err := <-done; err != nil {
		k.t.Fatal(err)
	}
	k.gone(a)
	k.nextIs(nil)
}

func TestAPermissionEndsWithoutAnyFrame(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		a := k.open()
		k.openUntil(a, permitted)
		if !errors.Is(a.Lifetime().Err(), context.Canceled) || a.State() != Closing {
			t.Fatalf("lifetime %v, state %s", a.Lifetime().Err(), a.State())
		}
		k.nextIs(ErrBusy)
	})
}

func TestTheFirstEndIsTheOneOfTheRecord(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(time.Time) time.Time
		want   time.Duration
	}{
		"a margin earlier": {func(end time.Time) time.Time { return end.Add(-time.Second) }, 9 * time.Second},
		"later":            {func(end time.Time) time.Time { return end.Add(time.Second) }, 11 * time.Second},
		"none":             {func(time.Time) time.Time { return time.Time{} }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			kept(t, func(k *keeping) {
				t := k.t
				k.record.stored = func(s Stored) Stored { s.PermissionUntil = tc.change(s.PermissionUntil); return s }
				a, _, err := k.session.Reserve(k.req.Scope.Owner, k.req)
				if err != nil {
					t.Fatal(err)
				}
				if tc.want == 0 {
					if err := a.ConfirmAnnouncement(); !errors.Is(err, ErrStale) {
						t.Fatalf("it goes on without an end: %v", err)
					}
					k.at(0)
					k.audio(a, false)
					return
				}
				k.openUntil(a, tc.want)
			})
		})
	}
}

// A process that was suspended wakes up with a timer that is late. The record allows everything here.
func TestALateTimerOpensNothing(t *testing.T) {
	kept(t, func(k *keeping) {
		k.record.generous.Store(true)
		a := k.open()
		a.timer.Stop()
		k.at(permitted - 1)
		k.audio(a, true)
		k.at(permitted)
		k.audio(a, false)
	})
	kept(t, func(k *keeping) {
		t := k.t
		a := k.reserve()
		a.timer.Stop()
		k.at(permitted)
		if err := k.allocate(a); !errors.Is(err, ErrStale) || k.count("begin create") != 0 {
			t.Fatalf("a step after the end: %v, %q", err, k.all())
		}
	})
	kept(t, func(k *keeping) {
		t := k.t
		a := k.open()
		a.timer.Stop()
		k.at(permitted)
		if err := a.renew(); !errors.Is(err, ErrStale) || k.count("renew") != 0 {
			t.Fatalf("a renewal after the end: %v, %q", err, k.all())
		}
		k.audio(a, false)
	})
}

// The callback of the old end can run when a renewal has just moved the end.
func TestATimerThatComesBeforeTheEndIsArmedAgain(t *testing.T) {
	kept(t, func(k *keeping) {
		a := k.open()
		a.timer.Stop()
		k.at(2 * time.Second)
		a.expire()
		k.audio(a, true)
		k.openUntil(a, permitted)
	})
}

// shiftSteady moves only the steady clock of a reading of time.Now. The time package has no function for it, so this writes the field
// and checks the result.
func shiftSteady(t *testing.T, at time.Time, by time.Duration) time.Time {
	t.Helper()
	moved := at
	(*struct {
		wall  uint64
		ext   int64
		place *time.Location
	})(unsafe.Pointer(&moved)).ext += int64(by)
	if moved.Sub(at) != by || !moved.Round(0).Equal(at.Round(0)) {
		t.Fatalf("the layout of time.Time has changed: steady %v, wall %v", moved.Sub(at), moved.Round(0).Sub(at.Round(0)))
	}
	return moved
}

// The machine was suspended, or somebody set its clock: the end has passed on one clock only. Virtual time has no steady clock, so
// the real one runs.
func TestEitherClockEndsThePermission(t *testing.T) {
	for name, tc := range map[string]struct {
		end  func(now time.Time) time.Time
		open bool
	}{
		"no clock":              {func(now time.Time) time.Time { return now.Add(time.Minute) }, true},
		"only the steady clock": {func(now time.Time) time.Time { return shiftSteady(t, now.Add(time.Minute), -time.Minute) }, false},
		"only the wall clock":   {func(now time.Time) time.Time { return shiftSteady(t, now, time.Minute) }, false},
	} {
		for what, use := range map[string]func(*Activation) error{
			"a frame":   func(a *Activation) error { return a.withAudio(func() error { return nil }) },
			"a renewal": (*Activation).renew,
		} {
			t.Run(name+"/"+what, func(t *testing.T) {
				r := newRecorded(t)
				r.record.generous.Store(true)
				a := r.open()
				r.session.mu.Lock()
				a.until = tc.end(time.Now())
				r.session.mu.Unlock()
				if err := use(a); (err == nil) != tc.open || (a.Lifetime().Err() == nil) != tc.open {
					t.Fatalf("%v, lifetime %v", err, a.Lifetime().Err())
				}
			})
		}
	}
}

// The notice and the attach take longer than one permission, and the assistant stays longer than six.
func TestAKeptAssistantStaysUntilAConsentIsTakenBack(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		a := k.reserve()
		done := k.keep(t.Context(), a)
		k.at(25 * time.Second)
		if err := k.bringIn(a); err != nil {
			t.Fatal(err)
		}
		for after := 26 * time.Second; after < 90*time.Second; after += time.Second {
			k.at(after)
			k.audio(a, true)
		}
		if asked, renewed := k.asked.Load(), k.count("renew"); asked != 29 || renewed != 29 {
			t.Fatalf("the authority was asked %d times and the record %d times in 89 s", asked, renewed)
		}
		if _, err := k.session.Consent(k.req.Scope.Other, false); err != nil {
			t.Fatal(err)
		}
		k.audio(a, false)
		synctest.Wait()
		if k.provider.has(a.ResourceID()) {
			t.Fatalf("still there: %q", k.all())
		}
		k.leaves(a, done)
		if k.asked.Load() != 29 || k.count("renew") != 29 {
			t.Fatal("a renewal after the withdrawal")
		}
	})
}

// events are the ways to end an activation beside a renewal.
var events = map[string]func(k *keeping, a *Activation) error{
	"consent withdrawn": func(k *keeping, _ *Activation) error {
		_, err := k.session.Consent(k.req.Scope.Owner, false)
		return err
	},
	"consent withdrawn and given again": func(k *keeping, _ *Activation) error {
		_, err := k.session.Consent(k.req.Scope.Other, false)
		_, again := k.session.Consent(k.req.Scope.Other, true)
		return errors.Join(err, again)
	},
	"the other person replaced": func(k *keeping, _ *Activation) error {
		_, err := k.session.ReplaceOther(k.req.Scope.Other, Subject{Tenant: "guest", Principal: "new"}, k.req.ConsentRevision)
		return err
	},
	"stopped": func(_ *keeping, a *Activation) error { a.Stop(); return nil },
}

// The answer of the authority or of the record comes a second after the event, and it is a yes.
func TestAnEventBesideARenewalWins(t *testing.T) {
	for name, event := range events {
		for _, asked := range []string{"authority", "record"} {
			t.Run(name+"/"+asked, func(t *testing.T) {
				kept(t, func(k *keeping) {
					t := k.t
					a := k.open()
					slow := func() {
						if err := event(k, a); err != nil {
							t.Error(err)
						}
						k.audio(a, false)
						time.Sleep(time.Second)
					}
					if asked == "authority" {
						k.ask = func(context.Context) error { slow(); return nil }
					} else {
						k.record.after = func(_ context.Context, step string) error {
							if step == "renew" {
								slow()
							}
							return nil
						}
					}
					done := k.keep(t.Context(), a)
					if err := <-done; err != nil {
						t.Fatal(err)
					}
					if took := time.Since(k.started); took != settled {
						t.Fatalf("gone after %v", took)
					}
					k.gone(a)
					k.audio(a, false)
					if want := map[string]int{"authority": 0, "record": 1}[asked]; k.count("renew") != want || k.asked.Load() != 1 {
						t.Fatalf("asked %d times, steps %q", k.asked.Load(), k.all())
					}
				})
			})
		}
	}
}

// The renewal itself looks again when the answer comes, whatever else has noticed the event.
func TestAnAnswerThatComesTooLateExtendsNothing(t *testing.T) {
	late := maps.Clone(events)
	late["another revision of the consent"] = func(k *keeping, _ *Activation) error {
		k.session.mu.Lock()
		defer k.session.mu.Unlock()
		k.session.revision++ // and nothing else, which no method does
		return nil
	}
	late["the old end"] = func(_ *keeping, a *Activation) error { a.timer.Stop(); time.Sleep(permitted); return nil }
	for name, event := range late {
		t.Run(name, func(t *testing.T) {
			kept(t, func(k *keeping) {
				t := k.t
				a := k.open()
				k.at(time.Second)
				k.record.after = func(_ context.Context, step string) error {
					if step == "renew" {
						return event(k, a)
					}
					return nil
				}
				if err := a.renew(); !errors.Is(err, ErrStale) {
					t.Fatalf("renew: %v", err)
				}
				if got := a.until.Sub(k.started); got != permitted {
					t.Fatalf("the end moved to %v", got)
				}
				k.audio(a, false)
				if err := a.renew(); !errors.Is(err, ErrStale) || k.count("renew") != 1 {
					t.Fatalf("again: %v, %q", err, k.all())
				}
			})
		})
	}
}

func TestAnExtensionNeverShortens(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		a := k.open()
		k.at(time.Second)
		k.record.renewed = func(end time.Time) time.Time { return end.Add(-5 * time.Second) }
		if err := a.renew(); err != nil {
			t.Fatal(err)
		}
		k.openUntil(a, permitted)
	})
}

// A renewal holds nothing that a frame or a step needs, and a frame costs no allocation.
func TestNothingWaitsForARenewal(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		k.record.before = func(ctx context.Context, step string) error {
			if step == "renew" {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}
		a := k.reserve()
		done := k.keep(t.Context(), a)
		k.at(renewEach)
		if k.count("renew") != 1 {
			t.Fatal("no renewal is running")
		}
		if err := k.bringIn(a); err != nil {
			t.Fatal(err)
		}
		k.audio(a, true)
		use := func() error { return nil }
		if n := testing.AllocsPerRun(100, func() { _ = a.withAudio(use) }); n != 0 {
			t.Errorf("%v allocations for a frame", n)
		}
		k.openUntil(a, permitted)
		k.leaves(a, done)
	})
}

// answers of the authority or of the record, and when the audio ends. Zero means that it stays.
func TestWhatTheAnswerToARenewalDoes(t *testing.T) {
	broken := errors.New("no connection")
	hang := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
	once := func(bad func(context.Context) error) func(context.Context) error {
		first := true
		return func(ctx context.Context) error {
			if first {
				first = false
				return bad(ctx)
			}
			return nil
		}
	}
	says := func(err error) func(context.Context) error { return func(context.Context) error { return err } }
	for name, tc := range map[string]struct {
		authority, record func(context.Context) error
		end               time.Duration
		calls             int // of the one that gives the answer, before the end
	}{
		"the authority says no":       {authority: says(fmt.Errorf("revoked: %w", ErrDenied)), end: renewEach, calls: 1},
		"the authority fails":         {authority: says(broken), end: permitted, calls: 14},
		"the authority fails once":    {authority: once(says(broken))},
		"the authority hangs":         {authority: hang, end: permitted, calls: 2},
		"the authority hangs once":    {authority: once(hang)},
		"a refusal of something else": {authority: says(ErrRefused), end: permitted, calls: 14},
		"the record refuses":          {record: says(fmt.Errorf("row: %w", ErrRefused)), end: renewEach, calls: 1},
		"the record fails":            {record: says(broken), end: permitted, calls: 14},
		"the record fails once":       {record: once(says(broken))},
		"the record hangs":            {record: hang, end: permitted, calls: 2},
		"the record hangs once":       {record: once(hang)},
	} {
		t.Run(name, func(t *testing.T) {
			kept(t, func(k *keeping) {
				t := k.t
				a := k.open()
				k.ask = tc.authority
				k.record.before = func(ctx context.Context, step string) error {
					if step == "renew" && tc.record != nil {
						return tc.record(ctx)
					}
					return nil
				}
				done := k.keep(t.Context(), a)
				if tc.end == 0 {
					k.at(4 * permitted)
					k.audio(a, true)
					a.Stop()
					k.leaves(a, done)
					return
				}
				k.openUntil(a, tc.end)
				calls := int(k.asked.Load())
				if tc.record != nil {
					calls = k.count("renew")
				} else if k.count("renew") != 0 {
					t.Error("the record was asked without a yes of the authority")
				}
				if calls != tc.calls && calls != tc.calls+1 { // one more can begin at the moment of the end
					t.Errorf("%d requests until the end, want %d", calls, tc.calls)
				}
				k.leaves(a, done)
			})
		})
	}
}

// The authority never looks at its context. The assistant leaves all the same, and the yes that comes later changes nothing.
func TestAnAuthorityThatIgnoresItsContext(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		a := k.open()
		k.ask = func(context.Context) error { time.Sleep(time.Minute); return nil }
		done := k.keep(t.Context(), a)
		k.openUntil(a, permitted)
		k.leaves(a, done)
		if took := time.Since(k.started); took != permitted {
			t.Fatalf("gone after %v", took)
		}
		k.at(2 * time.Minute)
		if k.count("renew") != 0 || k.asked.Load() != 1 {
			t.Fatalf("a renewal after the end: %q", k.all())
		}
	})
	// A yes that took longer than a request may take is old. It does not count, and the authority is asked again.
	kept(t, func(k *keeping) {
		t := k.t
		a := k.open()
		k.ask = func(context.Context) error {
			if k.asked.Load() == 1 {
				time.Sleep(requestLimit + time.Second)
			}
			return nil
		}
		done := k.keep(t.Context(), a)
		k.at(renewEach + requestLimit + time.Second)
		if k.count("renew") != 0 {
			t.Fatal("a yes that came too late counted")
		}
		k.at(2 * permitted)
		k.audio(a, true)
		a.Stop()
		k.leaves(a, done)
	})
}

// AllocateResource and AttachMedia are at work when the consent goes, and the media server does not look at its context. They remove by
// themselves, and Keep goes on when they gave up.
func TestKeepBesideACommand(t *testing.T) {
	for _, command := range []string{"create", "attach"} {
		for _, gaveUp := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/gave up=%t", command, gaveUp), func(t *testing.T) {
				kept(t, func(k *keeping) {
					t := k.t
					slow := func(context.Context) error { time.Sleep(2 * time.Second); return nil }
					if command == "create" {
						k.provider.onCreate = slow
					} else {
						k.provider.onAttach = slow
					}
					a := k.reserve()
					done := k.keep(t.Context(), a)
					cleanup, cancel := context.WithCancel(t.Context())
					defer cancel()
					if gaveUp {
						cancel()
					}
					time.AfterFunc(time.Second, func() {
						_, _ = k.session.Consent(k.req.Scope.Other, false)
						if err := a.Remove(t.Context(), k.provider); !errors.Is(err, ErrBusy) {
							t.Errorf("the test did not prepare what it names: %v", err)
						}
					})
					err := a.AllocateResource(cleanup, k.provider, k.provider.create)
					if command == "attach" {
						if err != nil {
							t.Fatal(err)
						}
						_, err = a.AttachMedia(cleanup, "bridge", k.provider)
					}
					if !errors.Is(err, ErrStale) || errors.Is(err, ErrCleanupUnconfirmed) != gaveUp {
						t.Fatal(err)
					}
					k.leaves(a, done)
				})
			})
		}
	}
}

// The context of Keep ends: the process stops, or the call is over.
func TestTheEndOfTheContextTakesTheAssistantOut(t *testing.T) {
	down := errors.New("the media server does not answer")
	for _, when := range []string{"before", "reserved", "during create", "during attach", "after attach"} {
		for _, answers := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/answers=%t", when, answers), func(t *testing.T) {
				kept(t, func(k *keeping) {
					t := k.t
					ctx, stop := context.WithCancel(t.Context())
					defer stop()
					var stopped time.Time
					end := func(ctx context.Context) error {
						stopped = time.Now()
						stop()
						<-ctx.Done()
						return ctx.Err()
					}
					switch when {
					case "before":
						_ = end(ctx)
					case "during create":
						k.provider.onCreate = end
					case "during attach":
						k.provider.onAttach = end
					}
					if !answers {
						k.provider.onRemove = func(context.Context) error { return down }
					}
					a := k.reserve()
					k.provider.set(a.ResourceID(), !answers && when == "during create") // it can have been created
					done := k.keep(ctx, a)
					cleanup, cancel := context.WithTimeout(t.Context(), time.Second)
					defer cancel()
					switch when {
					case "reserved":
						k.at(time.Second)
						_ = end(ctx)
					case "after attach":
						if err := k.bringIn(a); err != nil {
							t.Fatal(err)
						}
						k.at(5 * time.Second)
						_ = end(ctx)
					case "during create", "during attach":
						err := a.AllocateResource(cleanup, k.provider, k.provider.create)
						if when == "during attach" {
							_, err = a.AttachMedia(cleanup, "bridge", k.provider)
						}
						if err == nil {
							t.Fatal("it went on")
						}
					}
					err := <-done
					k.audio(a, false)
					used := when != "before" && when != "reserved"
					if answers || !used {
						if err != nil {
							t.Fatal(err)
						}
						k.gone(a)
						return
					}
					if !errors.Is(err, ErrCleanupUnconfirmed) || !errors.Is(err, down) {
						t.Fatalf("the absence is not proven: %v", err)
					}
					if took := time.Since(stopped); took != removeLimit {
						t.Fatalf("gave up after %v", took)
					}
					if a.State() != Closing {
						t.Fatalf("state %s", a.State())
					}
					k.nextIs(ErrBusy)
				})
			})
		}
	}
}

// While its context lasts, Keep never gives up, also longer than one try may take.
func TestARemovalThatFailsIsRepeatedUntilTheProof(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		a := k.open()
		k.provider.onRemove = func(context.Context) error {
			if time.Since(k.started) < 3*removeLimit {
				return errors.New("the media server does not answer")
			}
			return nil
		}
		done := k.keep(t.Context(), a)
		k.at(time.Second)
		a.Stop()
		k.at(3*removeLimit - 1)
		if a.State() != Closing || !k.provider.has(a.ResourceID()) {
			t.Fatalf("state %s", a.State())
		}
		k.nextIs(ErrBusy)
		k.leaves(a, done)
	})
	// The same when the record is down, after the media server has taken the removal.
	kept(t, func(k *keeping) {
		t := k.t
		a := k.open()
		done := k.keep(t.Context(), a)
		k.at(time.Second)
		k.record.before = func(context.Context, string) error {
			if time.Since(k.started) < 3*removeLimit {
				return errors.New("the record is down")
			}
			return nil
		}
		a.Stop()
		k.at(3*removeLimit - 1)
		k.stillHeld(a)
		k.leaves(a, done)
	})
}

func TestKeepAcceptsWhatHasEnded(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		a := k.open()
		if err := a.Remove(t.Context(), k.provider); err != nil {
			t.Fatal(err)
		}
		steps := len(k.all())
		k.leaves(a, k.keep(t.Context(), a))
		if k.asked.Load() != 0 || len(k.all()) != steps+1 { // the next request
			t.Fatalf("steps %q", k.all()[steps:])
		}
	})
}

// A configuration that cannot keep the assistant closes the audio. Nothing is removed, because there may be nothing to do it with.
func TestKeepRefusesAWrongConfiguration(t *testing.T) {
	for name, change := range map[string]func(*KeepConfig){
		"no authority":          func(c *KeepConfig) { c.Authority = nil },
		"no inventory":          func(c *KeepConfig) { c.Inventory = nil },
		"no renewal":            func(c *KeepConfig) { c.Renew = 0 },
		"a negative renewal":    func(c *KeepConfig) { c.Renew = -time.Second },
		"a renewal too late":    func(c *KeepConfig) { c.Renew = permitted/2 + 1 },
		"no limit of a removal": func(c *KeepConfig) { c.RemoveLimit = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			kept(t, func(k *keeping) {
				t := k.t
				a := k.open()
				c := k.config()
				change(&c)
				if err := Keep(t.Context(), a, c); !errors.Is(err, ErrDenied) {
					t.Fatalf("keep: %v", err)
				}
				k.audio(a, false)
				if k.count("> remove") != 0 || a.State() != Closing {
					t.Fatalf("state %s, steps %q", a.State(), k.all())
				}
			})
		})
	}
	if err := Keep(t.Context(), nil, KeepConfig{}); !errors.Is(err, ErrDenied) {
		t.Fatalf("no activation: %v", err)
	}
}

// Nothing here has a context that ends with the test. A goroutine that is left would be a deadlock of the bubble.
func TestKeepLeavesNoGoroutine(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		ctx := context.WithoutCancel(t.Context())
		k.session.ctx = ctx
		a := k.open()
		done := k.keep(ctx, a)
		k.at(2 * permitted)
		a.Stop()
		k.leaves(a, done)
		synctest.Wait()
		if a.timer.Stop() {
			t.Fatal("the timer of the permission still runs")
		}
	})
}

// A limit too short for any removal does not make Keep spin: it pauses between two tries.
func TestKeepPausesBetweenTriesOfARemoval(t *testing.T) {
	kept(t, func(k *keeping) {
		t := k.t
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		down := errors.New("the media server does not answer")
		var tries atomic.Int64
		k.provider.onRemove = func(context.Context) error {
			if tries.Add(1) == 1000 {
				stop() // so that a spin ends
			}
			return down
		}
		a := k.open()
		c := k.config()
		c.RemoveLimit = time.Nanosecond
		done := make(chan error, 1)
		go func() { done <- Keep(ctx, a, c) }()
		k.at(time.Second)
		a.Stop()
		k.at(11 * time.Second)
		if n := tries.Load(); n == 0 || n > 100 { // a spin reaches 1000 at once
			t.Errorf("%d tries in 10 s", n)
		}
		stop()
		if err := <-done; !errors.Is(err, ErrCleanupUnconfirmed) || !errors.Is(err, down) {
			t.Fatalf("keep: %v", err)
		}
	})
}
