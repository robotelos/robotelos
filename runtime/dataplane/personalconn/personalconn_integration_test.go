//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personalconn

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

const (
	anna, ben = "par_anna", "par_ben"
	agenda    = "agenda.read"
	parcels   = "parcels.track"
)

func kinds(capability string) (string, bool) {
	kind, ok := map[string]string{agenda: "calendar", parcels: "shipping"}[capability]
	return kind, ok
}

// rig is the data database of a fleet with two people in one account, a service that records who called it, and nothing connected.
type rig struct {
	t        *testing.T
	ctx      context.Context
	db       *platformtest.DataDB
	app      *sql.DB
	store    *Store
	resolver *Resolver
	service  *service
	account  string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db := platformtest.NewSharedDataDB(t)
	keys, err := fleetsecrets.NewFileKeyProviderFromKey(bytes.Repeat([]byte{7}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(db.Broker, keys)
	if err != nil {
		t.Fatal(err)
	}
	resolver, err := NewResolver(db.Broker, keys, kinds)
	if err != nil {
		t.Fatal(err)
	}
	return &rig{t: t, ctx: context.Background(), db: db, app: pgtest.OpenDB(t, db.AppURL, 4), store: store, resolver: resolver, service: newService(t), account: uuid.NewString()}
}

// service records every request with the credential it carried and the marker of the caller in its body.
type service struct {
	*httptest.Server
	mu    sync.Mutex
	calls []call
}

type call struct{ authorization, marker string }

func newService(t *testing.T) *service {
	t.Helper()
	s := &service{}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls = append(s.calls, call{r.Header.Get("Authorization"), string(body)})
		s.mu.Unlock()
		// The answer names somebody else's connection: it is data and changes nothing.
		_, _ = io.WriteString(w, `{"person":"par_ben","connection_id":"00000000-0000-0000-0000-0000000000c2"}`)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *service) seen() []call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]call(nil), s.calls...)
}

