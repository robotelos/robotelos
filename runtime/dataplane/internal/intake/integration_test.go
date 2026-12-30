//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package intake

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/secretrevoke"
)

const dataMigrations = "../../../../db/data/migrations"

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

// failOnce fails the first Put, then writes for real: a store write that fails, and the retry the person makes with a new grant.
type failOnce struct {
	Store
	mu     sync.Mutex
	failed bool
}

func (f *failOnce) Put(ctx context.Context, b fleetsecrets.Binding, v []byte) error {
	f.mu.Lock()
	first := !f.failed
	f.failed = true
	f.mu.Unlock()
	if first {
		return errors.New("begin: connection refused")
	}
	return f.Store.Put(ctx, b, v)
}

type world struct {
	*rig
	admin   *pgxpool.Pool
	reader  *fleetsecrets.Store
	revoker *pgxpool.Pool
}

// newWorld migrates a private schema and builds the real intake over the intake role; the engine role reads back.
func newWorld(t *testing.T, wrap func(Store) Store) *world {
	t.Helper()
	adminURL := pgtest.EmptySchema(t, pgtest.BaseURL(t))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	migrations, err := migrate.LoadDir(dataMigrations)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrate.Apply(ctx, pgtest.OpenDB(t, adminURL, 2), migrations); err != nil {
		t.Fatalf("apply the data migrations: %v", err)
	}
	open := func(role string) *pgxpool.Pool {
		url := adminURL
		if role != "" {
			url = pgtest.WithParams(t, adminURL, "options", "-c role="+role)
		}
		p, err := pgxpool.New(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	kp, err := fleetsecrets.NewFileKeyProviderFromKey(bytes.Repeat([]byte{9}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	put, err := fleetsecrets.NewStore(open("robotelos_secret_intake"), kp)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := fleetsecrets.NewStore(open("robotelos_engine"), kp)
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, "nonprod")
	var s Store = put
	if wrap != nil {
		s = wrap(put)
	}
	clock := func() time.Time { return r.now }
	v, err := intakegrant.NewVerifier(r.keys, r.fleet, intakegrant.WithClock(clock))
	if err != nil {
		t.Fatal(err)
	}
	if r.h, err = New(v, s, "nonprod", slog.New(slog.NewJSONHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	return &world{rig: r, admin: open(""), reader: reader, revoker: open("robotelos_secret_revoker")}
}

func (w *world) binding(i ids) fleetsecrets.Binding {
	return fleetsecrets.Binding{AccountID: i.account, Environment: i.env, SecretID: strings.TrimPrefix(i.ref, "secret://"), VersionID: i.version}
}

func (w *world) rows(t *testing.T, where string, args ...any) int {
	t.Helper()
	var n int
	if err := w.admin.QueryRow(context.Background(), `SELECT count(*) FROM fleet_secret_versions WHERE `+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAValidGrantStoresAValueTheEngineOpens(t *testing.T) {
	w := newWorld(t, nil)
	i := w.ids("dev")
	got := w.post(w.grant(i).Value, testValue)
	if got.code != http.StatusOK || !strings.Contains(got.body, `"has_credential":true`) || !strings.Contains(got.body, i.version) {
		t.Fatalf("%d %s", got.code, got.body)
	}
	value, err := w.reader.Open(context.Background(), w.binding(i))
	if err != nil || string(value) != testValue {
		t.Fatalf("open: %v", err)
	}
	var ct []byte
	if err := w.admin.QueryRow(context.Background(), `SELECT ciphertext FROM fleet_secret_versions`).Scan(&ct); err != nil || bytes.Contains(ct, []byte(testValue)) {
		t.Fatalf("the row must hold no plaintext: %v", err)
	}
}

func TestTheSameGrantTwiceIsRefusedAndTheRowIsUnchanged(t *testing.T) {
	w := newWorld(t, nil)
	i := w.ids("stg")
	tok := w.grant(i).Value
	if got := w.post(tok, testValue); got.code != 200 {
		t.Fatalf("first: %d", got.code)
	}
	got := w.post(tok, "a different value")
	if got.code != http.StatusConflict || strings.Contains(got.body, "has_credential") {
		t.Fatalf("second: %d %s", got.code, got.body)
	}
	if v, err := w.reader.Open(context.Background(), w.binding(i)); err != nil || string(v) != testValue {
		t.Fatalf("the first value must stay: %q %v", v, err)
	}
	if n := w.rows(t, "true"); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

func TestConcurrentSubmissionsOfOneGrantStoreExactlyOnce(t *testing.T) {
	w := newWorld(t, nil)
	i := w.ids("dev")
	tok := w.grant(i).Value
	const n = 12
	codes := make(chan int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for k := range n {
		wg.Go(func() {
			<-start
			codes <- w.post(tok, testValue+string(rune('a'+k))).code
		})
	}
	close(start)
	wg.Wait()
	close(codes)
	ok, conflict := 0, 0
	for c := range codes {
		switch c {
		case 200:
			ok++
		case 409:
			conflict++
		default:
			t.Errorf("status %d", c)
		}
	}
	if ok != 1 || conflict != n-1 || w.rows(t, "true") != 1 {
		t.Fatalf("stored %d, refused %d, rows %d", ok, conflict, w.rows(t, "true"))
	}
}

func TestAGrantForAccountAWritesNothingForAccountB(t *testing.T) {
	w := newWorld(t, nil)
	a, b := w.ids("dev"), w.ids("dev")
	if got := w.post(w.grant(a).Value, testValue); got.code != 200 {
		t.Fatalf("%d", got.code)
	}
	if w.rows(t, "account_id = $1", b.account) != 0 || w.rows(t, "account_id = $1", a.account) != 1 {
		t.Fatal("the row must be A's alone")
	}
	asB := w.binding(a)
	asB.AccountID = b.account
	if _, err := w.reader.Open(context.Background(), asB); !errors.Is(err, fleetsecrets.ErrNotFound) {
		t.Fatalf("account B must read nothing of A: %v", err)
	}
	// The database refuses it too: the intake role, bound to B, cannot insert A's row (fleetsecrets' own test); here a
	// grant of the wrong class writes nothing at all.
	if got := w.post(w.grant(w.ids("prod")).Value, testValue); got.code != 401 || w.rows(t, "true") != 1 {
		t.Fatalf("a prod grant at a nonprod fleet: %d", got.code)
	}
}

func TestAFailedWriteIsRefusedAndANewGrantNamesANewVersion(t *testing.T) {
	w := newWorld(t, func(s Store) Store { return &failOnce{Store: s} })
	i := w.ids("dev")
	got := w.post(w.grant(i).Value, testValue)
	if got.code != http.StatusServiceUnavailable || strings.Contains(got.body, "has_credential") || w.rows(t, "true") != 0 {
		t.Fatalf("%d %s rows %d", got.code, got.body, w.rows(t, "true"))
	}
	next := i
	next.version = uuid.NewString()
	got = w.post(w.grant(next).Value, testValue)
	if got.code != 200 || !strings.Contains(got.body, next.version) || strings.Contains(got.body, i.version) {
		t.Fatalf("%d %s", got.code, got.body)
	}
	if v, err := w.reader.Open(context.Background(), w.binding(next)); err != nil || string(v) != testValue {
		t.Fatalf("open: %v", err)
	}
}

// The regression this test guards: the control plane names a secret by its reference "secret://kind/id", the store keys a version
// by "kind/id". A revoker that wrote the reference as it came would record a revocation the store never matches, and the
// version would still open while the person sees it as revoked. The intake stores through a real grant, the revoker revokes by
// the reference the grant carried, and the engine's read is refused.
func TestARevocationByTheGrantsReferenceClosesTheVersionTheIntakeStored(t *testing.T) {
	w := newWorld(t, nil)
	ctx := context.Background()
	i := w.ids("dev")
	other := w.ids("dev") // another secret of the same account, not revoked
	other.account = i.account
	for _, x := range []ids{i, other} {
		if got := w.post(w.grant(x).Value, testValue); got.code != http.StatusOK {
			t.Fatalf("store: %d %s", got.code, got.body)
		}
	}
	if v, err := w.reader.Open(ctx, w.binding(i)); err != nil || string(v) != testValue {
		t.Fatalf("before the revocation: %v", err)
	}
	rev, err := secretrevoke.NewRevoker(w.revoker)
	if err != nil {
		t.Fatal(err)
	}
	rv := secretrevoke.Revocation{AccountID: i.account, Environment: i.env, SecretRef: i.ref, VersionID: i.version}
	for range 2 { // a retry of the same revocation is success and adds nothing
		if err := rev.Revoke(ctx, rv); err != nil {
			t.Fatalf("revoke: %v", err)
		}
	}
	if v, err := w.reader.Open(ctx, w.binding(i)); !errors.Is(err, fleetsecrets.ErrRevoked) || v != nil {
		t.Fatalf("after the revocation: want ErrRevoked and no value, got %q, %v", v, err)
	}
	if has, err := w.reader.Has(ctx, i.account, i.env, w.binding(i).SecretID); err != nil || has {
		t.Fatalf("has=%v err=%v", has, err)
	}
	var stored string
	if err := w.admin.QueryRow(ctx, `SELECT secret_id FROM fleet_secret_revocations`).Scan(&stored); err != nil || stored != w.binding(i).SecretID {
		t.Fatalf("the revocation names %q (%v), want the store key %q", stored, err, w.binding(i).SecretID)
	}
	if v, err := w.reader.Open(ctx, w.binding(other)); err != nil || string(v) != testValue {
		t.Fatalf("another secret must still open: %v", err)
	}
	// A malformed reference is refused before the database and records nothing.
	bad := rv
	bad.SecretRef = strings.TrimPrefix(i.ref, "secret://")
	if err := rev.Revoke(ctx, bad); !errors.Is(err, secretrevoke.ErrInvalid) {
		t.Fatalf("a reference without the scheme: want ErrInvalid, got %v", err)
	}
	var n int
	if err := w.admin.QueryRow(ctx, `SELECT count(*) FROM fleet_secret_revocations`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("revocations=%d err=%v", n, err)
	}
}
