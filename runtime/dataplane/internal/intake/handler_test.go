// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
	"github.com/robotelos/robotelos/runtime/internal/domain/jwks"
	"github.com/robotelos/robotelos/secretrevoke"
)

var epoch = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

const (
	testValue = "sk-test-VALUE-0123456789-not-a-real-key"
	kid       = "test-key"
)

type testKey struct{ priv *ecdsa.PrivateKey }

func newKey(t *testing.T) testKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return testKey{priv}
}

func (k testKey) Sign(claims any) (string, error) {
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: k.priv, KeyID: kid}}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return "", fmt.Errorf("test signer: %w", err)
	}
	out, err := jwt.Signed(s).Claims(claims).Serialize()
	if err != nil {
		return "", fmt.Errorf("test signer: %w", err)
	}
	return out, nil
}

func (k testKey) jwks() []byte {
	b, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &k.priv.PublicKey, KeyID: kid, Algorithm: string(jose.ES256), Use: "sig"}}})
	return b
}

type fakeStore struct {
	mu    sync.Mutex
	calls []call
	err   error
	put   func(ctx context.Context, b fleetsecrets.Binding, v []byte) error
}

type call struct {
	b fleetsecrets.Binding
	v string
}

func (f *fakeStore) Put(ctx context.Context, b fleetsecrets.Binding, v []byte) error {
	f.mu.Lock()
	f.calls = append(f.calls, call{b, string(v)})
	f.mu.Unlock()
	if f.put != nil {
		return f.put(ctx, b, v)
	}
	return f.err
}

type rig struct {
	t      *testing.T
	key    testKey
	fleet  string
	now    time.Time
	issuer *intakegrant.Issuer
	store  *fakeStore
	logs   *bytes.Buffer
	h      *Handler
	keys   intakegrant.KeySource
	class  string
}

func newRig(t *testing.T, class string) *rig {
	t.Helper()
	r := &rig{t: t, key: newKey(t), fleet: uuid.NewString(), now: epoch, store: &fakeStore{}, logs: &bytes.Buffer{}, class: class}
	set := r.key.jwks()
	r.keys = func(context.Context) ([]byte, error) { return set, nil }
	r.build(r.keys)
	return r
}

