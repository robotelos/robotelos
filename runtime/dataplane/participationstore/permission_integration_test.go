//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"errors"
	"testing"
	"time"
)

func (w *world) renewsPermission(own Ownership, permission time.Duration) time.Time {
	w.t.Helper()
	until, err := w.store.RenewPermission(w.ctx, own, "one", permission)
	if err != nil {
		w.t.Fatalf("renew the permission: %v", err)
	}
	return until
}

// permitting renews the permission for ten minutes.
func (w *world) permitting(own Ownership) func() error {
	return func() error {
		_, err := w.store.RenewPermission(w.ctx, own, "one", 10*time.Minute)
		return err
	}
}

func (w *world) leaseUntil() (at time.Time) {
	w.t.Helper()
	if err := w.admin.QueryRowContext(w.ctx, `SELECT lease_until FROM robotelos_participation_calls`).Scan(&at); err != nil {
		w.t.Fatal(err)
	}
	return at
}

func (w *world) databaseNow() (now time.Time) {
	w.t.Helper()
	if err := w.admin.QueryRowContext(w.ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		w.t.Fatal(err)
	}
	return now
}

func TestAPermissionAndTheLeaseAreRenewedApart(t *testing.T) {
	w, own := reserved(t)
	for _, state := range []string{StateReserved, StateActive} {
		if state == StateActive {
			w.activate()
		}
		w.change("one", `permission_until = clock_timestamp() + interval '1 minute'`)
		before, lease := w.receipt("one"), w.leaseUntil()
		w.renewsPermission(own, 10*time.Minute)
		after := w.receipt("one")
		if grown := after.PermissionUntil.Sub(before.PermissionUntil); grown < 8*time.Minute || grown > 10*time.Minute {
			t.Fatalf("%s: the permission grew by %v", state, grown)
		}
		if !w.leaseUntil().Equal(lease) {
			t.Fatalf("%s: the renewal of the permission moved the lease", state)
		}
		after.PermissionUntil = before.PermissionUntil
		if after != before || after.State != state {
			t.Fatalf("%s: the renewal changed something else\ngot  %+v\nwant %+v", state, after, before)
		}
	}
	until, lease := w.receipt("one").PermissionUntil, w.leaseUntil()
	if _, _, err := w.store.Renew(w.ctx, own); err != nil {
		t.Fatal(err)
	}
	if !w.leaseUntil().After(lease) || !w.receipt("one").PermissionUntil.Equal(until) {
		t.Fatal("the renewal of the lease did not move the lease, or it moved the permission")
	}
}

// The lease has ended on the clock of the database, and nobody took the call over: owner and epoch are still the same. The tables
// would let the permission grow. Only the store refuses it.
func TestAPermissionIsNotRenewedWithoutARunningLease(t *testing.T) {
	w, own := reserved(t)
	w.endLease(testKey)
	rows := w.rows()
	_, err := w.store.RenewPermission(w.ctx, own, "one", 10*time.Minute)
	w.refused("renew after the lease", err, ErrRefused, "not renewed", rows)
}

func TestWhatHasEndedIsNotRenewed(t *testing.T) {
	for name, prepare := range map[string]func(*world, Ownership){
		"an ended permission": func(w *world, _ Ownership) {
			w.change("one", `permission_until = clock_timestamp() - interval '1 second'`)
		},
		"an ended permission of an active one": func(w *world, _ Ownership) {
			w.activate()
			w.change("one", `permission_until = clock_timestamp() - interval '1 second'`)
		},
		"a dismissed activation": func(w *world, _ Ownership) { w.dismisses() },
		"a closing activation":   func(w *world, own Ownership) { w.closes(own) },
		// The tables allow "closing" beside the wish "present".
		"a closing activation that is wanted": func(w *world, _ Ownership) { w.change("one", `state = 'closing'`) },
		"an ended activation": func(w *world, own Ownership) {
			if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
				w.t.Fatal(err)
			}
		},
		"a written-off activation": func(w *world, own Ownership) {
			w.closes(own)
			w.change("one", `state = 'written_off'`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, own := reserved(t)
			prepare(w, own)
			rows := w.rows()
			_, err := w.store.RenewPermission(w.ctx, own, "one", 10*time.Minute)
			w.refused(name, err, ErrRefused, "not renewed", rows)
		})
	}
}

// The tables look at the store epoch and at the owner epoch only when the end grows. A shorter permission does not grow, so the store
// has to look itself.
func TestAShorterPermissionChangesNothingAndIsCheckedToo(t *testing.T) {
	w, own := reserved(t)
	w.renewsPermission(own, 30*time.Minute)
	before := w.receipt("one")
	w.renewsPermission(own, 10*time.Minute)
	if after := w.receipt("one"); after != before {
		t.Fatalf("got  %+v\nwant %+v", after, before)
	}
	rows := w.rows()
	_, err := w.store.RenewPermission(w.ctx, own, "two", 10*time.Minute)
	w.refused("an unknown activation", err, ErrNotFound, "", rows)

	w.setBack(`UPDATE robotelos_participations SET owner_epoch = 0`)
	rows = w.rows()
	_, err = w.store.RenewPermission(w.ctx, own, "one", 10*time.Minute)
	w.refused("an activation of another epoch", err, ErrRefused, "another owner epoch", rows)
	w.setBack(`UPDATE robotelos_participations SET owner_epoch = 1`)

	w.rotate()
	rows = w.rows()
	_, err = w.store.RenewPermission(w.ctx, own, "one", 10*time.Minute)
	w.refused("an older store epoch", err, ErrOldStore, "", rows)
}

