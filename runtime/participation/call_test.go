// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
)

func TestOwnNeedsACompleteConfiguration(t *testing.T) {
	virtual(t, func(w *world) {
		good := testConfig("me", w.provider, w.told, w.logs)
		for name, change := range map[string]func(*Config){
			"no installation":        func(c *Config) { c.Installation = "" },
			"installation with dash": func(c *Config) { c.Installation = "te-st" },
			"no provider":            func(c *Config) { c.Provider = "" },
			"no inventory":           func(c *Config) { c.Inventory = nil },
			"no time to renew":       func(c *Config) { c.Renew = 0 },
			"nobody to tell":         func(c *Config) { c.Dismissed = nil },
			"no log":                 func(c *Config) { c.Log = nil },
		} {
			bad := good
			change(&bad)
			if call, err := own(w.t.Context(), bad, w.store); call != nil || err == nil {
				w.t.Errorf("%s: %v", name, err)
			}
		}
		if _, err := Own(w.t.Context(), good); !errors.Is(err, participationstore.ErrInvalid) {
			w.t.Errorf("no store: %v", err)
		}
		if len(w.store.steps) != 0 {
			w.t.Errorf("the store was asked: %q", w.store.steps)
		}
	})
}

func TestOwnFailsWhenAnotherProcessHasTheCall(t *testing.T) {
	owned(t, func(w *world) {
		another := testConfig("another", w.provider, w.told, w.logs)
		call, err := own(w.t.Context(), another, w.store)
		if call != nil {
			w.t.Fatal("two owners")
		}
		w.refused("own", err, participationstore.ErrOwned)
		w.store.setBefore(hangs("claim"))
		_, err = own(w.t.Context(), another, w.store)
		w.refused("own without an answer", err, errDatabase)
		if took := time.Since(w.started); took != requestLimit {
			w.t.Fatalf("a database without an answer holds Own for %v", took)
		}
	})
}

func TestTheLeaseIsRenewedOnTimeAndAudioGoesOn(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		for second := range 60 {
			w.at(time.Duration(second) * time.Second)
			w.audio(true)
		}
		for i, at := range w.store.renewals {
			if want := time.Duration(i+1) * 2 * time.Second; at.Sub(w.started) != want {
				w.t.Fatalf("renewal %d after %v, want %v", i, at.Sub(w.started), want)
			}
		}
		if len(w.store.renewals) != 29 || len(w.store.claims) != 1 {
			w.t.Fatalf("%d renewals, %d claims", len(w.store.renewals), len(w.store.claims))
		}
		w.toldTimes(0)
	})
}

func TestAFailedRenewalIsRepeatedWhileTheLeaseRuns(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.setBefore(fails("renew"))
		w.at(4500 * time.Millisecond)
		w.store.setBefore(nil)
		for _, second := range []time.Duration{5, 6, 9, 12} {
			w.at(second * time.Second)
			w.audio(true)
		}
		w.state("one", "active present")
		w.toldTimes(0)
		if len(w.store.claims) != 1 {
			w.t.Fatalf("%d claims", len(w.store.claims))
		}
	})
}

// The last good renewal was at second 2 and the lease has 100 ms more here, so audio ends before second 7.1. It is the same when the
// database fails at once and when it does not answer.
func TestAudioEndsForGoodWithTheLease(t *testing.T) {
	for name, fault := range map[string]func(...string) hook{"fails": fails, "hangs": hangs} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				end := 7100 * time.Millisecond
				w.store.timing.Lease += 100 * time.Millisecond
				w.own(w.t.Context())
				w.active("one")
				w.at(3 * time.Second)
				w.store.setBefore(fault("renew", "claim", "close"))
				w.at(end - 1)
				w.audio(true)
				w.at(end)
				w.audio(false)
				if w.call.AudioAllowed(w.started) {
					w.t.Fatal("audio again for an earlier frame")
				}
				ids, at := w.told.all()
				if len(ids) == 0 || ids[0] != "one" || at[0].Sub(w.started) != end {
					w.t.Fatalf("told %q at %v", ids, at)
				}
				// The database answers again, after the lease has ended there too.
				w.at(20 * time.Second)
				w.store.setBefore(nil)
				w.at(30 * time.Second)
				w.audio(false)
				w.state("one", "closing absent")
				w.isDone(false)
				w.remove("one")
				w.active("two")
			})
		})
	}
}

