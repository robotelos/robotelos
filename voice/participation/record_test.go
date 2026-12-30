// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// settled is when a command that has just begun can have no effect any more.
var settled = testTiming.Command + testTiming.Settle

func TestMemoryRefusesATimeOfZero(t *testing.T) {
	for _, timing := range []Timing{{Command: time.Second}, {Settle: time.Second}, {Command: -1, Settle: 1}} {
		if memory, err := NewMemory(timing); memory != nil || !errors.Is(err, ErrDenied) {
			t.Errorf("%+v: memory=%v err=%v", timing, memory, err)
		}
	}
}

func TestEachStepIsWrittenBeforeItIsTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		a := r.open()
		started := time.Now()
		if err := a.Remove(t.Context(), r.provider); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(started); took != settled {
			t.Errorf("the removal took %v", took)
		}
		want := []string{
			"reserve", "begin create", "> create", "finish create present",
			"> look", "begin attach", "> attach", "finish attach present", "> look", "activate",
			"> remove", "close", "confirm", "confirm", "> exists",
		}
		if got := r.all(); !slices.Equal(got, want) {
			t.Errorf("steps\n got %q\nwant %q", got, want)
		}
		r.gone(a)
		r.nextIs(nil)
	})
}

// TestNoStepOfTheRecordRunsUnderTheLock that each audio frame takes.
func TestNoStepOfTheRecordRunsUnderTheLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		free := 0
		r.record.before = func(_ context.Context, step string) error {
			if !r.session.mu.TryLock() {
				t.Errorf("%s runs under the lock", step)
				return nil
			}
			r.session.mu.Unlock()
			free++
			return nil
		}
		if err := r.open().Remove(t.Context(), r.provider); err != nil {
			t.Fatal(err)
		}
		if free != 9 {
			t.Fatalf("%d steps of the record, want 9", free)
		}
	})
}

// TestNothingIsSentWithoutAPermit breaks the begin of each command in each way.
func TestNothingIsSentWithoutAPermit(t *testing.T) {
	lost := errors.New("the record does not answer")
	for _, op := range []Operation{Create, Attach} {
		begin := "begin " + string(op)
		at := func(do func() error) func(context.Context, string) error {
			return func(_ context.Context, step string) error {
				if step == begin {
					return do()
				}
				return nil
			}
		}
		permit := func(r *recorded, change func(*Permit)) func(Permit) Permit {
			return func(p Permit) Permit {
				if r.count(begin) > 0 {
					change(&p)
				}
				return p
			}
		}
		for name, breakIt := range map[string]func(*recorded){
			"the record refuses": func(r *recorded) { r.record.before = at(func() error { return lost }) },
			"the answer is lost": func(r *recorded) { r.record.after = at(func() error { return lost }) },
			"the permit has expired": func(r *recorded) {
				r.record.permit = permit(r, func(p *Permit) { p.Expired = func(time.Time) bool { return true } })
			},
			"the answer is late": func(r *recorded) {
				r.record.permit = permit(r, func(*Permit) { time.Sleep(testTiming.Command) })
			},
			"the consent has gone": func(r *recorded) {
				r.record.after = at(func() error {
					_, err := r.session.Consent(r.req.Scope.Other, false)
					return err
				})
			},
		} {
			t.Run(string(op)+"/"+name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r := newRecorded(t)
					breakIt(r)
					a := r.reserve()
					if err := r.bringIn(a); err == nil || errors.Is(err, ErrCleanupUnconfirmed) {
						t.Fatalf("a command without a permit: %v", err)
					}
					if n := r.count("> " + string(op)); n != 0 {
						t.Fatalf("%d commands were sent: %q", n, r.all())
					}
					r.gone(a)
					r.nextIs(nil)
				})
			})
		}
	}
}

// TestACommandThatWasNotSentIsWrittenDown, so that the record knows what is at the provider.
func TestACommandThatWasNotSentIsWrittenDown(t *testing.T) {
	for op, want := range map[Operation]string{Create: "finish create nothing", Attach: "finish attach present"} {
		synctest.Test(t, func(t *testing.T) {
			r := newRecorded(t)
			r.record.permit = func(p Permit) Permit {
				if r.count("begin "+string(op)) > 0 {
					p.Expired = func(time.Time) bool { return true }
				}
				return p
			}
			if err := r.bringIn(r.reserve()); !errors.Is(err, ErrStale) {
				t.Fatal(err)
			}
			if n := r.count(want); n != 1 {
				t.Fatalf("%q was written %d times: %q", want, n, r.all())
			}
		})
	}
}

