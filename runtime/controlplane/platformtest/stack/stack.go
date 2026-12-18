//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package stack wires the control plane services over one platformtest.Env, for tests that
// cross services: the reconciler, the fleet coordinator, end-to-end and load tests. It is
// the one place that imports every service, so the services' own tests stay independent.
package stack

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/metering/meteringtest"
	"github.com/robotelos/robotelos/runtime/controlplane/agents"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/fleetsync"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/audit"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/channels"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/credentialseal"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetevents"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/intakegrants"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/mcpservers"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/prompts"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/reconcile"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretintake"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secrets"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/secretstore"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/skills"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/voicecatalog"
	"github.com/robotelos/robotelos/runtime/controlplane/models"
	"github.com/robotelos/robotelos/runtime/controlplane/testfixtures"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

// Stack is every service of the control plane over one env.
type Stack struct {
	Env         *platformtest.Env
	Agents      *agents.Service
	Deploy      *deploy.Service
	Audit       *audit.Service
	FleetEvents *fleetevents.Service
	Reconciler  *reconcile.Worker
	Coordinator *fleetsync.Coordinator
	// The authoring services: models, the secret store behind their credentials (a file store under the test's
	// temporary directory, with a key generated for the test) and the intake that writes into it.
	Models  *models.Service
	Prompts *prompts.Service
	Skills  *skills.Service
	Secrets *secretstore.File
	Intake  *secretintake.Intake
	// SecretVersions revokes secret versions and reads their state; IntakeGrants signs the grants a fleet's intake takes,
	// with GrantKeys (a key generated for the test) and the issuer GrantIssuer, which is not the default one, so a test
	// that verifies a grant must name it as the fleet's intake does. GrantKeys.JWKS() is what the control plane publishes.
	SecretVersions *secrets.Service
	IntakeGrants   *intakegrants.Service
	GrantKeys      *signingkeys.Ring
	// Log, when set before ServeAPI, receives the logs of the Platform API; nil discards them.
	Log *slog.Logger
	// McpServers calls McpMock, a real MCP server with deterministic tools, over the real client; the egress policy of
	// the stack lets the control plane reach the loopback of the test, which production does not.
	McpServers   *mcpservers.Service
	TestFixtures *testfixtures.Service
	Channels     *channels.Service
	// VoiceCatalog syncs from VoiceProvider. Who is the platform administrator is set with SetPlatformAdmin.
	VoiceCatalog  *voicecatalog.Service
	VoiceProvider *VoiceProvider
	adminMu       sync.Mutex
	platformAdmin string
	McpMock       *httptest.Server
	// Usage is the usage service over the fake Meter; the platform administrator is the one SetPlatformAdmin names.
	Usage *usage.Service
	Meter *meteringtest.Meter
}

// New builds the stack.
func New(t testing.TB, opts ...platformtest.Option) *Stack {
	t.Helper()
	env := platformtest.New(t, opts...)
	return Wire(t, env)
}

// Wire builds the services over an existing env.
func Wire(t testing.TB, env *platformtest.Env) *Stack {
	t.Helper()
	as, err := agents.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := deploy.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	au, err := audit.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	fe, err := fleetevents.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	rw, err := reconcile.New(env.Control, reconcile.WithProgressDeadline(0))
	if err != nil {
		t.Fatal(err)
	}
	co, err := fleetsync.New(env.Control, env.Fleet)
	if err != nil {
		t.Fatal(err)
	}
	store := testSecrets(t)
	ms, err := models.New(env.App, store)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := prompts.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	sk, err := skills.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	mock := httptest.NewServer(mcpmock.Handler())
	t.Cleanup(mock.Close)
	policy, err := mcpclient.ParsePolicy(true, "localhost")
	if err != nil {
		t.Fatal(err)
	}
	mcps, err := mcpservers.New(env.App, store, mcpclient.New(policy, mcpclient.DefaultLimits()))
	if err != nil {
		t.Fatal(err)
	}
	tfs, err := testfixtures.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	chs, err := channels.New(env.App)
	if err != nil {
		t.Fatal(err)
	}
	voiceProvider := newVoiceProvider(t)
	s := &Stack{}
	vc, err := voicecatalog.New(env.App, env.Control, s.isPlatformAdmin, voiceProvider.URL())
	if err != nil {
		t.Fatal(err)
	}
	in, err := secretintake.New(secretintake.Config{Pool: env.App, Store: store, Kinds: []secretintake.Kind{models.CredentialKind{}, mcpservers.CredentialKind{}}, PublicURL: "https://robotelos.test"})
	if err != nil {
		t.Fatal(err)
	}
	meter := meteringtest.NewMeter()
	usageService, err := usage.NewService(env.App, env.Control, meter, s.isPlatformAdmin)
	if err != nil {
		t.Fatal(err)
	}
	credentialKinds := []secretintake.Kind{models.CredentialKind{}, mcpservers.CredentialKind{}}
	sv, err := secrets.New(env.App, models.CredentialKind{}, mcpservers.CredentialKind{})
	if err != nil {
		t.Fatal(err)
	}
	ring := grantKeys(t)
	ig, err := intakegrants.New(intakegrants.Config{Pool: env.App, Signer: ring, Kinds: credentialKinds, Grant: []intakegrant.Option{intakegrant.WithIssuer(GrantIssuer)}})
	if err != nil {
		t.Fatal(err)
	}
	*s = Stack{Usage: usageService, Meter: meter, SecretVersions: sv, IntakeGrants: ig, GrantKeys: ring, Env: env, VoiceCatalog: vc, VoiceProvider: voiceProvider, Agents: as, Deploy: ds, Audit: au, FleetEvents: fe, Reconciler: rw, Coordinator: co, Models: ms, Prompts: ps, Skills: sk, Secrets: store, Intake: in, McpServers: mcps, TestFixtures: tfs, Channels: chs, McpMock: mock}
	return s
}

