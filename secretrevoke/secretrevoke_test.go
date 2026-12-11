// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package secretrevoke

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	acct = "a1111111-1111-4111-8111-11111111111a"
	ver  = "b2222222-2222-4222-8222-22222222222b"
)

// StoreKey is the one mapping from a control-plane reference to the key of the fleet's store. The intake writes under it and
// the revoker revokes under it, so a revocation always names the row the intake wrote.
func TestStoreKeyMapsAReferenceToTheKeyOfTheStore(t *testing.T) {
	for ref, want := range map[string]string{
		"secret://models/abc": "models/abc",
		"secret://mcp-bindings/0b9f8a7e-1c2d-4e5f-8a9b-0c1d2e3f4a5b": "mcp-bindings/0b9f8a7e-1c2d-4e5f-8a9b-0c1d2e3f4a5b",
		"secret://k/a/b":     "k/a/b",
		"secret://k/a.b_c-d": "k/a.b_c-d",
		"secret://0/1":       "0/1",
	} {
		got, err := StoreKey(ref)
		if err != nil || got != want {
			t.Errorf("StoreKey(%q) = %q, %v; want %q", ref, got, err, want)
		}
	}
}

func TestStoreKeyRefusesMalformedReferences(t *testing.T) {
	for _, ref := range []string{
		"",
		"models/abc",          // no scheme
		"secret://",           // nothing after the scheme
		"secret://models",     // no id
		"secret://models/",    // empty id
		"secret:///id",        // empty kind
		"secret://models//id", // empty segment
		"http://models/abc",
		"SECRET://models/abc",
		"secret://Models/abc",      // upper case
		"secret://models/ABC",      // upper case
		"secret://models/../other", // path traversal
		"secret://models/./abc",    // dot segment
		"secret://../models/abc",   // dot segment first
		"secret://models/..",       // dot-dot id
		"secret://.models/abc",     // a key starts with a letter or digit
		"secret://-models/abc",     // a key starts with a letter or digit
		"secret://models/a b",      // space
		"secret://models/a\tb",     // control character
		"secret://models/a\x00b",   // NUL
		"secret://models/a\\b",     // backslash
		"secret://models/a%2Fb",    // percent encoding
		"secret://models/abc?x=1",  // query
		"secret://models/abc#x",    // fragment
		"secret://user@models/abc", // userinfo
		"secret://models:1/abc",    // port
		"secret://secret://m/abc",  // a reference inside a reference
		"secret://models/äbc",      // non-ASCII
		" secret://models/abc",     // leading space
		"secret://models/abc\n",    // trailing newline
		"secret://models/abc/",     // trailing slash
	} {
		got, err := StoreKey(ref)
		if err == nil || got != "" {
			t.Errorf("StoreKey(%q) = %q, %v; want an error and no key", ref, got, err)
			continue
		}
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("StoreKey(%q): want ErrInvalid, got %v", ref, err)
		}
		if ref != "" && strings.Contains(err.Error(), ref) {
			t.Errorf("StoreKey(%q): the error repeats the reference: %v", ref, err)
		}
	}
}

// The key of the store is 1 to 255 bytes, so a reference whose key is longer is refused here and never reaches the database.
func TestStoreKeyLengthBoundary(t *testing.T) {
	atLimit := "models/" + strings.Repeat("a", maxStoreKey-len("models/"))
	if got, err := StoreKey(Scheme + atLimit); err != nil || len(got) != maxStoreKey {
		t.Fatalf("255 bytes: %d, %v", len(got), err)
	}
	if _, err := StoreKey(Scheme + atLimit + "a"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("256 bytes: want ErrInvalid, got %v", err)
	}
}

