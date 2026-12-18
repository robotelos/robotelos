//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/intakegrants"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/platformtest/fakes"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/reconcile"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/dataplane"
	"github.com/robotelos/robotelos/runtime/dataplane/fleetsecrets"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/secretrevoke"
)

// These tests run secret revocation end to end (issue 193): the real Platform API with the Secrets service, the real
// fleet coordinator over gRPC with its notifications, the reconciler's Run and a fleet agent's Run with the production
// defaults, the fleet's real intake role and the production revoker (secretrevoke.NewRevoker) over their own logins of
// a data database, and the robotelos binary for revoke and get. This package is the one exception of the architecture
// test that may import fleetsecrets and secretrevoke, and only in tests: it must open the fleet's store to show that a
// revoked version no longer opens, and it must give the agent the revoker production gives it.

// reconcileInterval is the reconciler role's default interval (ROBOTELOS_RECONCILE_INTERVAL unset).
const reconcileInterval = 2 * time.Second

// revocationRig is one account with a model, one nonprod fleet (dev and stg) with its data database, intake and agent,
// and the control plane's roles around them.
type revocationRig struct {
	s       *stack.Stack
	api     *stack.API
	tn      stack.Tenant
	fleet   platformtest.Fleet
	data    *platformtest.DataDB
	model   models.Model
	secrets controlplanev1.SecretsClient
	intake  string // the intake's URL
	engine  *fleetsecrets.Store
	logs    *syncBuffer
	cli     *cli
	coord   string // the coordinator's address
}

// syncBuffer collects the logs of every component of the rig.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p) //nolint:wrapcheck // a bytes.Buffer
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// listenHandler writes every record to the shared log and hands out the address the intake listens on.
type listenHandler struct {
	slog.Handler
	addr chan string
	once *sync.Once
}

func (h listenHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == "intake listening" {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "address" {
				h.once.Do(func() { h.addr <- a.Value.String() })
			}
			return true
		})
	}
	return h.Handler.Handle(ctx, r) //nolint:wrapcheck // passed on
}

func (h listenHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return listenHandler{Handler: h.Handler.WithAttrs(as), addr: h.addr, once: h.once}
}

func (h listenHandler) WithGroup(n string) slog.Handler {
	return listenHandler{Handler: h.Handler.WithGroup(n), addr: h.addr, once: h.once}
}

// revokerAdapter makes the production revoker the agent's fleet.SecretRevoker, as operator/app/fleetagent does.
type revokerAdapter struct{ r *secretrevoke.Revoker }

func (a revokerAdapter) Revoke(ctx context.Context, r fleet.SecretRevocation) error {
	return a.r.Revoke(ctx, secretrevoke.Revocation{AccountID: r.AccountID, Environment: r.Environment, SecretRef: r.SecretRef, VersionID: r.VersionID}) //nolint:wrapcheck // as it is
}

