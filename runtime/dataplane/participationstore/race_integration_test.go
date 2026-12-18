//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

func (w *world) reserving(own Ownership) func() error {
	return func() error {
		_, _, err := w.store.Reserve(w.ctx, own, testRequest("one"))
		return err
	}
}

func (w *world) releasing(own Ownership) func() error {
	return func() error { return w.store.Release(w.ctx, own) }
}

func (w *world) renewing(own Ownership) func() error {
	return func() error {
		_, _, err := w.store.Renew(w.ctx, own)
		return err
	}
}

func (w *world) claiming(owner string, into *Ownership) func() error {
	return func() (err error) {
		*into, _, err = w.store.Claim(w.ctx, testKey, owner)
		return err
	}
}

func TestRaceReleaseBesideReserve(t *testing.T) {
	t.Run("reserve first", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		reserve, release := w.beside(w.reserving(own), w.releasing(own))
		w.want("reserve", reserve, nil)
		w.want("release", release, ErrBusy)
	})
	t.Run("release first", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		release, reserve := w.beside(w.releasing(own), w.reserving(own))
		w.want("release", release, nil)
		w.want("reserve", reserve, ErrLost)
		_, err := w.store.Receipt(w.ctx, testKey, "one")
		w.want("receipt", err, ErrNotFound)
	})
}

func TestRaceTakeoverBesideReserve(t *testing.T) {
	t.Run("reserve first", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		var next Ownership
		reserve, takeover := w.beside(w.reserving(own), w.claiming("b", &next))
		w.want("reserve", reserve, nil)
		w.want("takeover while the lease runs", takeover, ErrOwned)
		w.endLease(testKey)
		if _, open := w.claim(testKey, "b"); len(open) != 1 || open[0].State != StateClosing {
			t.Fatalf("the new owner does not get the activation: %+v", open)
		}
	})
	t.Run("takeover first", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		w.endLease(testKey)
		var next Ownership
		takeover, reserve := w.beside(w.claiming("b", &next), w.reserving(own))
		w.want("takeover", takeover, nil)
		w.want("reserve of the old owner", reserve, ErrLost)
		w.reserve(next, "two")
	})
}

func TestRaceTakeoverBesideRenew(t *testing.T) {
	t.Run("renew first", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		var next Ownership
		renew, takeover := w.beside(w.renewing(own), w.claiming("b", &next))
		w.want("renew", renew, nil)
		w.want("takeover", takeover, ErrOwned)
	})
	t.Run("takeover first", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		w.endLease(testKey)
		var next Ownership
		takeover, renew := w.beside(w.claiming("b", &next), w.renewing(own))
		w.want("takeover", takeover, nil)
		w.want("renew", renew, ErrLost)
	})
}

// The lock on the call does not stop a change of the store row. Still nothing is reserved in the old life of the database.
func TestRaceNewStoreEpochBesideReserve(t *testing.T) {
	t.Run("after the check", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		gate := w.begin()
		gate.exec(`LOCK TABLE robotelos_participations IN ACCESS EXCLUSIVE MODE`)
		reserve := w.start(w.reserving(own))
		w.waitsFor("reserve behind the gate", gate.pid)
		w.rotate()
		gate.commit()
		err := <-reserve
		if !errors.Is(err, ErrOldStore) && !errors.Is(err, ErrRefused) {
			t.Fatalf("reserve: %v, want ErrOldStore or ErrRefused", err)
		}
		_, err = w.store.Receipt(w.ctx, testKey, "one")
		w.want("receipt", err, ErrNotFound)
	})
	t.Run("while the reserve waits for the call", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		holder := w.begin()
		holder.exec(`SELECT 1 FROM robotelos_participation_calls FOR UPDATE`)
		reserve := w.start(w.reserving(own))
		w.waitsFor("reserve behind the lock on the call", holder.pid)
		w.rotate()
		holder.commit()
		w.want("reserve", <-reserve, ErrOldStore)
	})
	t.Run("reserve first", func(t *testing.T) {
		w := newWorld(t)
		own, _ := w.claim(testKey, "a")
		rotation := w.begin()
		rotation.exec(`UPDATE robotelos_participation_store SET epoch = gen_random_uuid(), rotated_at = clock_timestamp()`)
		w.reserve(own, "one") // does not wait for the rotation
		rotation.commit()
		renewed, open, err := w.store.Renew(w.ctx, own)
		if err != nil || !renewed.CleanupOnly || len(open) != 1 {
			t.Fatalf("renew: %+v, %+v, %v", renewed, open, err)
		}
	})
}