func (r *rig) build(keys intakegrant.KeySource) {
	r.t.Helper()
	clock := func() time.Time { return r.now }
	var err error
	if r.issuer, err = intakegrant.NewIssuer(r.key, intakegrant.WithClock(clock)); err != nil {
		r.t.Fatal(err)
	}
	v, err := intakegrant.NewVerifier(keys, r.fleet, intakegrant.WithClock(clock))
	if err != nil {
		r.t.Fatal(err)
	}
	logger := slog.New(slog.NewJSONHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if r.h, err = New(v, r.store, r.class, logger); err != nil {
		r.t.Fatal(err)
	}
}

type ids struct{ account, version, ref, env string }

func (r *rig) ids(env string) ids {
	return ids{account: uuid.NewString(), version: uuid.NewString(), ref: "secret://models/" + uuid.NewString(), env: env}
}

func (r *rig) grant(i ids) intakegrant.Token {
	r.t.Helper()
	tok, err := r.issuer.Sign(intakegrant.Grant{Fleet: r.fleet, Account: i.account, Environment: i.env, SecretRef: i.ref, VersionID: i.version, Actor: uuid.NewString()})
	if err != nil {
		r.t.Fatal(err)
	}
	return tok
}

// forged signs claims the Issuer would never write, with the trusted key.
func (r *rig) forged(i ids, mutate func(map[string]any)) string {
	r.t.Helper()
	c := map[string]any{
		"iss": intakegrant.DefaultIssuer, "aud": intakegrant.Audience(r.fleet), "sub": uuid.NewString(), "jti": uuid.NewString(),
		"account": i.account, "environment": i.env, "secret_ref": i.ref, "version_id": i.version,
		"iat": r.now.Unix(), "nbf": r.now.Unix(), "exp": r.now.Add(5 * time.Minute).Unix(),
	}
	mutate(c)
	s, err := r.key.Sign(c)
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

type reply struct {
	code int
	body string
	hdr  http.Header
}

func (r *rig) post(token string, body string, mutate ...func(*http.Request)) reply {
	r.t.Helper()
	req := httptest.NewRequestWithContext(r.t.Context(), http.MethodPost, "/v1/intake", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, m := range mutate {
		m(req)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return reply{rec.Code, rec.Body.String(), rec.Header()}
}

func (r *rig) assertNoLeak(token string, replies ...reply) {
	r.t.Helper()
	var sb strings.Builder
	sb.WriteString(r.logs.String())
	for _, rp := range replies {
		sb.WriteString(rp.body)
	}
	all := sb.String()
	for _, secret := range []string{testValue, token} {
		if secret != "" && strings.Contains(all, secret) {
			r.t.Fatalf("a response or a log line holds the value or the token")
		}
	}
}

func TestStoresOneVersionFromTheClaimsAndAnswersSmall(t *testing.T) {
	r := newRig(t, "nonprod")
	i := r.ids("dev")
	tok := r.grant(i)
	got := r.post(tok.Value, testValue)
	if got.code != 200 {
		t.Fatalf("status %d: %s", got.code, got.body)
	}
	if want := fmt.Sprintf(`{"has_credential":true,"version_id":%q}`, i.version); strings.TrimSpace(got.body) != want {
		t.Fatalf("body %q, want %q", got.body, want)
	}
	if ct := got.hdr.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type %q", ct)
	}
	if len(r.store.calls) != 1 {
		t.Fatalf("%d writes", len(r.store.calls))
	}
	c := r.store.calls[0]
	if c.b != (fleetsecrets.Binding{AccountID: i.account, Environment: "dev", SecretID: strings.TrimPrefix(i.ref, "secret://"), VersionID: i.version}) || c.v != testValue {
		t.Fatalf("binding %+v", c.b)
	}
	r.assertNoLeak(tok.Value, got)
}

func TestTheRequestCannotOverrideTheClaims(t *testing.T) {
	r := newRig(t, "nonprod")
	i := r.ids("dev")
	other := r.ids("stg")
	tok := r.grant(i)
	got := r.post(tok.Value, testValue, func(req *http.Request) {
		req.URL.RawQuery = "account=" + other.account + "&environment=stg&secret_ref=" + other.ref + "&version_id=" + other.version
		for k, v := range map[string]string{"X-Account": other.account, "X-Environment": "stg", "X-Secret": other.ref, "X-Version-Id": other.version} {
			req.Header.Set(k, v)
		}
	})
	if got.code != 200 || len(r.store.calls) != 1 {
		t.Fatalf("status %d", got.code)
	}
	b := r.store.calls[0].b
	if b.AccountID != i.account || b.Environment != "dev" || b.VersionID != i.version || "secret://"+b.SecretID != i.ref {
		t.Fatalf("a request field reached the binding: %+v", b)
	}
}

func TestEveryRefusedGrantGetsOneIdenticalBody(t *testing.T) {
	r := newRig(t, "nonprod")
	i := r.ids("dev")
	good := r.grant(i)
	parts := strings.Split(good.Value, ".")
	tamperedPayload := base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(mustDecode(t, parts[1])), i.account, uuid.NewString(), 1)))
	foreignKey := testKey{newKey(t).priv}
	foreign, _ := foreignKey.Sign(map[string]any{"iss": intakegrant.DefaultIssuer})
	wrongFleet := r.forged(i, func(c map[string]any) { c["aud"] = intakegrant.Audience(uuid.NewString()) })
	cases := map[string]string{
		"no token":        "",
		"garbage":         "not-a-jwt",
		"wrong fleet":     wrongFleet,
		"prod at nonprod": r.grant(r.ids("prod")).Value,
		"unknown env":     r.forged(i, func(c map[string]any) { c["environment"] = "qa" }),
		"lives too long":  r.forged(i, func(c map[string]any) { c["exp"] = r.now.Add(11 * time.Minute).Unix() }),
		"bad signature":   foreign,
		"tampered claims": parts[0] + "." + tamperedPayload + "." + parts[2],
		"wrong issuer":    r.forged(i, func(c map[string]any) { c["iss"] = "someone-else" }),
		"already expired": r.forged(i, func(c map[string]any) {
			c["iat"] = r.now.Add(-20 * time.Minute).Unix()
			c["nbf"] = c["iat"]
			c["exp"] = r.now.Add(-12 * time.Minute).Unix()
		}),
		"not valid yet": r.forged(i, func(c map[string]any) {
			c["nbf"] = r.now.Add(time.Hour).Unix()
			c["iat"] = c["nbf"]
			c["exp"] = r.now.Add(time.Hour + time.Minute).Unix()
		}),
	}
	var first string
	for name, tok := range cases {
		got := r.post(tok, testValue)
		if got.code != http.StatusUnauthorized {
			t.Errorf("%s: status %d", name, got.code)
		}
		if first == "" {
			first = got.body
		}
		if got.body != first {
			t.Errorf("%s: body %q differs from %q", name, got.body, first)
		}
		if strings.Contains(got.body, "has_credential") {
			t.Errorf("%s: a refusal says has_credential", name)
		}
	}
	if len(r.store.calls) != 0 {
		t.Fatalf("%d writes for refused grants", len(r.store.calls))
	}
	// A grant that expires while the clock runs on.
	tok := r.grant(i)
	r.now = r.now.Add(11 * time.Minute)
	if got := r.post(tok.Value, testValue); got.code != 401 || got.body != first {
		t.Fatalf("expired: %d %q", got.code, got.body)
	}
	r.assertNoLeak(good.Value)
}