// TestACommandEndsWithItsPermit: a provider that hangs is given up before the settle time begins.
func TestACommandEndsWithItsPermit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		started := time.Now()
		r.provider.onCreate = func(ctx context.Context) error {
			<-ctx.Done()
			if took := time.Since(started); took != testTiming.Command {
				t.Errorf("the create ended after %v", took)
			}
			return ctx.Err()
		}
		a := r.reserve()
		if err := r.allocate(a); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatal(err)
		}
		r.gone(a)
	})
}

// TestTheResultOfACommandIsWrittenOnce for each outcome.
func TestTheResultOfACommandIsWrittenOnce(t *testing.T) {
	lost := errors.New("reply lost")
	for name, tc := range map[string]struct {
		create, attach error
		want           string
	}{
		"create worked":  {want: "finish create present"},
		"attach worked":  {want: "finish attach present"},
		"create refused": {create: createRefusal{definite: true}, want: "finish create nothing"},
		"create unclear": {create: lost, want: "finish create unclear"},
		"attach unclear": {attach: lost, want: "finish attach unclear"},
		"attach refused": {attach: createRefusal{definite: true}, want: "finish attach unclear"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRecorded(t)
				r.provider.onCreate = func(context.Context) error { return tc.create }
				r.provider.onAttach = func(context.Context) error { return tc.attach }
				broken := tc.create
				if broken == nil {
					broken = tc.attach
				}
				if err := r.bringIn(r.reserve()); !errors.Is(err, broken) {
					t.Fatal(err)
				}
				if n := r.count(tc.want); n != 1 {
					t.Fatalf("%q was written %d times: %q", tc.want, n, r.all())
				}
			})
		})
	}
}

// TestALateCreateNeverMeetsANewAssistant lets the create take effect after everybody gave up on it.
func TestALateCreateNeverMeetsANewAssistant(t *testing.T) {
	for _, late := range []time.Duration{0, 50 * time.Millisecond, time.Second, testTiming.Command, settled - time.Millisecond} {
		t.Run(late.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRecorded(t)
				r.provider.onCreate = func(context.Context) error { return errors.New("reply lost") }
				a := r.reserve()
				started := time.Now()
				time.AfterFunc(late, func() { r.provider.set(a.ResourceID(), true) })
				done := make(chan error, 1)
				go func() { done <- r.allocate(a) }()
				time.Sleep(settled - time.Millisecond)
				synctest.Wait()
				r.nextIs(ErrBusy)
				if err := <-done; errors.Is(err, ErrCleanupUnconfirmed) {
					t.Fatal(err)
				}
				if took := time.Since(started); took < settled {
					t.Fatalf("the reservation was free after %v", took)
				}
				r.gone(a)
				r.nextIs(nil)
			})
		})
	}
}

func TestACreateThatNeverTookEffectFreesTheReservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		r.provider.onCreate = func(context.Context) error { return errors.New("reply lost") }
		started := time.Now()
		if err := r.allocate(r.reserve()); errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatal(err)
		}
		if took := time.Since(started); took != settled {
			t.Fatalf("the reservation was free after %v", took)
		}
		r.nextIs(nil)
	})
}

// TestAResourceThatStaysIsRemovedAgain with growing pauses.
func TestAResourceThatStaysIsRemovedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		a := r.open()
		time.Sleep(settled)
		var at []time.Duration
		started := time.Now()
		r.provider.onRemove = func(context.Context) error {
			at = append(at, time.Since(started))
			if len(at) < 7 {
				return errors.New("not now")
			}
			return nil
		}
		if err := a.Remove(t.Context(), r.provider); err != nil {
			t.Fatal(err)
		}
		const ms = time.Millisecond
		if want := []time.Duration{0, 0, 100 * ms, 300 * ms, 700 * ms, 1500 * ms, 2500 * ms}; !slices.Equal(at, want) {
			t.Fatalf("removed at %v, want %v", at, want)
		}
		if n := r.count("close"); n != 1 {
			t.Fatalf("closed %d times", n)
		}
		r.gone(a)
	})
}