func (w *world) beginning(own Ownership) func() error {
	return func() error {
		_, err := w.store.Begin(w.ctx, own, "one", Create)
		return err
	}
}

func (w *world) dismissing() func() error {
	return func() error {
		_, err := w.store.Dismiss(w.ctx, testKey, "one")
		return err
	}
}

// nothingBegan checks that the activation one knows no command, not even one that has ended.
func (w *world) nothingBegan() {
	w.t.Helper()
	if a := w.receipt("one"); a.Operation != "" || a.Observed != None || !a.SettleAfter.IsZero() {
		w.t.Fatalf("a create began: %+v", a)
	}
}

func TestRaceTakeoverBesideBegin(t *testing.T) {
	t.Run("begin first", func(t *testing.T) {
		w, own := reserved(t)
		var next Ownership
		begin, takeover := w.beside(w.beginning(own), w.claiming("b", &next))
		w.want("begin", begin, nil)
		w.want("takeover while the lease runs", takeover, ErrOwned)
		w.endLease(testKey)
		_, open := w.claim(testKey, "b")
		if len(open) != 1 || open[0].State != StateClosing || open[0].Observed != Unknown || open[0].SettleAfter.IsZero() {
			t.Fatalf("the new owner does not see that a create may come in: %+v", open)
		}
	})
	t.Run("takeover first", func(t *testing.T) {
		w, own := reserved(t)
		w.endLease(testKey)
		var next Ownership
		takeover, begin := w.beside(w.claiming("b", &next), w.beginning(own))
		w.want("takeover", takeover, nil)
		w.want("begin of the old owner", begin, ErrLost)
		w.nothingBegan()
	})
}

func TestRaceTakeoverBesideEnd(t *testing.T) {
	looked := func(t *testing.T) (*world, func() error) {
		t.Helper()
		w, own := reserved(t)
		w.creates(own, Present)
		w.closes(own)
		w.settle()
		look := w.looks(own)
		w.endLease(testKey)
		return w, func() error { return w.store.End(w.ctx, own, look) }
	}
	t.Run("end first", func(t *testing.T) {
		w, end := looked(t)
		var next Ownership
		ended, takeover := w.beside(end, w.claiming("b", &next))
		w.want("end", ended, nil)
		w.want("takeover", takeover, nil)
		w.reserve(next, "two")
	})
	t.Run("takeover first", func(t *testing.T) {
		w, end := looked(t)
		var next Ownership
		takeover, ended := w.beside(w.claiming("b", &next), end)
		w.want("takeover", takeover, nil)
		w.want("end of the old owner", ended, ErrLost)
		if a := w.receipt("one"); a.State != StateClosing {
			t.Fatalf("the look of the old owner ended it: %+v", a)
		}
		w.ends(next, w.looks(next))
	})
}

func TestRaceReleaseBesideBegin(t *testing.T) {
	t.Run("begin first", func(t *testing.T) {
		w, own := reserved(t)
		begin, release := w.beside(w.beginning(own), w.releasing(own))
		w.want("begin", begin, nil)
		w.want("release", release, ErrBusy)
	})
	t.Run("release first", func(t *testing.T) {
		w, own := reserved(t)
		release, begin := w.beside(w.releasing(own), w.beginning(own))
		w.want("release of a call with a reservation", release, ErrBusy)
		w.want("begin", begin, nil)
	})
	t.Run("release first, with nothing open", func(t *testing.T) {
		w, own := reserved(t)
		if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
			t.Fatal(err)
		}
		release, begin := w.beside(w.releasing(own), w.beginning(own))
		w.want("release", release, nil)
		w.want("begin", begin, ErrLost)
		w.nothingBegan()
	})
}

