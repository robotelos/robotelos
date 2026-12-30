//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsecrets

// The fleet agent's start check of its revoker login (secretrevoke.CheckRole), against PostgreSQL with the data
// migrations applied. It lives here because this package may use pgtest, which the agent's package may not.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/secretrevoke"
)

// revokerRoleDB migrates the data schema into a private schema and returns its superuser URL and a pool on it.
func revokerRoleDB(t *testing.T) (string, *pgxpool.Pool) {
	t.Helper()
	adminURL := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	migrations, err := migrate.LoadDir(dataMigrations)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(ctx, pgtest.OpenDB(t, adminURL, 2), migrations); err != nil {
		t.Fatalf("apply the data migrations: %v", err)
	}
	admin, err := pgxpool.New(t.Context(), adminURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	return adminURL, admin
}

// revokerLogin creates a login role with the attributes given and returns its name and URL; it is dropped at the end.
func revokerLogin(t *testing.T, admin *pgxpool.Pool, adminURL, attrs string) (name, loginURL string) {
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
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	return name, u.String()
}

func checkRoleOf(t *testing.T, loginURL string, role string) error {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(loginURL)
	if err != nil {
		t.Fatal(err)
	}
	if role != "" {
		cfg.ConnConfig.RuntimeParams["role"] = role // SET ROLE at connect: current_user differs from session_user
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	return secretrevoke.CheckRole(t.Context(), pool)
}

func TestTheRevokerLoginIsCheckedLikeTheAgentChecksItAtStart(t *testing.T) {
	adminURL, admin := revokerRoleDB(t)
	for name, c := range map[string]struct {
		attrs string
		want  string // empty: accepted
	}{
		"a member of the revoker role":                {"NOSUPERUSER NOBYPASSRLS IN ROLE robotelos_secret_revoker", ""},
		"a login without the role":                    {"NOSUPERUSER NOBYPASSRLS", "not a member of robotelos_secret_revoker"},
		"a member that does not inherit":              {"NOSUPERUSER NOBYPASSRLS NOINHERIT IN ROLE robotelos_secret_revoker", "not a member of robotelos_secret_revoker"},
		"a superuser":                                 {"SUPERUSER IN ROLE robotelos_secret_revoker", "superuser"},
		"a member that bypasses row level security":   {"NOSUPERUSER BYPASSRLS IN ROLE robotelos_secret_revoker", "bypasses row-level security"},
		"a member of the release writer, not revoker": {"NOSUPERUSER NOBYPASSRLS IN ROLE robotelos_release_writer", "not a member of robotelos_secret_revoker"},
	} {
		t.Run(name, func(t *testing.T) {
			_, loginURL := revokerLogin(t, admin, adminURL, c.attrs)
			err := checkRoleOf(t, loginURL, "")
			if c.want == "" {
				if err != nil {
					t.Fatalf("a correct login was refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want it to contain %q", err, c.want)
			}
			u, _ := url.Parse(loginURL)
			pw, _ := u.User.Password()
			if strings.Contains(err.Error(), pw) || strings.Contains(err.Error(), u.User.Username()) {
				t.Fatalf("the error names the login or its password: %v", err)
			}
		})
	}
}

// When the membership cannot be read (the second read fails), CheckRole refuses with its fixed message. The failure is
// injected by the pool's PrepareConn hook on the second acquire, and it carries the login and its password, so the
// assertion that neither leaks is not vacuous.
func TestTheRevokerCheckRefusesAnUnreadableMembershipWithoutNamingTheLogin(t *testing.T) {
	adminURL, admin := revokerRoleDB(t)
	login, loginURL := revokerLogin(t, admin, adminURL, "NOSUPERUSER NOBYPASSRLS")
	u, err := url.Parse(loginURL)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	cfg, err := pgxpool.ParseConfig(loginURL)
	if err != nil {
		t.Fatal(err)
	}
	var acquires atomic.Int32
	cfg.PrepareConn = func(context.Context, *pgx.Conn) (bool, error) {
		if acquires.Add(1) == 2 {
			return true, fmt.Errorf("injected failure for user=%s password=%s", login, password)
		}
		return true, nil
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	err = secretrevoke.CheckRole(t.Context(), pool)
	if got := acquires.Load(); got != 2 {
		t.Fatalf("the pool was acquired %d times, want 2 (the role read and the failing membership read)", got)
	}
	if err == nil || !strings.Contains(err.Error(), "cannot read the membership") {
		t.Fatalf("err = %v, want the fixed message that the membership cannot be read", err)
	}
	if strings.Contains(err.Error(), login) || strings.Contains(err.Error(), password) {
		t.Fatalf("the error names the login or its password: %v", err)
	}
}

// The statements run as current_user, which SET ROLE changes: it is checked too, not only who logged in.
func TestTheRevokerCheckLooksAtTheCurrentUser(t *testing.T) {
	adminURL, admin := revokerRoleDB(t)
	session, loginURL := revokerLogin(t, admin, adminURL, "NOSUPERUSER NOBYPASSRLS IN ROLE robotelos_secret_revoker")
	plain, _ := revokerLogin(t, admin, adminURL, "NOSUPERUSER NOBYPASSRLS")
	bypass, _ := revokerLogin(t, admin, adminURL, "NOSUPERUSER BYPASSRLS IN ROLE robotelos_secret_revoker")
	for _, r := range []string{plain, bypass} {
		if _, err := admin.Exec(t.Context(), fmt.Sprintf(`GRANT %s TO %s`, r, session)); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkRoleOf(t, loginURL, plain); err == nil || !strings.Contains(err.Error(), "not a member") {
		t.Fatalf("SET ROLE to a role without the revoker role: err = %v, want refused", err)
	}
	if err := checkRoleOf(t, loginURL, bypass); err == nil || !strings.Contains(err.Error(), "bypasses row-level security") {
		t.Fatalf("SET ROLE to a role that bypasses row level security: err = %v, want refused", err)
	}
	if err := checkRoleOf(t, loginURL, ""); err != nil {
		t.Fatalf("the login itself was refused: %v", err)
	}
}
