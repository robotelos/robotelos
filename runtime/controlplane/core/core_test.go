// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package core_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

func TestErrorfWrapsItsKind(t *testing.T) {
	for _, kind := range []error{core.ErrNotFound, core.ErrConflict, core.ErrInvalid, core.ErrForbidden, core.ErrFailedPrecondition} {
		err := core.Errorf(kind, "thing %d", 7)
		if !errors.Is(err, kind) || err.Error() != kind.Error()+": thing 7" {
			t.Errorf("Errorf(%v) = %v", kind, err)
		}
	}
	if errors.Is(core.Errorf(core.ErrInvalid, "x"), core.ErrConflict) {
		t.Fatal("a kind matches another kind")
	}
}

func TestIsUUID(t *testing.T) {
	for s, want := range map[string]bool{
		"00000000-0000-0000-0000-000000000000": true, "AbCdEf01-2345-6789-abcd-ef0123456789": true,
		"": false, "not-a-uuid": false, "00000000-0000-0000-0000-00000000000": false, "00000000000000000000000000000000": false,
		"00000000-0000-0000-0000-00000000000g": false, " " + "00000000-0000-0000-0000-000000000000": false,
	} {
		if got := core.IsUUID(s); got != want {
			t.Errorf("IsUUID(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestPgCodeReadsWrappedDatabaseErrors(t *testing.T) {
	err := fmt.Errorf("write: %w", &pgconn.PgError{Code: "23505"})
	if got := core.PgCode(err); got != "23505" {
		t.Fatalf("PgCode = %q", got)
	}
	if core.PgCode(errors.New("plain")) != "" || core.PgCode(nil) != "" {
		t.Fatal("a non-database error has no code")
	}
}

func TestIsForeignKeyViolationAcceptsBothCodesOfAStillReferencedRow(t *testing.T) {
	for _, code := range []string{"23503", "23001"} {
		if !core.IsForeignKeyViolation(fmt.Errorf("delete: %w", &pgconn.PgError{Code: code})) {
			t.Fatalf("SQLSTATE %s is a foreign key violation", code)
		}
	}
	for _, err := range []error{&pgconn.PgError{Code: "23505"}, errors.New("plain"), nil} {
		if core.IsForeignKeyViolation(err) {
			t.Fatalf("%v is not a foreign key violation", err)
		}
	}
}

func TestInTxRefusesAnActorWithoutIdentifiers(t *testing.T) {
	for _, a := range []core.Actor{{}, {UserID: "00000000-0000-0000-0000-000000000001"}, {AccountID: "00000000-0000-0000-0000-000000000001"}, {UserID: "x", AccountID: "y"}} {
		err := core.InTx(context.Background(), nil, a, core.PermAgentsRead, func(context.Context, pgx.Tx) error { return nil })
		if !errors.Is(err, core.ErrInvalid) {
			t.Errorf("actor %+v: err = %v, want ErrInvalid before any database call", a, err)
		}
	}
}

func TestAVersionConflictIsAConflictAndCarriesBothVersions(t *testing.T) {
	err := fmt.Errorf("deploy: %w", core.NewVersionConflict("environment prod", 7, 5, "prod is at generation %d, not %d: reload and try again", 7, 5))
	if !errors.Is(err, core.ErrConflict) {
		t.Fatal("a version conflict must be a conflict, so every caller that tests for ErrConflict keeps working")
	}
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Resource != "environment prod" || conflict.Current != 7 || conflict.Attempted != 5 {
		t.Fatalf("conflict = %+v", conflict)
	}
	if want := "deploy: conflict: prod is at generation 7, not 5: reload and try again"; err.Error() != want {
		t.Fatalf("message = %q, want %q (the text of the existing conflicts must not change)", err.Error(), want)
	}
	if errors.Is(err, core.ErrNotFound) {
		t.Fatal("a version conflict matches another kind")
	}
}

func TestTheVersionCheckDecidesOneWayForEveryResource(t *testing.T) {
	one, zero, minusOne, three := int64(1), int64(0), int64(-1), int64(3)
	tests := []struct {
		name     string
		check    core.VersionCheck
		current  int64
		invalid  bool
		conflict bool
	}{
		{name: "no version and no force: a caller inside the service changes the resource as it is", check: core.VersionCheck{}, current: 3},
		{name: "the current version", check: core.VersionCheck{Expected: &three}, current: 3},
		{name: "a stale version", check: core.VersionCheck{Expected: &one}, current: 3, conflict: true},
		{name: "a stale version with force", check: core.VersionCheck{Expected: &one, Force: true}, current: 3},
		{name: "force alone", check: core.VersionCheck{Force: true}, current: 3},
		{name: "zero is not a version", check: core.VersionCheck{Expected: &zero}, current: 3, invalid: true},
		{name: "a negative number is not a version", check: core.VersionCheck{Expected: &minusOne}, current: 3, invalid: true},
		{name: "zero with force is still not a version", check: core.VersionCheck{Expected: &zero, Force: true}, current: 3, invalid: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.check.Check("model", tc.current)
			switch {
			case tc.invalid:
				if !errors.Is(err, core.ErrInvalid) || errors.Is(err, core.ErrConflict) {
					t.Fatalf("err = %v, want an invalid argument and no conflict", err)
				}
			case tc.conflict:
				var conflict *core.VersionConflict
				if !errors.As(err, &conflict) || !errors.Is(err, core.ErrConflict) || conflict.Resource != "model" || conflict.Current != 3 || conflict.Attempted != 1 {
					t.Fatalf("err = %v, want a version conflict of model 3 against 1", err)
				}
				if want := "conflict: the model is at version 3, not 1: reload it and apply again"; err.Error() != want {
					t.Fatalf("message = %q, want %q", err.Error(), want)
				}
			default:
				if err != nil {
					t.Fatalf("err = %v, want none", err)
				}
			}
		})
	}
}