// No frame and no request comes while the lease is over. Still the audio does not open again.
func TestTheLoopClosesTheAudioWithoutAFrame(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.setAfter(fails("renew")) // the lease in the database goes on, so the claim keeps the epoch
		w.at(6 * time.Second)
		if w.store.epoch != 1 || len(w.store.claims) != 2 {
			w.t.Fatalf("epoch %d after %d claims", w.store.epoch, len(w.store.claims))
		}
		w.audio(false)
	})
}

func TestAFailedClaimIsRepeatedWithGrowingPauses(t *testing.T) {
	owned(t, func(w *world) {
		var claims []time.Duration
		w.store.setBefore(func(_ context.Context, op string) error {
			if op == "claim" {
				claims = append(claims, time.Since(w.started))
			}
			return errDatabase
		})
		w.at(15 * time.Second)
		want := []time.Duration{5000, 5200, 5600, 6400, 8000, 10000, 12000, 14000}
		for i := range want {
			want[i] *= time.Millisecond
		}
		if !slices.Equal(claims, want) {
			w.t.Fatalf("claims at %v, want %v", claims, want)
		}
	})
}

// The database does not know this owner any more, and it takes no claim for a while. Nothing hopes for the old lease meanwhile.
func TestALostOwnershipIsNotRenewed(t *testing.T) {
	owned(t, func(w *world) {
		w.store.edit(func() { w.store.owner = "" })
		w.store.setBefore(fails("claim"))
		w.at(4 * time.Second)
		if renewals := w.store.count("renew"); renewals != 1 {
			w.t.Fatalf("%d renewals", renewals)
		}
		w.store.setBefore(nil)
		w.at(6 * time.Second)
		w.active("one")
	})
}

func TestAnActivationThatIsClosingInTheDatabaseIsClosed(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.rows[0].close() })
		w.at(2 * time.Second)
		w.toldTimes(1)
		w.audio(false)
	})
}

// The store does not answer while the loop closes an activation. That ends with the lease.
func TestACloseOfTheLoopIsBounded(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.rows[0].Wanted = participationstore.Absent })
		w.store.setBefore(hangs("close"))
		w.at(7 * time.Second) // the renewal at second 2 holds until then
		w.toldTimes(1)
		w.store.setBefore(nil)
		w.at(10 * time.Second)
		w.state("one", "closing absent")
	})
}

func TestAnotherOwnerEndsTheCall(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.at(time.Second)
		w.store.edit(func() { // the database was set back, so it does not know this owner
			w.store.owner, w.store.epoch, w.store.leaseUntil = "another", 7, time.Now().Add(time.Hour)
		})
		w.at(2 * time.Second)
		w.audio(false)
		w.isDone(true)
		w.noGoroutine()
		w.toldTimes(1)
		steps, ctx := len(w.store.steps), w.t.Context()
		w.reserveRefused("two", participation.ErrRefused)
		w.reserveRefused("one", participation.ErrRefused)
		_, begin := w.call.Begin(ctx, "one", participation.Attach)
		for name, err := range map[string]error{
			"begin":    begin,
			"finish":   w.call.Finish(ctx, "one", participation.Create, participation.Present),
			"activate": w.call.Activate(ctx, "one"),
			"close":    w.call.Close(ctx, "one"),
			"confirm":  w.call.ConfirmGone(ctx, "one", func(context.Context) (bool, error) { return false, nil }),
			// The assistant goes out anyway.
			"remove": participation.RemoveResource(ctx, w.call, "one", "rbt-test-one", w.provider),
		} {
			w.refused(name, err, participation.ErrRefused)
		}
		if len(w.store.steps) != steps {
			w.t.Errorf("the store was asked: %q", w.store.steps[steps:])
		}
		if w.provider.has("rbt-test-one") {
			w.t.Error("the assistant is still there")
		}
		// Nobody waits for the loop that has ended.
		w.refused("release", w.call.Release(ctx), participation.ErrRefused)
	})
}

