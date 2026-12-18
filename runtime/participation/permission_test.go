// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

const renewPermission = "renew permission"

// permitted runs test with an active assistant whose permission is 4 seconds long. The margin is 1, so audio ends at second 3.
func permitted(t *testing.T, test func(w *world)) {
	t.Helper()
	owned(t, func(w *world) {
		e := entry("one")
		e.Permission = 4 * time.Second
		_, err := w.call.Reserve(w.t.Context(), e)
		w.ok("reserve", err)
		w.command("one", participation.Create)
		w.command("one", participation.Attach)
		w.ok("activate", w.call.Activate(w.t.Context(), "one"))
		w.audio(true)
		test(w)
	})
}

// renews renews the permission and wants this end, counted from the start of the call.
func (w *world) renews(permission, want time.Duration) {
	w.t.Helper()
	end, err := w.call.RenewPermission(w.t.Context(), "one", permission)
	w.ok("renew the permission", err)
	if got := end.Sub(w.started); got != want {
		w.t.Fatalf("the end is after %v, want %v", got, want)
	}
}

func (w *world) renewalRefused(want error) {
	w.t.Helper()
	_, err := w.call.RenewPermission(w.t.Context(), "one", time.Hour)
	w.refused("renew the permission", err, want)
}

// silentForGood wants no audio, also not for an earlier frame, and that the store is not asked again.
func (w *world) silentForGood() {
	w.t.Helper()
	w.audio(false)
	if w.call.AudioAllowed(w.started) {
		w.t.Fatal("audio again for an earlier frame")
	}
	asked := w.store.count(renewPermission)
	w.renewalRefused(participation.ErrRefused)
	w.audio(false)
	if w.store.count(renewPermission) != asked {
		w.t.Fatal("the store was asked, and it could have said yes")
	}
}

func TestARenewedPermissionKeepsTheAudioOpen(t *testing.T) {
	permitted(t, func(w *world) {
		w.at(2 * time.Second)
		lease := w.call.ownership.Load()
		w.renews(4*time.Second, 5*time.Second)
		var stored time.Time
		w.store.edit(func() { stored = w.store.leaseUntil })
		if w.call.ownership.Load() != lease || !stored.Equal(w.started.Add(8*time.Second)) {
			w.t.Fatal("the renewal of the permission changed the lease of the owner")
		}
		w.at(4 * time.Second)
		w.audio(true)
		w.renews(2*time.Second, 5*time.Second) // shorter, so the old end stays
		w.renews(5*time.Second, 8*time.Second)
		w.at(8*time.Second - 1)
		w.audio(true)
		w.at(8 * time.Second)
		w.silentForGood()
	})
}

// The lease goes on for a long time. It does not extend the permission.
func TestTheLeaseDoesNotRenewThePermission(t *testing.T) {
	permitted(t, func(w *world) {
		w.at(3*time.Second - 1)
		w.audio(true)
		w.at(3 * time.Second)
		if w.call.ownership.Load().Expired(time.Now()) {
			w.t.Fatal("the test did not prepare what it names")
		}
		w.silentForGood()
	})
}

// The audio has no permission of its own: without the lease a long permission opens nothing.
func TestThePermissionDoesNotRenewTheLease(t *testing.T) {
	permitted(t, func(w *world) {
		w.store.setBefore(fails("renew", "claim"))
		w.at(time.Second)
		w.renews(time.Hour, time.Hour)
		w.at(5*time.Second - 1)
		w.audio(true)
		w.at(5 * time.Second)
		w.silentForGood()
		w.store.setBefore(nil)
	})
}

func TestOnlyTheLiveActivationIsRenewed(t *testing.T) {
	owned(t, func(w *world) {
		w.renewalRefused(participation.ErrRefused)
		w.active("two")
		w.renewalRefused(participation.ErrRefused)
		if w.store.count(renewPermission) != 0 {
			w.t.Fatal("the store was asked")
		}
		w.audio(true)
	})
}

// A renewal is no command to the media server: what was only reserved still ends without a look.
func TestARenewalBeginsNothing(t *testing.T) {
	owned(t, func(w *world) {
		w.reserve("one")
		w.renews(2*time.Hour, 2*time.Hour-time.Second)
		w.ok("close", w.call.Close(w.t.Context(), "one"))
		w.ok("confirm", w.call.ConfirmGone(w.t.Context(), "one", func(context.Context) (bool, error) {
			w.t.Error("the provider was asked")
			return false, nil
		}))
	})
}