// TestARecordThatHangsNeverHoldsTheAssistant: the record stops to answer at each step, and someone removes the assistant.
func TestARecordThatHangsNeverHoldsTheAssistant(t *testing.T) {
	for _, tc := range []struct {
		step    string
		created bool
	}{
		{"begin create", false},
		{"finish create present", true},
		{"begin attach", true},
		{"finish attach present", true},
		{"activate", true},
	} {
		t.Run(tc.step, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRecorded(t)
				down := false
				r.record.before = func(ctx context.Context, step string) error {
					down = down || step == tc.step
					if down {
						<-ctx.Done()
						return ctx.Err()
					}
					return nil
				}
				a := r.reserve()
				done := make(chan error, 1)
				go func() { done <- r.bringIn(a) }()
				time.Sleep(time.Second)
				synctest.Wait()
				if r.count(tc.step) != 1 || r.provider.has(a.ResourceID()) != tc.created {
					t.Fatalf("steps %q", r.all())
				}
				// Frames and people go on beside it.
				if err := a.withAudio(func() error { return nil }); !errors.Is(err, ErrStale) {
					t.Fatalf("audio: %v", err)
				}
				if _, err := openMedia(a); !errors.Is(err, ErrBusy) {
					t.Fatalf("open: %v", err)
				}
				if _, err := r.session.Consent(r.req.Scope.Other, true); err != nil {
					t.Fatal(err)
				}
				asked := time.Now()
				if err := a.Remove(t.Context(), r.provider); !errors.Is(err, ErrBusy) {
					t.Fatalf("remove beside the step: %v", err)
				}
				if err := <-done; !errors.Is(err, ErrCleanupUnconfirmed) {
					t.Fatalf("a removal without the record: %v", err)
				}
				if tc.created && !r.provider.removedAt.Equal(asked) {
					t.Fatalf("removed %v after the request", r.provider.removedAt.Sub(asked))
				}
				if took := time.Since(asked); took > 5*time.Second {
					t.Fatalf("gave up after %v", took)
				}
				r.record.before = nil
				r.stillHeld(a)
				if err := a.Remove(t.Context(), r.provider); err != nil {
					t.Fatal(err)
				}
				r.gone(a)
				r.nextIs(nil)
			})
		})
	}
}

// TestStopAndFramesGoOnBesideARecordThatHangs: Stop ends the step and the resource goes at once. While the removal then waits
// for the record, everything else answers.
func TestStopAndFramesGoOnBesideARecordThatHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		r.record.before = func(ctx context.Context, step string) error {
			if step == "activate" || step == "close" {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}
		a := r.reserve()
		done := make(chan error, 1)
		go func() { done <- r.bringIn(a) }()
		synctest.Wait()
		a.Stop()
		synctest.Wait()
		if r.provider.has(a.ResourceID()) || r.count("close") != 1 {
			t.Fatalf("steps %q", r.all())
		}
		if err := a.withAudio(func() error { return nil }); !errors.Is(err, ErrStale) {
			t.Fatalf("audio: %v", err)
		}
		if _, err := r.session.Consent(r.req.Scope.Other, false); err != nil || a.State() != Closing {
			t.Fatalf("state %s: %v", a.State(), err)
		}
		if err := <-done; !errors.Is(err, ErrStale) || !errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatal(err)
		}
	})
}

// TestAStepOfTheRecordHasALimit: a step that hangs ends without anybody who removes.
func TestAStepOfTheRecordHasALimit(t *testing.T) {
	const limit = 5 * time.Second
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		r.record.before = func(ctx context.Context, step string) error {
			if step == "finish create present" || step == "reserve" && r.count("reserve") == 1 {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}
		started := time.Now()
		_, _, err := r.session.Reserve(r.req.Scope.Owner, r.req)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) != limit {
			t.Fatalf("reserve ended after %v: %v", time.Since(started), err)
		}
		a := r.reserve()
		started = time.Now()
		if err := r.allocate(a); !errors.Is(err, context.DeadlineExceeded) || r.provider.removedAt.Sub(started) != limit {
			t.Fatalf("removed after %v: %v", r.provider.removedAt.Sub(started), err)
		}
		r.gone(a)
	})
}

