// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// looking runs test in virtual time with an assistant that is created and not in the call yet.
func looking(t *testing.T, test func(r *recorded, a *Activation)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		r := newRecorded(t)
		a := r.reserve()
		if err := r.allocate(a); err != nil {
			t.Fatal(err)
		}
		test(r, a)
	})
}

// onLook runs do in this look at the call: 1 is the one before the attach and 2 the one after it.
func (r *recorded) onLook(number int32, do func(ctx context.Context) error) {
	var asked atomic.Int32
	r.provider.onLook = func(ctx context.Context) error {
		if asked.Add(1) == number {
			return do(ctx)
		}
		return nil
	}
}

// leftSilent wants that the assistant never had audio, that its own resource is gone, and that these are in the call.
func (r *recorded) leftSilent(a *Activation, bridge ...string) {
	r.t.Helper()
	if n := r.count("activate"); n != 0 {
		r.t.Errorf("the assistant took part: %q", r.all())
	}
	out := &testAudio{}
	if err := a.GuardAudio(out).Play(nil); !errors.Is(err, ErrStale) || out.played != 0 {
		r.t.Errorf("%d frames were played: %v", out.played, err)
	}
	if got := r.provider.inBridge(); !slices.Equal(got, bridge) {
		r.t.Errorf("in the call are %q, want %q", got, bridge)
	}
	r.gone(a)
}

// notBegun wants that the attach was neither written down nor sent.
func (r *recorded) notBegun() {
	r.t.Helper()
	if r.count("begin attach")+r.count("> attach") != 0 {
		r.t.Errorf("an attach was begun: %q", r.all())
	}
}

func hears(t *testing.T, a *Activation) {
	t.Helper()
	out := &testAudio{}
	if err := a.GuardAudio(out).Play(nil); err != nil || out.played != 1 {
		t.Fatalf("the assistant has no audio: %d frames, %v", out.played, err)
	}
}

func TestNoAttachNextToAnotherAssistant(t *testing.T) {
	for name, other := range map[string]string{
		"of this installation": "rbt-lab-00000000000000000000000000000000", "of another installation": "rbt-other-1", "of no known form": "rbt-",
	} {
		t.Run(name, func(t *testing.T) {
			looking(t, func(r *recorded, a *Activation) {
				r.provider.join("person")
				r.provider.join(other)
				if err := r.attach(a); !errors.Is(err, ErrOtherAssistant) || errors.Is(err, ErrCleanupUnconfirmed) {
					t.Fatal(err)
				}
				r.notBegun()
				r.leftSilent(a, "person", other)
			})
		})
	}
}

func TestPeopleAreNoAssistants(t *testing.T) {
	looking(t, func(r *recorded, a *Activation) {
		people := []string{"1730000000.17", "person-rbt-lab-1", "RBT-lab-1", "rbt", "rbtlab-1"}
		for _, person := range people {
			r.provider.join(person)
		}
		if err := r.attach(a); err != nil {
			t.Fatal(err)
		}
		hears(t, a)
	})
}

func TestAnotherAssistantThatComesWithTheAttach(t *testing.T) {
	looking(t, func(r *recorded, a *Activation) {
		const other = "rbt-other-1"
		r.provider.onAttach = func(context.Context) error { r.provider.join(other); return nil }
		if err := r.attach(a); !errors.Is(err, ErrOtherAssistant) || errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatal(err)
		}
		r.leftSilent(a, other)
	})
}

func TestAnAttachThatChangedNothing(t *testing.T) {
	looking(t, func(r *recorded, a *Activation) {
		r.provider.join("person")
		r.provider.ineffective = true
		if err := r.attach(a); !errors.Is(err, errNotInCall) || errors.Is(err, ErrOtherAssistant) || errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatal(err)
		}
		r.leftSilent(a, "person")
	})
}

// Each look can fail, hang, answer too late, or see the permission go. The hooks take the lock of the session, so a look that runs
// under it would not end.
func TestNoAudioWithoutAnAnswerOfBothLooks(t *testing.T) {
	broken := errors.New("the media server fails")
	for number, name := range map[int32]string{1: "before the attach", 2: "after the attach"} {
		for what, c := range map[string]struct {
			look func(r *recorded, ctx context.Context) error
			want error
		}{
			"fails": {func(*recorded, context.Context) error { return broken }, broken},
			"hangs": {func(r *recorded, ctx context.Context) error {
				began := time.Now()
				<-ctx.Done()
				if took := time.Since(began); took != requestLimit {
					r.t.Errorf("a look had %v, want %v", took, requestLimit)
				}
				return ctx.Err()
			}, context.DeadlineExceeded},
			"answers after its limit": {func(*recorded, context.Context) error {
				time.Sleep(requestLimit + time.Second)
				return nil
			}, context.DeadlineExceeded},
			"sees the consent go": {func(r *recorded, ctx context.Context) error {
				if _, err := r.session.Consent(r.req.Scope.Other, false); err != nil || ctx.Err() == nil {
					r.t.Errorf("the withdrawal did not end the look: %v", err)
				}
				return nil
			}, ErrStale},
		} {
			t.Run(name+"/"+what, func(t *testing.T) {
				looking(t, func(r *recorded, a *Activation) {
					r.onLook(number, func(ctx context.Context) error { return c.look(r, ctx) })
					if err := r.attach(a); !errors.Is(err, c.want) || errors.Is(err, ErrCleanupUnconfirmed) {
						t.Fatal(err)
					}
					if number == 1 {
						r.notBegun()
					}
					r.leftSilent(a)
				})
			})
		}
	}
}

// sameCall returns two sessions in one call that know nothing of each other: the database lost a row. Each has created its assistant.
func sameCall(t *testing.T) (rs [2]*recorded, as [2]*Activation) {
	t.Helper()
	for i := range rs {
		rs[i] = newRecorded(t)
		if i > 0 {
			rs[i].provider.spyServer = rs[0].provider.spyServer
		}
		as[i] = rs[i].reserve()
		if err := rs[i].allocate(as[i]); err != nil {
			t.Fatal(err)
		}
	}
	return rs, as
}

// Both look before either attaches, both attach before either looks again, and both have looked again before either is removed.
func TestTwoAssistantsThatComeAtTheSameMomentBothLeave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rs, as := sameCall(t)
		var looked, attached, done sync.WaitGroup
		looked.Add(2)
		attached.Add(2)
		for i, r := range rs {
			r.provider.onAttach = func(context.Context) error { looked.Done(); looked.Wait(); return nil }
			r.onLook(2, func(context.Context) error { attached.Done(); attached.Wait(); return nil })
			r.provider.onRemove = func(context.Context) error { time.Sleep(time.Second); return nil }
			done.Go(func() {
				if err := r.attach(as[i]); !errors.Is(err, ErrOtherAssistant) || errors.Is(err, ErrCleanupUnconfirmed) {
					t.Errorf("assistant %d: %v", i, err)
				}
			})
		}
		done.Wait()
		for i, r := range rs {
			r.leftSilent(as[i])
		}
	})
}

func TestALiveAssistantStaysWhenAnotherOneComes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rs, as := sameCall(t)
		if err := rs[0].attach(as[0]); err != nil {
			t.Fatal(err)
		}
		hears(t, as[0])
		if err := rs[1].attach(as[1]); !errors.Is(err, ErrOtherAssistant) || errors.Is(err, ErrCleanupUnconfirmed) {
			t.Fatal(err)
		}
		rs[1].notBegun()
		rs[1].leftSilent(as[1], as[0].ResourceID())
		hears(t, as[0])
	})
}