// The database has the longer permission, and this process does not know it. So the old end counts until a renewal has an answer.
func TestARenewalWhoseAnswerWasLost(t *testing.T) {
	for name, again := range map[string]bool{"is asked again": true, "is not asked again": false} {
		t.Run(name, func(t *testing.T) {
			permitted(t, func(w *world) {
				w.at(time.Second)
				w.store.setAfter(fails(renewPermission))
				w.renewalRefused(errDatabase)
				w.store.setAfter(nil)
				var stored time.Time
				w.store.edit(func() { stored = w.store.rows[0].PermissionUntil })
				if left := time.Until(stored); left != time.Hour {
					w.t.Fatalf("%v left in the database: the test did not prepare what it names", left)
				}
				if again {
					w.renews(4*time.Second, 4*time.Second)
				}
				w.at(3*time.Second - 1)
				w.audio(true)
				w.at(3 * time.Second)
				w.audio(again)
				if !again {
					w.silentForGood()
					w.at(4 * time.Second)
					w.state("one", "closing absent") // the loop writes it, although the database has a longer permission
				}
			})
		})
	}
}

// late is a hook: the store has written the renewal, and its answer comes at this moment, also after the end of the context.
func (w *world) late(at time.Duration) hook {
	return func(_ context.Context, op string) error {
		if op == renewPermission {
			time.Sleep(at - time.Since(w.started))
		}
		return nil
	}
}

// No frame comes while the request runs, so only the renewal itself can see that the old end has passed.
func TestAnAnswerAfterTheOldEndOpensNothing(t *testing.T) {
	for name, c := range map[string]struct {
		answer time.Duration
		good   bool
	}{"just before": {3*time.Second - 1, true}, "at the end": {3 * time.Second, false}, "after it": {10 * time.Second, false}} {
		t.Run(name, func(t *testing.T) {
			permitted(t, func(w *world) {
				w.at(time.Second)
				w.store.setAfter(w.late(c.answer))
				if c.good {
					w.renews(time.Hour, time.Hour)
					w.at(20 * time.Second)
					w.audio(true)
					return
				}
				w.renewalRefused(participation.ErrRefused)
				w.store.setAfter(nil)
				w.silentForGood()
			})
		})
	}
}

// A frame between the old end and the answer closes the audio, and the answer does not open it.
func TestAFrameAfterTheOldEndClosesTheAudioForTheAnswerToo(t *testing.T) {
	permitted(t, func(w *world) {
		w.at(2 * time.Second)
		w.store.setAfter(w.late(4 * time.Second))
		time.AfterFunc(1500*time.Millisecond, func() {
			if w.call.AudioAllowed(time.Now()) {
				w.t.Error("audio after the old end")
			}
		})
		w.renewalRefused(participation.ErrRefused)
		w.store.setAfter(nil)
		w.silentForGood()
	})
}

func TestARenewalWithoutAnAnswerReturnsAtTheEnd(t *testing.T) {
	permitted(t, func(w *world) {
		w.at(time.Second)
		w.store.setBefore(hangs(renewPermission))
		_, err := w.call.RenewPermission(w.t.Context(), "one", time.Hour)
		w.refused("renew the permission", err, participation.ErrRefused)
		w.refused("the reason", err, errDatabase)
		if took := time.Since(w.started); took != 3*time.Second {
			w.t.Fatalf("a database without an answer holds the renewal until %v", took)
		}
		w.store.setBefore(nil)
		w.silentForGood()
	})
}

// The machine was suspended or somebody set its clock while the request ran: the old end has passed on one clock only. Virtual time
// has no steady clock, so this Call has no loop and the real clock runs.
func TestAClockThatJumpsWhileTheRenewalRuns(t *testing.T) {
	for name, c := range map[string]struct {
		oldEnd func(now time.Time) time.Time
		want   error
	}{
		"no clock":              {func(now time.Time) time.Time { return now.Add(time.Minute) }, nil},
		"only the steady clock": {func(now time.Time) time.Time { return shiftSteady(t, now.Add(time.Minute), -time.Minute) }, participation.ErrRefused},
		"only the wall clock":   {func(now time.Time) time.Time { return shiftSteady(t, now, time.Minute) }, participation.ErrRefused},
	} {
		t.Run(name, func(t *testing.T) {
			store := newFakeStore()
			store.timing.Lease = time.Minute
			own, _, err := store.Claim(t.Context(), testKey, "me")
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := store.Reserve(t.Context(), own, participationstore.Request{ID: "one", Permission: time.Minute}); err != nil {
				t.Fatal(err)
			}
			call := &Call{config: Config{Key: testKey}, store: store}
			call.ownership.Store(&own)
			live := newActivation("one", own, time.Now().Add(time.Minute))
			call.live.Store(live)
			store.setAfter(func(context.Context, string) error {
				end := c.oldEnd(time.Now())
				live.permission.Store(&end)
				return nil
			})
			if _, err := call.RenewPermission(t.Context(), "one", time.Hour); !errors.Is(err, c.want) {
				t.Fatalf("renew the permission: %v, want %v", err, c.want)
			}
			if got := call.AudioAllowed(time.Now()); got != (c.want == nil) {
				t.Fatalf("audio is allowed: %t", got)
			}
		})
	}
}