func newRevocationRig(t *testing.T) *revocationRig {
	t.Helper()
	logs := &syncBuffer{}
	text := slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})
	logger := slog.New(text)
	s := stack.New(t)
	s.Log = logger
	api := s.ServeAPI(t, "")
	tn := s.NewTenant()
	tn.Account.EnableEnvironment("stg")
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	model, err := s.Models.Create(ctx, tn.Owner, models.Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"})
	if err != nil {
		t.Fatal(err)
	}
	data := platformtest.NewDataDB(t)

	run, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	t.Cleanup(func() { cancel(); wg.Wait() })
	goRun := wg.Go

	// The control plane publishes its keys; the fleet's intake fetches them from there.
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(s.GrantKeys.JWKS()) }))
	t.Cleanup(jwks.Close)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "intake.key")
	if err := os.WriteFile(keyFile, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	kp, err := fleetsecrets.NewFileKeyProviderFromKey(key, "test")
	if err != nil {
		t.Fatal(err)
	}
	engine, err := fleetsecrets.NewStore(data.Engine, kp)
	if err != nil {
		t.Fatal(err)
	}

	// The fleet's intake role, as the data plane runs it.
	intakeEnv := map[string]string{
		dataplane.RolesVar: dataplane.RoleIntake, "ROBOTELOS_INTAKE_JWKS_URL": jwks.URL, "ROBOTELOS_INTAKE_FLEET_ID": fl.ID,
		"ROBOTELOS_INTAKE_FLEET_CLASS": "nonprod", "ROBOTELOS_INTAKE_DATABASE_URL": data.Login(platformtest.SecretIntakeRole),
		"ROBOTELOS_INTAKE_KEY_FILE": keyFile, "ROBOTELOS_INTAKE_ISSUER": stack.GrantIssuer, "ROBOTELOS_INTAKE_ADDR": "127.0.0.1:0",
		"ROBOTELOS_ENVIRONMENT": "test",
	}
	listen := listenHandler{Handler: text, addr: make(chan string, 1), once: &sync.Once{}}
	intakeDone := make(chan error, 1)
	goRun(func() {
		intakeDone <- dataplane.Run(run, func(k string) string { return intakeEnv[k] }, slog.New(listen))
	})
	var intakeAddr string
	select {
	case intakeAddr = <-listen.addr:
	case err := <-intakeDone:
		t.Fatalf("the intake ended before it listened: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("the intake did not listen")
	}

	// The coordinator as the fleets role runs it, with notifications; the reconciler as its role runs it.
	srv := startCoordinator(t, s, "127.0.0.1:0")
	if err := s.Coordinator.StartNotifications(run); err != nil {
		t.Fatal(err)
	}
	worker, err := reconcile.New(s.Env.Control, reconcile.WithLogger(logger))
	if err != nil {
		t.Fatal(err)
	}
	goRun(func() { _ = worker.Run(run, reconcileInterval) })

	// The fleet agent with the production defaults and the production revoker over its own login.
	control, err := fleet.Dial(fleet.DialOptions{Address: srv.addr, Credential: fl.Token})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	revokerPool, err := pgxpool.New(ctx, data.Login(platformtest.SecretRevokerRole))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(revokerPool.Close)
	if err := secretrevoke.CheckRole(ctx, revokerPool); err != nil {
		t.Fatal(err)
	}
	revoker, err := secretrevoke.NewRevoker(revokerPool)
	if err != nil {
		t.Fatal(err)
	}
	cache, err := fleet.NewFileCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	agent, err := fleet.New(control, fakes.NewRuntime(), nil, cache, fleet.Options{Logger: logger, SecretRevoker: revokerAdapter{revoker}})
	if err != nil {
		t.Fatal(err)
	}
	goRun(func() { _ = agent.Run(run) })

	conn, err := grpc.NewClient(api.Addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &revocationRig{
		s: s, api: api, tn: tn, fleet: fl, data: data, model: model, secrets: controlplanev1.NewSecretsClient(conn),
		intake: "http://" + intakeAddr + dataplane.IntakePath, engine: engine, logs: logs, coord: srv.addr,
	}
}

// as is a call context of the user.
func as(userID string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+stack.Token(userID))
}

func (r *revocationRig) modelID() string {
	return strings.TrimPrefix(r.model.SecretRef, models.SecretRefPrefix)
}

// storeKey is the secret's id in the fleet's store ("kind/id").
func (r *revocationRig) storeKey(t *testing.T) string {
	t.Helper()
	k, err := secretrevoke.StoreKey(r.model.SecretRef)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// grant issues an intake grant for the environment through the Platform API and hands the value to the fleet's intake
// with it. It returns the version id.
func (r *revocationRig) grant(t *testing.T, environment string, value []byte) (versionID, token string) {
	t.Helper()
	g, err := r.secrets.IssueSecretIntakeGrant(as(r.tn.Owner.UserID), &controlplanev1.IssueSecretIntakeGrantRequest{
		AccountId: r.tn.Account.ID, FleetId: r.fleet.ID, Environment: environment, SecretRef: r.model.SecretRef,
	})
	if err != nil {
		t.Fatalf("issue a grant for %s: %v", environment, err)
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, r.intake, bytes.NewReader(value))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+g.GetToken())
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("the intake took the value for %s with status %d", environment, resp.StatusCode)
	}
	return g.GetVersionId(), g.GetToken()
}

