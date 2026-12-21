//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"database/sql"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

func TestClaimGivesTheCallToOneOwner(t *testing.T) {
	w := newWorld(t)
	own, open := w.claim(testKey, "a")
	if own.Key != testKey || own.Owner != "a" || own.Epoch != 1 || own.StoreEpoch == "" || len(open) != 0 || !own.AudioAllowed(time.Now()) {
		t.Fatalf("a new call: %+v, %v", own, open)
	}
	again, _ := w.claim(testKey, "a")
	if again.Epoch != 1 || !again.ValidUntil.After(own.ValidUntil) {
		t.Fatalf("a repeated claim: %+v, want epoch 1 and a later end", again)
	}
	rows := w.rows()
	_, _, err := w.store.Claim(w.ctx, testKey, "b")
	w.want("claim beside a running lease", err, ErrOwned)
	if w.rows() != rows {
		t.Fatal("a refused claim wrote something")
	}
	w.endLease(testKey)
	if own, _ = w.claim(testKey, "b"); own.Epoch != 2 || own.Owner != "b" {
		t.Fatalf("takeover: %+v, want epoch 2", own)
	}
	w.endLease(testKey)
	if own, _ = w.claim(testKey, "b"); own.Epoch != 3 {
		t.Fatalf("my own name after the lease has ended: %+v, want epoch 3", own)
	}
	if err := w.store.Release(w.ctx, own); err != nil {
		t.Fatal(err)
	}
	if own, _ = w.claim(testKey, "b"); own.Epoch != 4 {
		t.Fatalf("a call without an owner: %+v, want epoch 4", own)
	}
}

// Whatever the old owner left, the new one gets it as closing and unwanted. What may still come in stays recorded.
func TestATakeoverClosesWhatIsOpen(t *testing.T) {
	for name, c := range map[string]struct {
		prepare  func(*world)
		observed string
		settles  bool
	}{
		"reserved":                 {func(*world) {}, None, false},
		"with a create on its way": {func(w *world) { w.change("one", createBegins) }, Unknown, true},
		"active":                   {func(w *world) { w.activate() }, Present, true},
		"closing with a remove on its way": {func(w *world) {
			w.activate()
			w.change("one", `state = 'closing', wanted = 'absent', operation = 'remove',
				operation_deadline = clock_timestamp() + interval '1 minute'`)
		}, Present, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			own, _ := w.claim(testKey, "a")
			w.reserve(own, "one")
			c.prepare(w)
			want := w.receipt("one")
			want.State, want.Wanted, want.Operation, want.OperationDeadline = StateClosing, Absent, "", time.Time{}
			w.endLease(testKey)
			next, open := w.claim(testKey, "b")
			if next.Epoch != 2 || len(open) != 1 || open[0] != want || w.receipt("one") != want {
				t.Fatalf("takeover: %+v\ngot  %+v\nwant %+v", next, open, want)
			}
			if want.Observed != c.observed || want.SettleAfter.IsZero() == c.settles || want.OwnerEpoch != 1 {
				t.Fatalf("the test did not prepare what it names: %+v", want)
			}
		})
	}
}

// Only rows that were set back have an open activation and no owner. The claim closes it as well.
func TestAClaimOfACallWithoutOwnerClosesWhatIsOpen(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	w.setBack(`UPDATE robotelos_participation_calls SET owner = '', lease_until = NULL`)
	next, open := w.claim(testKey, "b")
	if next.Epoch != 2 || len(open) != 1 || open[0].State != StateClosing || open[0].Wanted != Absent {
		t.Fatalf("%+v, %+v", next, open)
	}
}