// When the role cannot be read, CheckRole refuses with its fixed message. The connect error of the pool names the login
// (user=...), so the check must not pass that error on: the message names neither the login nor its password.
func TestCheckRoleRefusesAnUnreadableRoleWithoutNamingTheLogin(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil { // the port now refuses connections
		t.Fatal(err)
	}
	const login, password = "t_revoker_unreadable", "not-a-real-password-7f3a"
	pool, err := pgxpool.New(t.Context(), "postgres://"+login+":"+password+"@"+addr+"/db?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close) // left open: a closed pool fails without naming the login, and the assertion would prove nothing
	if perr := pool.Ping(t.Context()); perr == nil || !strings.Contains(perr.Error(), login) {
		t.Fatalf("precondition: the pool's own connect error should name the login, got %v", perr)
	}
	err = CheckRole(t.Context(), pool)
	if err == nil || !strings.Contains(err.Error(), "cannot read the role of the login") {
		t.Fatalf("err = %v, want the fixed message that the role cannot be read", err)
	}
	if strings.Contains(err.Error(), login) || strings.Contains(err.Error(), password) {
		t.Fatalf("the error names the login or its password: %v", err)
	}
}

func TestNewRevokerNeedsAPool(t *testing.T) {
	if _, err := NewRevoker(nil); err == nil {
		t.Fatal("a revoker needs a database pool")
	}
}

// Every input is checked before the database: a revoker without a pool would panic if a call reached it.
func TestRevokeRefusesInvalidInputBeforeTheDatabase(t *testing.T) {
	r := &Revoker{}
	ctx := context.Background()
	for name, rv := range map[string]Revocation{
		"account not a uuid":         {AccountID: "x", Environment: "dev", SecretRef: "secret://models/a", VersionID: ver},
		"account upper case":         {AccountID: strings.ToUpper(acct), Environment: "dev", SecretRef: "secret://models/a", VersionID: ver},
		"environment unknown":        {AccountID: acct, Environment: "production", SecretRef: "secret://models/a", VersionID: ver},
		"environment empty":          {AccountID: acct, Environment: "", SecretRef: "secret://models/a", VersionID: ver},
		"reference without scheme":   {AccountID: acct, Environment: "dev", SecretRef: "models/a", VersionID: ver},
		"reference with a traversal": {AccountID: acct, Environment: "dev", SecretRef: "secret://models/../a", VersionID: ver},
		"version not a uuid":         {AccountID: acct, Environment: "dev", SecretRef: "secret://models/a", VersionID: "v1"},
	} {
		if err := r.Revoke(ctx, rv); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
	for name, args := range map[string][4]string{
		"empty key":     {acct, "dev", "", ver},
		"key too long":  {acct, "stg", strings.Repeat("k", maxStoreKey+1), ver},
		"bad account":   {"", "prod", "models/a", ver},
		"bad env":       {acct, "qa", "models/a", ver},
		"bad version":   {acct, "dev", "models/a", ""},
		"version upper": {acct, "dev", "models/a", strings.ToUpper(ver)},
	} {
		if err := r.RevokeStoreKey(ctx, args[0], args[1], args[2], args[3]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
}

// A failed commit is the one failure after which the row may exist: the answer of the server can be lost. It is
// ErrOutcomeUnknown. A commit the server answered with an error, or with a rollback, did not write.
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
		{"admin shutdown 57P01", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "57P01"}, true},
		{"query canceled 57014 is definite", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "57014"}, false},
		{"serialization failure", &pgconn.PgError{SeverityUnlocalized: "ERROR", Code: "40001"}, false},
		{"rollback", pgx.ErrTxCommitRollback, false},
		{"wrapped fatal", fmt.Errorf("w: %w", &pgconn.PgError{SeverityUnlocalized: "FATAL", Code: "57P01"}), true},
		{"no server answer", errors.New("EOF"), true},
		{"timeout", context.DeadlineExceeded, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CommitError(tc.err)
			if errors.Is(got, ErrOutcomeUnknown) != tc.unknown || !errors.Is(got, tc.err) {
				t.Fatalf("unknown=%v, got %v", errors.Is(got, ErrOutcomeUnknown), got)
			}
		})
	}
}