// SetPlatformAdmin makes the user the platform administrator of the voice catalog.
func (s *Stack) SetPlatformAdmin(userID string) {
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	s.platformAdmin = userID
}

func (s *Stack) isPlatformAdmin(id string) bool {
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	return s.platformAdmin != "" && id == s.platformAdmin
}

// GrantIssuer is the issuer of the stack's intake grants. It is not intakegrant.DefaultIssuer on purpose: a fleet's
// intake accepts a grant only from the issuer it is configured with.
const GrantIssuer = "robotelos-stack-test"

// grantKeys is a signing key that exists for this test only.
func grantKeys(tb testing.TB) *signingkeys.Ring {
	tb.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	ring, err := signingkeys.New(key)
	if err != nil {
		tb.Fatal(err)
	}
	return ring
}

// testSecrets builds the development secret store over a key that exists for this test only.
func testSecrets(t testing.TB) *secretstore.File {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(key)), 0o600); err != nil {
		t.Fatal(err)
	}
	sealer, err := credentialseal.FromKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	store, err := secretstore.NewFile(t.TempDir(), sealer, "test")
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// Tenant is an account with its dependencies and one actor per role.
type Tenant struct {
	Account    platformtest.Account
	Deps       platformtest.Dependencies
	Owner      core.Actor
	Developer  core.Actor
	Maintainer core.Actor
	Reporter   core.Actor
}

// NewTenant creates an account with dependencies and members.
func (s *Stack) NewTenant() Tenant {
	acct := s.Env.NewAccount()
	actor := func(u platformtest.User) core.Actor { return core.Actor{UserID: u.ID, AccountID: acct.ID} }
	return Tenant{
		Account: acct, Deps: acct.NewDependencies(), Owner: actor(acct.Owner),
		Developer: actor(acct.NewMember("developer")), Maintainer: actor(acct.NewMember("maintainer")), Reporter: actor(acct.NewMember("reporter")),
	}
}

// Publish creates an agent and its first version.
func (s *Stack) Publish(t testing.TB, tn Tenant, name string) (agents.Agent, agents.Release) {
	t.Helper()
	ctx := s.Env.Ctx()
	a, d, err := s.Agents.CreateAgent(ctx, tn.Owner, agents.CreateAgent{Name: name, Spec: agents.Spec{
		ModelVersionID: tn.Deps.ModelVersionID, PromptVersionID: tn.Deps.PromptVersionID,
	}})
	if err != nil {
		t.Fatalf("CreateAgent %s: %v", name, err)
	}
	v, err := s.Agents.CreateRelease(ctx, tn.Owner, a.ID, d.Revision)
	if err != nil {
		t.Fatalf("CreateVersion %s: %v", name, err)
	}
	return a, v
}

// Republish edits the draft's temperature and creates the next version.
func (s *Stack) Republish(t testing.TB, tn Tenant, agentID string, temperature float64) agents.Release {
	t.Helper()
	ctx := s.Env.Ctx()
	d, err := s.Agents.GetDraft(ctx, tn.Owner, agentID)
	if err != nil {
		t.Fatal(err)
	}
	spec := d.Spec
	spec.Temperature = &temperature
	d, err = s.Agents.UpdateDraft(ctx, tn.Owner, agentID, d.Revision, spec)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Agents.CreateRelease(ctx, tn.Owner, agentID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