func mustDecode(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFleetClassDecidesWhichEnvironmentsAreServed(t *testing.T) {
	for _, tc := range []struct {
		class, env string
		want       int
	}{
		{"nonprod", "dev", 200},
		{"nonprod", "stg", 200},
		{"nonprod", "prod", 401},
		{"prod", "prod", 200},
		{"prod", "dev", 401},
		{"prod", "stg", 401},
	} {
		r := newRig(t, tc.class)
		if got := r.post(r.grant(r.ids(tc.env)).Value, testValue); got.code != tc.want {
			t.Errorf("%s fleet, %s grant: status %d, want %d", tc.class, tc.env, got.code, tc.want)
		}
	}
}

// The rule is a copy of controlplane/deploy.FleetClass (the data plane may not import it): this is its truth table.
func TestClassOfPinsTheFleetClassTruthTable(t *testing.T) {
	for env, want := range map[string]string{"dev": "nonprod", "stg": "nonprod", "prod": "prod"} {
		if got, ok := ClassOf(env); !ok || got != want {
			t.Errorf("ClassOf(%q) = %q, %v; want %q", env, got, ok, want)
		}
	}
	for _, env := range []string{"", "qa", "Prod", "production", "development", " dev"} {
		if got, ok := ClassOf(env); ok {
			t.Errorf("ClassOf(%q) = %q, true; want it refused", env, got)
		}
	}
}

func TestNewRefusesBadArguments(t *testing.T) {
	v, _ := intakegrant.NewVerifier(func(context.Context) ([]byte, error) { return nil, nil }, uuid.NewString())
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	for name, f := range map[string]func() (*Handler, error){
		"no verifier": func() (*Handler, error) { return New(nil, &fakeStore{}, "prod", logger) },
		"no store":    func() (*Handler, error) { return New(v, nil, "prod", logger) },
		"no logger":   func() (*Handler, error) { return New(v, &fakeStore{}, "prod", nil) },
		"bad class":   func() (*Handler, error) { return New(v, &fakeStore{}, "dev", logger) },
		"empty class": func() (*Handler, error) { return New(v, &fakeStore{}, "", logger) },
	} {
		if _, err := f(); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestKeysUnavailableIs503AndStoresNothing(t *testing.T) {
	r := newRig(t, "nonprod")
	tok := r.grant(r.ids("dev"))
	r.build(func(context.Context) ([]byte, error) { return nil, errors.New("jwks down") })
	got := r.post(tok.Value, testValue)
	if got.code != 503 || len(r.store.calls) != 0 || strings.Contains(got.body, "has_credential") {
		t.Fatalf("status %d, writes %d, body %q", got.code, len(r.store.calls), got.body)
	}
}

func TestStoreFailuresMapToStatuses(t *testing.T) {
	for name, tc := range map[string]struct {
		err     error
		code    int
		inBody  []string
		notBody []string
	}{
		"version exists": {fleetsecrets.ErrVersionExists, 409, nil, []string{"has_credential", "unknown"}},
		"revoked":        {fmt.Errorf("put: %w", fleetsecrets.ErrRevoked), 409, nil, []string{"has_credential", "unknown", "revoked"}},
		"bad binding":    {fmt.Errorf("x: %w", fleetsecrets.ErrInvalidBinding), 422, nil, []string{"has_credential"}},
		"provider":       {fmt.Errorf("seal: %w", fleetsecrets.ErrProvider), 503, nil, []string{"has_credential", "unknown"}},
		"before write":   {errors.New("begin: connection refused"), 503, nil, []string{"has_credential", "unknown"}},
		"unknown":        {fmt.Errorf("commit: %w: %w", fleetsecrets.ErrOutcomeUnknown, errors.New("reset")), 503, []string{"unknown", "version_id"}, []string{"has_credential\":true"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, "nonprod")
			r.store.err = tc.err
			i := r.ids("dev")
			tok := r.grant(i)
			got := r.post(tok.Value, testValue)
			if got.code != tc.code {
				t.Fatalf("status %d, want %d: %s", got.code, tc.code, got.body)
			}
			for _, s := range tc.inBody {
				if !strings.Contains(got.body, s) {
					t.Errorf("body %q lacks %q", got.body, s)
				}
			}
			for _, s := range tc.notBody {
				if strings.Contains(got.body, s) {
					t.Errorf("body %q holds %q", got.body, s)
				}
			}
			if name == "unknown" {
				if !strings.Contains(got.body, i.version) {
					t.Errorf("the unknown outcome names no version id: %q", got.body)
				}
				if !strings.Contains(r.logs.String(), "UNKNOWN") || !strings.Contains(r.logs.String(), i.version) {
					t.Errorf("the log does not say UNKNOWN with the version id: %s", r.logs.String())
				}
			}
			r.assertNoLeak(tok.Value, got)
		})
	}
}

// The error text of the driver (the Detail of a PostgreSQL error can quote a row) never reaches a log line.
func TestLogsHoldTheErrorKindOnly(t *testing.T) {
	r := newRig(t, "nonprod")
	r.store.err = fmt.Errorf("commit: %w: %w", fleetsecrets.ErrOutcomeUnknown, errors.New("DETAIL: Key (secret_id)=(models/leaky-detail) conflicts"))
	tok := r.grant(r.ids("dev"))
	got := r.post(tok.Value, testValue)
	if strings.Contains(r.logs.String(), "leaky-detail") || strings.Contains(got.body, "leaky-detail") {
		t.Fatal("an error text reached a log line or a response")
	}
	if !strings.Contains(r.logs.String(), `"kind"`) {
		t.Fatalf("the log has no error kind: %s", r.logs.String())
	}
}

func TestSecretIDMappingAndItsBoundary(t *testing.T) {
	for ref, want := range map[string]string{
		"secret://models/abc": "models/abc",
		"secret://k/a/b":      "k/a/b",
	} {
		if got, err := SecretID(ref); err != nil || got != want {
			t.Errorf("SecretID(%q) = %q, %v; want %q", ref, got, err, want)
		}
	}
	for _, ref := range []string{"", "models/abc", "secret://", "secret://models", "secret://models/", "secret:///id", "http://models/abc", "SECRET://models/abc"} {
		if _, err := SecretID(ref); err == nil {
			t.Errorf("SecretID(%q): want an error", ref)
		}
	}
	atLimit := "models/" + strings.Repeat("a", 255-len("models/"))
	if got, err := SecretID("secret://" + atLimit); err != nil || len(got) != 255 {
		t.Fatalf("255 bytes: %d, %v", len(got), err)
	}
	if _, err := SecretID("secret://" + atLimit + "a"); !errors.Is(err, fleetsecrets.ErrInvalidBinding) {
		t.Fatalf("256 bytes: want ErrInvalidBinding, got %v", err)
	}
}

// SecretID is secretrevoke.StoreKey: the intake writes under the key a revocation names. A reference that is no logical name
// (a path trick, upper case, a character outside the reference alphabet) is refused, as the binding error the handler maps to 422.
func TestSecretIDIsTheOneMappingAndRefusesPathTricks(t *testing.T) {
	for _, ref := range []string{"secret://models/abc", "secret://k/a/b"} {
		want, werr := secretrevoke.StoreKey(ref)
		got, err := SecretID(ref)
		if err != nil || werr != nil || got != want {
			t.Errorf("SecretID(%q) = %q, %v; StoreKey = %q, %v", ref, got, err, want, werr)
		}
	}
	for _, ref := range []string{"secret://models/../other", "secret://models/./a", "secret://Models/abc", "secret://models/a b", "secret://models/a%2Fb", "secret://models//a", "secret://secret://models/a"} {
		got, err := SecretID(ref)
		if !errors.Is(err, fleetsecrets.ErrInvalidBinding) || !errors.Is(err, secretrevoke.ErrInvalid) || got != "" {
			t.Errorf("SecretID(%q) = %q, %v; want ErrInvalidBinding and ErrInvalid", ref, got, err)
		}
	}
}

func TestSecretIDBoundaryThroughTheHandler(t *testing.T) {
	r := newRig(t, "nonprod")
	long := "models/" + strings.Repeat("a", 255-len("models/"))
	i := r.ids("dev")
	i.ref = "secret://" + long
	if got := r.post(r.grant(i).Value, testValue); got.code != 200 {
		t.Fatalf("255 bytes: %d %s", got.code, got.body)
	}
	i = r.ids("dev")
	i.ref = "secret://" + long + "a"
	if got := r.post(r.grant(i).Value, testValue); got.code != 422 || strings.Contains(got.body, "has_credential") {
		t.Fatalf("256 bytes: %d %s", got.code, got.body)
	}
	i.ref = "models/no-scheme"
	if got := r.post(r.grant(i).Value, testValue); got.code != 422 {
		t.Fatalf("no scheme: %d", got.code)
	}
	if len(r.store.calls) != 1 {
		t.Fatalf("%d writes, want 1", len(r.store.calls))
	}
}

func TestBodyAndContentTypeRules(t *testing.T) {
	r := newRig(t, "nonprod")
	tok := func() string { return r.grant(r.ids("dev")).Value }
	if got := r.post(tok(), strings.Repeat("a", MaxValueBytes)); got.code != 200 {
		t.Fatalf("exactly the limit: %d", got.code)
	}
	if got := r.post(tok(), strings.Repeat("a", MaxValueBytes+1)); got.code != 413 {
		t.Fatalf("over the limit: %d", got.code)
	}
	declared := r.post(tok(), "x", func(req *http.Request) { req.ContentLength = MaxValueBytes + 1 })
	if declared.code != 413 {
		t.Fatalf("declared length over the limit: %d", declared.code)
	}
	for _, ct := range []string{"application/json", "text/html", "", "multipart/form-data; boundary=x", "garbage;;"} {
		got := r.post(tok(), testValue, func(req *http.Request) {
			if ct == "" {
				req.Header.Del("Content-Type")
			} else {
				req.Header.Set("Content-Type", ct)
			}
		})
		if got.code != 415 {
			t.Errorf("content type %q: %d", ct, got.code)
		}
	}
	for _, ct := range []string{"text/plain", "text/plain; charset=utf-8", "application/octet-stream"} {
		if got := r.post(tok(), testValue, func(req *http.Request) { req.Header.Set("Content-Type", ct) }); got.code != 200 {
			t.Errorf("content type %q: %d", ct, got.code)
		}
	}
	if got := r.post(tok(), ""); got.code != 400 {
		t.Fatalf("empty body: %d", got.code)
	}
	for _, m := range []string{http.MethodGet, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := httptest.NewRecorder()
		r.h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), m, "/v1/intake", http.NoBody))
		if rec.Code != 405 || rec.Header().Get("Allow") != "POST" {
			t.Errorf("%s: %d allow %q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}
}

func TestMalformedAuthorizationHeaders(t *testing.T) {
	r := newRig(t, "nonprod")
	tok := r.grant(r.ids("dev")).Value
	for _, h := range []string{"", "Bearer", "Bearer ", "Basic " + tok, tok, "Bearer " + tok + " extra", "Bearer " + strings.Repeat("a", 9000)} {
		got := r.post("", testValue, func(req *http.Request) {
			if h != "" {
				req.Header.Set("Authorization", h)
			}
		})
		if got.code != 401 {
			t.Errorf("header %.20q: %d", h, got.code)
		}
	}
	if got := r.post("", testValue, func(req *http.Request) { req.Header.Set("Authorization", "bearer "+tok) }); got.code != 200 {
		t.Fatalf("a lower-case scheme is allowed: %d", got.code)
	}
}

// The write runs to its end when the client leaves, and it is bounded by a timeout.
func TestPutIsDetachedFromTheRequestAndBounded(t *testing.T) {
	r := newRig(t, "nonprod")
	ctx, cancel := context.WithCancel(context.Background())
	var seen error
	var deadline bool
	r.store.put = func(c context.Context, _ fleetsecrets.Binding, _ []byte) error {
		cancel() // the client goes away during the write
		seen = c.Err()
		_, deadline = c.Deadline()
		return nil
	}
	got := r.post(r.grant(r.ids("dev")).Value, testValue, func(req *http.Request) { *req = *req.WithContext(ctx) })
	if seen != nil || !deadline || got.code != 200 {
		t.Fatalf("ctx err %v, deadline %v, status %d", seen, deadline, got.code)
	}
	r.h.putTimeout = 20 * time.Millisecond
	r.store.put = func(c context.Context, _ fleetsecrets.Binding, _ []byte) error {
		<-c.Done()
		return c.Err()
	}
	if got := r.post(r.grant(r.ids("dev")).Value, testValue); got.code != 503 {
		t.Fatalf("a write that times out: %d", got.code)
	}
}

func TestNothingSecretInAnyResponseOrLog(t *testing.T) {
	r := newRig(t, "nonprod")
	var toks []string
	var replies []reply
	for _, e := range []error{nil, fleetsecrets.ErrVersionExists, fleetsecrets.ErrRevoked, fleetsecrets.ErrProvider, fleetsecrets.ErrInvalidBinding, fleetsecrets.ErrOutcomeUnknown, errors.New("boom " + testValue)} {
		r.store.err = e
		tok := r.grant(r.ids("dev")).Value
		toks = append(toks, tok)
		replies = append(replies, r.post(tok, testValue))
	}
	bad := r.grant(r.ids("prod")).Value
	toks = append(toks, bad)
	replies = append(replies, r.post(bad, testValue))
	var sb strings.Builder
	sb.WriteString(r.logs.String())
	for _, rp := range replies {
		sb.WriteString(rp.body)
	}
	all := sb.String()
	for _, tok := range toks {
		if strings.Contains(all, tok) {
			t.Fatal("a token appears in a response or a log")
		}
	}
	for _, claim := range []string{"secret://", r.fleet} {
		if strings.Contains(all, claim) {
			t.Fatalf("a claim (%s) appears in a response or a log", claim)
		}
	}
	if strings.Contains(all, testValue) {
		t.Fatal("the value appears in a response or a log")
	}
	if r.logs.Len() == 0 {
		t.Fatal("nothing was logged")
	}
}

func TestTheValueIsClearedAfterTheWrite(t *testing.T) {
	r := newRig(t, "nonprod")
	var kept []byte
	r.store.put = func(_ context.Context, _ fleetsecrets.Binding, v []byte) error { kept = v; return nil }
	r.post(r.grant(r.ids("dev")).Value, testValue)
	if len(kept) == 0 || bytes.Contains(kept, []byte("VALUE")) {
		t.Fatalf("the buffer must be zeroed once the write is done: %q", kept)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("client went away") }

func TestAnUnreadableBodyIs400AndStoresNothing(t *testing.T) {
	r := newRig(t, "nonprod")
	got := r.post(r.grant(r.ids("dev")).Value, "", func(req *http.Request) { req.Body = io.NopCloser(errReader{}); req.ContentLength = -1 })
	if got.code != 400 || len(r.store.calls) != 0 {
		t.Fatalf("%d, %d writes", got.code, len(r.store.calls))
	}
}

type brokenVerifier struct{}

func (brokenVerifier) Verify(context.Context, string) (intakegrant.Claims, error) {
	return intakegrant.Claims{}, errors.New("something else")
}

// An error the verifier does not classify fails closed: not 401 (the grant may be good) and never a write.
func TestAnUnclassifiedVerifierErrorIs503(t *testing.T) {
	st := &fakeStore{}
	h, err := New(brokenVerifier{}, st, "nonprod", slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/intake", strings.NewReader(testValue))
	req.Header.Set("Authorization", "Bearer abc")
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 503 || len(st.calls) != 0 {
		t.Fatalf("%d, %d writes", rec.Code, len(st.calls))
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout with a secret detail" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestErrorKindNamesTheKindNotTheText(t *testing.T) {
	for want, err := range map[string]error{
		"key provider":   fmt.Errorf("seal: %w", fleetsecrets.ErrProvider),
		"sqlstate 42501": fmt.Errorf("x: %w", &pgconn.PgError{Code: "42501", Detail: "row (secret) detail"}),
		"timeout":        fmt.Errorf("x: %w", context.DeadlineExceeded),
		"canceled":       fmt.Errorf("x: %w", context.Canceled),
		"network":        fmt.Errorf("x: %w", timeoutErr{}),
		"commit":         fmt.Errorf("commit: %w: %w", fleetsecrets.ErrOutcomeUnknown, errors.New("reset")),
		"other":          errors.New("anything"),
	} {
		if got := errorKind(err); got != want {
			t.Errorf("errorKind(%v) = %q, want %q", err, got, want)
		}
	}
}

// ctxVerifier runs fn with the context the handler gives to Verify.
type ctxVerifier struct {
	fn func(ctx context.Context) (intakegrant.Claims, error)
}

func (v ctxVerifier) Verify(ctx context.Context, _ string) (intakegrant.Claims, error) {
	return v.fn(ctx)
}

func post(t *testing.T, h http.Handler, ctx context.Context, body string) *httptest.ResponseRecorder { //nolint:revive // a test helper
	t.Helper()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/intake", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer abc")
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// The verification (which may fetch the shared key set) is not tied to the client: a client that disconnects cannot fail it.
func TestVerificationIsDetachedFromTheClientAndBounded(t *testing.T) {
	var seen error
	var deadline time.Time
	clientCtx, cancel := context.WithCancel(t.Context())
	v := ctxVerifier{func(ctx context.Context) (intakegrant.Claims, error) {
		cancel() // the client disconnects during the verification
		seen = ctx.Err()
		deadline, _ = ctx.Deadline()
		return intakegrant.Claims{}, intakegrant.ErrInvalid
	}}
	h, err := New(v, &fakeStore{}, "nonprod", slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if rec := post(t, h, clientCtx, testValue); rec.Code != 401 {
		t.Fatalf("status %d", rec.Code)
	}
	if seen != nil {
		t.Fatalf("the verification context ended with the client: %v", seen)
	}
	if left := time.Until(deadline); deadline.IsZero() || left > 10*time.Second || left < 5*time.Second {
		t.Fatalf("the verification deadline is %v away, want about 10s", left)
	}
}

// A request whose client disconnects during the key fetch does not make the next request fail.
func TestADisconnectingClientDoesNotPoisonTheNextRequest(t *testing.T) {
	r := newRig(t, "nonprod")
	started, release := make(chan struct{}), make(chan struct{})
	var hits int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		hits++
		first := hits == 1
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		_, _ = w.Write(r.key.jwks())
	}))
	t.Cleanup(srv.Close)
	f, err := jwks.NewFetcher(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	r.build(f.Keys)
	tok := r.grant(r.ids("dev")).Value
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/intake", strings.NewReader(testValue))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "text/plain")
		r.h.ServeHTTP(httptest.NewRecorder(), req)
	}()
	<-started
	cancel()
	time.Sleep(20 * time.Millisecond)
	close(release)
	<-done
	if got := r.post(r.grant(r.ids("dev")).Value, testValue); got.code != 200 {
		t.Fatalf("the next request got %d: %s", got.code, got.body)
	}
}

// The 413 has three ways in: a declared length over the limit, a chunked body (no length) over the limit, and a body longer than
// the length it declared. Each is refused, and none reaches the store.
func TestAnOversizeBodyIs413InEveryShape(t *testing.T) {
	over := strings.Repeat("a", MaxValueBytes+1)
	for name, mutate := range map[string]func(*http.Request){
		"chunked, no length":     func(req *http.Request) { req.ContentLength = -1 },
		"declared over, as sent": func(req *http.Request) { req.ContentLength = MaxValueBytes + 1 },
		"declared over, short": func(req *http.Request) {
			req.ContentLength = MaxValueBytes + 1
			req.Body = io.NopCloser(strings.NewReader("x"))
		},
		"declared under, longer": func(req *http.Request) { req.ContentLength = 10 },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, "nonprod")
			got := r.post(r.grant(r.ids("dev")).Value, over, mutate)
			if got.code != http.StatusRequestEntityTooLarge || strings.TrimSpace(got.body) != bodyTooLarge || len(r.store.calls) != 0 {
				t.Fatalf("status %d body %q, %d writes", got.code, got.body, len(r.store.calls))
			}
		})
	}
}