func TestRaceNewStoreEpochBesideBegin(t *testing.T) {
	t.Run("after the check", func(t *testing.T) {
		w, own := reserved(t)
		gate := w.begin()
		gate.exec(`LOCK TABLE robotelos_participations IN ACCESS EXCLUSIVE MODE`)
		begin := w.start(w.beginning(own))
		w.waitsFor("begin behind the gate", gate.pid)
		w.rotate()
		gate.commit()
		if err := <-begin; !errors.Is(err, ErrOldStore) && !errors.Is(err, ErrRefused) {
			t.Fatalf("begin: %v, want ErrOldStore or ErrRefused", err)
		}
		w.nothingBegan()
	})
	t.Run("while the begin waits for the call", func(t *testing.T) {
		w, own := reserved(t)
		holder := w.begin()
		holder.exec(`SELECT 1 FROM robotelos_participation_calls FOR UPDATE`)
		begin := w.start(w.beginning(own))
		w.waitsFor("begin behind the lock on the call", holder.pid)
		w.rotate()
		holder.commit()
		w.want("begin", <-begin, ErrOldStore)
		w.nothingBegan()
	})
	t.Run("begin first", func(t *testing.T) {
		w, own := reserved(t)
		rotation := w.begin()
		rotation.exec(`UPDATE robotelos_participation_store SET epoch = gen_random_uuid(), rotated_at = clock_timestamp()`)
		w.begins(own, Create) // does not wait for the rotation
		rotation.commit()
		w.finishes(own, Create, Present)
		w.want("activate", w.store.Activate(w.ctx, own, "one"), ErrOldStore)
	})
}

func TestRaceDismissBesideBegin(t *testing.T) {
	t.Run("begin first", func(t *testing.T) {
		w, own := reserved(t)
		begin, dismiss := w.beside(w.beginning(own), w.dismissing())
		w.want("begin", begin, nil)
		w.want("dismiss", dismiss, nil)
		w.finishes(own, Create, Present)
		_, err := w.store.Begin(w.ctx, own, "one", Attach)
		w.want("attach after the dismissal", err, ErrRefused)
	})
	t.Run("dismiss first", func(t *testing.T) {
		w, own := reserved(t)
		dismiss, begin := w.beside(w.dismissing(), w.beginning(own))
		w.want("dismiss", dismiss, nil)
		w.want("begin", begin, ErrRefused)
		w.nothingBegan()
	})
}

func TestRaceDismissBesideActivate(t *testing.T) {
	ready := func(t *testing.T) (*world, func() error) {
		t.Helper()
		w, own := reserved(t)
		w.creates(own, Present)
		return w, func() error { return w.store.Activate(w.ctx, own, "one") }
	}
	t.Run("activate first", func(t *testing.T) {
		w, activating := ready(t)
		activate, dismiss := w.beside(activating, w.dismissing())
		w.want("activate", activate, nil)
		w.want("dismiss", dismiss, nil)
		if a := w.receipt("one"); a.State != StateActive || a.Wanted != Absent {
			t.Fatalf("the owner does not see the wish: %+v", a)
		}
	})
	t.Run("dismiss first", func(t *testing.T) {
		w, activating := ready(t)
		dismiss, activate := w.beside(w.dismissing(), activating)
		w.want("dismiss", dismiss, nil)
		w.want("activate", activate, ErrRefused)
		if a := w.receipt("one"); a.State != StateReserved {
			t.Fatalf("active after the dismissal: %+v", a)
		}
	})
}

