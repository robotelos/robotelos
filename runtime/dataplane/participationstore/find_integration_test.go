//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const testPrefix = "rbt-test-"

func (w *world) finder() *Finder {
	w.t.Helper()
	url := pgtest.WithParams(w.t, w.url, "options", "-c role=robotelos_participation_sweeper")
	f, err := NewFinder(pgtest.OpenDB(w.t, url, 4))
	if err != nil {
		w.t.Fatal(err)
	}
	return f
}

func (w *world) stranded(f *Finder, limit int) []Key {
	w.t.Helper()
	keys, err := f.Stranded(w.ctx, "asterisk", testPrefix, limit)
	if err != nil {
		w.t.Fatalf("stranded: %v", err)
	}
	return keys
}

// finds wants exactly these calls, in this order.
func (w *world) finds(what string, f *Finder, want ...Key) {
	w.t.Helper()
	if got := w.stranded(f, MostStranded); !slices.Equal(got, want) {
		w.t.Fatalf("%s: found %v, want %v", what, got, want)
	}
}

func numbered(n int) Key {
	return Key{Account: testKey.Account, Call: fmt.Sprintf("call-0000000000-%03d", n), Generation: 1}
}

// leaves is a call whose owner reserved an activation and then stopped.
func (w *world) leaves(key Key, resource string) Ownership {
	w.t.Helper()
	own, _ := w.claim(key, "stopped")
	r := testRequest("one")
	r.Resource = resource
	if _, _, err := w.store.Reserve(w.ctx, own, r); err != nil {
		w.t.Fatalf("reserve: %v", err)
	}
	w.endLease(key)
	return own
}

func TestTheFinderFindsWhatAStoppedOwnerLeftOpen(t *testing.T) {
	w := newWorld(t)
	f := w.finder()
	own, _ := w.claim(testKey, "a")
	w.finds("a call with nothing open", f)
	w.reserve(own, "one")
	w.finds("a running lease", f)
	w.endLease(testKey)
	w.finds("reserved, and the lease has ended", f, testKey)
	own, _ = w.claim(testKey, "a")
	w.endLease(testKey)
	w.finds("closing", f, testKey)

	w.change("one", `next_check = clock_timestamp() + interval '1 minute'`)
	w.finds("a later check", f)
	w.change("one", `next_check = clock_timestamp()`)
	w.finds("a check that is due", f, testKey)

	if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
		t.Fatal(err)
	}
	w.finds("ended", f)
}

func TestTheFinderFindsAnActiveAssistantAndOneWithoutAnyOwner(t *testing.T) {
	w := newWorld(t)
	f := w.finder()
	own, _ := w.claim(testKey, "a")
	w.reserve(own, "one")
	w.activate()
	w.finds("active with a running lease", f)
	w.endLease(testKey)
	w.finds("active", f, testKey)
	// The tables do not let an owner go while something is open. Only a restore can leave this behind.
	w.setBack(`UPDATE robotelos_participation_calls SET owner = '', lease_until = NULL`)
	w.finds("no owner", f, testKey)
}

func TestTheFinderLeavesWhatWasWrittenOff(t *testing.T) {
	w := newWorld(t)
	own := w.leaves(testKey, "rbt-test-one")
	w.closes(own)
	w.change("one", `state = 'written_off'`)
	w.finds("written off", w.finder())
}

// LIKE would read _ and % of a prefix as any character.
func TestTheFinderFindsOnlyThisInstallationAndThisMediaServer(t *testing.T) {
	w := newWorld(t)
	f := w.finder()
	for i, resource := range []string{"rbt-test-one", "rbt-test2-one", "rbt-tes", "rbt-a_b%c\\-one", "rbt-aXbYYc\\-one", "rbt-TEST-one"} {
		w.leaves(numbered(i), resource)
	}
	w.finds("the own prefix", f, numbered(0))
	for prefix, want := range map[string][]Key{`rbt-a_b%c\-`: {numbered(3)}, "rbt-_est-": nil, "rbt-%": nil} {
		if got, err := f.Stranded(w.ctx, "asterisk", prefix, MostStranded); err != nil || !slices.Equal(got, want) {
			t.Errorf("prefix %q: %v, %v, want %v", prefix, got, err, want)
		}
	}
	if got, err := f.Stranded(w.ctx, "another", testPrefix, MostStranded); err != nil || len(got) != 0 {
		t.Errorf("another media server: %v, %v", got, err)
	}
}