// The lease is lost while the request runs, and the claim under the same name keeps the epoch. The database accepts the renewal. The
// audio was closed meanwhile, so it stays closed.
func TestAClaimUnderTheSameNameBesideARenewal(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.setAfter(func(ctx context.Context, op string) error {
			if op == "renew" {
				return errDatabase
			}
			return w.late(6*time.Second)(ctx, op)
		})
		w.store.setBefore(fails("close"))
		w.renewalRefused(participation.ErrRefused)
		if w.store.epoch != 1 || len(w.store.claims) != 2 || w.store.rows[0].State != participationstore.StateActive {
			w.t.Fatalf("epoch %d after %d claims: the test did not prepare what it names", w.store.epoch, len(w.store.claims))
		}
		w.store.setAfter(nil)
		w.store.setBefore(nil)
		w.silentForGood()
	})
}

func TestAWithdrawalBesideARenewalWins(t *testing.T) {
	permitted(t, func(w *world) {
		w.at(time.Second)
		w.store.setAfter(w.late(2 * time.Second))
		time.AfterFunc(500*time.Millisecond, func() { _ = w.call.Close(w.t.Context(), "one") })
		w.renewalRefused(participation.ErrRefused)
		w.store.setAfter(nil)
		w.silentForGood()
		w.state("one", "closing absent")
	})
}

// The same between the check after the request and the new end, where no test can stop a renewal.
func TestAnExtensionDoesNotOpenClosedAudio(t *testing.T) {
	now := time.Now()
	a := newActivation("one", participationstore.Ownership{}, now.Add(time.Minute))
	if end, open := a.extend(now.Add(time.Hour)); !open || !end.Equal(now.Add(time.Hour)) {
		t.Fatalf("an open one: %v, %t", end, open)
	}
	a.silenced.Store(true)
	if _, open := a.extend(now.Add(2 * time.Hour)); open {
		t.Fatal("a closed one is open")
	}
}

// Renewals beside each other and beside frames: the latest end stays.
func TestRenewalsBesideFrames(t *testing.T) {
	now := time.Now()
	own := participationstore.Ownership{ValidUntil: now.Add(time.Hour)}
	a := newActivation("one", own, now.Add(time.Minute))
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() { a.extend(now.Add(time.Minute + time.Duration(i)*time.Second)) })
		wg.Go(func() {
			if !a.allowed(&own, now) {
				t.Error("no audio")
			}
		})
	}
	wg.Wait()
	if got := a.permission.Load().Sub(now); got != time.Minute+63*time.Second {
		t.Fatalf("the end is after %v", got)
	}
}

// The first request is shorter, and its answer comes last.
func TestTwoAnswersInReverseOrder(t *testing.T) {
	permitted(t, func(w *world) {
		w.at(time.Second)
		w.store.setAfter(w.late(2500 * time.Millisecond))
		first := make(chan time.Time, 1)
		go func() {
			end, err := w.call.RenewPermission(w.t.Context(), "one", 4*time.Second)
			if err != nil {
				w.t.Error(err)
			}
			first <- end
		}()
		w.at(2 * time.Second)
		w.store.setAfter(nil)
		w.renews(10*time.Second, 11*time.Second)
		if got := (<-first).Sub(w.started); got != 11*time.Second || time.Since(w.started) != 2500*time.Millisecond {
			w.t.Fatalf("after %v the older answer tells an end after %v, want the later one", time.Since(w.started), got)
		}
		w.at(11*time.Second - 1)
		w.audio(true)
		w.at(11 * time.Second)
		w.audio(false)
	})
}

// The store says no while the old end is still ahead here. The audio does not wait for the loop, which sees the reason later.
func TestANoOfTheStoreClosesTheAudioAtOnce(t *testing.T) {
	for _, no := range []error{
		participationstore.ErrRefused, participationstore.ErrLost, participationstore.ErrOldStore, participationstore.ErrNotFound,
	} {
		t.Run(no.Error(), func(t *testing.T) {
			permitted(t, func(w *world) {
				w.store.setBefore(func(_ context.Context, op string) error {
					if op == renewPermission {
						return no
					}
					return nil
				})
				w.at(time.Second)
				w.audio(true)
				w.renewalRefused(participation.ErrRefused)
				w.store.setBefore(nil)
				w.silentForGood()
				w.at(2 * time.Second)
				w.toldTimes(1)
				w.state("one", "closing absent")
			})
		})
	}
}