// TestARequestThatIsBeingStored lets nobody in, and a removal ends it.
func TestARequestThatIsBeingStored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		r.record.before = func(ctx context.Context, _ string) error { <-ctx.Done(); return ctx.Err() }
		done := make(chan error, 1)
		go func() {
			_, _, err := r.session.Reserve(r.req.Scope.Owner, r.req)
			done <- err
		}()
		synctest.Wait()
		a, fresh, err := r.session.Reserve(r.req.Scope.Owner, r.req)
		if err != nil || fresh {
			t.Fatalf("the same request: fresh=%t err=%v", fresh, err)
		}
		if name := a.ResourceID(); name != "" {
			t.Fatalf("a name that is not stored yet: %q", name)
		}
		_, openErr := openMedia(a)
		for what, err := range map[string]error{"open": openErr, "attach": r.attach(a), "allocate": r.allocate(a)} {
			if !errors.Is(err, ErrBusy) {
				t.Errorf("%s: %v", what, err)
			}
		}
		started := time.Now()
		if err := a.Remove(t.Context(), r.provider); !errors.Is(err, ErrBusy) {
			t.Fatalf("remove: %v", err)
		}
		if err := <-done; !errors.Is(err, context.Canceled) || time.Since(started) != 0 {
			t.Fatalf("after %v: %v", time.Since(started), err)
		}
		if a.State() != Ended || len(r.all()) != 1 {
			t.Fatalf("state %s, steps %q", a.State(), r.all())
		}
	})
}

// TestARecordThatIsDownDuringTheRemoval: the resource goes, the reservation stays, and a later removal ends it.
func TestARecordThatIsDownDuringTheRemoval(t *testing.T) {
	down := errors.New("the record is down")
	for _, at := range []string{"close", "confirm"} {
		t.Run(at, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRecorded(t)
				a := r.open()
				r.record.before = func(_ context.Context, step string) error {
					if step == at {
						return down
					}
					return nil
				}
				if err := a.Remove(t.Context(), r.provider); !errors.Is(err, ErrCleanupUnconfirmed) || !errors.Is(err, down) {
					t.Fatal(err)
				}
				r.stillHeld(a)
				r.record.before = nil
				if err := a.Remove(t.Context(), r.provider); err != nil {
					t.Fatal(err)
				}
				r.gone(a)
				r.nextIs(nil)
			})
		})
	}
}

// TestALostBeginWaitsForTheSettleTime: the session sent nothing, but the record does not know that.
func TestALostBeginWaitsForTheSettleTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		r.record.after = func(_ context.Context, step string) error {
			if step == "begin create" {
				return errors.New("answer lost")
			}
			return nil
		}
		started := time.Now()
		if err := r.allocate(r.reserve()); err == nil || errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatal(err)
		}
		if took := time.Since(started); took != settled {
			t.Fatalf("free after %v", took)
		}
		r.nextIs(nil)
	})
}

func TestAnActivationWithoutACommandAsksNobodyAndEndsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		a := r.reserve()
		started := time.Now()
		if err := a.Remove(t.Context(), r.provider); err != nil || time.Since(started) != 0 {
			t.Fatalf("after %v: %v", time.Since(started), err)
		}
		if got := r.all(); !slices.Equal(got, []string{"reserve", "close", "confirm"}) {
			t.Fatalf("steps %q", got)
		}
		r.nextIs(nil)
	})
}

func TestARemovalThatWasGivenUpGoesOnLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		a := r.open()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		started := time.Now()
		if err := a.Remove(ctx, r.provider); !errors.Is(err, ErrCleanupUnconfirmed) || !errors.Is(err, context.DeadlineExceeded) ||
			time.Since(started) != time.Second {
			t.Fatalf("after %v: %v", time.Since(started), err)
		}
		r.stillHeld(a)
		if err := a.Remove(t.Context(), r.provider); err != nil {
			t.Fatal(err)
		}
		r.gone(a)
		r.nextIs(nil)
	})
}

