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
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
	"github.com/robotelos/robotelos/runtime/internal/domain/jwks"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const intakeDataMigrations = "../../db/data/migrations"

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
	stmt := fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' %s`, name, password, attrs)
	if len(memberOf) > 0 {
		stmt += " IN ROLE " + strings.Join(memberOf, ", ")
	}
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
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if rotated.Load() {
			_, _ = w.Write(jwksOf(first, second))
			return
		}
		_, _ = w.Write(jwksOf(first))
	}))
	t.Cleanup(keys.Close)
	kp, err := fleetsecrets.NewFileKeyProviderFromKey(bytes.Repeat([]byte{9}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "not-the-default-issuer"
	fleet := uuid.NewString()
	cfg := IntakeConfig{JWKSURL: keys.URL, FleetID: fleet, FleetClass: "nonprod", DatabaseURL: login, Issuer: issuer, Keys: kp}
	h, closeIntake, err := buildIntake(t.Context(), cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), jwks.WithMinRefresh(time.Millisecond))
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

// A login that is not what the intake needs is refused with a message that names the problem, not the URL or the password.
func TestCheckIntakeRoleRefusesALoginWithoutTheRightOrWithoutTheSchema(t *testing.T) {
	migrated := intakeSchema(t)
	stranger, strangerPassword := intakeLogin(t, migrated, "")
	// A login that can see the schema but holds no right on the table: the check reads its privileges and finds no INSERT.
	seeing, seeingPassword := intakeLogin(t, migrated, "")
	var schema string
	admin := intakePool(t, migrated)
	if err := admin.QueryRow(t.Context(), "SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatal(err)
	}
	user, err := url.Parse(seeing)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(t.Context(), fmt.Sprintf("GRANT USAGE ON SCHEMA %s TO %s", schema, user.User.Username())); err != nil {
		t.Fatal(err)
	}
	// The grant ties the role to the schema, so DROP ROLE in the role cleanup fails until it is taken back (cleanups run last in, first out).
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), fmt.Sprintf("REVOKE USAGE ON SCHEMA %s FROM %s", schema, user.User.Username()))
	})
	unmigrated := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	bare, barePassword := intakeLogin(t, unmigrated, "")
	for _, tc := range []struct {
		name, url, password, problem string
	}{
		{"not a member of robotelos_secret_intake and cannot see the schema", stranger, strangerPassword, "cannot read the privileges"},
		{"not a member of robotelos_secret_intake but sees the schema", seeing, seeingPassword, "cannot INSERT"},
		{"the data schema is not migrated", bare, barePassword, "cannot read the privileges"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkIntakeRole(t.Context(), intakePool(t, tc.url))
			if err == nil || !strings.Contains(err.Error(), tc.problem) {
				t.Fatalf("want a refusal naming %q, got %v", tc.problem, err)
			}
			if strings.Contains(err.Error(), tc.password) || strings.Contains(err.Error(), "postgres://") {
				t.Fatalf("the message holds a URL or a password: %v", err)
			}
		})
	}
}

func intakeKeys(t *testing.T) fleetsecrets.KeyProvider {
	t.Helper()
	kp, err := fleetsecrets.NewFileKeyProviderFromKey(bytes.Repeat([]byte{9}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	return kp
}

// Every part that buildIntake wires can refuse, and the refusal names the part. A wrong password is refused at the connection
// and its text never reaches the error.
func TestBuildIntakeRefusesWhatItCannotWire(t *testing.T) {
	adminURL := intakeSchema(t)
	login, password := intakeLogin(t, adminURL, "", "robotelos_secret_intake")
	u, err := url.Parse(login)
	if err != nil {
		t.Fatal(err)
	}
	stranger, _ := intakeLogin(t, adminURL, "")
	wrongPassword := "not-" + password
	wrong := *u
	wrong.User = url.UserPassword(u.User.Username(), wrongPassword)
	good := IntakeConfig{JWKSURL: "https://control.example/jwks.json", FleetID: uuid.NewString(), FleetClass: "nonprod", DatabaseURL: login, Issuer: "robotelos-web", Keys: intakeKeys(t)}
	for _, tc := range []struct {
		name   string
		mutate func(*IntakeConfig)
		want   string
	}{
		{"a wrong password", func(c *IntakeConfig) { c.DatabaseURL = wrong.String() }, "intake database: cannot connect"},
		{"a login that is not a member of robotelos_secret_intake", func(c *IntakeConfig) { c.DatabaseURL = stranger }, "intake database: cannot read the privileges"},
		{"no key provider", func(c *IntakeConfig) { c.Keys = nil }, "intake store"},
		{"a JWKS URL that is not http or https", func(c *IntakeConfig) { c.JWKSURL = "ftp://control.example/jwks" }, "intake keys"},
		{"a fleet id that is not a UUID", func(c *IntakeConfig) { c.FleetID = "fleet-1" }, "intake verifier"},
		{"no issuer", func(c *IntakeConfig) { c.Issuer = "" }, "intake verifier"},
		{"a fleet class that is not prod or nonprod", func(c *IntakeConfig) { c.FleetClass = "dev" }, "fleet class"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := good
			tc.mutate(&cfg)
			h, closeIntake, err := buildIntake(t.Context(), cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)))
			if err == nil {
				closeIntake()
				t.Fatalf("want a refusal naming %q, got a handler %v", tc.want, h)
			}
			if h != nil || closeIntake != nil {
				t.Fatal("a refused build returns neither a handler nor a close function")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q in %v", tc.want, err)
			}
			for _, secret := range []string{password, wrongPassword, "postgres://"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("the error holds a URL or a password: %v", err)
				}
			}
		})
	}
}