func TestRenewKeepsOnlyARunningLease(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	reserved := w.reserve(own, "one")
	w.exec(`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() + interval '1 minute'`)
	later, open, err := w.store.Renew(w.ctx, own)
	if err != nil || !later.ValidUntil.After(own.ValidUntil) {
		t.Fatalf("renew: %+v, %v", later, err)
	}
	later.ValidUntil = own.ValidUntil
	if later != own {
		t.Fatalf("renew: %+v, want %+v", later, own)
	}
	reserved.ValidUntil = time.Time{} // only the Reserve that stored it tells it
	if len(open) != 1 || open[0] != reserved {
		t.Fatalf("a renewal changes no activation, also not its permission: %+v", open)
	}
	var renewed bool
	if err := w.admin.QueryRowContext(w.ctx, `
		SELECT lease_until > clock_timestamp() + interval '7 minutes' FROM robotelos_participation_calls`).Scan(&renewed); err != nil || !renewed {
		t.Fatalf("the lease was not renewed: %v", err)
	}
	if _, err := w.store.Dismiss(w.ctx, testKey, "one"); err != nil {
		t.Fatal(err)
	}
	if _, open, err = w.store.Renew(w.ctx, own); err != nil || len(open) != 1 || open[0].Wanted != Absent {
		t.Fatalf("the owner does not see the wish for absence: %+v, %v", open, err)
	}
	w.endLease(testKey)
	rows := w.rows()
	_, _, err = w.store.Renew(w.ctx, own)
	w.want("renew an ended lease", err, ErrLost)
	if w.rows() != rows {
		t.Fatal("a refused renewal wrote something")
	}
	own.Key.Generation = 9
	_, _, err = w.store.Renew(w.ctx, own)
	w.want("renew a missing call", err, ErrLost)
}

