//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetagent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// revokerTestDB is a superuser URL. The PostgreSQL container helper (runtime/internal/pgtest) is internal to runtime/, so
// this package takes the database it shares with the other integration tests from ROBOTELOS_TEST_DATABASE_URL.
func revokerTestDB(t *testing.T) string {
	t.Helper()
	u := os.Getenv("ROBOTELOS_TEST_DATABASE_URL")
	if u == "" {
		t.Skip("ROBOTELOS_TEST_DATABASE_URL is not set: the revoker role check needs a PostgreSQL superuser URL")
	}
	return u
}

func adminPool(t *testing.T, u string) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(t.Context(), u)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// ensureRevokerRole creates robotelos_secret_revoker as the data migration does, when it is not there (roles are
// cluster-wide).
func ensureRevokerRole(t *testing.T, admin *pgxpool.Pool) {
	t.Helper()
	if _, err := admin.Exec(t.Context(), `DO $$ BEGIN
		IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'robotelos_secret_revoker') THEN
			BEGIN CREATE ROLE robotelos_secret_revoker NOLOGIN NOSUPERUSER NOBYPASSRLS;
			EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END;
		END IF; END $$`); err != nil {
		t.Fatalf("create the revoker role: %v", err)
	}
}

// login creates a login role with the attributes given and returns its URL. It is dropped when the test ends.
func login(t *testing.T, admin *pgxpool.Pool, base, attrs string) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	name, password := "t_revoker_"+hex.EncodeToString(b[:]), hex.EncodeToString(b[:])+"pw"
	if _, err := admin.Exec(t.Context(), fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' %s`, name, password, attrs)); err != nil {
		t.Fatalf("create the login: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), `DROP ROLE IF EXISTS `+name) })
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	return u.String()
}

func TestTheRevokerLoginIsCheckedAtStart(t *testing.T) {
	base := revokerTestDB(t)
	admin := adminPool(t, base)
	ensureRevokerRole(t, admin)
	for name, c := range map[string]struct {
		attrs string
		want  string // empty: accepted
	}{
		"a member of the revoker role":              {"NOSUPERUSER NOBYPASSRLS IN ROLE robotelos_secret_revoker", ""},
		"a login without the role":                  {"NOSUPERUSER NOBYPASSRLS", "not a member of robotelos_secret_revoker"},
		"a member that does not inherit":            {"NOSUPERUSER NOBYPASSRLS NOINHERIT IN ROLE robotelos_secret_revoker", "not a member of robotelos_secret_revoker"},
		"a superuser":                               {"SUPERUSER IN ROLE robotelos_secret_revoker", "superuser"},
		"a member that bypasses row level security": {"NOSUPERUSER BYPASSRLS IN ROLE robotelos_secret_revoker", "bypasses row-level security"},
	} {
		t.Run(name, func(t *testing.T) {
			u := login(t, admin, base, c.attrs)
			r, closePool, err := newRevoker(t.Context(), u)
			if c.want == "" {
				if err != nil || r == nil {
					t.Fatalf("newRevoker = %v, %v; want a revoker", r, err)
				}
				closePool()
				return
			}
			if err == nil {
				closePool()
				t.Fatalf("a login that is %s was accepted", name)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to contain %q", err, c.want)
			}
			parsed, _ := url.Parse(u)
			pw, _ := parsed.User.Password()
			if strings.Contains(err.Error(), pw) {
				t.Fatalf("the error shows the password: %v", err)
			}
		})
	}
}

// A login that runs SET ROLE to another role is checked as current_user too: the statements run as that role.
func TestTheRevokerRoleCheckLooksAtTheCurrentUserToo(t *testing.T) {
	base := revokerTestDB(t)
	admin := adminPool(t, base)
	ensureRevokerRole(t, admin)
	u := login(t, admin, base, "NOSUPERUSER NOBYPASSRLS IN ROLE robotelos_secret_revoker")
	other := login(t, admin, base, "NOSUPERUSER NOBYPASSRLS")
	otherName, _ := url.Parse(other)
	sessionName, _ := url.Parse(u)
	if _, err := admin.Exec(t.Context(), fmt.Sprintf(`GRANT %s TO %s`, otherName.User.Username(), sessionName.User.Username())); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(u)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["role"] = otherName.User.Username()
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := checkRevokerRole(t.Context(), pool); err == nil || !strings.Contains(err.Error(), "not a member") {
		t.Fatalf("err = %v, want the current_user without the role refused", err)
	}
}
