//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// timesOf sets the times of the activation with this resource as a restore does, without the guards and without the trigger.
// closingAgo of zero leaves closing_at empty, as it is for a row from before the column. createdAgo of zero leaves created_at alone.
func (w *world) timesOf(resource string, closingAgo, createdAgo time.Duration) {
	w.t.Helper()
	closing, created := "NULL", "created_at"
	if closingAgo > 0 {
		closing = fmt.Sprintf("clock_timestamp() - interval '%d seconds'", int(closingAgo.Seconds()))
	}
	if createdAgo > 0 {
		created = fmt.Sprintf("clock_timestamp() - interval '%d seconds'", int(createdAgo.Seconds()))
	}
	w.setBack(fmt.Sprintf(`UPDATE robotelos_participations SET closing_at = %s, created_at = %s WHERE resource_id = '%s'`, closing, created, resource))
}

func (w *world) counts(f *Finder) Open {
	w.t.Helper()
	o, err := f.Open(w.ctx)
	if err != nil {
		w.t.Fatalf("open: %v", err)
	}
	return o
}

// The count is over every account, and ended activations are not in it.
func TestOpenCountsTheActivationsByStateInEveryAccount(t *testing.T) {
	w := newWorld(t)
	f := w.finder()
	if got := w.counts(f); got != (Open{}) {
		t.Fatalf("an empty database: %+v", got)
	}
	for _, account := range []string{"account-one", "account-two"} {
		for _, state := range []string{StateReserved, StateActive, StateClosing, StateEnded, StateWrittenOff} {
			w.plant(account, "asterisk", fmt.Sprintf("rbt-test-%s-%s", account, state), state)
		}
	}
	w.plant("account-two", "another", "rbt-test-elsewhere", StateActive)
	w.plant("account-two", "asterisk", "rbt-test-more", StateClosing)
	want := Open{Reserved: 2, Active: 3, Closing: 3, WrittenOff: 2}
	got := w.counts(f)
	if got.OldestClosing <= 0 || got.OldestClosing > time.Minute {
		t.Errorf("rows without closing_at count from created_at, which is just now: %v", got.OldestClosing)
	}
	got.OldestClosing = 0
	if got != want {
		t.Fatalf("open: %+v, want %+v", got, want)
	}
	// A superuser passes the check of the role and is not bound by row-level security: it sees the same.
	admin, err := NewFinder(w.admin)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.counts(admin); got.Reserved != 2 || got.Active != 3 || got.Closing != 3 || got.WrittenOff != 2 {
		t.Fatalf("open for a superuser: %+v", got)
	}
}

// The age is since the change to closing. An activation that was active for hours and has just begun to close is young.
func TestOpenCountsTheAgeFromTheChangeToClosing(t *testing.T) {
	w := newWorld(t)
	w.plant("account-one", "asterisk", "rbt-test-young", StateClosing)
	w.timesOf("rbt-test-young", time.Minute, 5*time.Hour)
	f := w.finder()
	if got := w.counts(f).OldestClosing; got < time.Minute || got > 2*time.Minute {
		t.Fatalf("the oldest: %v, want about a minute and not five hours", got)
	}
	w.plant("account-one", "asterisk", "rbt-test-old", StateClosing)
	w.timesOf("rbt-test-old", 30*time.Minute, time.Hour)
	if got := w.counts(f).OldestClosing; got < 30*time.Minute || got > 31*time.Minute {
		t.Fatalf("the oldest of two: %v", got)
	}
	// Written off, active and reserved activations have no age that counts, however old their time is.
	for i, state := range []string{StateWrittenOff, StateActive, StateReserved} {
		resource := fmt.Sprintf("rbt-test-other-%d", i)
		w.plant("account-one", "asterisk", resource, state)
		w.timesOf(resource, 20*time.Hour, 21*time.Hour)
	}
	if got := w.counts(f).OldestClosing; got < 30*time.Minute || got > 31*time.Minute {
		t.Fatalf("the oldest ignores other states: %v", got)
	}
	// A row without the time, from before the column, counts from its request: too old, never too young.
	w.plant("account-one", "asterisk", "rbt-test-null", StateClosing)
	w.timesOf("rbt-test-null", 0, 3*time.Hour)
	if got := w.counts(f).OldestClosing; got < 3*time.Hour || got > 3*time.Hour+time.Minute {
		t.Fatalf("a row without closing_at counts from created_at: %v", got)
	}
}