func TestAStaleOwnerIsRefused(t *testing.T) {
	w := newWorld(t)
	old, _ := w.claim(testKey, "a")
	w.reserve(old, "one")
	w.endLease(testKey)
	current, _ := w.claim(testKey, "b")
	guessed := old
	guessed.Epoch = current.Epoch
	otherStore := current
	otherStore.StoreEpoch = "00000000-0000-0000-0000-000000000000"
	look := w.looks(current)
	rows := w.rows()
	for name, own := range map[string]Ownership{
		"the old owner": old, "the old owner with the new epoch": guessed, "another store epoch": otherStore,
	} {
		_, _, err := w.store.Renew(w.ctx, own)
		w.want(name+": renew", err, ErrLost)
		_, _, err = w.store.Reserve(w.ctx, own, testRequest("two"))
		w.want(name+": reserve", err, ErrLost)
		_, err = w.store.RenewPermission(w.ctx, own, "one", time.Hour)
		w.want(name+": renew the permission", err, ErrLost)
		w.want(name+": close", w.store.Close(w.ctx, own, "one"), ErrLost)
		_, err = w.store.Begin(w.ctx, own, "one", Create)
		w.want(name+": begin", err, ErrLost)
		w.want(name+": finish", w.store.Finish(w.ctx, own, "one", Create, Present), ErrLost)
		w.want(name+": activate", w.store.Activate(w.ctx, own, "one"), ErrLost)
		_, err = w.store.StartLook(w.ctx, own, "one")
		w.want(name+": look", err, ErrLost)
		w.want(name+": end after a look", w.store.End(w.ctx, own, look), ErrLost)
		w.want(name+": end", w.store.EndUnused(w.ctx, own, "one"), ErrLost)
		w.want(name+": release", w.store.Release(w.ctx, own), ErrLost)
		// A known ID is a question, and everyone gets the receipt.
		a, fresh, err := w.store.Reserve(w.ctx, own, testRequest("one"))
		if err != nil || fresh || a != w.receipt("one") {
			t.Fatalf("%s: receipt %+v, fresh %v, %v", name, a, fresh, err)
		}
	}
	if w.rows() != rows {
		t.Fatal("a stale owner wrote something")
	}
	// The new owner ends what the old one left, and gives the call back.
	if err := w.store.EndUnused(w.ctx, current, "one"); err != nil {
		t.Fatal(err)
	}
	if err := w.store.Release(w.ctx, current); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseNeedsThatNothingIsOpen(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	w.want("release with a reserved activation", w.store.Release(w.ctx, own), ErrBusy)
	w.activate()
	w.want("release with an active activation", w.store.Release(w.ctx, own), ErrBusy)
	if err := w.store.Close(w.ctx, own, "one"); err != nil {
		t.Fatal(err)
	}
	w.want("release with a closing activation", w.store.Release(w.ctx, own), ErrBusy)
	// The settle time of the create has passed, or nothing is written off.
	w.setBack(`UPDATE robotelos_participations SET settle_after = clock_timestamp()`)
	w.writeOff()
	// Also after the lease has ended, when nobody took the call over.
	w.endLease(testKey)
	if err := w.store.Release(w.ctx, own); err != nil {
		t.Fatal(err)
	}
	rows := w.rows()
	if err := w.store.Release(w.ctx, own); err != nil || w.rows() != rows {
		t.Fatalf("a repeated release: %v", err)
	}
	_, _, err := w.store.Renew(w.ctx, own)
	w.want("renew after the release", err, ErrLost)
	next, _ := w.claim(testKey, "b")
	w.want("release after another claim", w.store.Release(w.ctx, own), ErrLost)
	if err := w.store.Release(w.ctx, next); err != nil {
		t.Fatal(err)
	}
	w.want("release of an older epoch", w.store.Release(w.ctx, own), ErrLost)
	own.Key.Generation = 9
	w.want("release of a missing call", w.store.Release(w.ctx, own), ErrLost)
}

func TestReserveStoresTheRequestAndAnswersARepeat(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	r := testRequest("one")
	a := w.reserve(own, "one")
	want := Activation{
		ID: "one", OwnerEpoch: 1, Principal: r.Principal, Agent: r.Agent, Audience: r.Audience, Grant: r.Grant,
		ConsentRevision: 3, PermissionUntil: a.PermissionUntil, Provider: r.Provider, Resource: r.Resource,
		State: StateReserved, Wanted: Present, Observed: None, digest: r.digest(testKey),
	}
	if a.ValidUntil.IsZero() {
		t.Fatal("the owner does not learn until when the permission holds")
	}
	a.ValidUntil = time.Time{}
	if a != want || w.receipt("one") != want {
		t.Fatalf("got  %+v\nwant %+v", a, want)
	}
	var permitted bool
	if err := w.admin.QueryRowContext(w.ctx, `
		SELECT permission_until BETWEEN created_at + interval '2 minutes' AND clock_timestamp() + interval '2 minutes'
		  FROM robotelos_participations`).Scan(&permitted); err != nil || !permitted {
		t.Fatalf("the permission is not two minutes from the request: %v", err)
	}
	// A new try brings a new resource name and a new duration. What was stored first counts.
	repeat := r
	repeat.Resource, repeat.Provider, repeat.Permission = "rbt-test-again", "other", 90*time.Second
	rows := w.rows()
	if again, fresh, err := w.store.Reserve(w.ctx, own, repeat); err != nil || fresh || again != want {
		t.Fatalf("repeat: %+v, fresh %v, %v", again, fresh, err)
	}
	other := r
	other.Grant = "grant-secret-two"
	_, _, err := w.store.Reserve(w.ctx, own, other)
	w.want("the same ID with another grant", err, ErrConflict)
	_, _, err = w.store.Reserve(w.ctx, own, testRequest("two"))
	w.want("a second assistant", err, ErrBusy)
	if w.rows() != rows {
		t.Fatal("a repeated or refused request wrote something")
	}
	w.endLease(testKey)
	if _, fresh, err := w.store.Reserve(w.ctx, own, r); err != nil || fresh {
		t.Fatalf("the receipt after the lease: fresh %v, %v", fresh, err)
	}
	_, _, err = w.store.Reserve(w.ctx, own, testRequest("two"))
	w.want("reserve after the lease", err, ErrLost)
	own.Key.Generation = 9
	_, _, err = w.store.Reserve(w.ctx, own, testRequest("two"))
	w.want("reserve in a missing call", err, ErrLost)
}

func TestAResourceNameIsNeverUsedTwice(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	elsewhere, _ := w.claim(Key{Account: "account-two", Call: "call-0000000000-two", Generation: 1}, "a")
	r := testRequest("two")
	r.Resource = testRequest("one").Resource
	_, _, err := w.store.Reserve(w.ctx, elsewhere, r)
	w.want("the name of another assistant", err, ErrConflict)
}

func TestAnActivationOfAnotherGenerationBlocksTheCall(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	newer := testKey
	newer.Generation = 2
	next, open := w.claim(newer, "b")
	if len(open) != 0 {
		t.Fatalf("a claim returns only its own generation: %+v", open)
	}
	_, _, err := w.store.Reserve(w.ctx, next, testRequest("two"))
	w.want("reserve beside an older generation", err, ErrBusy)
	if want := ErrBusy.Error() + ": generation 1"; err.Error() != want {
		t.Fatalf("%q, want %q", err, want)
	}
	if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
		t.Fatal(err)
	}
	w.reserve(next, "two")
}