func (r *revocationRig) binding(t *testing.T, environment, versionID string) fleetsecrets.Binding {
	t.Helper()
	return fleetsecrets.Binding{AccountID: r.tn.Account.ID, Environment: environment, SecretID: r.storeKey(t), VersionID: versionID}
}

// state reads the state of one version through the Platform API.
func (r *revocationRig) state(t *testing.T, versionID string) string {
	t.Helper()
	got, err := r.secrets.GetSecret(as(r.tn.Owner.UserID), &controlplanev1.GetSecretRequest{AccountId: r.tn.Account.ID, Id: r.modelID()})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got.GetVersions() {
		if v.GetVersionId() == versionID {
			return strings.TrimPrefix(v.GetState().String(), "SECRET_VERSION_STATE_")
		}
	}
	return ""
}

// waitRevoked waits, with a deadline, until the control plane says the version is REVOKED: every fleet that holds it
// reported it APPLIED.
func (r *revocationRig) waitRevoked(t *testing.T, versionID string, deadline time.Duration) time.Duration {
	t.Helper()
	start := time.Now()
	waitFor(t, deadline, func() bool { return r.state(t, versionID) == "REVOKED" })
	return time.Since(start)
}

// cliAs runs the robotelos binary as a user of the rig's account.
func (r *revocationRig) cliAs(t *testing.T, userID, account string, args ...string) (string, error) {
	t.Helper()
	if r.cli == nil {
		r.cli = newCLI(t, r.api, r.tn.Account.ID, r.tn.Developer.UserID, r.tn.Maintainer.UserID)
	}
	out, err := r.cli.exec(userID, append(append([]string{"--context", "dev"}, args...), "--account", account)...)
	t.Logf("$ robotelos %s\n%s", strings.Join(args, " "), strings.TrimRight(out, "\n"))
	return out, err
}

// tableState is the state the `get secret` table shows for a version in an environment.
func tableState(out, versionID, environment string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if f := strings.Fields(line); len(f) == 3 && f[0] == versionID && f[1] == environment {
			return f[2]
		}
	}
	return ""
}

func (r *revocationRig) count(sql string, args ...any) int64 { return r.s.Env.Count(sql, args...) }

func marker(t *testing.T, label string) []byte {
	t.Helper()
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return []byte("e2e-marker-" + label + "-" + hex.EncodeToString(b[:]))
}