// listenLog is a log handler that hands the address of the "intake listening" line to a channel.
type listenLog struct {
	addr chan string
	once *sync.Once
}

func newListenLog() listenLog { return listenLog{addr: make(chan string, 1), once: &sync.Once{}} }

func (listenLog) Enabled(context.Context, slog.Level) bool { return true }
func (l listenLog) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "intake listening" {
		return nil
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "address" {
			l.once.Do(func() { l.addr <- a.Value.String() })
		}
		return true
	})
	return nil
}
func (l listenLog) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l listenLog) WithGroup(string) slog.Handler      { return l }

func intakeRoleEnv(t *testing.T, login, addr string) map[string]string {
	t.Helper()
	e := intakeEnv(t)
	e["ROBOTELOS_INTAKE_DATABASE_URL"] = login
	e["ROBOTELOS_INTAKE_ADDR"] = addr
	e["ROBOTELOS_INTAKE_JWKS_URL"] = "http://127.0.0.1:1/jwks.json" // never fetched: the requests below are refused before a grant is verified
	return e
}

// The role serves the intake until its context ends, answers with the handler's refusals, and then stops cleanly and frees the
// port.
func TestTheIntakeRoleServesAndStopsWithItsContext(t *testing.T) {
	login, _ := intakeLogin(t, intakeSchema(t), "", "robotelos_secret_intake")
	logs := newListenLog()
	rs, err := build(env(intakeRoleEnv(t, login, "127.0.0.1:0")), slog.New(logs))
	if err != nil || len(rs) != 1 {
		t.Fatalf("%v, %v", rs, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- rs[0].Run(ctx) }()
	var addr string
	select {
	case addr = <-logs.addr:
	case err := <-done:
		t.Fatalf("the role ended before it listened: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the role did not listen")
	}
	get, err := doRequest(t, http.MethodGet, "http://"+addr+IntakePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = get.Body.Close()
	if get.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", get.StatusCode)
	}
	post, err := doRequest(t, http.MethodPost, "http://"+addr+IntakePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = post.Body.Close()
	if post.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST without a grant: %d", post.StatusCode)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("a stop by the context is not an error: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the role did not stop")
	}
	if c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr); err == nil {
		_ = c.Close()
		t.Fatal("the port is still open")
	}
}

// An address that is already taken is a startup error that names the address, not a silent role.
func TestTheIntakeRoleFailsToStartOnATakenAddress(t *testing.T) {
	login, _ := intakeLogin(t, intakeSchema(t), "", "robotelos_secret_intake")
	held, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	addr := held.Addr().String()
	rs, err := build(env(intakeRoleEnv(t, login, addr)), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil || len(rs) != 1 {
		t.Fatalf("%v, %v", rs, err)
	}
	err = rs[0].Run(t.Context())
	var opErr *net.OpError
	if err == nil || !errors.As(err, &opErr) || !strings.Contains(err.Error(), "listen for the intake on "+addr) {
		t.Fatalf("want a wrapped listen error naming %s, got %v", addr, err)
	}
}

// A role whose database cannot be used does not listen: the build error is the role's error.
func TestTheIntakeRoleFailsToStartWhenTheDatabaseRefusesIt(t *testing.T) {
	login, password := intakeLogin(t, intakeSchema(t), "", "robotelos_secret_intake")
	u, err := url.Parse(login)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(u.User.Username(), "not-"+password)
	rs, err := build(env(intakeRoleEnv(t, u.String(), "127.0.0.1:0")), slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil || len(rs) != 1 {
		t.Fatalf("%v, %v", rs, err)
	}
	err = rs[0].Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "intake database: cannot connect") || strings.Contains(err.Error(), password) {
		t.Fatalf("got %v", err)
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