// The oldest check comes first, and what was never checked before it.
func TestTheFinderReturnsTheOldestCheckFirstInAllAccounts(t *testing.T) {
	w := newWorld(t)
	f := w.finder()
	other := numbered(0)
	other.Account = "account-two"
	keys := []Key{numbered(3), numbered(0), other, numbered(2), numbered(1)}
	for i, key := range keys {
		w.leaves(key, fmt.Sprintf("rbt-test-%d", i))
	}
	w.setBack(
		`UPDATE robotelos_participations SET created_at = now() - interval '1 hour'`,
		`UPDATE robotelos_participations SET created_at = now() - interval '2 hours' WHERE resource_id = 'rbt-test-0'`,
		`UPDATE robotelos_participations SET next_check = now() - interval '1 second' WHERE resource_id = 'rbt-test-3'`,
		`UPDATE robotelos_participations SET next_check = now() - interval '2 seconds' WHERE resource_id = 'rbt-test-4'`,
	)
	want := []Key{numbered(3), numbered(0), other, numbered(1), numbered(2)}
	w.finds("all", f, want...)
	if got := w.stranded(f, 2); !slices.Equal(got, want[:2]) {
		t.Fatalf("the first two: %v", got)
	}
}

func TestTheFinderWritesNothingAndReadsNobody(t *testing.T) {
	w := newWorld(t)
	w.leaves(testKey, "rbt-test-one")
	f := w.finder()
	before := w.rows()
	for name, query := range map[string]string{
		"write an activation": `UPDATE robotelos_participations SET next_check = now()`,
		"write a call":        `UPDATE robotelos_participation_calls SET owner = ''`,
		"delete":              `DELETE FROM robotelos_participations`,
		"lock":                `SELECT account_id FROM robotelos_participation_calls FOR UPDATE`,
		"read the principal":  `SELECT principal FROM robotelos_participations`,
		"read the grant":      `SELECT grant_id FROM robotelos_participations`,
	} {
		_, err := f.db.ExecContext(w.ctx, query)
		if pe, ok := errors.AsType[*pgconn.PgError](err); !ok || pe.Code != "42501" {
			t.Errorf("%s: %v, want a missing right", name, err)
		}
	}
	if w.rows() != before {
		t.Error("the finder wrote something")
	}
}

func TestTheFinderSaysThatTheDatabaseFails(t *testing.T) {
	w := newWorld(t)
	f := w.finder()
	ctx, cancel := context.WithCancel(w.ctx)
	cancel()
	if _, err := f.Stranded(ctx, "asterisk", testPrefix, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled question: %v", err)
	}
}

// schedule is when an activation is looked at again, from the last write on, and how often it was looked at.
func (w *world) schedule(key Key) (pause time.Duration, checks int64) {
	w.t.Helper()
	var micros int64
	if err := w.admin.QueryRowContext(w.ctx, `
		SELECT COALESCE(round(extract(epoch FROM next_check - updated_at) * 1000000), 0)::bigint, checks FROM robotelos_participations
		 WHERE account_id = $1 AND call_id = $2 AND generation = $3`, key.Account, key.Call, key.Generation).Scan(&micros, &checks); err != nil {
		w.t.Fatal(err)
	}
	return time.Duration(micros) * time.Microsecond, checks
}

// pauses wants this pause. Both times are of one statement, which reads the clock twice.
func (w *world) pauses(what string, key Key, want time.Duration, wantChecks int64) {
	w.t.Helper()
	pause, checks := w.schedule(key)
	if checks != wantChecks || pause < want-10*time.Millisecond || pause > want+10*time.Millisecond {
		w.t.Fatalf("%s: %v after %d checks, want %v after %d", what, pause, checks, want, wantChecks)
	}
}