// J1: a version revoked through the CLI stops opening on the fleet; the other environment and a newer version stay usable;
// a repeat changes nothing; the stored row and its ciphertext remain.
func TestARevokedSecretVersionNoLongerOpensOnTheFleetAndTheRestStaysUsable(t *testing.T) {
	r := newRevocationRig(t)
	ctx := r.s.Env.Ctx()
	acct := r.tn.Account.ID
	devValue, stgValue, newerValue := marker(t, "dev"), marker(t, "stg"), marker(t, "newer")
	dev, _ := r.grant(t, "dev", devValue)
	stg, _ := r.grant(t, "stg", stgValue)
	newer, _ := r.grant(t, "dev", newerValue)
	for _, c := range []struct {
		env, version string
		want         []byte
	}{{"dev", dev, devValue}, {"stg", stg, stgValue}, {"dev", newer, newerValue}} {
		if got, err := r.engine.Open(ctx, r.binding(t, c.env, c.version)); err != nil || !bytes.Equal(got, c.want) {
			t.Fatalf("before the revocation %s/%s does not open: %v", c.env, c.version, err)
		}
	}

	out, err := r.cliAs(t, r.tn.Owner.UserID, acct, "revoke", "secret", r.modelID(), dev)
	if err != nil {
		t.Fatalf("revoke secret: %v", err)
	}
	if !strings.Contains(out, dev) || !strings.Contains(out, "(dev)") {
		t.Fatalf("revoke secret printed %q; want the version and its environment", out)
	}
	r.waitRevoked(t, dev, 30*time.Second)

	out, err = r.cliAs(t, r.tn.Owner.UserID, acct, "get", "secret", r.modelID())
	if err != nil {
		t.Fatalf("get secret: %v", err)
	}
	for _, c := range []struct{ version, env, want string }{{dev, "dev", "REVOKED"}, {stg, "stg", "GRANTED"}, {newer, "dev", "GRANTED"}} {
		if got := tableState(out, c.version, c.env); got != c.want {
			t.Errorf("get secret shows %s/%s as %q, want %s", c.env, c.version, got, c.want)
		}
	}
	if got, err := r.engine.Open(ctx, r.binding(t, "dev", dev)); !errors.Is(err, fleetsecrets.ErrRevoked) || got != nil {
		t.Fatalf("the revoked version opens on the fleet: value %d bytes, err %v; want ErrRevoked and no value", len(got), err)
	}
	if got, err := r.engine.Open(ctx, r.binding(t, "stg", stg)); err != nil || !bytes.Equal(got, stgValue) {
		t.Errorf("the other environment no longer opens: %v", err)
	}
	if got, err := r.engine.Open(ctx, r.binding(t, "dev", newer)); err != nil || !bytes.Equal(got, newerValue) {
		t.Errorf("the newer version no longer opens: %v", err)
	}

	// A second revoke succeeds and changes nothing, on either side.
	revocations := r.count(`SELECT count(*) FROM secret_revocations WHERE account_id = $1`, acct)
	audits := r.count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'secret.revoke'`, acct)
	events := r.count(`SELECT count(*) FROM outbox_events WHERE account_id = $1 AND event_type = 'secret.revoked'`, acct)
	fleetRevocations := r.data.SecretRevocations(acct)
	if revocations != 1 || audits != 1 || events != 1 || fleetRevocations != 1 {
		t.Fatalf("after one revoke: %d revocations, %d audit entries, %d events, %d on the fleet; want 1 each", revocations, audits, events, fleetRevocations)
	}
	out, err = r.cliAs(t, r.tn.Owner.UserID, acct, "revoke", "secret", r.modelID(), dev)
	if err != nil || !strings.Contains(out, "REVOKED") {
		t.Fatalf("a second revoke: %v, %q; want success that shows REVOKED", err, out)
	}
	if n := r.count(`SELECT count(*) FROM secret_revocations WHERE account_id = $1`, acct); n != revocations {
		t.Errorf("a second revoke changed the revocations: %d", n)
	}
	if n := r.count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'secret.revoke'`, acct); n != audits {
		t.Errorf("a second revoke wrote an audit entry: %d", n)
	}
	if n := r.count(`SELECT count(*) FROM outbox_events WHERE account_id = $1 AND event_type = 'secret.revoked'`, acct); n != events {
		t.Errorf("a second revoke wrote an event: %d", n)
	}
	if n := r.data.SecretRevocations(acct); n != fleetRevocations {
		t.Errorf("a second revoke changed the fleet's revocations: %d", n)
	}
	if got := r.state(t, dev); got != "REVOKED" {
		t.Errorf("after a second revoke the state is %s", got)
	}
	// The version's row and its ciphertext remain: a revocation never deletes.
	r.data.RequireSecretVersionKept(acct, "dev", r.storeKey(t), dev)
}