// The answers of the renewals are lost, so this process closes the audio while its lease in the database still runs. The claim under
// the same name then keeps the epoch and closes nothing in the database.
func TestAClaimThatKeepsTheEpochOpensNothingAgain(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(*world, string)
		state   string
		step    string
		comesIn func(*world) error
	}{
		"active": {(*world).active, "active present", "activate", func(w *world) error { return w.call.Activate(w.t.Context(), "one") }},
		"reserved": {(*world).reserve, "reserved present", "begin create", func(w *world) error {
			_, err := w.call.Begin(w.t.Context(), "one", participation.Create)
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			owned(t, func(w *world) {
				c.prepare(w, "one")
				w.store.setAfter(fails("renew"))
				w.store.setBefore(fails("close"))
				w.at(6 * time.Second)
				if w.store.epoch != 1 || len(w.store.claims) != 2 {
					w.t.Fatalf("epoch %d after %d claims: the test did not prepare what it names", w.store.epoch, len(w.store.claims))
				}
				w.store.setAfter(nil)
				w.audio(false)
				asked := w.store.count(c.step)
				w.refused(c.step, c.comesIn(w), participation.ErrRefused)
				if w.store.count(c.step) != asked {
					w.t.Fatal("the store was asked, and it would have said yes")
				}
				w.state("one", c.state)
				w.store.setBefore(nil)
				w.at(8 * time.Second)
				w.state("one", "closing absent")
				w.audio(false)
				w.remove("one")
				w.active("two")
			})
		})
	}
}

func TestAWishForAbsenceIsSeenAtTheNextRenewal(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.at(2500 * time.Millisecond)
		w.store.edit(func() { w.store.rows[0].Wanted = participationstore.Absent })
		w.at(4 * time.Second)
		w.audio(false)
		w.state("one", "closing absent")
		w.toldTimes(1)
		// It is told until the assistant is gone, so a removal that failed is not the last one.
		w.at(7 * time.Second)
		w.toldTimes(2)
		if w.provider.removals() != 0 {
			w.t.Fatal("the call removes what the session has to remove")
		}
		w.remove("one")
		// The removal ends at second 10, as a renewal does, and that one may still tell it. The next renewal is at second 12.
		w.at(11 * time.Second)
		before := w.told.times()
		w.at(30 * time.Second)
		w.toldTimes(before)
		w.active("two")
		w.remove("two")
		w.state("two", "ended absent")
	})
}

// No frame came, so the gate did not see the end of the permission.
func TestTheLoopSeesTheEndOfThePermission(t *testing.T) {
	owned(t, func(w *world) {
		e := entry("one")
		e.Permission = 4 * time.Second // one second is the margin
		_, err := w.call.Reserve(w.t.Context(), e)
		w.ok("reserve", err)
		w.at(3 * time.Second)
		w.state("one", "reserved present")
		w.at(4 * time.Second)
		w.state("one", "closing absent")
		w.toldTimes(1)
	})
}

func TestAnActivationThatTheDatabaseLostIsClosed(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.rows = nil })
		w.at(2 * time.Second)
		w.audio(false)
		w.toldTimes(1)
		// Nobody has proven that it is gone, and the database does not know it. So there is no second one.
		w.reserveRefused("two", participation.ErrBusy)
		w.at(4 * time.Second)
		w.state("two", "ended absent")
		w.audio(false)
	})
}

func TestALeftoverOfAnEarlierOwnerIsRemoved(t *testing.T) {
	for _, state := range []string{participationstore.StateReserved, participationstore.StateActive, participationstore.StateClosing} {
		t.Run(state, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.earlier("media", "rbt-test-old", state)
				w.provider.set("rbt-test-other", true)
				w.provider.set("person", true)
				w.own(w.t.Context())
				if w.provider.has("rbt-test-old") {
					w.t.Fatal("the leftover is not removed at once")
				}
				w.reserveRefused("one", participation.ErrBusy) // it has not settled
				w.at(3 * time.Second)
				w.state("old", "ended absent")
				if !w.provider.has("rbt-test-other") || !w.provider.has("person") {
					w.t.Fatalf("something else was touched: %q", w.provider.touched)
				}
				w.toldTimes(0)
				w.active("one")
			})
		})
	}
}

func TestWhatIsNotOursIsNotTouched(t *testing.T) {
	for name, c := range map[string]struct {
		media, resource, state string
		reported               int
	}{
		"another media server":    {"elsewhere", "rbt-test-old", participationstore.StateActive, 1},
		"another installation":    {"media", "rbt-test2-old", participationstore.StateActive, 1},
		"only the general prefix": {"media", "rbt-old", participationstore.StateActive, 1},
		"written off":             {"media", "rbt-test-old", participationstore.StateWrittenOff, 0},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.earlier(c.media, c.resource, c.state)
				w.own(w.t.Context())
				w.at(20 * time.Second)
				if !w.provider.has(c.resource) || w.provider.removals() != 0 {
					w.t.Fatalf("touched %q", w.provider.touched)
				}
				if n := strings.Count(w.logs.String(), "level=ERROR"); n != c.reported {
					w.t.Fatalf("%d errors in the log, want %d: %s", n, c.reported, w.logs)
				}
				w.reserveRefused("one", participation.ErrBusy)
			})
		})
	}
}