// TestAWaitOfZeroIsNoBusyLoop, when a record says that it settles and names no time.
func TestAWaitOfZeroIsNoBusyLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		a := r.open()
		r.record.before = func(_ context.Context, step string) error {
			if step == "confirm" {
				return &SettlingError{}
			}
			return nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if err := a.Remove(ctx, r.provider); !errors.Is(err, ErrCleanupUnconfirmed) || r.count("confirm") > 51 {
			t.Fatalf("asked %d times: %v", r.count("confirm"), err)
		}
	})
}

// TestAProviderThatHangsDoesNotHoldTheRecord: the activation is closed there after the limit of one request.
func TestAProviderThatHangsDoesNotHoldTheRecord(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		a := r.open()
		started := time.Now()
		r.provider.onRemove = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
		r.record.before = func(_ context.Context, step string) error {
			if took := time.Since(started); step == "close" && took != 5*time.Second {
				t.Errorf("closed after %v", took)
			}
			return nil
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if err := a.Remove(ctx, r.provider); !errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatal(err)
		}
		if r.count("close") != 1 || r.count("> remove") < 2 || a.State() != Closing {
			t.Fatalf("state %s, steps %q", a.State(), r.all())
		}
	})
}

// TestTheGateClosesForGood at the first frame that the record does not allow, in each direction.
func TestTheGateClosesForGood(t *testing.T) {
	for _, inward := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			r := newRecorded(t)
			a := r.open()
			transport := &testAudio{}
			audio := a.GuardAudio(transport)
			received := 0
			audio.SetAudioHandler(func([]int16) { received++ })
			frame := func(in bool) {
				if in {
					transport.handler(nil)
				} else if err := audio.Play(nil); err != nil && !errors.Is(err, ErrStale) {
					t.Fatal(err)
				}
			}
			for range 3 {
				frame(true)
				frame(false)
			}
			if received != 3 || transport.played != 3 || r.record.asked.Load() != 6 {
				t.Fatalf("received %d, played %d, asked %d times", received, transport.played, r.record.asked.Load())
			}
			r.record.silent.Store(true)
			frame(inward)
			if a.Lifetime().Err() == nil || a.State() != Closing {
				t.Fatalf("state %s after a refused frame", a.State())
			}
			r.record.silent.Store(false)
			frame(true)
			frame(false)
			if received != 3 || transport.played != 3 {
				t.Fatalf("received %d and played %d after the gate closed", received, transport.played)
			}
		})
	}
}

// TestConsentWithdrawnDuringAStep of the record: no audio, and the assistant is taken out.
func TestConsentWithdrawnDuringAStep(t *testing.T) {
	for _, step := range []string{
		"reserve", "begin create", "finish create present", "begin attach", "finish attach present", "activate",
	} {
		t.Run(step, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRecorded(t)
				r.record.after = func(_ context.Context, now string) error {
					if now == step {
						_, err := r.session.Consent(r.req.Scope.Other, false)
						return err
					}
					return nil
				}
				a, _, err := r.session.Reserve(r.req.Scope.Owner, r.req)
				if err != nil {
					t.Fatal(err)
				}
				if err := a.ConfirmAnnouncement(); (err == nil) != (step != "reserve") {
					t.Fatal(err)
				}
				if err := r.bringIn(a); !errors.Is(err, ErrStale) {
					t.Fatal(err)
				}
				if err := a.withAudio(func() error { return nil }); !errors.Is(err, ErrStale) {
					t.Fatalf("audio: %v", err)
				}
				if err := a.Remove(t.Context(), r.provider); err != nil {
					t.Fatal(err)
				}
				r.gone(a)
				r.nextIs(nil)
			})
		})
	}
}