func TestRaceTwoClaims(t *testing.T) {
	for name, epoch := range map[string]int64{"of a new call": 1, "of a call with an ended lease": 2} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			if epoch == 2 {
				w.claim(testKey, "old")
				w.endLease(testKey)
			}
			var first, second Ownership
			firstErr, secondErr := w.beside(w.claiming("a", &first), w.claiming("b", &second))
			w.want("first claim", firstErr, nil)
			w.want("second claim", secondErr, ErrOwned)
			if first.Epoch != epoch {
				t.Fatalf("epoch %d, want %d", first.Epoch, epoch)
			}
			if _, _, err := w.store.Renew(w.ctx, first); err != nil {
				t.Fatalf("the first claim does not hold: %v", err)
			}
		})
	}
}

func TestRaceTheSameRequestTwice(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	var got [2]Activation
	var fresh [2]bool
	reserve := func(i int) func() error {
		return func() (err error) {
			got[i], fresh[i], err = w.store.Reserve(w.ctx, own, testRequest("one"))
			return err
		}
	}
	first, second := w.beside(reserve(0), reserve(1))
	w.want("first", first, nil)
	w.want("second", second, nil)
	if !got[1].ValidUntil.IsZero() {
		t.Fatalf("the repeated request tells an end: %v", got[1].ValidUntil)
	}
	got[0].ValidUntil = time.Time{}
	if !fresh[0] || fresh[1] || got[0] != got[1] {
		t.Fatalf("fresh %v, %+v", fresh, got)
	}
}

// Two generations have two rows to lock, so only the unique index decides between them.
func TestRaceTwoGenerations(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	newer := testKey
	newer.Generation = 2
	w.claim(newer, "b")
	other := w.begin()
	other.exec(`INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, owner_epoch, request_digest, principal,
			agent_id, audience, grant_id, consent_revision, permission_until, provider, resource_id)
		VALUES ($1, $2, 2, 'two', 1, 'digest', 'p', 'a', 'a', 'g', 1, now() + interval '1 minute', 'asterisk', 'rbt-other')`,
		newer.Account, newer.Call)
	reserve := w.start(w.reserving(own))
	w.waitsFor("reserve behind the index", other.pid)
	other.commit()
	w.want("reserve", <-reserve, ErrBusy)
}

// Another session locks the activation and then the call, against the order of the store. PostgreSQL ends the claim, because only the
// session of the claim looks for a deadlock in time. The claim runs again and counts its lease from there.
func TestRaceADeadlockRunsAgain(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	w.endLease(testKey)

	wrongOrder := w.begin()
	wrongOrder.exec(`SET LOCAL deadlock_timeout = '10min'`)
	wrongOrder.exec(`SELECT 1 FROM robotelos_participations FOR UPDATE`)
	holder := w.begin()
	holder.exec(`SELECT 1 FROM robotelos_participation_calls FOR UPDATE`)

	var shown *[]time.Time
	w.store.now, shown = ticking(time.Second)
	var next Ownership
	var open []Activation
	claim := w.start(func() (err error) {
		next, open, err = w.store.Claim(w.ctx, testKey, "b")
		return err
	})
	claimPID := w.waitsFor("the claim behind the holder", holder.pid)
	call := w.start(func() error {
		_, err := wrongOrder.tx.ExecContext(w.ctx, `SELECT 1 FROM robotelos_participation_calls FOR UPDATE`)
		return err //nolint:wrapcheck // only the test reads it
	})
	w.waitsFor("the other session behind the claim", claimPID)
	holder.commit()
	w.want("the other session", <-call, nil)
	wrongOrder.commit()
	w.want("claim", <-claim, nil)

	if next.Epoch != 2 || len(open) != 1 || open[0].State != StateClosing {
		t.Fatalf("claim: %+v, %+v", next, open)
	}
	if len(*shown) != 3 {
		t.Fatalf("%d readings of the clock, want two attempts and the end", len(*shown))
	}
	if want := (*shown)[1].Add(testTiming.Lease - testTiming.Margin); next.ValidUntil != want {
		t.Fatalf("valid until %v, want %v: from the last attempt", next.ValidUntil, want)
	}
}