func TestAReserveWhoseAnswerWasLostIsALeftover(t *testing.T) {
	owned(t, func(w *world) {
		w.store.setAfter(fails("reserve"))
		w.reserveRefused("one", errDatabase)
		w.store.setAfter(nil)
		w.state("one", "reserved present")
		w.audio(false)
		// The same request again is not fresh, and it brings nothing in.
		stored, err := w.call.Reserve(w.t.Context(), entry("one"))
		if err != nil || stored.Fresh {
			w.t.Fatalf("%+v, %v", stored, err)
		}
		w.audio(false)
		_, err = w.call.Begin(w.t.Context(), "one", participation.Create)
		w.refused("begin", err, participation.ErrRefused)
		w.at(2 * time.Second)
		w.state("one", "ended absent")
		w.active("two")
	})
}

// slow is a hook: the answer of an operation comes three seconds late, beyond the next renewal.
func slow(slowOp string) hook {
	return func(_ context.Context, op string) error {
		if op == slowOp {
			time.Sleep(3 * time.Second)
		}
		return nil
	}
}

func TestARunningReserveIsNotALeftover(t *testing.T) {
	owned(t, func(w *world) {
		w.store.setAfter(slow("reserve"))
		w.active("one")
		w.at(5 * time.Second)
		w.state("one", "active present")
		w.audio(true)
		w.toldTimes(0)
		if w.provider.removals() != 0 {
			w.t.Fatalf("touched %q", w.provider.touched)
		}
	})
}

// The answer to the request comes when the call has been claimed again with a new epoch.
func TestAReserveOfAnOlderEpochBringsNothingIn(t *testing.T) {
	owned(t, func(w *world) {
		w.store.setAfter(slow("reserve"))
		time.AfterFunc(time.Second, func() { w.store.edit(func() { w.store.leaseUntil = time.Now() }) })
		w.reserveRefused("one", participation.ErrRefused)
		if w.store.epoch != 2 {
			w.t.Fatalf("epoch %d: the test did not prepare what it names", w.store.epoch)
		}
		w.audio(false)
		w.at(6 * time.Second)
		w.state("one", "ended absent")
		w.store.setAfter(nil)
		w.active("two")
	})
}

// The lease has ended with something open that the session does not know. The claim closes it, and it goes out at once.
func TestALeftoverIsRemovedWithTheClaim(t *testing.T) {
	owned(t, func(w *world) {
		w.at(time.Second)
		w.store.setAfter(fails("reserve"))
		w.reserveRefused("one", errDatabase)
		w.store.edit(func() { w.store.leaseUntil = time.Now() })
		w.at(2 * time.Second)
		w.state("one", "ended absent")
	})
}

func TestACleanupThatFailsIsRepeated(t *testing.T) {
	virtual(t, func(w *world) {
		w.earlier("media", "rbt-test-old", participationstore.StateActive)
		w.store.setBefore(fails("close"))
		w.own(w.t.Context())
		w.at(5 * time.Second)
		if got := w.provider.removals(); got != 3 { // at the start and at two renewals
			w.t.Fatalf("%d removals", got)
		}
		w.store.setBefore(nil)
		w.at(6 * time.Second)
		w.state("old", "ended absent")
	})
}

// The media server takes no removal. One goroutine goes on, and the lease stays alive beside it.
func TestOnlyOneCleanupRuns(t *testing.T) {
	virtual(t, func(w *world) {
		w.earlier("media", "rbt-test-old", participationstore.StateActive)
		running, most := 0, 0
		w.provider.onRemove = func(ctx context.Context) error {
			running++
			most = max(most, running)
			<-ctx.Done()
			running--
			return ctx.Err()
		}
		w.own(w.t.Context())
		w.at(150 * time.Second)
		if most != 1 || w.provider.removals() < 10 || len(w.store.claims) != 1 {
			w.t.Fatalf("%d at once, %d removals, %d claims", most, w.provider.removals(), len(w.store.claims))
		}
		if !strings.Contains(w.logs.String(), "a leftover was not removed") {
			w.t.Fatalf("nobody is told: %s", w.logs)
		}
	})
}

