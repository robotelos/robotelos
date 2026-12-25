//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// plant writes an activation in this state as a restore does, without the guards. Each one has a call of its own.
func (w *world) plant(account, provider, resource, state string) {
	w.t.Helper()
	call := "call-" + strings.ToLower(rand.Text())
	set := map[string]string{
		StateReserved:   `'present', 'none', NULL, NULL`,
		StateActive:     `'present', 'present', clock_timestamp(), NULL`,
		StateClosing:    `'absent', 'unknown', clock_timestamp(), NULL`,
		StateEnded:      `'absent', 'absent', clock_timestamp(), clock_timestamp()`,
		StateWrittenOff: `'absent', 'unknown', clock_timestamp(), NULL`,
	}[state]
	w.setBack(
		fmt.Sprintf(`INSERT INTO robotelos_participation_calls (account_id, call_id, generation, store_epoch)
		             SELECT '%s', '%s', 1, epoch FROM robotelos_participation_store`, account, call),
		fmt.Sprintf(`INSERT INTO robotelos_participations (account_id, call_id, generation, activation_id, owner_epoch, request_digest,
		                 principal, agent_id, audience, grant_id, consent_revision, permission_until, provider, resource_id, state,
		                 wanted, observed, settle_after, ended_at)
		             VALUES ('%s', '%s', 1, 'one', 1, 'digest', 'principal-secret', 'agent', 'audience', 'grant-secret', 1,
		                 clock_timestamp() + interval '1 minute', '%s', '%s', '%s', %s)`, account, call, provider, resource, state, set),
	)
}

func (w *world) inUse(f *Finder, names ...string) []string {
	w.t.Helper()
	used, err := f.InUse(w.ctx, names)
	if err != nil {
		w.t.Fatalf("in use: %v", err)
	}
	return slices.Sorted(maps.Keys(used))
}

// Any media server: a wrong name of it in the configuration must not make a live assistant look like a leftover.
func TestTheSweeperSeesWhichNamesAreInUseInEveryAccountAndOnEveryMediaServer(t *testing.T) {
	w := newWorld(t)
	var names []string
	for _, account := range []string{"account-one", "account-two"} {
		for _, state := range []string{StateReserved, StateActive, StateClosing, StateEnded, StateWrittenOff} {
			resource := fmt.Sprintf("rbt-test-%s-%s", account, state)
			w.plant(account, "asterisk", resource, state)
			names = append(names, resource)
		}
	}
	w.plant("account-two", "another", "rbt-test-elsewhere", StateActive)
	w.plant("account-two", "asterisk", "rbt-test-not-asked", StateActive)
	names = append(names, "rbt-test-elsewhere", "rbt-test-unknown", "person", "rbt-test-account-one-active")
	want := []string{
		"rbt-test-account-one-active", "rbt-test-account-one-closing", "rbt-test-account-one-reserved",
		"rbt-test-account-two-active", "rbt-test-account-two-closing", "rbt-test-account-two-reserved", "rbt-test-elsewhere",
	}
	if got := w.inUse(w.finder(), names...); !slices.Equal(got, want) {
		t.Fatalf("in use: %q, want %q", got, want)
	}
	// A superuser passes the check of the role and is not bound by row-level security, so it sees the same.
	admin, err := NewFinder(w.admin)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.inUse(admin, names...); !slices.Equal(got, want) {
		t.Fatalf("in use for a superuser: %q, want %q", got, want)
	}
}

// Row-level security shows another login no rows and no error. Then every live assistant would look like a leftover.
func TestOnlyTheSweeperLearnsWhichNamesAreInUse(t *testing.T) {
	w := newWorld(t)
	w.plant("account-one", "asterisk", "rbt-test-one", StateActive)
	owner := w.tableOwner()
	for name, options := range map[string]string{
		"the controller without an account": "-c role=robotelos_participation",
		"the controller of the account":     "-c role=robotelos_participation -c robotelos.account_id=account-one",
		"the owner of the tables":           "-c role=" + owner,
	} {
		if used, err := w.finderAs(options).InUse(w.ctx, []string{"rbt-test-one", "rbt-test-two"}); err == nil || used != nil {
			t.Errorf("%s: %v, %v, want an error", name, used, err)
		}
	}
	if got := w.inUse(w.finder(), "rbt-test-one"); !slices.Equal(got, []string{"rbt-test-one"}) {
		t.Fatalf("the sweeper: %q", got)
	}
}

// tableOwner makes a role that owns the table of the activations. It is no superuser: row-level security is forced, so it sees no row.
func (w *world) tableOwner() string {
	w.t.Helper()
	t := w.t
	owner := "participation_owner_" + strings.ToLower(rand.Text())
	w.exec(`CREATE ROLE ` + owner + ` NOLOGIN NOSUPERUSER NOBYPASSRLS`)
	t.Cleanup(func() {
		// The database is dropped after this, so its objects can go with the role.
		for _, q := range []string{`DROP OWNED BY ` + owner + ` CASCADE`, `DROP ROLE ` + owner} {
			if _, err := w.admin.ExecContext(context.WithoutCancel(w.ctx), q); err != nil {
				t.Errorf("%s: %v", q, err)
			}
		}
	})
	w.exec(`DO $$ BEGIN EXECUTE format('GRANT USAGE ON SCHEMA %I TO ` + owner + `', current_schema()); END $$`)
	w.exec(`ALTER TABLE robotelos_participations OWNER TO ` + owner)
	return owner
}

// finderAs is a finder whose connections run with these options.
func (w *world) finderAs(options string) *Finder {
	w.t.Helper()
	f, err := NewFinder(pgtest.OpenDB(w.t, pgtest.WithParams(w.t, w.url, "options", options), 2))
	if err != nil {
		w.t.Fatal(err)
	}
	return f
}

func TestInUseSaysThatTheDatabaseFails(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancel(w.ctx)
	cancel()
	if used, err := w.finder().InUse(ctx, []string{"rbt-test-one"}); !errors.Is(err, context.Canceled) || used != nil {
		t.Fatalf("a canceled question: %v, %v", used, err)
	}
}

// A read copy can be behind the primary and not know a live assistant. The test database is no copy, so pg_is_in_recovery of this
// database alone is replaced; the catalog of a database is its own.
func TestInUseRefusesToAnswerFromAReadCopy(t *testing.T) {
	w := newWorld(t)
	w.plant("account-one", "asterisk", "rbt-test-one", StateActive)
	f := w.finder()
	w.exec(`CREATE OR REPLACE FUNCTION pg_catalog.pg_is_in_recovery() RETURNS boolean LANGUAGE sql AS 'SELECT true'`)
	if used, err := f.InUse(w.ctx, []string{"rbt-test-one", "rbt-test-two"}); err == nil || used != nil {
		t.Fatalf("a read copy: %v, %v, want an error", used, err)
	}
}

// The question reads open rows only, also when the table holds many that have ended.
func TestInUseDoesNotReadTheWholeTable(t *testing.T) {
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
		w.plant("account-one", "asterisk", fmt.Sprintf("rbt-test-open-%d", i), StateActive)
	}
	w.exec(`ANALYZE robotelos_participations`)
	f := w.finder()
	if got := w.inUse(f, "rbt-test-open-1", "rbt-test-ended-7"); !slices.Equal(got, []string{"rbt-test-open-1"}) {
		t.Fatalf("in use: %q", got)
	}
	rows, err := f.db.QueryContext(w.ctx, `EXPLAIN `+inUseQuery, []string{"rbt-test-open-1", "rbt-test-ended-7"})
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
