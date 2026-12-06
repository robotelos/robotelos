// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapPutError(t *testing.T) {
	dup := &pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"}
	if err := mapPutError(fmt.Errorf("wrapped: %w", dup)); !errors.Is(err, ErrVersionExists) {
		t.Fatalf("23505 must map to ErrVersionExists, got %v", err)
	}
	other := &pgconn.PgError{Code: "42501", Message: "permission denied"}
	err := mapPutError(other)
	if errors.Is(err, ErrVersionExists) || !errors.As(err, new(*pgconn.PgError)) {
		t.Fatalf("another error must pass through wrapped: %v", err)
	}
	if mapPutError(nil) != nil {
		t.Fatal("nil stays nil")
	}
}

func TestNewStoreValidates(t *testing.T) {
	p := testProvider(t)
	if _, err := NewStore(nil, p); err == nil {
		t.Fatal("a store needs a pool")
	}
}

func TestStoreRefusesInvalidBindingBeforeTheDatabase(t *testing.T) {
	p := testProvider(t)
	s := &Store{kp: p} // no pool: a call that reached the database would panic
	if err := s.Put(context.Background(), Binding{}, testValue); !errors.Is(err, ErrInvalidBinding) {
		t.Fatalf("want ErrInvalidBinding, got %v", err)
	}
	if _, err := s.Has(context.Background(), "x", "dev", "s"); !errors.Is(err, ErrInvalidBinding) {
		t.Fatalf("want ErrInvalidBinding, got %v", err)
	}
	if _, err := s.Open(context.Background(), Binding{}); !errors.Is(err, ErrInvalidBinding) {
		t.Fatalf("want ErrInvalidBinding, got %v", err)
	}
}

// A failed commit is the one failure of Put after which the version may exist: the answer of the server can be lost. It is
// ErrOutcomeUnknown. A commit the server answered with an error, or with a rollback, did not write.
func TestCommitErrorSaysWhenTheOutcomeIsUnknown(t *testing.T) {
	lost := errors.New("connection reset by peer")
	err := commitError(lost)
	if !errors.Is(err, ErrOutcomeUnknown) || !errors.Is(err, lost) {
		t.Fatalf("a lost answer must be ErrOutcomeUnknown and keep its cause, got %v", err)
	}
	if errors.Is(err, ErrVersionExists) {
		t.Fatal("an unknown outcome is not a duplicate")
	}
	if err := commitError(context.DeadlineExceeded); !errors.Is(err, ErrOutcomeUnknown) {
		t.Fatalf("a timeout during commit is unknown, got %v", err)
	}
	for name, definite := range map[string]error{
		"rolled back by the server": pgx.ErrTxCommitRollback,
		"error from the server":     &pgconn.PgError{Code: "40001"},
	} {
		got := commitError(fmt.Errorf("wrapped: %w", definite))
		if errors.Is(got, ErrOutcomeUnknown) || !errors.Is(got, definite) {
			t.Errorf("%s: the commit did not write, got %v", name, got)
		}
	}
}