// After a restore of the database everything is only cleaned up. Then the same Call goes on in the new life.
func TestANewStoreEpoch(t *testing.T) {
	for name, active := range map[string]bool{"while an assistant is active": true, "while nothing is open": false} {
		t.Run(name, func(t *testing.T) {
			owned(t, func(w *world) {
				if active {
					w.active("one")
				}
				w.at(3 * time.Second)
				w.store.rotate()
				w.at(4 * time.Second)
				w.audio(false)
				if active {
					w.toldTimes(1)
					w.state("one", "closing absent")
					w.reserveRefused("two", participation.ErrRefused)
					w.remove("one")
					w.state("one", "ended absent")
				}
				// After a restore the store waits 6 s for a lease and 5 s to settle. The next renewal after that is at second 16.
				w.at(16 * time.Second)
				w.active("two")
				w.at(time.Minute)
				w.audio(true)
				w.isDone(false)
			})
		})
	}
}

func TestReleaseWithAnOpenActivationChangesNothing(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.refused("release", w.call.Release(w.t.Context()), participation.ErrBusy)
		w.at(20 * time.Second)
		w.audio(true)
		w.isDone(false)
		w.remove("one")
		w.ok("release", w.call.Release(w.t.Context()))
		w.isDone(true)
		w.noGoroutine()
		steps := len(w.store.steps)
		w.reserveRefused("two", participation.ErrRefused)
		w.reserveRefused("one", participation.ErrRefused)
		if len(w.store.steps) != steps {
			w.t.Fatalf("the store was asked: %q", w.store.steps[steps:])
		}
		next, err := own(w.t.Context(), testConfig("another", w.provider, w.told, w.logs), w.store)
		w.ok("the next owner claims at once", err)
		w.ok("release of the next owner", next.Release(w.t.Context()))
		steps = len(w.store.steps)
		time.Sleep(time.Minute)
		if len(w.store.steps) != steps {
			w.t.Fatalf("after the end: %q", w.store.steps[steps:])
		}
	})
}

func TestNothingRenewsOrClaimsBesideARelease(t *testing.T) {
	owned(t, func(w *world) {
		w.store.setAfter(slow("release"))
		w.ok("release", w.call.Release(w.t.Context()))
		if w.store.count("renew") != 0 || w.store.count("claim") != 1 || w.store.owner != "" {
			w.t.Fatalf("%q, owner %q", w.store.steps, w.store.owner)
		}
		w.noGoroutine()
		w.store.setAfter(nil)
		w.ok("release again", w.call.Release(w.t.Context()))
	})
}

func TestAReleaseThatFailsKeepsTheCall(t *testing.T) {
	owned(t, func(w *world) {
		w.store.setBefore(hangs("release"))
		w.refused("release", w.call.Release(w.t.Context()), errDatabase)
		if took := time.Since(w.started); took != requestLimit {
			w.t.Fatalf("a database without an answer holds Release for %v", took)
		}
		w.store.setBefore(nil)
		// The database gives the call back and the answer is lost: the call goes on with a new claim.
		w.at(8 * time.Second)
		w.store.setAfter(fails("release"))
		w.refused("release", w.call.Release(w.t.Context()), errDatabase)
		if w.store.owner != "" {
			w.t.Fatal("the test did not prepare what it names")
		}
		w.store.setAfter(nil)
		w.at(12 * time.Second)
		w.isDone(false)
		w.active("one")
		// Somebody who cannot wait for a round of the loop.
		w.store.setBefore(hangs("renew"))
		w.at(14 * time.Second)
		ctx, cancel := context.WithTimeout(w.t.Context(), time.Second)
		defer cancel()
		w.refused("release", w.call.Release(ctx), context.DeadlineExceeded)
		w.store.setBefore(nil)
	})
}

func TestTheEndOfTheContextStopsEverything(t *testing.T) {
	virtual(t, func(w *world) {
		ctx, cancel := context.WithCancel(w.t.Context())
		w.own(ctx)
		w.active("one")
		w.at(3 * time.Second)
		cancel()
		w.noGoroutine()
		w.isDone(true)
		w.audio(false)
		if !strings.HasPrefix(w.store.owner, "me/") || w.store.count("release") != 0 {
			w.t.Fatalf("owner %q: the lease has to run out by itself", w.store.owner)
		}
		// The assistant can be taken out, and the record takes the proof. Nothing new comes in.
		w.remove("one")
		w.state("one", "ended absent")
		w.reserveRefused("two", participation.ErrRefused)
		w.audio(false)
	})
}