// J2: the value never appears in the revoke request, its response, the logs of any component or the audit record.
func TestTheRevokeCarriesNoValue(t *testing.T) {
	r := newRevocationRig(t)
	acct := r.tn.Account.ID
	value := marker(t, "value")
	version, token := r.grant(t, "dev", value)
	if got, err := r.engine.Open(r.s.Env.Ctx(), r.binding(t, "dev", version)); err != nil || !bytes.Equal(got, value) {
		t.Fatalf("the marker is not the stored value: %v", err)
	}
	req := &controlplanev1.RevokeSecretVersionRequest{AccountId: acct, Id: r.modelID(), VersionId: version}
	reqJSON, err := protojson.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.cliAs(t, r.tn.Owner.UserID, acct, "revoke", "secret", r.modelID(), version, "-o", "json")
	if err != nil {
		t.Fatalf("revoke secret: %v", err)
	}
	if !strings.Contains(out, version) {
		t.Fatalf("the JSON response %q does not name the version", out)
	}
	r.waitRevoked(t, version, 30*time.Second)
	audit := platformtest.Value[string](r.s.Env, `SELECT COALESCE(string_agg(a::text, E'\n'), '') FROM audit_events a WHERE account_id = $1`, acct)
	if !strings.Contains(audit, "secret.revoke") {
		t.Fatalf("no audit record of the revocation in %q", audit)
	}
	events := platformtest.Value[string](r.s.Env, `SELECT COALESCE(string_agg(o::text, E'\n'), '') FROM outbox_events o WHERE account_id = $1`, acct)
	logs := r.logs.String()
	if logs == "" {
		t.Fatal("no component logged anything: the log check would prove nothing")
	}
	for name, text := range map[string]string{"request": string(reqJSON) + " " + req.String(), "response": out, "logs": logs, "audit record": audit, "outbox": events} {
		if strings.Contains(text, string(value)) {
			t.Errorf("the %s holds the value", name)
		}
		if strings.Contains(text, token) {
			t.Errorf("the %s holds the grant", name)
		}
	}
}