// The whole chain: a leftover that stays closing has an age, and after the write-off the age is gone.
func TestOpenFollowsAnActivationThatCannotBeProvenGone(t *testing.T) {
	w := newWorld(t)
	f := w.finder()
	o, _ := w.operator()
	w.closingCall(testKey, "rbt-test-one")
	got := w.counts(f)
	if got.Closing != 1 || got.Reserved != 0 || got.OldestClosing < 0 || got.OldestClosing > time.Minute {
		t.Fatalf("closing: %+v", got)
	}
	// Seen from the operator's list, with the same time.
	list, err := o.Stuck(w.ctx, 5)
	if err != nil || len(list) != 1 || list[0].Closing.IsZero() || list[0].Closing.After(list[0].Now) {
		t.Fatalf("stuck: %+v, %v", list, err)
	}
	w.exec(`UPDATE robotelos_participations SET settle_after = clock_timestamp() - interval '1 second'`)
	if _, err := o.WriteOff(w.ctx, request(testKey)); err != nil {
		t.Fatal(err)
	}
	if got := w.counts(f); got != (Open{WrittenOff: 1}) {
		t.Fatalf("written off: %+v, want one written off and no age", got)
	}
}

// Row-level security would show another login no rows and no error: zeros look like "all is well".
func TestOnlyTheSweeperLearnsHowManyAreOpen(t *testing.T) {
	w := newWorld(t)
	w.plant("account-one", "asterisk", "rbt-test-one", StateClosing)
	owner := w.tableOwner()
	for name, options := range map[string]string{
		"the controller without an account": "-c role=robotelos_participation",
		"the controller of the account":     "-c role=robotelos_participation -c robotelos.account_id=account-one",
		"the owner of the tables":           "-c role=" + owner,
		"the operator":                      "-c role=robotelos_participation_operator",
	} {
		if got, err := w.finderAs(options).Open(w.ctx); !errors.Is(err, ErrRefused) || got != (Open{}) {
			t.Errorf("%s: %+v, %v, want ErrRefused", name, got, err)
		}
	}
	if got := w.counts(w.finder()); got.Closing != 1 {
		t.Fatalf("the sweeper: %+v", got)
	}
}

func TestOpenSaysThatTheDatabaseFails(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancel(w.ctx)
	cancel()
	if got, err := w.finder().Open(ctx); !errors.Is(err, context.Canceled) || got != (Open{}) {
		t.Fatalf("a canceled question: %+v, %v", got, err)
	}
}

// A read copy can be behind the primary. The test database is no copy, so pg_is_in_recovery of this database alone is replaced.
func TestOpenRefusesToAnswerFromAReadCopy(t *testing.T) {
	w := newWorld(t)
	w.plant("account-one", "asterisk", "rbt-test-one", StateActive)
	f := w.finder()
	w.exec(`CREATE OR REPLACE FUNCTION pg_catalog.pg_is_in_recovery() RETURNS boolean LANGUAGE sql AS 'SELECT true'`)
	if got, err := f.Open(w.ctx); !errors.Is(err, ErrRefused) || got != (Open{}) {
		t.Fatalf("a read copy: %+v, %v, want ErrRefused", got, err)
	}
}

// The question reads open rows only, also when the table holds many that have ended.
func TestOpenDoesNotReadTheWholeTable(t *testing.T) {
	w := newWorld(t)
	w.setBack(
		`INSERT INTO robotelos_participation_calls (account_id, call_id, generation, store_epoch)
		 SELECT 'account-one', 'call-ended-' || lpad(i::text, 10, '0'), 1, (SELECT epoch FROM robotelos_participation_store)
		   FROM generate_series(1, 20000) i`,
		`INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, owner_epoch, request_digest, principal,
		     agent_id, audience, grant_id, consent_revision, permission_until, provider, resource_id, state, wanted, observed, ended_at)
		 SELECT 'account-one', 'call-ended-' || lpad(i::text, 10, '0'), 1, 'one', 1, 'digest', 'principal-secret', 'agent', 'audience',
		        'grant-secret', 1, clock_timestamp(), 'asterisk', 'rbt-test-ended-' || i, 'ended', 'absent', 'absent', clock_timestamp()
		   FROM generate_series(1, 20000) i`,
	)
	for i := range 5 {
		w.plant("account-one", "asterisk", fmt.Sprintf("rbt-test-open-%d", i), StateClosing)
	}
	w.exec(`ANALYZE robotelos_participations`)
	f := w.finder()
	if got := w.counts(f); got.Closing != 5 {
		t.Fatalf("open: %+v", got)
	}
	// The sweeper is held to the rows that are not ended by a policy; a superuser is held to them by the question alone.
	for name, db := range map[string]*sql.DB{"the sweeper": f.db, "a superuser": w.admin} {
		t.Run(name, func(t *testing.T) { w.plan(t, db) })
	}
}

func (w *world) plan(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.QueryContext(w.ctx, `EXPLAIN `+openQuery)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(plan, "\n")
	t.Logf("the plan:\n%s", text)
	if strings.Contains(text, "Seq Scan on robotelos_participations") || !strings.Contains(text, "robotelos_participations") {
		t.Fatal("the question reads the whole table")
	}
}