// The request is stored when the context ends, and its answer comes later. Nobody would renew or dismiss it.
func TestAReserveBesideTheEndOfTheContextBringsNothingIn(t *testing.T) {
	virtual(t, func(w *world) {
		ctx, cancel := context.WithCancel(w.t.Context())
		w.own(ctx)
		w.store.setAfter(slow("reserve"))
		time.AfterFunc(time.Second, cancel)
		w.reserveRefused("one", participation.ErrRefused)
		w.state("one", "reserved present")
		w.audio(false)
	})
}

func TestTheEndStopsACleanup(t *testing.T) {
	for name, end := range map[string]func(w *world, cancel context.CancelFunc){
		"the context ends": func(_ *world, cancel context.CancelFunc) { cancel() },
		"another owner": func(w *world, _ context.CancelFunc) {
			w.store.edit(func() { w.store.owner, w.store.leaseUntil = "another", time.Now().Add(time.Hour) })
			w.at(2 * time.Second)
		},
		"a release": func(w *world, _ context.CancelFunc) {
			w.store.edit(func() { w.store.rows[0].State = participationstore.StateWrittenOff })
			w.ok("release", w.call.Release(w.t.Context()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			virtual(t, func(w *world) {
				w.earlier("media", "rbt-test-old", participationstore.StateActive)
				w.provider.onRemove = func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }
				ctx, cancel := context.WithCancel(w.t.Context())
				defer cancel()
				w.own(ctx)
				end(w, cancel)
				w.noGoroutine()
			})
		})
	}
}

// TestOneProcessCannotHoldACallTwice: the same configuration is another owner each time.
func TestOneProcessCannotHoldACallTwice(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		if _, err := own(w.t.Context(), testConfig("me", w.provider, w.told, w.logs), w.store); !errors.Is(err, participationstore.ErrOwned) {
			w.t.Fatalf("a second Call with the same configuration: %v", err)
		}
		w.audio(true)
	})
}

// TestACallIsKeptWhileNobodyKnowsWhereItsAssistantIs: the database was set back and does not know the live activation. Only this Call
// still knows that its assistant may be in the call.
func TestACallIsKeptWhileNobodyKnowsWhereItsAssistantIs(t *testing.T) {
	for _, restored := range []bool{false, true} {
		owned(t, func(w *world) {
			w.active("one")
			w.store.edit(func() { w.store.rows = nil })
			if restored {
				w.store.rotate()
			}
			w.refused("release", w.call.Release(w.t.Context()), participation.ErrBusy)
			w.at(20 * time.Second)
			w.audio(false)
			w.refused("release", w.call.Release(w.t.Context()), participation.ErrBusy)
			w.reserveRefused("two", participation.ErrBusy)
			if w.store.owner == "" || w.store.count("release") != 0 {
				w.t.Fatal("the call was given away")
			}
			if n := strings.Count(w.logs.String(), "level=ERROR"); n != 1 {
				w.t.Errorf("%d alarms, want one:\n%s", n, w.logs)
			}
		})
	}
}

// TestAnEndBesideARenewalIsNoAlarm: the list of the renewal is from a moment at which the end was just written.
func TestAnEndBesideARenewalIsNoAlarm(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.ok("close", w.call.Close(w.t.Context(), "one"))
		w.store.edit(func() { w.store.find("one").State = participationstore.StateEnded })
		w.at(3 * time.Second)
		w.ok("confirm", w.call.ConfirmGone(w.t.Context(), "one", nil))
		w.at(20 * time.Second)
		if strings.Contains(w.logs.String(), "level=ERROR") {
			w.t.Errorf("an alarm:\n%s", w.logs)
		}
	})
}

func TestReserveAfterTheEndStoresNothing(t *testing.T) {
	virtual(t, func(w *world) {
		ctx, cancel := context.WithCancel(w.t.Context())
		w.own(ctx)
		cancel()
		w.noGoroutine()
		w.reserveRefused("one", participation.ErrRefused)
		w.state("one", "missing")
	})
}