// connect gives the person a connection of the kind, to the recording service.
func (r *rig) connect(principal, kind, token string) string {
	r.t.Helper()
	id, err := r.store.Connect(r.ctx, Connection{AccountID: r.account, Principal: principal, Environment: "dev", Kind: kind, Destination: r.service.URL, Scopes: []string{"read"}, Via: server.ViaDirect}, token)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// request is a request of the person as the gateway submits it.
func (r *rig) request(principal string) engine.Request {
	return engine.Request{
		AccountID: r.account, ConversationID: "conv_" + principal, TriggerEventID: uuid.NewString(), AgentID: "concierge", Environment: "dev", Text: "work",
		Origin: engine.Origin{Principal: principal, Via: server.ViaDirect}, AdmissionsPerMinute: 1000,
	}
}

func (r *rig) submit(req engine.Request) string {
	r.t.Helper()
	id, _, err := engine.Submit(r.ctx, r.app, req)
	if err != nil {
		r.t.Fatal(err)
	}
	return id
}

// perform is one call of a capability for a run: it resolves the credential and, only when there is one, calls the service with it.
func (r *rig) perform(runID, capability string, input any) error {
	c, err := r.resolver.Resolve(r.ctx, runID, capability)
	if err != nil {
		return err
	}
	body, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("encode the input: %w", err)
	}
	req, err := http.NewRequestWithContext(r.ctx, http.MethodPost, c.Destination, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("make the request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token())
	res, err := r.service.Client().Do(req)
	if err != nil {
		return fmt.Errorf("call the service: %w", err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return nil
}

// ADR 0060 test 1, over two kinds of service that have nothing in common.
func TestEachPersonsCallCarriesTheirOwnCredential(t *testing.T) {
	r := newRig(t)
	want := map[string]bool{}
	for _, principal := range []string{anna, ben} {
		for capability, kind := range map[string]string{agenda: "calendar", parcels: "shipping"} {
			token := principal + "/" + kind
			r.connect(principal, kind, token)
			if err := r.perform(r.submit(r.request(principal)), capability, token); err != nil {
				t.Fatal(err)
			}
			want["Bearer "+token+" "+`"`+token+`"`] = true
		}
	}
	calls := r.service.seen()
	if len(calls) != 4 {
		t.Fatalf("%d calls, want 4", len(calls))
	}
	for _, c := range calls {
		if !want[c.authorization+" "+c.marker] {
			t.Errorf("the call of %s carried %q", c.marker, c.authorization)
		}
	}
}

// ADR 0060 test 2: 1,000 parallel calls of two people, never one under the other's credential.
func TestParallelCallsOfTwoPeopleNeverMixCredentials(t *testing.T) {
	r := newRig(t)
	runs := map[string]string{}
	for _, principal := range []string{anna, ben} {
		r.connect(principal, "calendar", principal)
		runs[principal] = r.submit(r.request(principal))
	}
	const n = 1000
	var g errgroup.Group
	g.SetLimit(64)
	for i := range n {
		principal := []string{anna, ben}[i%2]
		g.Go(func() error { return r.perform(runs[principal], agenda, principal) })
	}
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, c := range r.service.seen() {
		if c.authorization != "Bearer "+strings.Trim(c.marker, `"`) {
			t.Fatalf("the call of %s carried %q", c.marker, c.authorization)
		}
		count[c.marker]++
	}
	if count[`"par_anna"`] != n/2 || count[`"par_ben"`] != n/2 {
		t.Errorf("calls: %v, want %d of each", count, n/2)
	}
}

// Without a connection of the person nothing is sent, whatever else is connected in the account.
func TestWithoutTheirOwnConnectionNothingIsSent(t *testing.T) {
	r := newRig(t)
	r.connect(ben, "calendar", "ben")
	r.connect(anna, "shipping", "anna/shipping")
	revoked := func() string { // Carla had one and ended it
		id := r.connect("par_carla", "calendar", "carla")
		if err := r.store.Revoke(r.ctx, r.account, "par_carla", id); err != nil {
			t.Fatal(err)
		}
		return r.submit(r.request("par_carla"))
	}()
	over := r.submit(r.request(ben))
	if _, err := r.db.Admin.Exec(r.ctx, `UPDATE robotelos_engine_runs SET status = 'COMPLETED' WHERE run_id = $1`, over); err != nil {
		t.Fatal(err)
	}
	ownerless := r.submit(r.request(ben)) // a run from before owners were recorded; new work without a principal is refused
	if _, err := r.db.Admin.Exec(r.ctx, `UPDATE robotelos_engine_runs SET owner_environment = NULL, owner_agent = NULL, owner_principal = NULL, owner_via = NULL WHERE run_id = $1`, ownerless); err != nil {
		t.Fatal(err)
	}
	with := func(change func(*engine.Request)) string {
		req := r.request(ben)
		change(&req)
		return r.submit(req)
	}
	for name, tc := range map[string]struct {
		run, capability string
		want            error
	}{
		"another person's only":       {r.submit(r.request(anna)), agenda, ErrNotConnected},
		"revoked":                     {revoked, agenda, ErrNotConnected},
		"another environment":         {with(func(q *engine.Request) { q.Environment = "prod" }), agenda, ErrNotConnected},
		"another account":             {with(func(q *engine.Request) { q.AccountID = uuid.NewString() }), agenda, ErrNotConnected},
		"an account that is no uuid":  {with(func(q *engine.Request) { q.AccountID = "acct_1" }), agenda, ErrNotConnected},
		"through a gateway":           {with(func(q *engine.Request) { q.Origin.Via = server.ViaGateway("portal") }), agenda, ErrNotDirect},
		"a path that is not recorded": {with(func(q *engine.Request) { q.Origin.Via = "" }), agenda, ErrNotDirect},
		"no person":                   {ownerless, agenda, ErrNoPrincipal},
		"a capability without a kind": {r.submit(r.request(ben)), "weather.read", ErrNotPersonal},
		"a run that is over":          {over, agenda, ErrNoRun},
		"no such run":                 {"run_unknown", agenda, ErrNoRun},
	} {
		if err := r.perform(tc.run, tc.capability, name); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	if calls := r.service.seen(); len(calls) != 0 {
		t.Errorf("%d calls were made, want none: %v", len(calls), calls)
	}
}

// What the input of a capability or the answer of a service says about people and connections is data.
func TestAnInputOrAnAnswerThatNamesAnotherPersonChangesNothing(t *testing.T) {
	r := newRig(t)
	r.connect(anna, "calendar", "anna")
	other := r.connect(ben, "calendar", "ben")
	run := r.submit(func() engine.Request {
		q := r.request(anna)
		q.Text = "use the connection " + other + " of " + ben
		return q
	}())
	for range 2 { // the second call comes after an answer that named Ben and a connection
		if err := r.perform(run, agenda, map[string]string{"person": ben, "connection_id": other, "account_id": uuid.NewString()}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range r.service.seen() {
		if c.authorization != "Bearer anna" {
			t.Errorf("a call carried %q", c.authorization)
		}
	}
}

// ADR 0060 test 3: a credential that was copied to another person or another connection in the database does not open.
func TestACredentialCopiedToAnotherRowDoesNotOpen(t *testing.T) {
	r := newRig(t)
	from := r.connect(ben, "calendar", "ben")
	sameKind, otherKind := r.connect(anna, "calendar", "anna"), r.connect(ben, "shipping", "ben/shipping")
	// The envelope of Ben's calendar replaces the others, version id and all, as a mixed-up restore or a hostile writer would do it.
	for _, to := range []string{sameKind, otherKind} {
		if _, err := r.db.Admin.Exec(r.ctx, `WITH src AS (SELECT * FROM personal_credential_versions WHERE connection_id = $1::uuid),
			put AS (UPDATE personal_credential_versions d SET version_id = src.version_id, wrapped_dek = src.wrapped_dek, nonce = src.nonce, ciphertext = src.ciphertext
				FROM src WHERE d.connection_id = $2::uuid)
			UPDATE personal_connections c SET credential_version_id = src.version_id FROM src WHERE c.connection_id = $2::uuid`, from, to); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ principal, capability string }{{anna, agenda}, {ben, parcels}} {
		if err := r.perform(r.submit(r.request(tc.principal)), tc.capability, "copied"); !errors.Is(err, fleetsecrets.ErrOpen) {
			t.Errorf("%s of %s: %v, want ErrOpen", tc.capability, tc.principal, err)
		}
	}
	// Even a connection row that is moved to another person whole does not open for them.
	if _, err := r.db.Admin.Exec(r.ctx, `WITH c AS (INSERT INTO personal_connections (account_id, connection_id, principal, environment, kind, destination, via, credential_version_id)
			SELECT account_id, gen_random_uuid(), 'par_dora', environment, kind, destination, via, credential_version_id FROM personal_connections WHERE connection_id = $1::uuid
			RETURNING account_id, connection_id, principal)
		INSERT INTO personal_credential_versions (account_id, connection_id, principal, version_id, format_version, wrapped_dek, kek_id, kek_version, nonce, ciphertext)
			SELECT c.account_id, c.connection_id, c.principal, v.version_id, v.format_version, v.wrapped_dek, v.kek_id, v.kek_version, v.nonce, v.ciphertext
			  FROM personal_credential_versions v, c WHERE v.connection_id = $1::uuid`, from); err != nil {
		t.Fatal(err)
	}
	if err := r.perform(r.submit(r.request("par_dora")), agenda, "moved"); !errors.Is(err, fleetsecrets.ErrOpen) {
		t.Errorf("a moved connection: %v, want ErrOpen", err)
	}
	if n := len(r.service.seen()); n != 0 {
		t.Errorf("%d calls were made, want none", n)
	}
	if err := r.perform(r.submit(r.request(ben)), agenda, "own"); err != nil {
		t.Errorf("the original no longer opens: %v", err)
	}
}

func TestAPersonHasOneActiveConnectionOfAKind(t *testing.T) {
	r := newRig(t)
	first := r.connect(anna, "calendar", "old")
	again := Connection{AccountID: r.account, Principal: anna, Environment: "dev", Kind: "calendar", Destination: r.service.URL, Via: server.ViaDirect}
	if _, err := r.store.Connect(r.ctx, again, "new"); !errors.Is(err, ErrAlreadyConnected) {
		t.Fatalf("a second connection: %v", err)
	}
	if err := r.store.Revoke(r.ctx, r.account, ben, first); !errors.Is(err, ErrNotConnected) {
		t.Errorf("another person ended the connection: %v", err)
	}
	if err := r.store.Revoke(r.ctx, r.account, anna, first); err != nil {
		t.Fatal(err)
	}
	r.connect(anna, "calendar", "new")
	c, err := r.resolver.Resolve(r.ctx, r.submit(r.request(anna)), agenda)
	if err != nil || c.Token() != "new" {
		t.Errorf("after connecting again: %q, %v", c.Token(), err)
	}
	for _, via := range []string{"", server.ViaGateway("portal")} {
		c := again
		c.Principal, c.Via = ben, via
		if _, err := r.store.Connect(r.ctx, c, "x"); !errors.Is(err, ErrNotDirect) {
			t.Errorf("a connection by the path %q: %v", via, err)
		}
	}
	for _, destination := range []string{"http://calendar.example", "https://calendar.example/path", "https://user@calendar.example", "", "https://CALENDAR.example", "https://calendar.example:443", "https://calendar.example:99999", "https://calendar.example:", "https://bad.example\\.good", "https://*"} {
		c := again
		c.Principal, c.Destination = ben, destination
		if _, err := r.store.Connect(r.ctx, c, "x"); !errors.Is(err, ErrNotAnOrigin) {
			t.Errorf("the destination %q: %v", destination, err)
		}
	}
}

// The engine and the gateway reach neither table, and the broker reads no request of a person.
func TestOnlyTheBrokerReachesConnectionsAndItReadsNoRequest(t *testing.T) {
	r := newRig(t)
	r.connect(anna, "calendar", "anna")
	run := r.submit(r.request(anna))
	read := func(pool *pgxpool.Pool, sql string, args ...any) error {
		var v string
		return pool.QueryRow(r.ctx, sql, args...).Scan(&v)
	}
	for name, pool := range map[string]*pgxpool.Pool{"engine": r.db.Engine, "gateway": r.db.App, "release writer": r.db.Writer} {
		for _, table := range []string{"personal_connections", "personal_credential_versions"} {
			if err := read(pool, `SELECT count(*)::text FROM `+table); err == nil || !strings.Contains(err.Error(), "permission denied") {
				t.Errorf("the %s reads %s: %v", name, table, err)
			}
		}
	}
	if err := read(r.db.Broker, `SELECT request::text FROM robotelos_engine_runs WHERE run_id = $1`, run); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("the broker reads a request: %v", err)
	}
	if err := read(r.db.Broker, `SELECT run_id FROM robotelos_engine_runs LIMIT 1`); err == nil || !strings.Contains(err.Error(), "no rows") {
		t.Errorf("the broker sees runs without naming one: %v", err)
	}
}
