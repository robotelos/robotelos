// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package pglock_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

type recorder struct {
	sql  string
	args []any
	err  error
}

func (r *recorder) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.sql, r.args = sql, args
	return pgconn.CommandTag{}, r.err
}

func TestSetLockTimeoutSetsTheBoundLocallyInMilliseconds(t *testing.T) {
	r := &recorder{}
	if err := pglock.SetLockTimeout(t.Context(), r, 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if r.sql != `SELECT set_config('lock_timeout', $1, true)` {
		t.Fatalf("sql = %q", r.sql)
	}
	if len(r.args) != 1 || r.args[0] != "1500ms" {
		t.Fatalf("args = %v, want [1500ms]", r.args)
	}
}

func TestSetLockTimeoutRefusesABoundThatWouldDisableTheLimit(t *testing.T) {
	for _, bound := range []time.Duration{0, -time.Second, 500 * time.Microsecond} {
		r := &recorder{}
		if err := pglock.SetLockTimeout(t.Context(), r, bound); err == nil {
			t.Fatalf("bound %v accepted", bound)
		}
		if r.sql != "" {
			t.Fatalf("bound %v reached the database", bound)
		}
	}
}

func TestSetLockTimeoutWrapsTheDatabaseError(t *testing.T) {
	cause := errors.New("down")
	err := pglock.SetLockTimeout(t.Context(), &recorder{err: cause}, time.Second)
	if !errors.Is(err, cause) {
		t.Fatalf("err = %v, want the cause kept", err)
	}
}

func TestClassifyMarksALockTimeoutAndKeepsTheCause(t *testing.T) {
	pg := &pgconn.PgError{Code: "55P03", Message: "canceling statement due to lock timeout"}
	err := pglock.Classify(fmt.Errorf("select: %w", pg))
	if !errors.Is(err, pglock.ErrLockTimeout) {
		t.Fatalf("err = %v, want ErrLockTimeout", err)
	}
	if got, ok := errors.AsType[*pgconn.PgError](err); !ok || got != pg {
		t.Fatalf("the cause is lost: %v", err)
	}
}

func TestClassifyLeavesOtherErrorsAlone(t *testing.T) {
	if pglock.Classify(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	for _, e := range []error{errors.New("x"), &pgconn.PgError{Code: "40001"}} {
		if got := pglock.Classify(e); !errors.Is(got, e) || errors.Is(got, pglock.ErrLockTimeout) {
			t.Fatalf("Classify(%v) = %v", e, got)
		}
	}
}

func TestDefaultBoundIsTenSeconds(t *testing.T) {
	if pglock.DefaultBound != 10*time.Second {
		t.Fatalf("DefaultBound = %v", pglock.DefaultBound)
	}
}

func TestValidateBound(t *testing.T) {
	if err := pglock.ValidateBound(time.Second); err != nil {
		t.Fatal(err)
	}
	if err := pglock.ValidateBound(0); err == nil {
		t.Fatal("zero accepted")
	}
}

type sqlRecorder struct {
	sql  string
	args []any
	err  error
}

func (r *sqlRecorder) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	r.sql, r.args = query, args
	return nil, r.err
}

func TestSetLockTimeoutSQLSetsTheBoundLocallyInMilliseconds(t *testing.T) {
	r := &sqlRecorder{}
	if err := pglock.SetLockTimeoutSQL(t.Context(), r, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if r.sql != `SELECT set_config('lock_timeout', $1, true)` || len(r.args) != 1 || r.args[0] != "2000ms" {
		t.Fatalf("sql = %q args = %v", r.sql, r.args)
	}
}

func TestSetLockTimeoutSQLRefusesAnUnboundedValueAndKeepsTheCause(t *testing.T) {
	r := &sqlRecorder{}
	if err := pglock.SetLockTimeoutSQL(t.Context(), r, 0); err == nil || r.sql != "" {
		t.Fatalf("bound 0 reached the database or was accepted: %v", err)
	}
	cause := errors.New("down")
	if err := pglock.SetLockTimeoutSQL(t.Context(), &sqlRecorder{err: cause}, time.Second); !errors.Is(err, cause) {
		t.Fatalf("err = %v, want the cause kept", err)
	}
}