// The body is read into one buffer sized from the declared length (plus one byte to see the end), or to the limit plus one when
// the length is not known, so the plaintext is not copied by a growing buffer.
func TestTheBodyIsReadIntoOnePresizedBuffer(t *testing.T) {
	for name, tc := range map[string]struct {
		length  int64
		body    string
		wantCap int
		wantLen int
	}{
		"known length":                           {length: 100, body: strings.Repeat("a", 100), wantCap: 101, wantLen: 100},
		"unknown length":                         {length: -1, body: strings.Repeat("a", 100), wantCap: MaxValueBytes + 1, wantLen: 100},
		"longer than declared, within the limit": {length: 10, body: strings.Repeat("a", 100), wantCap: MaxValueBytes + 1, wantLen: 100},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, "nonprod")
			var gotCap, gotLen int
			r.store.put = func(_ context.Context, _ fleetsecrets.Binding, v []byte) error {
				gotCap, gotLen = cap(v), len(v)
				return nil
			}
			got := r.post(r.grant(r.ids("dev")).Value, tc.body, func(req *http.Request) { req.ContentLength = tc.length })
			if got.code != 200 || gotCap != tc.wantCap || gotLen != tc.wantLen {
				t.Fatalf("status %d, cap %d (want %d), len %d (want %d)", got.code, gotCap, tc.wantCap, gotLen, tc.wantLen)
			}
		})
	}
}