// TestEqualRequestsBesideASlowRecord: one is fresh, another ID is refused, and a failure ends the activation for all.
func TestEqualRequestsBesideASlowRecord(t *testing.T) {
	for _, fails := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			r := newRecorded(t)
			down := errors.New("down")
			r.record.before = func(context.Context, string) error {
				time.Sleep(time.Second)
				if fails {
					return down
				}
				return nil
			}
			var fresh, failed, same atomic.Int32
			var first atomic.Pointer[Activation]
			var wg sync.WaitGroup
			for range 12 {
				wg.Go(func() {
					a, isFresh, err := r.session.Reserve(r.req.Scope.Owner, r.req)
					if errors.Is(err, down) {
						failed.Add(1)
						return
					}
					if err != nil {
						t.Error(err)
						return
					}
					if isFresh {
						fresh.Add(1)
					}
					if first.CompareAndSwap(nil, a) || first.Load() == a {
						same.Add(1)
					}
				})
			}
			time.Sleep(time.Millisecond)
			r.nextIs(ErrBusy)
			wg.Wait()
			a := first.Load()
			if !fails {
				if fresh.Load() != 1 || same.Load() != 12 || a.State() != Reserved {
					t.Fatalf("%d fresh, %d the same, state %s", fresh.Load(), same.Load(), a.State())
				}
				return
			}
			if failed.Load() != 1 || same.Load() != 11 || a.State() != Ended {
				t.Fatalf("%d failed, %d the same, state %s", failed.Load(), same.Load(), a.State())
			}
			if err := a.Remove(t.Context(), r.provider); err != nil {
				t.Fatal(err)
			}
			r.record.before = nil
			if r.reserve() == a {
				t.Fatal("the failed activation came back")
			}
		})
	}
}

// TestAKnownActivationIsOnlyCleanedUp: the record knows it from an earlier life, in each state.
func TestAKnownActivationIsOnlyCleanedUp(t *testing.T) {
	for state, earlier := range map[State]func(*recorded, *Activation) error{
		Reserved: (*recorded).allocate,
		Active:   (*recorded).bringIn,
		Closing: func(r *recorded, a *Activation) error {
			return errors.Join(r.bringIn(a), r.record.Close(r.t.Context(), a.request.ID))
		},
		Ended: func(r *recorded, a *Activation) error { return a.Remove(r.t.Context(), r.provider) },
	} {
		t.Run(string(state), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				before := newRecorded(t)
				old := before.reserve()
				if err := earlier(before, old); err != nil {
					t.Fatal(err)
				}
				r := newRecordedOn(t, before.record)
				r.provider = before.provider
				a, fresh, err := r.session.Reserve(r.req.Scope.Owner, r.req)
				if err != nil || fresh || a.ResourceID() != old.ResourceID() {
					t.Fatalf("fresh=%t name=%q want %q err=%v", fresh, a.ResourceID(), old.ResourceID(), err)
				}
				if got := a.State(); got != Closing && state != Ended || got != Ended && state == Ended {
					t.Fatalf("state %s", got)
				}
				sent := r.count("> create") + r.count("> attach")
				_, openErr := openMedia(a)
				for what, err := range map[string]error{
					"announce": a.ConfirmAnnouncement(), "open": openErr, "attach": r.attach(a), "allocate": r.allocate(a),
					"audio": a.withAudio(func() error { return nil }),
				} {
					if !errors.Is(err, ErrStale) {
						t.Errorf("%s: %v", what, err)
					}
				}
				if r.count("> create")+r.count("> attach") != sent {
					t.Fatal("a known activation was brought in again")
				}
				if state != Ended {
					r.nextIs(ErrBusy)
				}
				left, started := r.provider.has(a.ResourceID()), time.Now()
				if err := a.Remove(t.Context(), r.provider); err != nil {
					t.Fatal(err)
				}
				if left && !r.provider.removedAt.Equal(started) {
					t.Fatalf("removed %v after the request", r.provider.removedAt.Sub(started))
				}
				r.gone(a)
				r.nextIs(nil)
			})
		})
	}
}

// TestALostAnswerOfReserveCanBeCleanedUp: the repeat is not fresh, and after its removal a new one is.
func TestALostAnswerOfReserveCanBeCleanedUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		r.record.after = func(_ context.Context, step string) error {
			if step == "reserve" && r.count("reserve") == 1 {
				return errors.New("answer lost")
			}
			return nil
		}
		if _, _, err := r.session.Reserve(r.req.Scope.Owner, r.req); err == nil {
			t.Fatal("a lost answer is no error")
		}
		r.nextIs(ErrBusy)
		a, fresh, err := r.session.Reserve(r.req.Scope.Owner, r.req)
		if err != nil || fresh || a.State() != Closing {
			t.Fatalf("the repeat: fresh=%t err=%v", fresh, err)
		}
		if err := a.Remove(t.Context(), r.provider); err != nil {
			t.Fatal(err)
		}
		r.nextIs(nil)
	})
}

