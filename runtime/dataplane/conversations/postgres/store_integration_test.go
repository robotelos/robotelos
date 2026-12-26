//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server/faulttest"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// schemaDB is a private database with every migration applied (see pgtest). Every
// connection of a test must come from its URLs: base is another database.
type schemaDB struct{ pgtest.Schema }

func baseURL(t *testing.T) string { return pgtest.BaseURL(t) }

// newSchema clones the migrated template database (pgtest.NewDatabase) instead of
// applying every migration again, which made the package slow. The schema name is the
// same in every clone; isolation is the database.
func newSchema(t *testing.T, base string) schemaDB {
	t.Helper()
	return schemaDB{pgtest.NewDatabase(t, base, pgtest.MigrationsDir(t))}
}

// newMigratedSchema applies every migration in a private schema, for the test of the
// migration runner, which must see a schema that the migrations built.
func newMigratedSchema(t *testing.T, base string) schemaDB {
	t.Helper()
	return schemaDB{pgtest.NewSchema(t, base, pgtest.MigrationsDir(t))}
}

func openDB(t *testing.T, url string, maxConns int) *sql.DB { return pgtest.OpenDB(t, url, maxConns) }

// newStore returns a store that connects as the application role, with the worker
// role for claims, as a deployment would.
func (s schemaDB) newStore(t *testing.T, opts ...Option) *Store {
	t.Helper()
	opts = append([]Option{WithWorkerDB(openDB(t, s.Worker, 10)), WithPollInterval(25 * time.Millisecond)}, opts...)
	st := New(openDB(t, s.App, 40), opts...)
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// newSchemaStore is the factory the conformance suite uses.
func newSchemaStore(t *testing.T, base string) *Store {
	t.Helper()
	return newSchema(t, base).newStore(t)
}

// The same suite that memstore passes must pass on PostgreSQL unchanged, with the
// application connected as a role that row level security applies to.
func TestConformance(t *testing.T) {
	base := baseURL(t)
	storetest.Run(t, func() store.Store { return newSchemaStore(t, base) })
}

// A transaction that waits for a conversation lock gives up after the lock
// timeout, with an error a client can retry, instead of blocking behind a stuck
// holder for ever.
func TestLockTimeoutFailsAWaiterInsteadOfBlocking(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	st := sd.newStore(t)
	storetest.Seed(t, st, "conv_lock")
	waiter := sd.newStore(t, WithLockTimeout(300*time.Millisecond))

	holding, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- st.Update(store.WithAccount(context.Background(), storetest.Account), "conv_lock", func(store.Tx) error {
			close(holding)
			<-release // a stuck holder
			return nil
		})
	}()
	<-holding

	start := time.Now()
	err := waiter.Update(store.AsSystem(context.Background()), "conv_lock", func(store.Tx) error { return nil })
	close(release)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("the waiter must fail quickly with a lock timeout, got %v after %v", err, time.Since(start))
	}
	if !strings.Contains(err.Error(), "55P03") {
		t.Fatalf("want a lock_not_available error (55P03), got %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the holder: %v", err)
	}
}

// A context can end at any point of the read of the head, also between two statements, where the driver reports a broken connection and not
// the context. The waiter gets the end of its context all the same.
func TestWaitEndsWithItsContextWhereverTheReadIs(t *testing.T) {
	st := newSchemaStore(t, baseURL(t))
	storetest.Seed(t, st, "conv_wait_end")
	for i := range 600 {
		ctx, cancel := context.WithTimeout(store.WithAccount(t.Context(), storetest.Account), time.Duration(i%200)*10*time.Microsecond)
		err := st.Wait(ctx, "conv_wait_end", 1<<40)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("wait %d ended with %v, want the end of its context", i, err)
		}
	}
}

// A create without an account fails closed, before anything reaches the database.
func TestCreateNeedsAnAccount(t *testing.T) {
	st := newSchema(t, baseURL(t)).newStore(t)
	_, err := st.Create(context.Background(), store.ReceiptKey{Sender: "s", CommandID: "c"}, "conv_x", func(store.Tx) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "no account") {
		t.Fatalf("want ErrNoAccount, got %v", err)
	}
}

// The migration runner records versions, skips what ran, refuses an edited
// migration, and two runners at once take turns.
func TestMigrationRunner(t *testing.T) {
	base := baseURL(t)
	sd := newMigratedSchema(t, base) // applies all migrations once
	db := openDB(t, sd.Admin, 10)
	ctx := context.Background()

	migrations, err := migrate.LoadInstance(pgtest.MigrationsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(ctx, db, migrations); err != nil {
		t.Fatalf("a second run must do nothing and succeed: %v", err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_schema_migrations`).Scan(&n); err != nil || n != len(migrations) {
		t.Fatalf("recorded versions: %d (%v), want %d", n, err, len(migrations))
	}

	// An applied migration that was edited is an error.
	edited := append([]migrate.Migration(nil), migrations...)
	edited[1].Checksum = strings.Repeat("0", 64)
	if err := migrate.Apply(ctx, db, edited); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("an edited migration must be refused: %v", err)
	}

	// Concurrent runners on a fresh schema: one applies, the others find it done.
	fresh := pgtest.EmptySchema(t, base)
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		go func() { errs <- migrate.Apply(ctx, openDB(t, fresh, 2), migrations) }()
	}
	for i := 0; i < 4; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent migrator: %v", err)
		}
	}
	fdb := openDB(t, fresh, 2)
	if err := fdb.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_schema_migrations`).Scan(&n); err != nil || n != len(migrations) {
		t.Fatalf("after concurrent runs: %d (%v)", n, err)
	}
}

// The fault scenarios of faulttest, on PostgreSQL: a store that only passes them
// in memory is not shown to survive a lost commit acknowledgement.
func TestFaultScenarios(t *testing.T) {
	base := baseURL(t)
	faulttest.Run(t, func() store.Store { return newSchemaStore(t, base) })
}

// A database error inside Event, HeardMarkers, HeardMarkersOf or HeardMarkersUpTo fails the transaction. It is never read as "not
// found", because a server that took it for that would refuse a valid marker as an unknown target
// and, worse, a caller that treats "no marker" as permission would be wrong.
func TestReaderErrorsFailTheTransactionInsteadOfReadingAsNotFound(t *testing.T) {
	st := newSchema(t, baseURL(t)).newStore(t)
	storetest.Seed(t, st, "conv_err")
	for name, read := range map[string]func(store.Reader){
		"Event":            func(r store.Reader) { _, _ = r.Event("evt_any") },
		"HeardMarkers":     func(r store.Reader) { _ = r.HeardMarkers("evt_any") },
		"HeardMarkersOf":   func(r store.Reader) { _ = r.HeardMarkersOf("evt_any") },
		"HeardMarkersUpTo": func(r store.Reader) { _ = r.HeardMarkersUpTo(10) },
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(store.WithAccount(context.Background(), storetest.Account))
			defer cancel()
			err := st.Update(ctx, "conv_err", func(tx store.Tx) error {
				cancel() // the next statement fails
				read(tx)
				return nil
			})
			if err == nil {
				t.Fatalf("%s: a failed read must fail the commit, got nil", name)
			}
		})
	}
}