func TestDismissIsForAnyReplicaAndFinal(t *testing.T) {
	w := newWorld(t)
	_, err := w.store.Dismiss(w.ctx, testKey, "one")
	w.want("dismiss in a missing call", err, ErrNotFound)
	_, err = w.store.Receipt(w.ctx, testKey, "one")
	w.want("receipt in a missing call", err, ErrNotFound)
	own, _ := w.claim(testKey, "a")
	_, err = w.store.Dismiss(w.ctx, testKey, "one")
	w.want("dismiss nothing", err, ErrNotFound)
	_, err = w.store.Receipt(w.ctx, testKey, "one")
	w.want("receipt of nothing", err, ErrNotFound)
	w.reserve(own, "one")
	w.activate()
	want := w.receipt("one")
	want.Wanted = Absent
	if a, err := w.store.Dismiss(w.ctx, testKey, "one"); err != nil || a != want || w.receipt("one") != want {
		t.Fatalf("dismiss: %+v, %v, want %+v", a, err, want)
	}
	rows := w.rows()
	if a, err := w.store.Dismiss(w.ctx, testKey, "one"); err != nil || a != want || w.rows() != rows {
		t.Fatalf("a repeated dismissal: %+v, %v", a, err)
	}
}

func TestEndUnusedEndsWhatWasNeverBegun(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.want("end nothing", w.store.EndUnused(w.ctx, own, "one"), ErrNotFound)
	w.reserve(own, "one")
	w.endLease(testKey) // it needs no running lease
	if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
		t.Fatal(err)
	}
	if a := w.receipt("one"); a.State != StateEnded || a.Wanted != Absent {
		t.Fatalf("ended: %+v", a)
	}
	rows := w.rows()
	if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
		t.Fatalf("end again: %v", err)
	}
	if err := w.store.Close(w.ctx, own, "one"); err != nil {
		t.Fatalf("close what has ended: %v", err)
	}
	if a, err := w.store.Dismiss(w.ctx, testKey, "one"); err != nil || a.State != StateEnded {
		t.Fatalf("dismiss what has ended: %+v, %v", a, err)
	}
	if w.rows() != rows {
		t.Fatal("a row that has ended was written")
	}
}

func TestCloseKeepsWhatMayStillComeIn(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.want("close nothing", w.store.Close(w.ctx, own, "one"), ErrNotFound)
	w.reserve(own, "one")
	w.endLease(testKey) // it needs no running lease
	if err := w.store.Close(w.ctx, own, "one"); err != nil {
		t.Fatal(err)
	}
	if a := w.receipt("one"); a.State != StateClosing || a.Wanted != Absent {
		t.Fatalf("closed: %+v", a)
	}
	rows := w.rows()
	if err := w.store.Close(w.ctx, own, "one"); err != nil || w.rows() != rows {
		t.Fatalf("a repeated close: %v", err)
	}
	if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
		t.Fatalf("end after the close: %v", err)
	}

	own, _ = w.claim(testKey, "a")
	w.reserve(own, "two")
	w.change("two", createBegins)
	want := w.receipt("two")
	want.State, want.Wanted, want.Operation, want.OperationDeadline = StateClosing, Absent, "", time.Time{}
	if err := w.store.Close(w.ctx, own, "two"); err != nil {
		t.Fatal(err)
	}
	if a := w.receipt("two"); a != want || a.Observed != Unknown || a.SettleAfter.IsZero() {
		t.Fatalf("got  %+v\nwant %+v", a, want)
	}
	err := w.store.EndUnused(w.ctx, own, "two")
	w.want("end what may still come in", err, ErrSettling)
	if settling, ok := errors.AsType[*SettlingError](err); !ok || settling.Wait <= 7*time.Minute || settling.Wait > 10*time.Minute {
		t.Fatalf("wait: %v, want almost ten minutes", err)
	}
	// Also when the time has passed: it needs a look at the media server.
	w.setBack(`UPDATE robotelos_participations SET settle_after = clock_timestamp() - interval '1 second' WHERE activation_id = 'two'`)
	err = w.store.EndUnused(w.ctx, own, "two")
	w.want("end without a look", err, ErrSettling)
	if settling, ok := errors.AsType[*SettlingError](err); !ok || settling.Wait != 0 {
		t.Fatalf("wait: %v, want zero", err)
	}
	if a := w.receipt("two"); a.State != StateClosing {
		t.Fatalf("after the settle time: %+v", a)
	}
}

