//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/internal/intakegrant"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/pgtest"
)

const intakeDataMigrations = "../../../db/data/migrations"

// intakeSchema migrates the data schema into a private schema and returns the superuser URL of it.
func intakeSchema(t *testing.T) string {
	t.Helper()
	adminURL := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	migrations, err := migrate.LoadDir(intakeDataMigrations)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := migrate.Apply(ctx, pgtest.OpenDB(t, adminURL, 2), migrations); err != nil {
		t.Fatalf("apply the data migrations: %v", err)
	}
	return adminURL
}

// intakeLogin creates a real login role with a password, as a member of the roles given, and returns its URL and password.
// The role is dropped when the test ends.
func intakeLogin(t *testing.T, adminURL, attrs string, memberOf ...string) (loginURL, password string) {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	name, password := "t_login_"+hex.EncodeToString(b[:]), hex.EncodeToString(b[:])+"pw"
	admin := pgtest.OpenDB(t, adminURL, 1)
	stmt := fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' %s IN ROLE %s`, name, password, attrs, strings.Join(memberOf, ", "))
	if _, err := admin.ExecContext(t.Context(), stmt); err != nil {
		t.Fatalf("create the login role: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(context.Background(), `DROP ROLE IF EXISTS `+name) })
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	return u.String(), password
}

func intakePool(t *testing.T, dbURL string) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(t.Context(), dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// The check refuses a pool that row-level security would not bind or that can do more than insert, and says what is wrong
// without naming the URL or the password.
func TestCheckIntakeRoleRefusesAnOverPrivilegedLogin(t *testing.T) {
	adminURL := intakeSchema(t)
	proper, password := intakeLogin(t, adminURL, "", "robotelos_secret_intake")
	bypass, _ := intakeLogin(t, adminURL, "BYPASSRLS", "robotelos_secret_intake")
	reads, _ := intakeLogin(t, adminURL, "", "robotelos_secret_intake", "robotelos_engine")
	revokes, _ := intakeLogin(t, adminURL, "", "robotelos_secret_intake", "robotelos_secret_revoker")
	blind, _ := intakeLogin(t, adminURL, "", "robotelos_secret_revoker")
	if _, err := pgtest.OpenDB(t, adminURL, 1).ExecContext(t.Context(), "GRANT INSERT ON fleet_secret_versions TO "+loginName(t, blind)); err != nil {
		t.Fatal(err)
	}
	// A grant ties the role to the table, so DROP ROLE in the cleanup fails until it is taken back. Cleanups run last in, first out.
	t.Cleanup(func() {
		_, _ = pgtest.OpenDB(t, adminURL, 1).ExecContext(context.Background(), "REVOKE INSERT ON fleet_secret_versions FROM "+loginName(t, blind))
	})
	for _, tc := range []struct {
		name, url, problem string
	}{
		{"a superuser", adminURL, "superuser"},
		{"a superuser that switched role", pgtest.WithParams(t, adminURL, "options", "-c role=robotelos_secret_intake"), "superuser"},
		{"a login that bypasses row-level security", bypass, "bypass"},
		{"a login that can also read", reads, "SELECT"},
		{"a login that can also revoke", revokes, "fleet_secret_revocations"},
		{"a login that cannot read the revocations", blind, "cannot SELECT fleet_secret_revocations"},
		{"the proper login", proper, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkIntakeRole(t.Context(), intakePool(t, tc.url))
			if tc.problem == "" {
				if err != nil {
					t.Fatalf("the proper login was refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.problem) {
				t.Fatalf("want a refusal naming %q, got %v", tc.problem, err)
			}
			if strings.Contains(err.Error(), password) || strings.Contains(err.Error(), "postgres://") {
				t.Fatalf("the message holds a URL or a password: %v", err)
			}
		})
	}
}

type jwksKey struct {
	priv *ecdsa.PrivateKey
	kid  string
}

func newJWKSKey(t *testing.T, kid string) jwksKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return jwksKey{priv, kid}
}

func (k jwksKey) Sign(claims any) (string, error) {
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: k.priv, KeyID: k.kid}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return "", fmt.Errorf("test signer: %w", err)
	}
	out, err := jwt.Signed(s).Claims(claims).Serialize()
	if err != nil {
		return "", fmt.Errorf("test signer: %w", err)
	}
	return out, nil
}

func jwksOf(keys ...jwksKey) []byte {
	set := jose.JSONWebKeySet{}
	for _, k := range keys {
		set.Keys = append(set.Keys, jose.JSONWebKey{Key: &k.priv.PublicKey, KeyID: k.kid, Algorithm: string(jose.ES256), Use: "sig"})
	}
	b, _ := json.Marshal(set)
	return b
}

// The role's wiring is what the tests of the handler cannot see: the issuer of the configuration is the one that is enforced, and
// a key that the control plane rotated in is found by a refresh after an unknown key id.
func TestBuildIntakeWiresTheIssuerAndTheRefresh(t *testing.T) {
	adminURL := intakeSchema(t)
	login, _ := intakeLogin(t, adminURL, "", "robotelos_secret_intake")
	first, second := newJWKSKey(t, "first"), newJWKSKey(t, "second")
	var rotated atomic.Bool
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if rotated.Load() {
			_, _ = w.Write(jwksOf(first, second))
			return
		}
		_, _ = w.Write(jwksOf(first))
	}))
	t.Cleanup(jwks.Close)
	kp, err := fleetsecrets.NewFileKeyProviderFromKey(bytes.Repeat([]byte{9}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "not-the-default-issuer"
	fleet := uuid.NewString()
	cfg := IntakeConfig{JWKSURL: jwks.URL, FleetID: fleet, FleetClass: "nonprod", DatabaseURL: login, Issuer: issuer, Keys: kp}
	h, closeIntake, err := buildIntake(t.Context(), cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), intakegrant.WithMinRefresh(time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeIntake)
	grant := func(signer intakegrant.Signer, opts ...intakegrant.Option) string {
		t.Helper()
		iss, err := intakegrant.NewIssuer(signer, opts...)
		if err != nil {
			t.Fatal(err)
		}
		tok, err := iss.Sign(intakegrant.Grant{Fleet: fleet, Account: uuid.NewString(), Environment: "dev", SecretRef: "secret://models/" + uuid.NewString(), VersionID: uuid.NewString(), Actor: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return tok.Value
	}
	post := func(tok string) int {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, IntakePath, strings.NewReader("sk-test-VALUE"))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "text/plain")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := post(grant(first, intakegrant.WithIssuer(issuer))); got != http.StatusOK {
		t.Fatalf("a grant of the configured issuer: %d", got)
	}
	if got := post(grant(first)); got != http.StatusUnauthorized {
		t.Fatalf("a grant of another issuer (the default one) must be refused: %d", got)
	}
	rotated.Store(true)
	time.Sleep(20 * time.Millisecond) // past the minimum refresh gap
	if got := post(grant(second, intakegrant.WithIssuer(issuer))); got != http.StatusOK {
		t.Fatalf("a grant signed with a key that was published after the first fetch: %d (the refresh is not wired)", got)
	}
}

func loginName(t *testing.T, loginURL string) string {
	t.Helper()
	u, err := url.Parse(loginURL)
	if err != nil {
		t.Fatal(err)
	}
	return u.User.Username()
}