func TestALockWaitThatTakesTooLongIsNotRepeated(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	holder := w.begin()
	holder.exec(`SELECT 1 FROM robotelos_participation_calls FOR UPDATE`)
	w.store.timing.LockTimeout = 50 * time.Millisecond
	var shown *[]time.Time
	w.store.now, shown = ticking(0)
	_, _, err := w.store.Renew(w.ctx, own)
	w.want("renew", err, pglock.ErrLockTimeout)
	if len(*shown) != 1 {
		t.Fatalf("%d attempts, want one", len(*shown))
	}
}

// lostAnswer is one operation whose commit arrives while the answer is lost.
type lostAnswer struct {
	prepare func(*world, Ownership)
	run     func(*world, *Store, Ownership) (Ownership, Activation, bool, error)
	stored  string // a condition that is true as soon as the commit has arrived
	check   func(Ownership, Activation, bool) bool
}

// The caller gets an error and repeats the operation, which finds what was stored.
func TestALostAnswerToTheCommit(t *testing.T) {
	prepareNothing := func(*world, Ownership) {}
	reserve := func(w *world, own Ownership) { w.reserve(own, "one") }
	succeeds := func(Ownership, Activation, bool) bool { return true }
	var look Look
	for name, c := range map[string]lostAnswer{
		"claim": {
			prepareNothing,
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				key := own.Key
				key.Generation = 2
				got, _, err := s.Claim(w.ctx, key, "a")
				return got, Activation{}, false, err
			},
			`SELECT count(*) = 1 FROM robotelos_participation_calls WHERE generation = 2 AND owner = 'a'`,
			func(own Ownership, _ Activation, _ bool) bool { return own.Epoch == 1 && own.Key.Generation == 2 },
		},
		"renew": {
			func(w *world, _ Ownership) {
				w.exec(`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() + interval '5 minutes'`)
			},
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				got, _, err := s.Renew(w.ctx, own)
				return got, Activation{}, false, err
			},
			`SELECT lease_until > clock_timestamp() + interval '6 minutes' FROM robotelos_participation_calls`,
			func(own Ownership, _ Activation, _ bool) bool { return own.Epoch == 1 },
		},
		"renew the permission": {
			reserve,
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				until, err := s.RenewPermission(w.ctx, own, "one", time.Hour)
				return Ownership{}, Activation{ValidUntil: until}, false, err
			},
			`SELECT permission_until > clock_timestamp() + interval '50 minutes' FROM robotelos_participations`,
			func(_ Ownership, a Activation, _ bool) bool { return !a.ValidUntil.IsZero() },
		},
		"release": {
			prepareNothing,
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				return Ownership{}, Activation{}, false, s.Release(w.ctx, own)
			},
			`SELECT owner = '' AND epoch = 1 FROM robotelos_participation_calls`,
			succeeds,
		},
		"reserve": {
			prepareNothing,
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				a, fresh, err := s.Reserve(w.ctx, own, testRequest("one"))
				return Ownership{}, a, fresh, err
			},
			`SELECT count(*) = 1 FROM robotelos_participations`,
			func(_ Ownership, a Activation, fresh bool) bool { return !fresh && a.State == StateReserved },
		},
		"dismiss": {
			reserve,
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				a, err := s.Dismiss(w.ctx, own.Key, "one")
				return Ownership{}, a, false, err
			},
			`SELECT wanted = 'absent' AND state = 'reserved' FROM robotelos_participations`,
			func(_ Ownership, a Activation, _ bool) bool { return a.Wanted == Absent },
		},
		"close": {
			reserve,
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				return Ownership{}, Activation{}, false, s.Close(w.ctx, own, "one")
			},
			`SELECT state = 'closing' FROM robotelos_participations`,
			succeeds,
		},
		"end": {
			reserve,
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				return Ownership{}, Activation{}, false, s.EndUnused(w.ctx, own, "one")
			},
			`SELECT state = 'ended' FROM robotelos_participations`,
			succeeds,
		},
		"finish": {
			func(w *world, own Ownership) {
				w.reserve(own, "one")
				w.begins(own, Create)
			},
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				return Ownership{}, Activation{}, false, s.Finish(w.ctx, own, "one", Create, NothingCreated)
			},
			`SELECT operation = '' AND observed = 'none' FROM robotelos_participations`,
			succeeds,
		},
		"activate": {
			func(w *world, own Ownership) {
				w.reserve(own, "one")
				w.creates(own, Present)
			},
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				return Ownership{}, Activation{}, false, s.Activate(w.ctx, own, "one")
			},
			`SELECT state = 'active' FROM robotelos_participations`,
			succeeds,
		},
		"start a look": {
			func(w *world, own Ownership) {
				w.reserve(own, "one")
				w.closes(own)
			},
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				_, err := s.StartLook(w.ctx, own, "one")
				return Ownership{}, Activation{}, false, err
			},
			`SELECT state = 'closing' FROM robotelos_participations`, // it writes nothing
			succeeds,
		},
		"end after a look": {
			func(w *world, own Ownership) {
				w.reserve(own, "one")
				w.closes(own)
				look = w.looks(own)
			},
			func(w *world, s *Store, own Ownership) (Ownership, Activation, bool, error) {
				return Ownership{}, Activation{}, false, s.End(w.ctx, own, look)
			},
			`SELECT state = 'ended' AND observed = 'absent' FROM robotelos_participations`,
			succeeds,
		},
	} {
		t.Run(name, func(t *testing.T) { c.test(t) })
	}
}