func TestAWrittenOffActivationIsNeverWritten(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	if err := w.store.Close(w.ctx, own, "one"); err != nil {
		t.Fatal(err)
	}
	w.writeOff()
	want := w.receipt("one")
	if err := w.store.Close(w.ctx, own, "one"); err != nil {
		t.Fatalf("close: %v", err)
	}
	if a, err := w.store.Dismiss(w.ctx, testKey, "one"); err != nil || a != want {
		t.Fatalf("dismiss: %+v, %v", a, err)
	}
	w.want("end", w.store.EndUnused(w.ctx, own, "one"), ErrRefused)
	_, _, err := w.store.Reserve(w.ctx, own, testRequest("two"))
	w.want("reserve", err, ErrBusy)
	w.endLease(testKey)
	if _, open := w.claim(testKey, "b"); len(open) != 1 || open[0] != want {
		t.Fatalf("takeover: %+v, want %+v", open, want)
	}
}

// The same call in two accounts is two calls, and nothing of the other one shows.
func TestAnAccountSeesAndChangesNothingOfAnother(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	rows := w.rows()
	foreign := own
	foreign.Key.Account = "account-two"
	_, _, err := w.store.Renew(w.ctx, foreign)
	w.want("renew", err, ErrLost)
	w.want("release", w.store.Release(w.ctx, foreign), ErrLost)
	_, err = w.store.RenewPermission(w.ctx, foreign, "one", time.Hour)
	w.want("renew the permission", err, ErrLost)
	w.want("close", w.store.Close(w.ctx, foreign, "one"), ErrLost)
	_, err = w.store.Begin(w.ctx, foreign, "one", Create)
	w.want("begin", err, ErrLost)
	w.want("finish", w.store.Finish(w.ctx, foreign, "one", Create, Present), ErrLost)
	w.want("activate", w.store.Activate(w.ctx, foreign, "one"), ErrLost)
	_, err = w.store.StartLook(w.ctx, foreign, "one")
	w.want("look", err, ErrLost)
	w.want("end after a look", w.store.End(w.ctx, foreign, Look{key: own.Key, id: "one", epoch: 1}), ErrLost)
	w.want("end", w.store.EndUnused(w.ctx, foreign, "one"), ErrLost)
	_, _, err = w.store.Reserve(w.ctx, foreign, testRequest("one"))
	w.want("reserve", err, ErrLost)
	_, err = w.store.Dismiss(w.ctx, foreign.Key, "one")
	w.want("dismiss", err, ErrNotFound)
	_, err = w.store.Receipt(w.ctx, foreign.Key, "one")
	w.want("receipt", err, ErrNotFound)
	if w.rows() != rows {
		t.Fatal("another account wrote something")
	}
	theirs, open := w.claim(foreign.Key, "b")
	if theirs.Epoch != 1 || len(open) != 0 {
		t.Fatalf("the call of the other account: %+v, %+v", theirs, open)
	}
	w.reserve(theirs, "two")
}

