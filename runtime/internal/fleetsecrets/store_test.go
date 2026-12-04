// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

import (
	"context"
	"errors"
	"fmt"
	"testing"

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
