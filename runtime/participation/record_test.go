// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/voice/participation"
	"github.com/robotelos/robotelos/voice/participation/recordtest"
)

func TestTheCallKeepsTheRulesOfARecord(t *testing.T) {
	recordtest.Run(t, func(t *testing.T, check func(*testing.T, recordtest.Fixture)) {
		t.Helper()
		owned(t, func(w *world) {
			check(w.t, recordtest.Fixture{
				Record: w.call, Scope: testScope(testKey), Timing: participation.Timing{Command: 5 * time.Second, Settle: 5 * time.Second},
				Wait: func(d time.Duration) { time.Sleep(d); synctest.Wait() },
			})
		})
	})
}

// The gate is asked under the lock of the session, for each frame.
func TestTheGateWaitsForNothing(t *testing.T) {
	owned(t, func(w *world) {
		w.audio(false) // nothing is there
		w.active("one")
		w.store.setBefore(hangs("renew"))
		w.at(3 * time.Second)
		w.call.mu.Lock()
		w.store.mu.Lock()
		now := time.Now()
		if n := testing.AllocsPerRun(100, func() { w.call.AudioAllowed(now) }); n != 0 {
			w.t.Errorf("%v allocations for a frame", n)
		}
		w.audio(true)
		w.store.mu.Unlock()
		w.call.mu.Unlock()
		w.store.setBefore(nil)
	})
}