// J3, through the CLI: a foreign account finds nothing and changes nothing, a member without the manage permission is
// refused with nothing written, an unknown version is refused.
func TestTheCLIRevokeRefusesWhatItMayNotRevoke(t *testing.T) {
	s := stack.New(t)
	api := s.ServeAPI(t, "")
	tn, other := s.NewTenant(), s.NewTenant()
	fl := s.Env.NewFleet("nonprod", tn.Account)
	ctx := s.Env.Ctx()
	model, err := s.Models.Create(ctx, tn.Owner, models.Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.IntakeGrants.Issue(ctx, tn.Owner, intakegrants.Request{FleetID: fl.ID, Environment: "dev", SecretRef: model.SecretRef})
	if err != nil {
		t.Fatal(err)
	}
	version := versionOf(t, s, tn, model.SecretRef)
	r := &revocationRig{s: s, api: api, tn: tn, model: model}
	id := r.modelID()
	written := func() int64 {
		return s.Env.Count(`SELECT count(*) FROM secret_revocations WHERE version_id = $1`, version) +
			s.Env.Count(`SELECT count(*) FROM audit_events WHERE action = 'secret.revoke'`) +
			s.Env.Count(`SELECT count(*) FROM outbox_events WHERE event_type = 'secret.revoked'`)
	}
	refused := func(what, userID, account, versionID, want string) {
		t.Helper()
		out, err := r.cliAs(t, userID, account, "revoke", "secret", id, versionID)
		if err == nil || !strings.Contains(strings.ToLower(out), want) {
			t.Errorf("%s: err %v, output %q; want a failure that says %q", what, err, out, want)
		}
		if n := written(); n != 0 {
			t.Errorf("%s wrote %d rows", what, n)
		}
	}
	refused("an owner of another account", other.Owner.UserID, other.Account.ID, version, "not found")
	refused("a reporter", tn.Reporter.UserID, tn.Account.ID, version, "permission")
	refused("an unknown version", tn.Owner.UserID, tn.Account.ID, "00000000-0000-4000-8000-000000000001", "not found")
	if got, err := s.SecretVersions.Get(ctx, tn.Owner, id); err != nil || len(got.Versions) != 1 || got.Versions[0].State != "GRANTED" {
		t.Errorf("after the refusals: %+v, %v; want the version GRANTED", got, err)
	}
}

// versionOf reads the version id of the only grant record of the reference.
func versionOf(t *testing.T, s *stack.Stack, tn stack.Tenant, ref string) string {
	t.Helper()
	got, err := s.SecretVersions.Get(s.Env.Ctx(), tn.Owner, strings.TrimPrefix(ref, models.SecretRefPrefix))
	if err != nil || len(got.Versions) != 1 {
		t.Fatalf("the versions of %s: %+v, %v", ref, got, err)
	}
	return got.Versions[0].VersionID
}

// J4: how long a revocation takes from the revoke call to REVOKED, with the production defaults over gRPC, and how large
// a fleet's snapshot is with N revocations. Opt-in (ROBOTELOS_LOAD=1); it asserts only a generous bound. Runs:
// ROBOTELOS_SECRET_RUNS (default 10).
func TestLoadSecretRevocationPropagation(t *testing.T) {
	if os.Getenv("ROBOTELOS_LOAD") != "1" {
		t.Skip("set ROBOTELOS_LOAD=1 to measure the propagation of a secret revocation")
	}
	r := newRevocationRig(t)
	ctx := r.s.Env.Ctx()
	runs := intEnv("ROBOTELOS_SECRET_RUNS", 10)
	var took []time.Duration
	for range runs {
		version, _ := r.grant(t, "dev", marker(t, "load"))
		if _, err := r.secrets.RevokeSecretVersion(as(r.tn.Owner.UserID), &controlplanev1.RevokeSecretVersionRequest{AccountId: r.tn.Account.ID, Id: r.modelID(), VersionId: version}); err != nil {
			t.Fatal(err)
		}
		d := r.waitRevoked(t, version, 2*time.Minute)
		if _, err := r.engine.Open(ctx, r.binding(t, "dev", version)); !errors.Is(err, fleetsecrets.ErrRevoked) {
			t.Fatalf("REVOKED, but the version opens: %v", err)
		}
		took = append(took, d)
	}
	slices.Sort(took)
	median, maximum := took[len(took)/2], took[len(took)-1]
	if len(took)%2 == 0 {
		median = (took[len(took)/2-1] + took[len(took)/2]) / 2
	}
	host, _ := os.Hostname()
	t.Logf("secret revocation propagation (revoke call to REVOKED, production defaults over gRPC): host %s, %s/%s, %d CPUs, %d runs, median %v, max %v",
		host, runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runs, median.Round(time.Millisecond), maximum.Round(time.Millisecond))
	if maximum > time.Minute {
		t.Errorf("a revocation took %v to reach REVOKED; the generous bound is 1 min", maximum)
	}

	// The snapshot of a fleet with N revocations, as the coordinator sends it over gRPC.
	for _, n := range []int{0, 1, 10, 100, 1000} {
		tn := r.s.NewTenant()
		fl := r.s.Env.NewFleet("nonprod", tn.Account)
		model, err := r.s.Models.Create(ctx, tn.Owner, models.Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"})
		if err != nil {
			t.Fatal(err)
		}
		for range n {
			if _, err := r.s.IntakeGrants.Issue(ctx, tn.Owner, intakegrants.Request{FleetID: fl.ID, Environment: "dev", SecretRef: model.SecretRef}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := r.s.SecretVersions.Get(ctx, tn.Owner, strings.TrimPrefix(model.SecretRef, models.SecretRefPrefix))
		if n > 0 && (err != nil || len(got.Versions) != n) {
			t.Fatalf("%d versions, %v", len(got.Versions), err)
		}
		for _, v := range got.Versions {
			if _, err := r.s.SecretVersions.Revoke(ctx, core.Actor{UserID: tn.Owner.UserID, AccountID: tn.Account.ID}, strings.TrimPrefix(model.SecretRef, models.SecretRefPrefix), v.VersionID); err != nil {
				t.Fatal(err)
			}
		}
		client, closer, err := fleet.DialClient(fleet.DialOptions{Address: r.coord, Credential: fl.Token})
		if err != nil {
			t.Fatal(err)
		}
		snap, err := client.GetSnapshot(ctx, &fleetv1.GetSnapshotRequest{SupportsSecretRevocations: true})
		_ = closer.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.GetSecretRevocations()) != n {
			t.Fatalf("the snapshot holds %d revocations, want %d", len(snap.GetSecretRevocations()), n)
		}
		t.Logf("snapshot with %d revocations: %d bytes", n, proto.Size(snap))
	}
}