// One connection serves two accounts in turn. Neither the account nor the lock timeout stays on it.
func TestAPooledConnectionKeepsNoAccount(t *testing.T) {
	w := newWorld(t)
	db := pgtest.OpenDB(t, w.url, 1)
	s, err := New(db, testTiming)
	if err != nil {
		t.Fatal(err)
	}
	look := func() (pid int) {
		t.Helper()
		var account, user, timeout, idle string
		var rows int
		if err := db.QueryRowContext(w.ctx, `
			SELECT pg_backend_pid(), COALESCE(current_setting('robotelos.account_id', true), ''), current_user::text,
			       current_setting('lock_timeout'), (SELECT count(*) FROM robotelos_participation_calls),
			       (SELECT setting FROM pg_settings WHERE name = 'idle_in_transaction_session_timeout')`).
			Scan(&pid, &account, &user, &timeout, &rows, &idle); err != nil {
			t.Fatal(err)
		}
		if account != "" || user != "robotelos_participation" || timeout != "0" || rows != 0 || idle != "0" {
			t.Fatalf("after the transaction: account %q, user %q, lock timeout %q, %d rows, idle limit %q ms",
				account, user, timeout, rows, idle)
		}
		return pid
	}
	pid := look()
	other := testKey
	other.Account = "account-two"
	for _, key := range []Key{testKey, other, testKey} {
		if _, _, err := s.Claim(w.ctx, key, "a"); err != nil {
			t.Fatal(err)
		}
		if look() != pid {
			t.Fatal("the pool used another connection, so this shows nothing")
		}
		// Inside a transaction of the store an idle wait is limited to half the lease, in milliseconds.
		if err := s.inCall(w.ctx, key, ErrLost, func(tx *sql.Tx, _ call) error {
			var idle string
			if err := tx.QueryRowContext(w.ctx,
				`SELECT setting FROM pg_settings WHERE name = 'idle_in_transaction_session_timeout'`).Scan(&idle); err != nil {
				return err
			}
			if want := strconv.FormatInt((testTiming.Lease / 2).Milliseconds(), 10); idle != want {
				t.Errorf("inside the transaction the idle limit is %q ms, want %s", idle, want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		look()
		_, err := s.Receipt(w.ctx, key, "none") // a transaction that is rolled back
		w.want("receipt", err, ErrNotFound)
		look()
	}
}

// The default of the database must not decide: the guards refuse every other isolation level.
func TestTheStoreNamesItsIsolationLevel(t *testing.T) {
	w := newWorld(t)
	s := w.open(pgtest.WithParams(t, w.url, "default_transaction_isolation", "serializable"))
	own, _, err := s.Claim(w.ctx, testKey, "a")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Reserve(w.ctx, own, testRequest("one")); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyADeadlockRunsAgainAndAtMostFourTimes(t *testing.T) {
	w := newWorld(t)
	w.claim(testKey, "a")
	for code, want := range map[string]int{"40P01": 4, "40001": 1, "55P03": 1, "23505": 1, "57P01": 1} {
		runs := 0
		cause := &pgconn.PgError{Code: code}
		err := w.store.inCall(w.ctx, testKey, ErrNotFound, func(*sql.Tx, call) error {
			runs++
			return cause
		})
		if !errors.Is(err, cause) || runs != want {
			t.Errorf("%s: %d runs, want %d, %v", code, runs, want, err)
		}
	}
}

// ticking returns a clock that moves by step after each reading, and what it has shown.
func ticking(step time.Duration) (now func() time.Time, shown *[]time.Time) {
	shown = &[]time.Time{}
	at := time.Now()
	return func() time.Time {
		was := at
		*shown = append(*shown, was)
		at = at.Add(step)
		return was
	}, shown
}

func TestTheOwnerCountsFromBeforeTheRequest(t *testing.T) {
	w := newWorld(t)
	var shown *[]time.Time
	w.store.now, shown = ticking(time.Minute)
	own, _ := w.claim(testKey, "a")
	if want := (*shown)[0].Add(testTiming.Lease - testTiming.Margin); own.ValidUntil != want {
		t.Fatalf("claim: valid until %v, want %v", own.ValidUntil, want)
	}
	w.store.now, shown = ticking(time.Minute)
	own, _, err := w.store.Renew(w.ctx, own)
	if err != nil {
		t.Fatal(err)
	}
	if want := (*shown)[0].Add(testTiming.Lease - testTiming.Margin); own.ValidUntil != want {
		t.Fatalf("renew: valid until %v, want %v", own.ValidUntil, want)
	}
	// The answer comes when the time is over. It is worth nothing, although the database has stored it.
	w.store.now, _ = ticking(testTiming.Lease - testTiming.Margin)
	got, open, err := w.store.Renew(w.ctx, own)
	w.want("a late renewal", err, ErrLost)
	if got != (Ownership{}) || open != nil {
		t.Fatalf("a late answer was returned: %+v, %+v", got, open)
	}
	late := testKey
	late.Generation = 2
	_, _, err = w.store.Claim(w.ctx, late, "a")
	w.want("a late claim", err, ErrLost)
	w.store.now = time.Now
	if own, _ = w.claim(late, "a"); own.Epoch != 1 {
		t.Fatalf("claim after a late claim: %+v, want epoch 1", own)
	}
}

// The database goes back to a time when an activation was open. The call is cleaned up before it goes on.
func TestAfterARestoreACallIsOnlyCleanedUp(t *testing.T) {
	w := newWorld(t)
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	w.rotate()
	// The owner still has a running lease and uses it to clean up.
	renewed, open, err := w.store.Renew(w.ctx, own)
	if err != nil || !renewed.CleanupOnly || renewed.AudioAllowed(time.Now()) || renewed.StoreEpoch != own.StoreEpoch ||
		renewed.Epoch != 1 || len(open) != 1 {
		t.Fatalf("renew: %+v, %+v, %v", renewed, open, err)
	}
	if renewed, _, err = w.store.Renew(w.ctx, renewed); err != nil || !renewed.CleanupOnly {
		t.Fatalf("renew again: %+v, %v", renewed, err)
	}
	// own is from before the new store epoch and does not say CleanupOnly. The store looks at the rows, not at this flag.
	_, _, err = w.store.Reserve(w.ctx, own, testRequest("two"))
	w.want("reserve", err, ErrOldStore)
	w.want("end without a look", w.store.EndUnused(w.ctx, own, "one"), ErrOldStore)

	if again, _ := w.claim(testKey, "a"); !again.CleanupOnly || again.Epoch != 1 {
		t.Fatalf("claim again: %+v", again)
	}
	w.endLease(testKey)
	next, open := w.claim(testKey, "b")
	if !next.CleanupOnly || next.Epoch != 2 || next.StoreEpoch != own.StoreEpoch || len(open) != 1 || open[0].State != StateClosing {
		t.Fatalf("takeover: %+v, %+v", next, open)
	}
	if err := w.store.Close(w.ctx, next, "one"); err != nil {
		t.Fatalf("close: %v", err)
	}
	// What End writes after a look at the media server. StartLook would wait here.
	w.change("one", `observed = 'absent'`)
	w.change("one", `state = 'ended', ended_at = clock_timestamp()`)
	// My own name and a running lease, and still a new epoch, because the store epoch changes.
	clean, open := w.claim(testKey, "b")
	if clean.CleanupOnly || clean.Epoch != 3 || clean.StoreEpoch == own.StoreEpoch || len(open) != 0 {
		t.Fatalf("claim after the cleanup: %+v, %+v", clean, open)
	}
	_, _, err = w.store.Renew(w.ctx, next)
	w.want("renew the ownership for cleanup", err, ErrLost)

	_, _, err = w.store.Reserve(w.ctx, clean, testRequest("two"))
	w.want("reserve right after a restore", err, ErrSettling)
	most := testTiming.Lease + testTiming.Settle
	if settling, ok := errors.AsType[*SettlingError](err); !ok || settling.Wait <= most-3*time.Minute || settling.Wait > most {
		t.Fatalf("wait: %v, want almost %v", err, most)
	}
	w.storeRotatedLongAgo()
	w.reserve(clean, "two")
}

// The longer one of lease and command counts: either can still run when the store epoch changes.
func TestAfterARestoreTheWaitCoversTheCommandToo(t *testing.T) {
	w := newWorld(t)
	w.store.timing.Lease, w.store.timing.Command = 5*time.Minute, 20*time.Minute
	own, _ := w.claim(testKey, "a")
	w.exec(`UPDATE robotelos_participation_store SET rotated_at = clock_timestamp() - interval '10 minutes'`)
	_, _, err := w.store.Reserve(w.ctx, own, testRequest("one"))
	w.want("reserve", err, ErrSettling)
	if settling, ok := errors.AsType[*SettlingError](err); !ok || settling.Wait <= 7*time.Minute || settling.Wait > 10*time.Minute+testTiming.Settle {
		t.Fatalf("wait: %v, want almost ten minutes", err)
	}
}

// The database goes back to a time before the claim. The name of the owner and the epoch come again, and only the store epoch tells
// the two lives apart.
func TestAfterARestoreTheOwnerOfTheLostLifeIsRefused(t *testing.T) {
	w := newWorld(t)
	lost, _ := w.claim(testKey, "a")
	w.reserve(lost, "one")
	w.setBack(`DELETE FROM robotelos_participations`, `UPDATE robotelos_participation_calls SET owner = '', epoch = 0, lease_until = NULL`)
	w.rotate()
	_, _, err := w.store.Renew(w.ctx, lost)
	w.want("renew in a row that went back", err, ErrLost)
	next, _ := w.claim(testKey, "a")
	if next.Owner != lost.Owner || next.Epoch != lost.Epoch || next.StoreEpoch == lost.StoreEpoch || next.CleanupOnly {
		t.Fatalf("claim: %+v beside %+v", next, lost)
	}
	_, _, err = w.store.Renew(w.ctx, lost)
	w.want("renew", err, ErrLost)
	_, _, err = w.store.Reserve(w.ctx, lost, testRequest("two"))
	w.want("reserve", err, ErrLost)
	w.want("release", w.store.Release(w.ctx, lost), ErrLost)
}