func TestThePermissionCountsFromBeforeTheRequest(t *testing.T) {
	owned(t, func(w *world) {
		w.store.setAfter(slow("reserve"))
		e := entry("one")
		e.Permission = 4500 * time.Millisecond
		stored, err := w.call.Reserve(w.t.Context(), e)
		w.ok("reserve", err)
		end := e.Permission - time.Second // the margin of the store
		if got := stored.PermissionUntil.Sub(w.started); got != end {
			w.t.Fatalf("the session is told an end after %v, want %v", got, end)
		}
		w.at(end - 1)
		w.audio(true)
		w.at(end)
		w.audio(false)
		if w.call.AudioAllowed(w.started) {
			w.t.Fatal("audio again for an earlier frame")
		}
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

func TestTheGateComparesBothClocksAndTheOwner(t *testing.T) {
	now := time.Now()
	own := participationstore.Ownership{Epoch: 3, StoreEpoch: "life", ValidUntil: now.Add(time.Hour)}
	for name, c := range map[string]struct {
		change func(*participationstore.Ownership)
		now    time.Time
		want   bool
	}{
		"everything is good":             {nil, now, true},
		"just before the end":            {nil, now.Add(time.Minute - 1), true},
		"the permission ends":            {nil, now.Add(time.Minute), false},
		"only on the steady clock":       {nil, shiftSteady(t, now, time.Minute), false},
		"only on the wall clock":         {nil, shiftSteady(t, now.Add(time.Minute), -time.Minute), false},
		"another epoch":                  {func(o *participationstore.Ownership) { o.Epoch++ }, now, false},
		"the same epoch of another life": {func(o *participationstore.Ownership) { o.StoreEpoch = "next" }, now, false},
		"only cleanup":                   {func(o *participationstore.Ownership) { o.CleanupOnly = true }, now, false},
		"the lease has ended":            {func(o *participationstore.Ownership) { o.ValidUntil = now }, now, false},
	} {
		live, changed := newActivation("one", own, now.Add(time.Minute)), own
		if c.change != nil {
			c.change(&changed)
		}
		if got := live.allowed(&changed, c.now); got != c.want {
			t.Errorf("%s: %t", name, got)
		}
		if got := live.allowed(&own, now); got != c.want {
			t.Errorf("%s: asked again with everything good: %t", name, got)
		}
	}
}

func TestCloseClosesTheAudioFirst(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.refused("close of another one", w.call.Close(w.t.Context(), "another"), participation.ErrRefused)
		w.audio(true)
		w.store.setBefore(func(_ context.Context, op string) error {
			if op != "close" {
				return nil
			}
			if w.call.AudioAllowed(time.Now()) {
				w.t.Error("audio while the database is asked")
			}
			return errDatabase
		})
		err := w.call.Close(w.t.Context(), "one")
		w.refused("close", err, errDatabase)
		if errors.Is(err, participation.ErrRefused) {
			w.t.Fatal("an error of the database is no refusal")
		}
		w.audio(false)
		w.store.setBefore(nil)
		w.at(2 * time.Second)
		w.state("one", "closing absent") // the loop writes it
		w.toldTimes(1)
	})
}

func TestReserveRefusesWhatDoesNotFitTheCall(t *testing.T) {
	owned(t, func(w *world) {
		for name, change := range map[string]func(*participation.Entry){
			"another account":                    func(e *participation.Entry) { e.Scope.Owner.Tenant += "x" },
			"another call":                       func(e *participation.Entry) { e.Scope.Call += "x" },
			"a consent beyond the column":        func(e *participation.Entry) { e.ConsentRevision = math.MaxInt64 + 1 },
			"a resource of another installation": func(e *participation.Entry) { e.ResourceID = "rbt-test2-one" },
		} {
			e := entry("one")
			change(&e)
			_, err := w.call.Reserve(w.t.Context(), e)
			w.refused(name, err, participation.ErrDenied)
		}
		if w.store.count("reserve") != 0 {
			w.t.Fatal("the store was asked")
		}
		e := entry("one")
		e.ConsentRevision = math.MaxInt64
		_, err := w.call.Reserve(w.t.Context(), e)
		w.ok("reserve", err)
		got, want := w.store.rows[0].request, participationstore.Request{
			ID: "one", Principal: "principal-secret", Other: "13:tenant-secret:other-secret", Agent: "agent", Audience: "both people",
			Grant: "grant-secret", ConsentRevision: math.MaxInt64, Permission: time.Hour, Provider: "media", Resource: "rbt-test-one",
		}
		if got != want {
			w.t.Errorf("got  %+v\nwant %+v", got, want)
		}
		e.Scope.Other.Tenant, e.Scope.Other.Principal = "tenant-secret:other-secret", ""
		_, err = w.call.Reserve(w.t.Context(), e)
		w.refused("the same ID for another person", err, participation.ErrConflict)
	})
}

func TestAWrittenOffActivationIsNotGone(t *testing.T) {
	owned(t, func(w *world) {
		w.reserve("one")
		w.store.edit(func() { w.store.rows[0].State = participationstore.StateWrittenOff })
		if stored, err := w.call.Reserve(w.t.Context(), entry("one")); err != nil || stored.State != participation.Closing {
			w.t.Fatalf("%+v, %v", stored, err)
		}
	})
}

func TestTheErrorsOfTheStoreBecomeThoseOfARecord(t *testing.T) {
	for _, c := range []struct{ store, want error }{
		{participationstore.ErrBusy, participation.ErrBusy},
		{participationstore.ErrInvalid, participation.ErrDenied},
		{participationstore.ErrNotFound, participation.ErrRefused},
		{participationstore.ErrOwned, participation.ErrRefused},
		{participationstore.ErrLost, participation.ErrRefused},
		{participationstore.ErrConflict, participation.ErrRefused},
		{participationstore.ErrOldStore, participation.ErrRefused},
		{participationstore.ErrRefused, participation.ErrRefused},
		{participationstore.ErrUnclear, participation.ErrRefused},
		{participationstore.ErrLate, participation.ErrRefused},
		{errDatabase, errDatabase},
		{context.DeadlineExceeded, context.DeadlineExceeded},
	} {
		got := recordError("step", fmt.Errorf("wrapped: %w", c.store))
		if !errors.Is(got, c.want) || !errors.Is(got, c.store) {
			t.Errorf("%v became %v", c.store, got)
		}
		for _, kind := range []error{participation.ErrRefused, participation.ErrBusy, participation.ErrConflict, participation.ErrDenied} {
			if errors.Is(got, kind) != errors.Is(c.want, kind) {
				t.Errorf("%v became %v", c.store, got)
			}
		}
	}
	settling, ok := errors.AsType[*participation.SettlingError](recordError("step", &participationstore.SettlingError{Wait: time.Minute}))
	if !ok || settling.Wait != time.Minute {
		t.Errorf("settling: %v", settling)
	}
}

func TestConfirmGoneAsksFirstWhetherTheActivationIsClosing(t *testing.T) {
	owned(t, func(w *world) {
		w.reserve("one")
		never := func(context.Context) (bool, error) { w.t.Error("the provider was asked"); return false, nil }
		w.refused("confirm without a close", w.call.ConfirmGone(w.t.Context(), "one", never), participation.ErrRefused)
		w.state("one", "reserved present")
		w.audio(true)
		w.ok("close", w.call.Close(w.t.Context(), "one"))
		// No command was begun, so the answer needs no look.
		w.ok("confirm", w.call.ConfirmGone(w.t.Context(), "one", never))
		w.store.edit(func() { w.store.owner = "another" })
		w.ok("the receipt says that it is gone", w.call.ConfirmGone(w.t.Context(), "one", never))
	})
}

// The call is claimed again while the provider is asked. The answer belongs to the older epoch and proves nothing.
func TestALookOfAnOlderEpochIsRepeated(t *testing.T) {
	owned(t, func(w *world) {
		w.active("one")
		w.ok("close", w.call.Close(w.t.Context(), "one"))
		w.at(10 * time.Second)
		looks := 0
		look := func(context.Context) (bool, error) {
			looks++
			if looks == 1 {
				w.store.edit(func() { w.store.leaseUntil = time.Now() })
				time.Sleep(3 * time.Second)
			}
			return false, nil
		}
		err := w.call.ConfirmGone(w.t.Context(), "one", look)
		settling, ok := errors.AsType[*participation.SettlingError](err)
		if w.store.epoch != 2 || !ok || settling.Wait != time.Millisecond {
			w.t.Fatalf("epoch %d: %v", w.store.epoch, err)
		}
		w.state("one", "closing absent")
		w.ok("confirm again", w.call.ConfirmGone(w.t.Context(), "one", look))
		w.state("one", "ended absent")
		// Without a new epoch the same refusal is no reason to ask again at once.
		w.active("two")
		w.ok("close", w.call.Close(w.t.Context(), "two"))
		w.store.setBefore(func(context.Context, string) error { return participationstore.ErrLost })
		err = w.call.ConfirmGone(w.t.Context(), "two", look)
		w.refused("confirm", err, participation.ErrRefused)
		if errors.Is(err, participation.ErrSettling) {
			w.t.Fatal(err)
		}
		w.store.setBefore(nil)
	})
}
