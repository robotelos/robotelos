//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package intakegrants_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/intakegrants"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretintake"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

type fixture struct {
	env                         *platformtest.Env
	svc                         *intakegrants.Service
	ring                        *signingkeys.Ring
	acct, other                 platformtest.Account
	owner, reporter, otherOwner core.Actor
	model, otherModel           models.Model
	fleet, otherFleet           platformtest.Fleet
	allocated                   atomic.Int32
}

func newFixture(t *testing.T, signer intakegrant.Signer) *fixture {
	t.Helper()
	env := platformtest.New(t)
	f := &fixture{env: env, ring: newRing(t)}
	if signer == nil {
		signer = f.ring
	}
	f.acct, f.other = env.NewAccount(), env.NewAccount()
	as := func(a platformtest.Account, u platformtest.User) core.Actor {
		return core.Actor{UserID: u.ID, AccountID: a.ID}
	}
	f.owner, f.otherOwner = as(f.acct, f.acct.Owner), as(f.other, f.other.Owner)
	f.reporter = as(f.acct, f.acct.NewMember("reporter"))
	msvc, err := models.New(env.App, nil)
	if err != nil {
		t.Fatal(err)
	}
	spec := models.Spec{Name: "gpt", Provider: "openai", ProviderModelID: "gpt-4.1", AuthStrategy: "api_key"}
	if f.model, err = msvc.Create(env.Ctx(), f.owner, spec); err != nil {
		t.Fatal(err)
	}
	if f.otherModel, err = msvc.Create(env.Ctx(), f.otherOwner, spec); err != nil {
		t.Fatal(err)
	}
	f.fleet = env.NewFleet("nonprod", f.acct)
	f.otherFleet = env.NewFleet("nonprod", f.other)
	f.svc, err = intakegrants.New(intakegrants.Config{
		Pool: env.App, Signer: signer, Kinds: []secretintake.Kind{models.CredentialKind{}},
		NewVersionID: func() string { f.allocated.Add(1); return uuid.NewString() },
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) request() intakegrants.Request {
	return intakegrants.Request{FleetID: f.fleet.ID, Environment: "dev", SecretRef: f.model.SecretRef}
}

func (f *fixture) verifier(t *testing.T, fleetID string) *intakegrant.Verifier {
	t.Helper()
	v, err := intakegrant.NewVerifier(func(context.Context) ([]byte, error) { return f.ring.JWKS(), nil }, fleetID)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *fixture) auditRows(accountID string) int64 {
	return f.env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'credential.grant.issue'`, accountID)
}

func TestAMemberWhoMayManageTheCredentialGetsAGrantBoundToTheirRequest(t *testing.T) {
	f := newFixture(t, nil)
	tok, err := f.svc.Issue(f.env.Ctx(), f.owner, f.request())
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.verifier(t, f.fleet.ID).Verify(f.env.Ctx(), tok.Value)
	if err != nil {
		t.Fatalf("the ring's own JWKS refuses the grant: %v", err)
	}
	if got.Account != f.acct.ID || got.Fleet != f.fleet.ID || got.Environment != "dev" || got.SecretRef != f.model.SecretRef ||
		got.Actor != f.owner.UserID || uuid.Validate(got.VersionID) != nil || got.JTI == "" {
		t.Errorf("claims = %+v", got)
	}
	if f.allocated.Load() != 1 {
		t.Errorf("%d version ids allocated for one grant, want 1", f.allocated.Load())
	}
	// The same grant means nothing at another fleet.
	if _, err := f.verifier(t, f.otherFleet.ID).Verify(f.env.Ctx(), tok.Value); !errors.Is(err, intakegrant.ErrInvalid) {
		t.Errorf("at another fleet: %v, want ErrInvalid", err)
	}

	// One audit entry: who asked, for what, the version and the fleet; never the token, the jti or a value.
	if n := f.auditRows(f.acct.ID); n != 1 {
		t.Fatalf("%d audit entries, want 1", n)
	}
	var actor, resourceType, resourceID, detail string
	if err := f.env.Admin.QueryRow(f.env.Ctx(), `SELECT actor_user_id::text, resource_type, resource_id, detail::text FROM audit_events
		WHERE account_id = $1 AND action = 'credential.grant.issue'`, f.acct.ID).Scan(&actor, &resourceType, &resourceID, &detail); err != nil {
		t.Fatal(err)
	}
	if actor != f.owner.UserID || resourceType != "credential" || resourceID != f.model.SecretRef {
		t.Errorf("audit: actor %s, %s %s", actor, resourceType, resourceID)
	}
	for _, want := range []string{got.VersionID, f.fleet.ID, "dev"} {
		if !strings.Contains(detail, want) {
			t.Errorf("audit detail %s lacks %s", detail, want)
		}
	}
	for _, secret := range []string{tok.Value, got.JTI, strings.Split(tok.Value, ".")[2]} {
		if n := f.env.Count(`SELECT count(*) FROM audit_events WHERE audit_events::text LIKE '%' || $1 || '%'`, secret); n != 0 {
			t.Errorf("the token or its jti is in %d audit rows", n)
		}
		if n := f.env.Count(`SELECT count(*) FROM outbox_events WHERE payload::text LIKE '%' || $1 || '%'`, secret); n != 0 {
			t.Errorf("the token or its jti is in %d outbox rows", n)
		}
	}
}

func TestEveryGrantAllocatesItsOwnVersionID(t *testing.T) {
	f := newFixture(t, nil)
	versions, jtis := map[string]bool{}, map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			tok, err := f.svc.Issue(f.env.Ctx(), f.owner, f.request())
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if versions[tok.Claims.VersionID] || jtis[tok.Claims.JTI] {
				t.Errorf("version %s or jti %s issued twice", tok.Claims.VersionID, tok.Claims.JTI)
			}
			versions[tok.Claims.VersionID], jtis[tok.Claims.JTI] = true, true
		})
	}
	wg.Wait()
	if len(versions) != 12 || f.auditRows(f.acct.ID) != 12 {
		t.Errorf("%d versions, %d audit entries, want 12 each", len(versions), f.auditRows(f.acct.ID))
	}
}

// Everything the person may not do is refused before an id exists: nothing is allocated, nothing is audited.
func TestADeniedRequestAllocatesNoVersionAndWritesNoAudit(t *testing.T) {
	f := newFixture(t, nil)
	disabled := f.env.NewFleet("nonprod", f.acct)
	f.env.Exec(`UPDATE fleets SET status = 'disabled' WHERE id = $1`, disabled.ID)

	cases := []struct {
		name  string
		actor core.Actor
		req   func(intakegrants.Request) intakegrants.Request
		want  error
	}{
		{"a reporter may not manage models", f.reporter, nil, core.ErrForbidden},
		{"a member of another account", core.Actor{UserID: f.otherOwner.UserID, AccountID: f.acct.ID}, nil, core.ErrForbidden},
		{"a reference of another account", f.owner, func(r intakegrants.Request) intakegrants.Request { r.SecretRef = f.otherModel.SecretRef; return r }, core.ErrNotFound},
		{"a reference of no kind", f.owner, func(r intakegrants.Request) intakegrants.Request { r.SecretRef = "secret://other/x"; return r }, core.ErrInvalid},
		{"a reference that is not a reference", f.owner, func(r intakegrants.Request) intakegrants.Request { r.SecretRef = "models/x"; return r }, core.ErrInvalid},
		{"a model that does not exist", f.owner, func(r intakegrants.Request) intakegrants.Request {
			r.SecretRef = models.SecretRefOf(uuid.NewString())
			return r
		}, core.ErrNotFound},
		{"a fleet that does not exist", f.owner, func(r intakegrants.Request) intakegrants.Request { r.FleetID = uuid.NewString(); return r }, core.ErrNotFound},
		{"a fleet that is not an id", f.owner, func(r intakegrants.Request) intakegrants.Request { r.FleetID = "prod"; return r }, core.ErrInvalid},
		{"a disabled fleet", f.owner, func(r intakegrants.Request) intakegrants.Request { r.FleetID = disabled.ID; return r }, core.ErrNotFound},
		{"an environment that does not exist", f.owner, func(r intakegrants.Request) intakegrants.Request { r.Environment = "qa"; return r }, core.ErrInvalid},
		{"an environment that is switched off", f.owner, func(r intakegrants.Request) intakegrants.Request { r.Environment = "stg"; return r }, core.ErrInvalid},
		{"no environment", f.owner, func(r intakegrants.Request) intakegrants.Request { r.Environment = ""; return r }, core.ErrInvalid},
	}
	for _, c := range cases {
		req := f.request()
		if c.req != nil {
			req = c.req(req)
		}
		tok, err := f.svc.Issue(f.env.Ctx(), c.actor, req)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
		if tok.Value != "" {
			t.Errorf("%s: a token came back with an error", c.name)
		}
	}
	if n := f.allocated.Load(); n != 0 {
		t.Errorf("%d version ids allocated for refused requests, want 0", n)
	}
	if n := f.auditRows(f.acct.ID) + f.auditRows(f.other.ID); n != 0 {
		t.Errorf("%d audit entries for refused requests, want 0", n)
	}
}

func TestAFleetGrantedToAnotherAccountOnlyIsRefused(t *testing.T) {
	f := newFixture(t, nil)
	req := f.request()
	req.FleetID = f.otherFleet.ID
	if _, err := f.svc.Issue(f.env.Ctx(), f.owner, req); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if f.allocated.Load() != 0 || f.auditRows(f.acct.ID) != 0 {
		t.Error("a refused request allocated an id or wrote an audit entry")
	}
}

func TestAnEnvironmentThatIsSwitchedOnIsAccepted(t *testing.T) {
	f := newFixture(t, nil)
	f.acct.EnableEnvironment("stg")
	req := f.request()
	req.Environment = "stg"
	if _, err := f.svc.Issue(f.env.Ctx(), f.owner, req); err != nil {
		t.Errorf("stg after it was switched on: %v", err)
	}
}

type failingSigner struct{ err error }

func (s failingSigner) Sign(any) (string, error) { return "", s.err }

// The commit is first, the signature second. When signing fails the person gets no token and the error says nothing of the
// claims or the key; the audit entry and the version id are already there, and nothing is spent or stored by it.
func TestASigningFailureAfterTheCommitReturnsNoTokenAndLeaksNothing(t *testing.T) {
	cause := errors.New("hsm said no for key QUJDREVGRw== ")
	f := newFixture(t, failingSigner{cause})
	tok, err := f.svc.Issue(f.env.Ctx(), f.owner, f.request())
	if !errors.Is(err, intakegrant.ErrSigning) {
		t.Fatalf("err = %v, want ErrSigning", err)
	}
	if tok.Value != "" {
		t.Error("a token came back with an error")
	}
	var detail string
	_ = f.env.Admin.QueryRow(f.env.Ctx(), `SELECT detail::text FROM audit_events WHERE action = 'credential.grant.issue' AND account_id = $1`, f.acct.ID).Scan(&detail)
	for _, leak := range []string{f.acct.ID, f.model.SecretRef, f.fleet.ID, f.owner.UserID, "QUJD", "dev", "eyJ"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("the error holds %q: %v", leak, err)
		}
	}
	if f.auditRows(f.acct.ID) != 1 || f.allocated.Load() != 1 {
		t.Errorf("audit entries %d, ids %d: the commit came first, so both exist", f.auditRows(f.acct.ID), f.allocated.Load())
	}
	if strings.Contains(detail, "QUJD") {
		t.Errorf("the audit holds key material: %s", detail)
	}
}

func TestACancelledContextIssuesNothing(t *testing.T) {
	f := newFixture(t, nil)
	ctx, cancel := context.WithCancel(f.env.Ctx())
	cancel()
	if tok, err := f.svc.Issue(ctx, f.owner, f.request()); err == nil || tok.Value != "" {
		t.Errorf("a cancelled request: %v", err)
	}
	if f.auditRows(f.acct.ID) != 0 {
		t.Error("a cancelled request wrote an audit entry")
	}
}

func TestNewValidatesItsConfiguration(t *testing.T) {
	f := newFixture(t, nil)
	good := intakegrants.Config{Pool: f.env.App, Signer: f.ring, Kinds: []secretintake.Kind{models.CredentialKind{}}}
	for name, mutate := range map[string]func(*intakegrants.Config){
		"no pool":   func(c *intakegrants.Config) { c.Pool = nil },
		"no signer": func(c *intakegrants.Config) { c.Signer = nil },
		"no kinds":  func(c *intakegrants.Config) { c.Kinds = nil },
	} {
		c := good
		mutate(&c)
		if _, err := intakegrants.New(c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := intakegrants.New(good); err != nil {
		t.Errorf("a good configuration: %v", err)
	}
}

// A grant for an environment is served only by a fleet of that environment's class, in both directions: a prod grant for a
// nonprod fleet and a dev or stg grant for a prod fleet are refused before an id exists.
func TestAGrantForAFleetOfAnotherClassIsRefusedInBothDirections(t *testing.T) {
	f := newFixture(t, nil)
	f.acct.EnableEnvironment("prod")
	f.acct.EnableEnvironment("stg")
	prodFleet := f.env.NewFleet("prod", f.acct)
	cases := []struct{ name, fleet, environment string }{
		{"a prod grant for a nonprod fleet", f.fleet.ID, "prod"},
		{"a dev grant for a prod fleet", prodFleet.ID, "dev"},
		{"a stg grant for a prod fleet", prodFleet.ID, "stg"},
	}
	for _, c := range cases {
		req := f.request()
		req.FleetID, req.Environment = c.fleet, c.environment
		tok, err := f.svc.Issue(f.env.Ctx(), f.owner, req)
		if err == nil || tok.Value != "" {
			t.Errorf("%s: accepted (err = %v)", c.name, err)
		}
	}
	if n := f.allocated.Load(); n != 0 {
		t.Errorf("%d version ids allocated for refused requests, want 0", n)
	}
	if n := f.auditRows(f.acct.ID); n != 0 {
		t.Errorf("%d audit entries for refused requests, want 0", n)
	}
	// The matching pairs still work.
	ok := f.request()
	ok.FleetID, ok.Environment = prodFleet.ID, "prod"
	if _, err := f.svc.Issue(f.env.Ctx(), f.owner, ok); err != nil {
		t.Errorf("a prod grant for a prod fleet: %v", err)
	}
	if _, err := f.svc.Issue(f.env.Ctx(), f.owner, f.request()); err != nil {
		t.Errorf("a dev grant for a nonprod fleet: %v", err)
	}
}

// An environment that is unknown is reported as such, even when the fleet does not exist either: the environment is
// checked first, so it never surfaces as a misleading missing fleet.
func TestAnUnknownEnvironmentIsNotReportedAsAMissingFleet(t *testing.T) {
	f := newFixture(t, nil)
	req := f.request()
	req.Environment = "qa"
	req.FleetID = uuid.NewString()
	if _, err := f.svc.Issue(f.env.Ctx(), f.owner, req); !errors.Is(err, core.ErrInvalid) || errors.Is(err, core.ErrNotFound) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}

func (f *fixture) signFailedRows(accountID string) int64 {
	return f.env.Count(`SELECT count(*) FROM audit_events WHERE account_id = $1 AND action = 'credential.grant.sign_failed'`, accountID)
}

// The issue entry is committed before the signer runs, so a failed signature gets an entry of its own: the log then says
// that the grant was recorded and never handed out.
func TestASigningFailureIsAuditedInItsOwnEntry(t *testing.T) {
	f := newFixture(t, failingSigner{errors.New("hsm said no")})
	if _, err := f.svc.Issue(f.env.Ctx(), f.owner, f.request()); !errors.Is(err, intakegrant.ErrSigning) {
		t.Fatalf("err = %v, want ErrSigning", err)
	}
	if n := f.signFailedRows(f.acct.ID); n != 1 {
		t.Fatalf("%d sign_failed entries, want 1", n)
	}
	var actor, resourceID, detail string
	if err := f.env.Admin.QueryRow(f.env.Ctx(), `SELECT actor_user_id::text, resource_id, detail::text FROM audit_events
		WHERE account_id = $1 AND action = 'credential.grant.sign_failed'`, f.acct.ID).Scan(&actor, &resourceID, &detail); err != nil {
		t.Fatal(err)
	}
	if actor != f.owner.UserID || resourceID != f.model.SecretRef || !strings.Contains(detail, f.fleet.ID) {
		t.Errorf("sign_failed entry: actor %s, resource %s, detail %s", actor, resourceID, detail)
	}
	if strings.Contains(detail, "hsm said no") {
		t.Errorf("the entry holds the signer's message: %s", detail)
	}
}

// When the entry of the failure cannot be written, the caller still sees the signing error, next to the write error.
func TestASigningErrorIsNeverHiddenByAFailedAuditWrite(t *testing.T) {
	var f *fixture
	f = newFixture(t, signerFunc(func() {
		f.env.Exec(`ALTER TABLE audit_events ADD CONSTRAINT no_sign_failed CHECK (action <> 'credential.grant.sign_failed')`)
	}))
	_, err := f.svc.Issue(f.env.Ctx(), f.owner, f.request())
	if !errors.Is(err, intakegrant.ErrSigning) {
		t.Fatalf("err = %v, want ErrSigning", err)
	}
	if !strings.Contains(err.Error(), "audit") {
		t.Errorf("the audit write error is not reported: %v", err)
	}
	if f.signFailedRows(f.acct.ID) != 0 {
		t.Error("an entry exists although the write was refused")
	}
}

type signerFunc func()

func (s signerFunc) Sign(any) (string, error) { s(); return "", errors.New("hsm said no") }

// countingSigner counts the calls and signs with the ring.
type countingSigner struct {
	ring  *signingkeys.Ring
	calls *atomic.Int32
}

func (s countingSigner) Sign(claims any) (string, error) {
	s.calls.Add(1)
	return s.ring.Sign(claims)
}

func (f *fixture) versionRows(accountID string) int64 {
	return f.env.Count(`SELECT count(*) FROM secret_versions WHERE account_id = $1`, accountID)
}

// An issued grant records the version for the fleet in the same transaction (plan-secrets-3b.md D3, v5): one row of
// secret_versions with the fleet, the environment, the reference and the version id of the signed grant.
func TestAnIssuedGrantRecordsTheVersionForTheFleet(t *testing.T) {
	f := newFixture(t, nil)
	tok, err := f.svc.Issue(f.env.Ctx(), f.owner, f.request())
	if err != nil {
		t.Fatal(err)
	}
	if n := f.env.Count(`SELECT count(*) FROM secret_versions WHERE account_id = $1 AND fleet_id = $2 AND environment = 'dev'
		AND secret_ref = $3 AND version_id = $4`, f.acct.ID, f.fleet.ID, f.model.SecretRef, tok.Claims.VersionID); n != 1 {
		t.Fatalf("%d grant records of the issued version, want 1", n)
	}
	if n := f.versionRows(f.acct.ID); n != 1 {
		t.Errorf("%d grant records in the account, want 1", n)
	}
}

// When the record cannot be written there is no grant: the transaction rolls back (no audit entry), the signer is never
// called, and no token comes back.
func TestAFailedRecordIssuesNoGrantAndNeverSigns(t *testing.T) {
	calls := &atomic.Int32{}
	ring := newRing(t)
	f := newFixture(t, countingSigner{ring: ring, calls: calls})
	f.env.Exec(`ALTER TABLE secret_versions ADD CONSTRAINT refuse_every_record CHECK (false) NOT VALID`)
	tok, err := f.svc.Issue(f.env.Ctx(), f.owner, f.request())
	if err == nil || tok.Value != "" {
		t.Fatalf("Issue = %v with a token %v, want an error and none", err, tok.Value != "")
	}
	if calls.Load() != 0 {
		t.Errorf("the signer was called %d times after a failed record", calls.Load())
	}
	if f.auditRows(f.acct.ID) != 0 || f.versionRows(f.acct.ID) != 0 {
		t.Errorf("audit %d, records %d after a failed record, want 0 and 0", f.auditRows(f.acct.ID), f.versionRows(f.acct.ID))
	}
}

// A refused request records nothing: a check that fails before the id, and a fleet of another account.
func TestARefusedRequestRecordsNoVersion(t *testing.T) {
	f := newFixture(t, nil)
	foreign := f.request()
	foreign.FleetID = f.otherFleet.ID
	noEnv := f.request()
	noEnv.Environment = "qa"
	for name, c := range map[string]struct {
		actor core.Actor
		req   intakegrants.Request
	}{
		"a fleet of another account": {f.owner, foreign},
		"a reporter":                 {f.reporter, f.request()},
		"an unknown environment":     {f.owner, noEnv},
	} {
		if _, err := f.svc.Issue(f.env.Ctx(), c.actor, c.req); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if n := f.versionRows(f.acct.ID) + f.versionRows(f.other.ID); n != 0 {
		t.Errorf("%d grant records after refused requests, want 0", n)
	}
}