func TestTheGrantIsPartOfTheRequest(t *testing.T) {
	r := newRecorded(t)
	for name, grant := range map[string]string{"empty": "", "too long": strings.Repeat("ä", 256), "no text": "\xff"} {
		wrong := r.req
		wrong.Grant = grant
		if _, _, err := r.session.Reserve(r.req.Scope.Owner, wrong); !errors.Is(err, ErrDenied) {
			t.Errorf("%s: %v", name, err)
		}
	}
	r.req.Grant = strings.Repeat("ä", 255)
	a := r.reserve()
	other := r.req
	other.Grant = "another"
	if _, _, err := r.session.Reserve(r.req.Scope.Owner, other); !errors.Is(err, ErrConflict) {
		t.Errorf("another grant: %v", err)
	}
	want := Entry{
		ID: r.req.ID, ResourceID: a.ResourceID(), Scope: r.req.Scope, Grant: r.req.Grant,
		ConsentRevision: r.req.ConsentRevision, Permission: time.Minute,
	}
	if stored := r.record.entries[r.req.ID].Entry; stored != want {
		t.Errorf("stored %+v\nwant %+v", stored, want)
	}
}

// TestNoLogAndNoErrorNamesAPerson or a grant, when every step fails.
func TestNoLogAndNoErrorNamesAPerson(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, req, a, logs := announcedForAllocation(t)
		said := []error{a.AllocateResource(t.Context(), &allocationInventory{}, func(context.Context, string) error {
			return errors.New("refused")
		})}
		_, _, err := s.Reserve(req.Scope.Other, req)
		said = append(said, err)
		text := logs.String() + errors.Join(said...).Error()
		for _, secret := range []string{req.Grant, req.Scope.Owner.Principal, req.Scope.Other.Principal, req.Scope.Other.Tenant} {
			if strings.Contains(text, secret) {
				t.Errorf("%q is in %s", secret, text)
			}
		}
	})
}

// TestAFailedRemovalIsRepeatedAtOnce: the assistant does not stay in the call for the settle time because one request
// was lost.
func TestAFailedRemovalIsRepeatedAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		a := r.open()
		start := time.Now()
		r.provider.onRemove = func(context.Context) error {
			if time.Since(start) < 2*time.Second {
				return errors.New("down")
			}
			return nil
		}
		if err := a.Remove(t.Context(), r.provider); err != nil {
			t.Fatal(err)
		}
		r.gone(a)
		if after := r.provider.removedAt.Sub(start); after > 3*time.Second {
			t.Errorf("removed %s after the request, the provider was back after 2 s", after)
		}
		if n := r.count("> remove"); n < 3 || n > 8 {
			t.Errorf("%d requests to remove, steps %q", n, r.all())
		}
		if took := time.Since(start); took != testTiming.Command+testTiming.Settle {
			t.Errorf("the end came after %s", took)
		}
	})
}

// TestARemovalIsRepeatedBesideARecordThatIsDown: the provider loses the first request and the record fails at the same time.
func TestARemovalIsRepeatedBesideARecordThatIsDown(t *testing.T) {
	down := errors.New("down")
	for _, at := range []string{"close", "confirm"} {
		for _, hangs := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s hangs=%t", at, hangs), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					r := newRecorded(t)
					a := r.open()
					start := time.Now()
					r.provider.onRemove = func(context.Context) error {
						if time.Since(start) < 2*time.Second {
							return down
						}
						return nil
					}
					r.record.before = func(ctx context.Context, step string) error {
						if step != at {
							return nil
						}
						if hangs {
							<-ctx.Done()
						}
						return down
					}
					ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
					defer cancel()
					if err := a.Remove(ctx, r.provider); !errors.Is(err, ErrCleanupUnconfirmed) || !errors.Is(err, down) {
						t.Fatal(err)
					}
					if after := r.provider.removedAt.Sub(start); after > 2*time.Second+2*requestLimit {
						t.Errorf("removed only after %s", after)
					}
					if ctx.Err() != nil {
						t.Error("the removal went on after the provider had taken it")
					}
					r.stillHeld(a)
					r.record.before = nil
					if err := a.Remove(t.Context(), r.provider); err != nil {
						t.Fatal(err)
					}
					r.gone(a)
				})
			})
		}
	}
}