// What the owner is told is always before the end in the database. Both clocks are compared through what is left on each: the clock of
// the database is read first, so a slow answer cannot make a good end look bad.
func TestThePermissionEndsForTheOwnerAMarginEarlier(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	check := func(what string, until time.Time) {
		t.Helper()
		left := w.receipt("one").PermissionUntil.Sub(w.databaseNow())
		if mine := time.Until(until); mine <= 0 || mine > left-testTiming.Margin {
			t.Fatalf("%s: %v left for the owner and %v in the database, want a margin of %v", what, mine, left, testTiming.Margin)
		}
	}
	check("reserve", w.reserve(own, "one").ValidUntil)
	check("renew", w.renewsPermission(own, 10*time.Minute))
}

func TestThePermissionCountsFromBeforeTheRequest(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	var shown *[]time.Time
	w.store.now, shown = ticking(time.Second)
	a := w.reserve(own, "one")
	if want := (*shown)[0].Add(testRequest("one").Permission - testTiming.Margin); a.ValidUntil != want {
		t.Fatalf("reserve: valid until %v, want %v", a.ValidUntil, want)
	}
	w.store.now, shown = ticking(time.Second)
	until := w.renewsPermission(own, 10*time.Minute)
	if want := (*shown)[0].Add(10*time.Minute - testTiming.Margin); until != want {
		t.Fatalf("renew: valid until %v, want %v", until, want)
	}
}

func TestRaceDismissBesideAPermission(t *testing.T) {
	t.Run("renew first", func(t *testing.T) {
		w, own := reserved(t)
		renew, dismiss := w.beside(w.permitting(own), w.dismissing())
		w.want("renew", renew, nil)
		w.want("dismiss", dismiss, nil)
		w.want("renew after the dismissal", w.permitting(own)(), ErrRefused)
	})
	t.Run("dismiss first", func(t *testing.T) {
		w, own := reserved(t)
		until := w.receipt("one").PermissionUntil
		dismiss, renew := w.beside(w.dismissing(), w.permitting(own))
		w.want("dismiss", dismiss, nil)
		w.want("renew", renew, ErrRefused)
		if !w.receipt("one").PermissionUntil.Equal(until) {
			t.Fatal("the permission grew after the dismissal")
		}
	})
}

func TestRaceTakeoverBesideAPermission(t *testing.T) {
	t.Run("renew first", func(t *testing.T) {
		w, own := reserved(t)
		var next Ownership
		renew, takeover := w.beside(w.permitting(own), w.claiming("b", &next))
		w.want("renew", renew, nil)
		w.want("takeover while the lease runs", takeover, ErrOwned)
	})
	t.Run("takeover first", func(t *testing.T) {
		w, own := reserved(t)
		until := w.receipt("one").PermissionUntil
		w.endLease(testKey)
		var next Ownership
		takeover, renew := w.beside(w.claiming("b", &next), w.permitting(own))
		w.want("takeover", takeover, nil)
		w.want("renew of the old owner", renew, ErrLost)
		w.want("renew of the new owner", w.permitting(next)(), ErrRefused)
		if !w.receipt("one").PermissionUntil.Equal(until) {
			t.Fatal("the permission grew after the takeover")
		}
	})
}

func TestRaceNewStoreEpochBesideAPermission(t *testing.T) {
	t.Run("after the check", func(t *testing.T) {
		w, own := reserved(t)
		until := w.receipt("one").PermissionUntil
		gate := w.begin()
		gate.exec(`LOCK TABLE robotelos_participations IN ACCESS EXCLUSIVE MODE`)
		renew := w.start(w.permitting(own))
		w.waitsFor("the renewal behind the gate", gate.pid)
		w.rotate()
		gate.commit()
		if err := <-renew; !errors.Is(err, ErrOldStore) && !errors.Is(err, ErrRefused) {
			t.Fatalf("renew: %v, want ErrOldStore or ErrRefused", err)
		}
		if !w.receipt("one").PermissionUntil.Equal(until) {
			t.Fatal("the permission grew in an older store epoch")
		}
	})
	t.Run("while the renewal waits for the call", func(t *testing.T) {
		w, own := reserved(t)
		holder := w.begin()
		holder.exec(`SELECT 1 FROM robotelos_participation_calls FOR UPDATE`)
		renew := w.start(w.permitting(own))
		w.waitsFor("the renewal behind the lock on the call", holder.pid)
		w.rotate()
		holder.commit()
		w.want("renew", <-renew, ErrOldStore)
	})
	t.Run("renew first", func(t *testing.T) {
		w, own := reserved(t)
		rotation := w.begin()
		rotation.exec(`UPDATE robotelos_participation_store SET epoch = gen_random_uuid(), rotated_at = clock_timestamp()`)
		w.renewsPermission(own, 10*time.Minute) // does not wait for the rotation
		rotation.commit()
		w.want("renew again", w.permitting(own)(), ErrOldStore)
	})
}

// The renewal waits for the lock on the call, and reads the clock only after that.
func TestAPermissionThatEndsWhileTheRenewalWaitsForTheCallIsRefused(t *testing.T) {
	for name, ends := range map[string]string{
		"the permission": `UPDATE robotelos_participations SET permission_until = clock_timestamp()`,
		"the lease":      `UPDATE robotelos_participation_calls SET lease_until = clock_timestamp()`,
	} {
		t.Run(name, func(t *testing.T) {
			w, own := reserved(t)
			holder := w.begin()
			holder.exec(`SELECT 1 FROM robotelos_participation_calls FOR UPDATE`)
			renew := w.start(w.permitting(own))
			w.waitsFor("the renewal behind the lock on the call", holder.pid)
			holder.exec(ends)
			holder.commit()
			w.want("renew", <-renew, ErrRefused)
		})
	}
}