// A wrong length is a mistake of the caller, and an error of the database is no answer. The old end counts after both.
func TestWhatIsNoRefusalLeavesTheOldEnd(t *testing.T) {
	permitted(t, func(w *world) {
		for _, permission := range []time.Duration{0, time.Second} { // one second is the margin
			_, err := w.call.RenewPermission(w.t.Context(), "one", permission)
			w.refused("a permission that is too short", err, participation.ErrDenied)
			if errors.Is(err, participation.ErrRefused) {
				w.t.Fatalf("it looks like a final no: %v", err)
			}
		}
		w.store.setBefore(fails(renewPermission))
		w.renewalRefused(errDatabase)
		w.store.setBefore(nil)
		ctx, cancel := context.WithCancel(w.t.Context())
		cancel()
		_, err := w.call.RenewPermission(ctx, "one", time.Hour)
		w.refused("a context that has ended", err, context.Canceled)
		w.at(3*time.Second - 1)
		w.audio(true)
		w.at(3 * time.Second)
		w.audio(false)
	})
}

// A renewal that waits for the store holds nothing that a frame needs, and the longer end costs no allocation.
func TestAFrameDoesNotWaitForARenewal(t *testing.T) {
	permitted(t, func(w *world) {
		w.renews(time.Hour, time.Hour-time.Second)
		w.store.setBefore(hangs(renewPermission))
		ctx, cancel := context.WithCancel(w.t.Context())
		returned := make(chan error, 1)
		go func() {
			_, err := w.call.RenewPermission(ctx, "one", 2*time.Hour)
			returned <- err
		}()
		synctest.Wait()
		now := time.Now()
		if n := testing.AllocsPerRun(100, func() { w.call.AudioAllowed(now) }); n != 0 {
			w.t.Errorf("%v allocations for a frame", n)
		}
		w.audio(true)
		cancel()
		w.refused("renew", <-returned, errDatabase)
		w.audio(true) // an error of the database is no refusal
		w.store.setBefore(nil)
	})
}

// bridge is the media server with an attach that always works.
type bridge struct{ *provider }

func (bridge) Attach(context.Context, string, string) error { return nil }

// A session keeps its assistant on this record: it stays while the database renews, and leaves by itself when it does not. Its lifetime
// ends with the margin, and no frame comes meanwhile.
func TestASessionKeepsItsAssistantOnACall(t *testing.T) {
	owned(t, func(w *world) {
		ctx, scope := w.t.Context(), testScope(testKey)
		session, err := participation.New(ctx, scope, w.call, "test", 4*time.Second, 1)
		w.ok("session", err)
		_, err = session.Consent(scope.Owner, true)
		w.ok("consent", err)
		revision, err := session.Consent(scope.Other, true)
		w.ok("consent", err)
		a, _, err := session.Reserve(scope.Owner, participation.Request{ID: "one", Scope: scope, Grant: "grant", ConsentRevision: revision})
		w.ok("reserve", err)
		kept := make(chan error, 1)
		go func() {
			kept <- participation.Keep(ctx, a, participation.KeepConfig{
				Authority: func(context.Context, participation.Request) error { return nil },
				Inventory: w.provider, Renew: time.Second, RemoveLimit: time.Minute,
			})
		}()
		w.ok("announcement", a.ConfirmAnnouncement())
		w.ok("create", a.AllocateResource(ctx, w.provider, func(_ context.Context, id string) error { w.provider.set(id, true); return nil }))
		_, err = a.AttachMedia(ctx, "bridge", bridge{w.provider})
		w.ok("attach", err)
		w.at(20*time.Second + time.Millisecond)
		w.audio(true)
		w.store.setBefore(fails(renewPermission))
		w.at(23*time.Second - 1)
		w.ok("the lifetime before the end", a.Lifetime().Err())
		w.at(23*time.Second + time.Millisecond)
		if a.Lifetime().Err() == nil {
			w.t.Fatal("the assistant stays without a renewal")
		}
		w.audio(false)
		w.ok("keep", <-kept)
		if a.State() != participation.Ended || w.provider.has(a.ResourceID()) {
			w.t.Fatalf("the assistant is %s", a.State())
		}
	})
}