// A check is counted when it starts. The pause after it is the same one, counted again from its end.
func TestThePauseGrowsWithEachCheckUpToTheLongest(t *testing.T) {
	w, own := reserved(t)
	const first, most = time.Second, 30 * time.Second
	for i, seconds := range []int64{1, 2, 4, 8, 16, 30, 30} {
		want, checks := time.Duration(seconds)*time.Second, int64(i+1)
		if err := w.store.StartCheck(w.ctx, own, first, most); err != nil {
			t.Fatal(err)
		}
		w.pauses("at the start", testKey, want, checks)
		w.change("one", `next_check = NULL`)
		if err := w.store.Postpone(w.ctx, own, first, most); err != nil {
			t.Fatal(err)
		}
		w.pauses("at the end", testKey, want, checks)
	}
}

func TestThePauseIsBoundedForEveryNumberOfChecks(t *testing.T) {
	w, own := reserved(t)
	if err := w.store.Postpone(w.ctx, own, time.Second, time.Minute); err != nil {
		t.Fatal(err)
	}
	w.pauses("before any check", testKey, time.Second, 0)
	for _, checks := range []int64{31, 63, 1100, math.MaxInt32 - 1, math.MaxInt32} {
		w.change("one", fmt.Sprintf(`checks = %d`, checks))
		if err := w.store.StartCheck(w.ctx, own, time.Hour, time.Hour); err != nil {
			t.Fatalf("start a check after %d: %v", checks, err)
		}
		want := min(checks+1, math.MaxInt32)
		w.pauses("at the start", testKey, time.Hour, want)
		if err := w.store.Postpone(w.ctx, own, time.Microsecond, 30*time.Second); err != nil {
			t.Fatalf("postpone after %d: %v", checks, err)
		}
		w.pauses("at the end", testKey, 30*time.Second, want)
	}
}

func TestOnlyTheOwnerSetsTheNextCheckAndOnlyOfItsCall(t *testing.T) {
	w, own := reserved(t)
	neighbour := numbered(1)
	w.leaves(neighbour, "rbt-test-neighbour")
	otherEpoch, otherOwner, otherStore, otherAccount := own, own, own, own
	otherEpoch.Epoch++
	otherOwner.Owner = "b"
	otherStore.StoreEpoch = "00000000-0000-0000-0000-000000000000"
	otherAccount.Key.Account = "account-two"
	before := w.rows()
	for name, stale := range map[string]Ownership{
		"epoch": otherEpoch, "owner": otherOwner, "store epoch": otherStore, "account": otherAccount,
	} {
		w.want(name, w.store.StartCheck(w.ctx, stale, time.Second, time.Minute), ErrLost)
		w.want(name, w.store.Postpone(w.ctx, stale, time.Second, time.Minute), ErrLost)
	}
	if w.rows() != before {
		t.Fatal("somebody else wrote something")
	}
	w.endLease(testKey) // the owner needs its epoch and no running lease
	if err := w.store.StartCheck(w.ctx, own, time.Second, time.Minute); err != nil {
		t.Fatal(err)
	}
	w.pauses("the call", testKey, time.Second, 1)
	w.pauses("its neighbour", neighbour, 0, 0)
}

func TestWhatIsFinalHasNoNextCheck(t *testing.T) {
	for _, state := range []string{StateEnded, StateWrittenOff} {
		w, own := reserved(t)
		w.closes(own)
		if state == StateEnded {
			if err := w.store.EndUnused(w.ctx, own, "one"); err != nil {
				t.Fatal(err)
			}
		} else {
			w.change("one", `state = 'written_off'`)
		}
		before := w.rows()
		if err := errors.Join(
			w.store.StartCheck(w.ctx, own, time.Second, time.Minute), w.store.Postpone(w.ctx, own, time.Second, time.Minute),
		); err != nil {
			t.Errorf("%s: %v, and nothing open is no error", state, err)
		}
		if w.rows() != before {
			t.Errorf("%s: something was written", state)
		}
	}
}