// The fleet class is checked right after the grant, before the request's shape: a grant for another class gets the identical 401
// whatever the content type or the size of the body, so the answer does not reveal which environments the fleet serves.
func TestTheFleetClassIsCheckedBeforeTheShapeOfTheRequest(t *testing.T) {
	r := newRig(t, "nonprod")
	want := r.post(r.grant(r.ids("prod")).Value, testValue)
	if want.code != 401 {
		t.Fatalf("wrong class: %d", want.code)
	}
	for name, mutate := range map[string]func(*http.Request){
		"bad content type":  func(req *http.Request) { req.Header.Set("Content-Type", "application/json") },
		"no content type":   func(req *http.Request) { req.Header.Del("Content-Type") },
		"declared oversize": func(req *http.Request) { req.ContentLength = MaxValueBytes + 1 },
		"chunked oversize": func(req *http.Request) {
			req.ContentLength = -1
			req.Body = io.NopCloser(strings.NewReader(strings.Repeat("a", MaxValueBytes+1)))
		},
		"empty body":      func(req *http.Request) { req.ContentLength = 0; req.Body = http.NoBody },
		"unreadable body": func(req *http.Request) { req.ContentLength = -1; req.Body = io.NopCloser(errReader{}) },
	} {
		got := r.post(r.grant(r.ids("prod")).Value, testValue, mutate)
		if got.code != 401 || got.body != want.body {
			t.Errorf("%s: %d %q, want the identical 401 %q", name, got.code, got.body, want.body)
		}
	}
	// A wrong-class grant whose reference cannot be stored is still a 401, not a 422.
	bad := r.ids("prod")
	bad.ref = "not-a-reference"
	if got := r.post(r.grant(bad).Value, testValue); got.code != 401 || got.body != want.body {
		t.Errorf("unstorable reference: %d %q", got.code, got.body)
	}
	if len(r.store.calls) != 0 {
		t.Fatalf("%d writes", len(r.store.calls))
	}
}

