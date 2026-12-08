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
	if err := s.Revoke(context.Background(), "x", "dev", "s", verA); !errors.Is(err, ErrInvalidBinding) {
		t.Fatalf("Revoke: want ErrInvalidBinding, got %v", err)
	}
	if err := s.Revoke(context.Background(), acctA, "production", "s", verA); !errors.Is(err, ErrInvalidBinding) {
		t.Fatalf("Revoke with a bad environment: want ErrInvalidBinding, got %v", err)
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

// The server's answer to the commit decides, and only some answers mean the server may have gone down mid-commit. A FATAL or PANIC
// (judged on the severity that is not localized), a connection exception (class 08) and an admin shutdown or crash (class 57P)
// leave the outcome open. An ordinary ERROR (a deferred constraint, a serialization failure) and a rollback did not write.
func TestCommitErrorClassifiesTheServersAnswer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		unknown bool
	}{
		{"fatal", &pgconn.PgError{SeverityUnlocalized: "FATAL", Code: "XX000"}, true},
		{"panic", &pgconn.PgError{SeverityUnlocalized: "PANIC", Code: "XX000"}, true},
		{"fatal, localized severity differs", &pgconn.PgError{Severity: "SCHWERWIEGEND", SeverityUnlocalized: "FATAL", Code: "XX000"}, true},
		{"error word is localized, code decides", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "ERROR", Code: "23505"}, false},
		{"connection failure 08006", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "08006"}, true},
		{"connection exception 08000", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "08000"}, true},
		{"admin shutdown 57P01", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "57P01"}, true},
		{"crash shutdown 57P02", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "57P02"}, true},
		{"cannot connect now 57P03", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "57P03"}, true},
		{"query canceled 57014 is definite", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "57014"}, false},
		{"deferred constraint at commit", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "23505"}, false},
		{"serialization failure", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "40001"}, false},
		{"rollback", pgx.ErrTxCommitRollback, false},
		{"wrapped fatal", fmt.Errorf("w: %w", &pgconn.PgError{SeverityUnlocalized: "FATAL", Code: "57P01"}), true},
		{"no server answer", errors.New("EOF"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := commitError(tc.err)
			if errors.Is(got, ErrOutcomeUnknown) != tc.unknown || !errors.Is(got, tc.err) {
				t.Fatalf("unknown=%v, got %v", errors.Is(got, ErrOutcomeUnknown), got)
			}
		})
	}
}