func (c lostAnswer) test(t *testing.T) {
	t.Helper()
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	c.prepare(w, own)

	s := w.loseAnswer(func(s *Store) error {
		_, _, _, err := c.run(w, s, own)
		return err
	}, c.stored)
	again, a, fresh, err := c.run(w, s, own)
	if err != nil || !c.check(again, a, fresh) {
		t.Fatalf("repeat: %+v, %+v, fresh %v, %v", again, a, fresh, err)
	}
}

// loseAnswer lets run commit a transaction through a proxy that cuts the connection before the answer. stored is a condition that is
// true as soon as the commit has arrived. After that the connections of the store work again.
func (w *world) loseAnswer(run func(*Store) error, stored string) *Store {
	w.t.Helper()
	u, err := url.Parse(w.url)
	if err != nil {
		w.t.Fatal(err)
	}
	px := proxy.New(w.t, u.Host)
	u.Host = px.Addr()
	s := w.open(u.String())
	_, err = s.Receipt(w.ctx, testKey, "none")
	w.want("the way through the proxy", err, ErrNotFound)

	// With the byte that ends the command: "begin isolation level read committed" must not match.
	px.CutAfterClientBytes("commit\x00", 200*time.Millisecond)
	if err := run(s); err == nil {
		w.t.Fatal("the answer was lost, and the operation reports success")
	}
	if px.Triggered() != 1 {
		w.t.Fatal("the commit was never sent")
	}
	wait.Eventually(w.t, "the commit in the database", time.Minute, func() bool {
		var done bool
		if err := w.admin.QueryRowContext(w.ctx, stored).Scan(&done); err != nil {
			w.t.Fatal(err)
		}
		return done
	})
	wait.Eventually(w.t, "the end of the fault", time.Minute, func() bool { return !px.Active() })
	return s
}

// Nobody knows whether a begin without an answer was stored. So nothing is sent, and no create begins again until it is settled.
func TestALostAnswerToTheCommitOfBegin(t *testing.T) {
	w, own := reserved(t)
	s := w.loseAnswer(func(s *Store) error {
		cmd, err := s.Begin(w.ctx, own, "one", Create)
		if cmd != (Command{}) {
			t.Fatalf("a command without an answer: %+v", cmd)
		}
		return err
	}, `SELECT operation = 'create' AND observed = 'unknown' FROM robotelos_participations`)
	_, err := s.Begin(w.ctx, own, "one", Create)
	w.want("begin again", err, ErrUnclear)
	w.finishes(own, Create, NothingCreated) // nothing was sent
	_, err = s.Begin(w.ctx, own, "one", Create)
	w.want("begin before the settle time", err, ErrSettling)
	w.settle()
	w.begins(own, Create)
}
