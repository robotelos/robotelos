//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/goleak"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// On Windows go-winio, which the Docker client behind Testcontainers uses, keeps one goroutine for the life of the process.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(withPostgres{m}, goleak.IgnoreAnyFunction("github.com/Microsoft/go-winio.ioCompletionProcessor"))
}

// withPostgres stops the PostgreSQL of this binary before goleak looks.
type withPostgres struct{ m *testing.M }

func (w withPostgres) Run() int { return pgtest.Run(w.m) }

// world is a database of its own. A lease ends and a store epoch changes only when the test writes it.
type world struct {
	t        *testing.T
	ctx      context.Context
	admin    *sql.DB // a superuser: sees every account, but the guards of the tables bind it too
	url      string  // as the role robotelos_participation
	adminURL string
	store    *Store
}

func newWorld(t *testing.T) *world {
	t.Helper()
	schema := pgtest.NewDatabase(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	w := &world{
		t: t, ctx: ctx, admin: pgtest.OpenDB(t, schema.Admin, 8), adminURL: schema.Admin,
		url: pgtest.WithParams(t, schema.Admin, "options", "-c role=robotelos_participation"),
	}
	w.store = w.open(w.url)
	w.storeRotatedLongAgo()
	return w
}

func (w *world) open(url string) *Store {
	w.t.Helper()
	s, err := New(pgtest.OpenDB(w.t, url, 8), testTiming)
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	if _, err := w.admin.ExecContext(w.ctx, query, args...); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
}

func (w *world) storeRotatedLongAgo() {
	w.t.Helper()
	w.exec(`UPDATE robotelos_participation_store SET rotated_at = now() - interval '1 day'`)
}

func (w *world) rotate() {
	w.t.Helper()
	w.exec(`UPDATE robotelos_participation_store SET epoch = gen_random_uuid(), rotated_at = clock_timestamp()`)
}

func (w *world) endLease(key Key) {
	w.t.Helper()
	w.exec(`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() - interval '1 second'
	         WHERE account_id = $1 AND call_id = $2 AND generation = $3`, key.Account, key.Call, key.Generation)
}

// change writes one step of the legal path of an activation, with the times and states that a test needs.
func (w *world) change(id, set string) {
	w.t.Helper()
	w.exec(`UPDATE robotelos_participations SET `+set+`
	         WHERE account_id = $1 AND call_id = $2 AND generation = $3 AND activation_id = $4`,
		testKey.Account, testKey.Call, testKey.Generation, id)
}

// setBack writes rows as a restore does, without the guards.
func (w *world) setBack(queries ...string) {
	w.t.Helper()
	s := w.begin()
	s.exec(`SET LOCAL session_replication_role = replica`)
	for _, q := range queries {
		s.exec(q)
	}
	s.commit()
}

// createBegins is a create that is on its way and can still settle for ten minutes.
const createBegins = `operation = 'create', operation_epoch = owner_epoch, operation_deadline = clock_timestamp() + interval '5 minutes',
	observed = 'unknown', settle_after = clock_timestamp() + interval '10 minutes'`

func (w *world) activate() {
	w.t.Helper()
	w.change("one", createBegins)
	w.change("one", `operation = '', operation_deadline = NULL, observed = 'present'`)
	w.change("one", `state = 'active'`)
}

// rows is the content of both tables, to show that nothing was written.
func (w *world) rows() string {
	w.t.Helper()
	var all string
	if err := w.admin.QueryRowContext(w.ctx, `
		SELECT COALESCE((SELECT string_agg(c::text, E'\n' ORDER BY c::text) FROM robotelos_participation_calls c), '') || E'\n' ||
		       COALESCE((SELECT string_agg(p::text, E'\n' ORDER BY p::text) FROM robotelos_participations p), '')`).Scan(&all); err != nil {
		w.t.Fatal(err)
	}
	return all
}

func (w *world) claim(key Key, owner string) (Ownership, []Activation) {
	w.t.Helper()
	own, open, err := w.store.Claim(w.ctx, key, owner)
	if err != nil {
		w.t.Fatalf("claim: %v", err)
	}
	return own, open
}

func (w *world) reserve(own Ownership, id string) Activation {
	w.t.Helper()
	a, fresh, err := w.store.Reserve(w.ctx, own, testRequest(id))
	if err != nil || !fresh {
		w.t.Fatalf("reserve %s: fresh %v, %v", id, fresh, err)
	}
	return a
}

func (w *world) receipt(id string) Activation {
	w.t.Helper()
	a, err := w.store.Receipt(w.ctx, testKey, id)
	if err != nil {
		w.t.Fatalf("receipt %s: %v", id, err)
	}
	return a
}

// want checks the kind of an error, and that it gives away nothing about a person.
func (w *world) want(what string, err, kind error) {
	w.t.Helper()
	if !errors.Is(err, kind) {
		w.t.Fatalf("%s: %v, want %v", what, err, kind)
	}
	if err == nil {
		return
	}
	text := err.Error()
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok {
		text += pe.Detail + pe.Where
	}
	for _, secret := range []string{"principal-secret", "other-secret", "grant-secret", "account-"} {
		if strings.Contains(text, secret) {
			w.t.Fatalf("%s: the error names %q: %s", what, secret, text)
		}
	}
}

// session is one connection of the administrator with an open transaction.
type session struct {
	w   *world
	tx  *sql.Tx
	pid int
}

func (w *world) begin() *session {
	w.t.Helper()
	tx, err := w.admin.BeginTx(w.ctx, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = tx.Rollback() })
	s := &session{w: w, tx: tx}
	if err := tx.QueryRowContext(w.ctx, `SELECT pg_backend_pid()`).Scan(&s.pid); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (s *session) exec(query string, args ...any) {
	s.w.t.Helper()
	if _, err := s.tx.ExecContext(s.w.ctx, query, args...); err != nil {
		s.w.t.Fatalf("%s: %v", query, err)
	}
}

func (s *session) commit() {
	s.w.t.Helper()
	if err := s.tx.Commit(); err != nil {
		s.w.t.Fatal(err)
	}
}

// waitsFor returns the backend that waits for a lock of backend pid, as soon as there is one.
func (w *world) waitsFor(what string, pid int) int {
	w.t.Helper()
	var waiter int
	wait.Eventually(w.t, what, time.Minute, func() bool {
		err := w.admin.QueryRowContext(w.ctx,
			`SELECT pid FROM pg_stat_activity WHERE $1::int = ANY (pg_blocking_pids(pid)) LIMIT 1`, pid).Scan(&waiter)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			w.t.Fatal(err)
		}
		return err == nil
	})
	return waiter
}

func (w *world) start(op func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- op() }()
	return done
}

// beside runs second while first is inside its transaction and holds the lock on the call. A lock on the table of the activations
// stops first at the statement after that lock. second has to wait for first, not for the table.
func (w *world) beside(first, second func() error) (firstErr, secondErr error) {
	w.t.Helper()
	gate := w.begin()
	gate.exec(`LOCK TABLE robotelos_participations IN ACCESS EXCLUSIVE MODE`)
	firstDone := w.start(first)
	pid := w.waitsFor("the first operation at the gate", gate.pid)
	secondDone := w.start(second)
	w.waitsFor("the second operation behind the first", pid)
	gate.commit()
	return <-firstDone, <-secondDone
}