func TestAnUnauthorizedAnswerIsNotCachedAndAsksForABearerToken(t *testing.T) {
	r := newRig(t, "nonprod")
	for name, tok := range map[string]string{"no token": "", "garbage": "not-a-jwt", "wrong class": r.grant(r.ids("prod")).Value} {
		got := r.post(tok, testValue)
		if got.code != 401 {
			t.Fatalf("%s: %d", name, got.code)
		}
		if got.hdr.Get("Cache-Control") != "no-store" || got.hdr.Get("WWW-Authenticate") != "Bearer" || got.hdr.Get("Content-Type") != "application/json" {
			t.Errorf("%s: headers %v", name, got.hdr)
		}
	}
}

// The account is a claim of the grant: it is not logged, on any path.
func TestTheAccountIdIsNeverLogged(t *testing.T) {
	r := newRig(t, "nonprod")
	var accounts []string
	for _, e := range []error{nil, fleetsecrets.ErrVersionExists, fleetsecrets.ErrRevoked, fleetsecrets.ErrProvider, fleetsecrets.ErrInvalidBinding, fleetsecrets.ErrOutcomeUnknown, errors.New("boom")} {
		r.store.err = e
		i := r.ids("dev")
		accounts = append(accounts, i.account)
		r.post(r.grant(i).Value, testValue)
	}
	wrong := r.ids("prod")
	accounts = append(accounts, wrong.account)
	r.post(r.grant(wrong).Value, testValue)
	if r.logs.Len() == 0 {
		t.Fatal("nothing was logged")
	}
	for _, a := range accounts {
		if strings.Contains(r.logs.String(), a) {
			t.Fatalf("the account id %s appears in a log line", a)
		}
	}
}