// TestTheSessionIsToldBeforeTheDatabase: a database that hangs does not hold the assistant in the call.
func TestTheSessionIsToldBeforeTheDatabase(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.find("one").Wanted = participationstore.Absent })
		w.store.setBefore(hangs("close"))
		w.at(2 * time.Second)
		w.toldTimes(1)
		w.store.setBefore(nil)
	})
}

func (w *world) alarms(want int) {
	w.t.Helper()
	if n := strings.Count(w.logs.String(), "level=ERROR"); n != want {
		w.t.Errorf("%d alarms, want %d:\n%s", n, want, w.logs)
	}
}

// TestALostActivationThatIsReservedAgainStillNeedsALook: the new row says that no command was begun. The assistant that came in under
// the lost one is in the call all the same.
func TestALostActivationThatIsReservedAgainStillNeedsALook(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.rows = nil })
		w.reserveRefused("one", participation.ErrBusy)
		w.provider.onRemove = func(context.Context) error { return errors.New("the media server refuses") }
		w.at(4 * time.Second)
		ctx, cancel := context.WithTimeout(w.t.Context(), 10*time.Second)
		defer cancel()
		if err := participation.RemoveResource(ctx, w.call, "one", "rbt-test-one", w.provider); err == nil {
			w.t.Error("the removal succeeded, and the assistant is in the call")
		}
		w.reserveRefused("two", participation.ErrBusy)
		w.provider.onRemove = nil
		w.remove("one")
		w.reserve("two")
	})
}

// TestAnotherOwnerAfterTheActivationWasLost: the restore lost the claim too, and another process is faster. It does not know of the
// assistant, so this one has to raise the alarm.
func TestAnotherOwnerAfterTheActivationWasLost(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.rows, w.store.owner, w.store.leaseUntil = nil, "", time.Time{} })
		w.store.rotate()
		next, err := own(w.t.Context(), testConfig("other", w.provider, &told{}, &logs{}), w.store)
		w.ok("own", err)
		w.at(20 * time.Second)
		w.isDone(true)
		w.audio(false)
		w.alarms(1)
		w.ok("release", next.Release(w.t.Context()))
	})
}

// TestATakeoverThatKnowsTheActivationIsNoAlarm: the new owner finds the assistant in the database and removes it.
func TestATakeoverThatKnowsTheActivationIsNoAlarm(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.owner, w.store.leaseUntil = "", time.Time{} })
		next, err := own(w.t.Context(), testConfig("other", w.provider, &told{}, &logs{}), w.store)
		w.ok("own", err)
		w.at(20 * time.Second)
		w.isDone(true)
		w.alarms(0)
		w.ok("release", next.Release(w.t.Context()))
	})
}

// TestAnEndWhoseAnswerWasLostIsNoAlarm: the session does not know yet that its removal was written down.
func TestAnEndWhoseAnswerWasLostIsNoAlarm(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.ok("close", w.call.Close(w.t.Context(), "one"))
		w.store.edit(func() { w.store.find("one").State = participationstore.StateEnded })
		w.at(20 * time.Second)
		w.alarms(0)
		w.ok("release", w.call.Release(w.t.Context()))
	})
}

// TestAReceiptThatHangsDoesNotCostTheLease: the question whether the activation is lost is asked between two renewals.
func TestAReceiptThatHangsDoesNotCostTheLease(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.rows = nil })
		w.store.setBefore(hangs("receipt"))
		for second := 3; second < 30; second++ {
			w.at(time.Duration(second) * time.Second)
			if w.call.ownership.Load().Expired(time.Now()) {
				w.t.Fatalf("the lease has ended at second %d", second)
			}
		}
		w.store.setBefore(nil)
		w.at(40 * time.Second)
		w.alarms(1)
	})
}

// TestALossThatCannotBeCheckedIsReported: another process has the call, and the database does not say whether it knows the assistant.
func TestALossThatCannotBeCheckedIsReported(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.store.edit(func() { w.store.owner, w.store.leaseUntil = "", time.Time{} })
		next, err := own(w.t.Context(), testConfig("other", w.provider, &told{}, &logs{}), w.store)
		w.ok("own", err)
		w.store.setBefore(hangs("receipt"))
		w.at(20 * time.Second)
		w.isDone(true)
		w.alarms(1)
		w.store.setBefore(nil)
		// The cleanup of the new owner asks the same database. A try that began at second 20 waits until second 30, and the
		// next renewal repeats it.
		w.at(40 * time.Second)
		w.ok("release", next.Release(w.t.Context()))
	})
}