// The verifier accepts any spelling of a UUID, the store only the canonical lower-case one. A grant whose account or version is
// spelled otherwise is verified and then refused as unstorable (422), and nothing is written.
func TestAGrantWithANonCanonicalUUIDIsUnprocessableAndWritesNothing(t *testing.T) {
	for name, mutate := range map[string]func(*ids){
		"upper-case account": func(i *ids) { i.account = strings.ToUpper(i.account) },
		"upper-case version": func(i *ids) { i.version = strings.ToUpper(i.version) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, "nonprod") // one rig and log per case, so a log line of one case cannot satisfy the other
			i := r.ids("dev")
			mutate(&i)
			got := r.post(r.forged(i, func(map[string]any) {}), testValue)
			if got.code != http.StatusUnprocessableEntity || strings.Contains(got.body, "has_credential") {
				t.Fatalf("%d %s", got.code, got.body)
			}
			if len(r.store.calls) != 0 {
				t.Fatalf("%d writes, want none", len(r.store.calls))
			}
			if !strings.Contains(r.logs.String(), `"reason":"binding"`) {
				t.Fatalf("the refusal is not logged as a binding problem: %s", r.logs)
			}
		})
	}
}

// A refusal for a revoked version answers like a version that exists: the same status and the same body, so the answer is no
// oracle for a revocation. Only the log tells them apart.
func TestRevokedVersionAnswersLikeAnExistingOneAndLogsItsOwnReason(t *testing.T) {
	answer := func(err error) (int, string, string) {
		r := newRig(t, "nonprod")
		r.store.err = err
		tok := r.grant(r.ids("dev"))
		got := r.post(tok.Value, testValue)
		r.assertNoLeak(tok.Value, got)
		return got.code, got.body, r.logs.String()
	}
	codeX, bodyX, logX := answer(fleetsecrets.ErrVersionExists)
	codeR, bodyR, logR := answer(fmt.Errorf("put: %w", fleetsecrets.ErrRevoked))
	if codeR != http.StatusConflict || codeR != codeX || bodyR != bodyX {
		t.Fatalf("revoked: %d %q, exists: %d %q", codeR, bodyR, codeX, bodyX)
	}
	if !strings.Contains(logR, "version revoked") || strings.Contains(logR, "version exists") {
		t.Errorf("the log does not carry its own reason: %s", logR)
	}
	if !strings.Contains(logX, "version exists") {
		t.Errorf("the log of an existing version changed: %s", logX)
	}
}
