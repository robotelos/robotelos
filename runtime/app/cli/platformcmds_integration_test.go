//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"
	"golang.org/x/oauth2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/apiserver"
	"github.com/robotelos/robotelos/runtime/controlplane/bearerauth"
	"github.com/robotelos/robotelos/runtime/controlplane/fleets"
	"github.com/robotelos/robotelos/runtime/controlplane/platformapi"
	"github.com/robotelos/robotelos/runtime/controlplane/platformtest/stack"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
)

// integrationIDP is the identity provider of this test binary: the harness server authenticates with the real bearer
// authenticator against it, and every test caller presents a token it signed for the user the test acts as.
var integrationIDP *testIdentityProvider

func TestMain(m *testing.M) {
	idp, stop, err := startTestIdentityProvider()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	integrationIDP = idp
	code := stack.Run(m)
	stop()
	os.Exit(code)
}

const cliPlatformAdmin = "00000000-0000-0000-0000-00000000ad01"

type bearerCreds struct{ user string }

func (b bearerCreds) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + integrationIDP.tokenFor(b.user)}, nil
}
func (bearerCreds) RequireTransportSecurity() bool { return false }

// cliHarness runs real CLI commands against a real server on a real database.
type cliHarness struct {
	t    *testing.T
	addr string
	s    *stack.Stack
	// web is the address of the credential intake, once a test starts one; env is what the commands read from the environment.
	web    string
	active *activeAccount
	env    map[string]string
}

func newCLIHarness(t *testing.T) *cliHarness {
	t.Helper()
	return newCLIHarnessLogging(t, nil)
}

// newCLIHarnessLogging is newCLIHarness with the logs of the server written to logger; nil keeps the defaults.
func newCLIHarnessLogging(t *testing.T, logger *slog.Logger) *cliHarness {
	t.Helper()
	s := stack.New(t)
	fleetSvc, err := fleets.New(s.Env.Control, func(id string) bool { return id == cliPlatformAdmin })
	if err != nil {
		t.Fatal(err)
	}
	authenticate := integrationIDP.authenticator.AuthFunc()
	accounts := &activeAccount{byUser: map[string]string{}}
	serverLog := logger
	if serverLog == nil {
		serverLog = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	server := apiserver.New(authenticate, accounts, serverLog)
	platformapi.Services{Agents: s.Agents, Deploy: s.Deploy, Audit: s.Audit, Fleets: fleetSvc, Models: s.Models, Prompts: s.Prompts, Skills: s.Skills, McpServers: s.McpServers, TestFixtures: s.TestFixtures, CredentialLinks: s.Intake, Secrets: s.SecretVersions, IntakeGrants: s.IntakeGrants, Logger: logger}.Register(server)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	return &cliHarness{t: t, addr: listener.Addr().String(), s: s, env: map[string]string{}, active: accounts}
}

// activeAccount answers GetCurrentUser so commands can default to the user's active account.
type activeAccount struct {
	controlplanev1.UnimplementedAccountsServer
	byUser map[string]string
}

func (a *activeAccount) GetCurrentUser(ctx context.Context, _ *controlplanev1.GetCurrentUserRequest) (*controlplanev1.CurrentUser, error) {
	p, _ := bearerauth.CallerFromContext(ctx)
	return &controlplanev1.CurrentUser{UserId: p.UserID, ActiveAccountId: a.byUser[p.UserID]}, nil
}

// run executes one CLI command line as a user and returns what it printed.
func (h *cliHarness) run(user, line string) (string, error) {
	h.t.Helper()
	return h.runArgs(user, strings.Fields(line)...)
}

// runArgs is run for arguments that contain spaces.
func (h *cliHarness) runArgs(user string, args ...string) (string, error) {
	h.t.Helper()
	return h.runArgsIn(user, nil, args...)
}

// runArgsIn is runArgs with standard input.
func (h *cliHarness) runArgsIn(user string, stdin io.Reader, args ...string) (string, error) {
	h.t.Helper()
	command, rest, ok := findPlatformCommand(args)
	if !ok {
		h.t.Fatalf("no command matches %q", args)
	}
	invoke, err := buildPlatformForTestIn(command, rest, stdin)
	if err != nil {
		return "", err
	}
	conn, err := grpc.NewClient(h.addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithPerRPCCredentials(bearerCreds{user}))
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	clients := platformClients{
		Accounts: controlplanev1.NewAccountsClient(conn), Agents: controlplanev1.NewAgentsClient(conn),
		Deployments: controlplanev1.NewDeploymentsClient(conn), Rollouts: controlplanev1.NewAgentRolloutsClient(conn), Permissions: controlplanev1.NewPermissionsClient(conn), Audit: controlplanev1.NewAuditClient(conn), Promotions: controlplanev1.NewPromotionsClient(conn), Fleets: controlplanev1.NewFleetsClient(conn),
		Models: controlplanev1.NewModelsClient(conn), Prompts: controlplanev1.NewPromptsClient(conn), Skills: controlplanev1.NewSkillsClient(conn), McpServers: controlplanev1.NewMcpServersClient(conn), Personas: controlplanev1.NewPersonasClient(conn), MockUsers: controlplanev1.NewMockUsersClient(conn), Channels: controlplanev1.NewChannelsClient(conn), Voices: controlplanev1.NewVoiceCatalogClient(conn), Secrets: controlplanev1.NewSecretsClient(conn), Getenv: func(k string) string { return h.env[k] },
	}
	if h.web != "" {
		clients.Intake = newIntakeClient(&session{
			resolved: cliconfig.Resolved{Name: "test", API: h.addr, Web: h.web},
			source:   oauth2.StaticTokenSource(&oauth2.Token{AccessToken: integrationIDP.tokenFor(user), TokenType: "Bearer"}),
		})
	}
	var out bytes.Buffer
	if err := invoke(h.s.Env.Ctx(), clients, &out); err != nil {
		return out.String(), apiError(err)
	}
	return out.String(), nil
}

// resource writes a resource file and returns its path.
func resource(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("apiVersion: robotelos.io/v1\n"+body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTheWholeLifecycleFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct := tn.Account.ID
	dev, maint := tn.Developer.UserID, tn.Maintainer.UserID
	must := func(user, line string) string {
		t.Helper()
		out, err := h.run(user, line)
		if err != nil {
			t.Fatalf("robotelos %s: %v\n%s", line, err, out)
		}
		return out
	}
	agent := resource(t, "agent.yaml", "kind: Agent\nmetadata:\n  name: support\n  description: first line\nspec:\n  model: "+tn.Deps.ModelVersionID+
		"\n  prompt: "+tn.Deps.PromptVersionID+"\n  skills: ["+tn.Deps.SkillVersionID+"]\n")
	version := resource(t, "version.yaml", "kind: AgentRelease\nmetadata:\n  agent: support\n")
	rollout := func(env, generation, spec string) string {
		meta := "  agent: support\n  environment: " + env + "\n"
		if generation != "" {
			meta += "  generation: " + generation + "\n"
		}
		return resource(t, "rollout-"+env+".yaml", "kind: AgentRollout\nmetadata:\n"+meta+"spec:\n"+spec)
	}

	// apply is declarative and idempotent; an agent file never publishes a version on its own.
	if out := must(dev, "apply -f "+agent+" --account "+acct); !strings.Contains(out, "agent/support created") {
		t.Fatalf("first apply: %q", out)
	}
	if out := must(dev, "apply -f "+agent+" --account "+acct); !strings.Contains(out, "agent/support unchanged") {
		t.Fatalf("second apply: %q", out)
	}
	if out := must(dev, "get releases support --account "+acct); strings.Contains(out, "sha256:") {
		t.Fatalf("applying an agent published a version: %q", out)
	}
	if out := must(dev, "apply -f "+version+" --account "+acct); !strings.Contains(out, "agentrelease/support version 1") || !strings.Contains(out, "sha256:") {
		t.Fatalf("apply a version: %q", out)
	}
	if out := must(dev, "apply -f "+version+" --account "+acct); !strings.Contains(out, "unchanged") {
		t.Fatalf("applying the same version again: %q", out)
	}

	// A rollout is applied by name; the same file again changes nothing.
	r1 := rollout("dev", "", "  version: 1\n")
	if out := must(dev, "apply -f "+r1+" --account "+acct); !strings.Contains(out, "agentrollout/support/dev generation 1") || !strings.Contains(out, "changed") {
		t.Fatalf("apply a rollout: %q", out)
	}
	if out := must(dev, "apply -f "+r1+" --account "+acct); !strings.Contains(out, "generation 1") || !strings.Contains(out, "unchanged") {
		t.Fatalf("apply the same rollout again: %q", out)
	}
	if out := must(dev, "get rollout support/dev --account "+acct); !strings.Contains(out, "version: 1") || !strings.Contains(out, "phase: Accepted") || !strings.Contains(out, "generation: 1") {
		t.Fatalf("get rollout: %q", out)
	}
	if _, err := h.run(dev, "apply -f "+rollout("dev", "7", "  version: 1\n")+" --account "+acct); err == nil || !strings.Contains(err.Error(), "Aborted") {
		t.Fatalf("a stale generation = %v", err)
	}
	if _, err := h.run(dev, "apply -f "+rollout("prod", "", "  version: 1\n")+" --account "+acct); err == nil || !strings.Contains(err.Error(), "FailedPrecondition") {
		t.Fatalf("a direct production rollout = %v", err)
	}

	// Promotion: evidence is a resource, the request is derived from applying the production rollout, and the decision is a verb by someone else.
	eval := resource(t, "eval.yaml", "kind: Evaluation\nspec:\n  agent: support\n  version: 1\n  environment: dev\n  name: smoke\n  passed: true\n")
	must(dev, "apply -f "+eval+" --account "+acct)
	// Applying a production rollout asks for a promotion; nothing changes until someone approves it.
	out := must(dev, "apply -f "+rollout("prod", "", "  version: 1\n")+" --account "+acct)
	if !strings.Contains(out, "generation 0 unchanged") || !strings.Contains(out, "awaiting_approval") {
		t.Fatalf("apply a production rollout: %q", out)
	}
	if out := must(dev, "apply -f "+rollout("prod", "", "  version: 1\n")+" --account "+acct); !strings.Contains(out, "awaiting_approval") {
		t.Fatalf("applying it again: %q", out)
	}
	id := strings.Fields(strings.SplitN(out, "promotion/", 2)[1])[0]
	if _, err := h.run(dev, "approve promotion "+id+" --account "+acct); err == nil || !strings.Contains(err.Error(), "PermissionDenied") {
		t.Fatalf("approval by a developer = %v", err)
	}
	if out := must(maint, "approve promotion "+id+" --comment ok --account "+acct); !strings.Contains(out, "applying") {
		t.Fatalf("approve: %q", out)
	}
	if out := must(dev, "get revisions support/prod --account "+acct); !strings.Contains(out, "promotion") {
		t.Fatalf("prod revisions: %q", out)
	}
	if out := must(dev, "get promotion "+id+" --account "+acct); !strings.Contains(out, "applying") {
		t.Fatalf("get promotion: %q", out)
	}

	// Rolling back and stopping are edits of the same resource.
	if out := must(maint, "apply -f "+rollout("dev", "1", "  version: 1\n  revoked: true\n")+" --account "+acct); !strings.Contains(out, "generation 2") {
		t.Fatalf("stopping the rollout: %q", out)
	}
	if out := must(dev, "get rollout support/dev --account "+acct); !strings.Contains(out, "state: REVOKED") {
		t.Fatalf("get a stopped rollout: %q", out)
	}
	if out := must(dev, "get rollout support/dev --account "+acct); !strings.Contains(out, "version: 1 (revoked)") {
		t.Fatalf("a stopped rollout shows its version and the revoked flag: %q", out)
	}
	// The verb stops the same way; on a rollout that is already stopped it changes nothing.
	if _, err := h.run(dev, "revoke rollout support/dev --account "+acct); err == nil || !strings.Contains(err.Error(), "PermissionDenied") {
		t.Fatalf("revoke without the permission = %v", err)
	}
	if out := must(maint, "revoke rollout support dev --account "+acct); !strings.Contains(out, "agentrollout/support/dev generation 2 revoked") {
		t.Fatalf("revoke verb: %q", out)
	}
	if _, err := h.run(maint, "revoke rollout support/dev --generation 1 --account "+acct); err == nil || !strings.Contains(err.Error(), "Aborted") {
		t.Fatalf("revoke on a stale generation = %v", err)
	}
	if out := must(dev, "get rollouts support --account "+acct); !strings.Contains(out, "dev") || !strings.Contains(out, "prod") {
		t.Fatalf("get rollouts: %q", out)
	}

	// Reading: lists, an environment resource, and JSON in the API's shape.
	if out := must(dev, "get agents --account "+acct+" -o json"); !strings.Contains(out, `"support"`) || !strings.Contains(out, `"currentReleaseId"`) {
		t.Fatalf("json: %q", out)
	}
	stg := resource(t, "env.yaml", "kind: Environment\nmetadata:\n  name: stg\nspec:\n  enabled: true\n")
	if out := must(maint, "apply -f "+stg+" --account "+acct); !strings.Contains(out, "environment/stg") {
		t.Fatalf("apply an environment: %q", out)
	}
	if out := must(dev, "get environments --account "+acct); !strings.Contains(out, "stg") {
		t.Fatalf("get environments: %q", out)
	}
	if out := must(dev, "get release support/1 --account "+acct); !strings.Contains(out, "digest: sha256:") || !strings.Contains(out, "status: published") || !strings.Contains(out, "You are a helpful assistant.") {
		t.Fatalf("get version: %q", out)
	}
	if _, err := h.run(dev, "get release support/9 --account "+acct); err == nil || !strings.Contains(err.Error(), "NotFound") {
		t.Fatalf("a version that is none = %v", err)
	}
	if out := must(dev, "get release support/1 -o json --account "+acct); !strings.Contains(out, `"artifact"`) || !strings.Contains(out, `"digest"`) {
		t.Fatalf("get release as json: %q", out)
	}
	if out := must(dev, "get draft support --account "+acct); !strings.Contains(out, "draft revision") {
		t.Fatalf("get draft: %q", out)
	}
}

func TestPlatformAdministrationFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	pool := filepath.Join(t.TempDir(), "pool.yaml")
	if err := os.WriteFile(pool, []byte("profile:\n  image: robotelos/harness:1\nreplicas:\n  min: 1\n  max: 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := h.run(tn.Owner.UserID, "fleet list"); err == nil || !strings.Contains(err.Error(), "PermissionDenied") {
		t.Fatalf("a tenant owner listing fleets = %v", err)
	}
	out, err := h.run(cliPlatformAdmin, "fleet create nonprod-1 --class nonprod")
	if err != nil || !strings.Contains(out, "credential (shown once") {
		t.Fatalf("fleet create: %q, %v", out, err)
	}
	fleetID := strings.Fields(strings.Split(out, "created: ")[1])[0]
	if _, err := h.run(cliPlatformAdmin, "fleet grant "+fleetID+" "+tn.Account.ID); err != nil {
		t.Fatal(err)
	}
	out, err = h.run(cliPlatformAdmin, "pool put "+fleetID+" shared -f "+pool)
	if err != nil || !strings.Contains(out, "pool shared  generation 1") {
		t.Fatalf("pool put: %q, %v", out, err)
	}
	if out, _ := h.run(cliPlatformAdmin, "pool put "+fleetID+" shared -f "+pool); !strings.Contains(out, "generation 1") {
		t.Fatalf("an identical pool put must not advance the generation: %q", out)
	}
	if out, err := h.run(cliPlatformAdmin, "pool get "+fleetID+" shared"); err != nil || !strings.Contains(out, "in sync: false") {
		t.Fatalf("pool get: %q, %v (nothing has observed it yet)", out, err)
	}
}

func TestAPersonCanAskWhetherTheyMayDoSomething(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct := tn.Account.ID
	ask := func(user, line string) (string, error) { return h.run(user, line+" --account "+acct) }

	if out, err := ask(tn.Developer.UserID, "can-i agents.deploy"); err != nil || strings.TrimSpace(out) != "yes" {
		t.Fatalf("a developer deploying = %q, %v; want yes", out, err)
	}
	out, err := ask(tn.Developer.UserID, "can-i promotions.review")
	if err == nil || !strings.Contains(err.Error(), "no") || !strings.Contains(err.Error(), "developer") || !strings.Contains(err.Error(), "promotions.review") {
		t.Fatalf("a developer reviewing = %q, %v; want a no that names the role and the permission", out, err)
	}
	if out, err := ask(tn.Maintainer.UserID, "can-i promotions.review"); err != nil || strings.TrimSpace(out) != "yes" {
		t.Fatalf("a maintainer reviewing = %q, %v; want yes", out, err)
	}
	// Without a name it lists what the role holds.
	out, err = ask(tn.Developer.UserID, "can-i")
	if err != nil || !strings.Contains(out, "role: developer") || !strings.Contains(out, "agents.deploy") || strings.Contains(out, "promotions.review") {
		t.Fatalf("the list = %q, %v", out, err)
	}
	if out, err := ask(tn.Developer.UserID, "can-i -o json"); err != nil || !strings.Contains(out, `"developer"`) && strings.Contains(out, `"permissions"`) {
		t.Fatalf("json = %q, %v", out, err)
	}
}

func TestACanaryAndABlueGreenFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, dev := tn.Account.ID, tn.Developer.UserID
	must := func(line string) string {
		t.Helper()
		out, err := h.run(dev, line)
		if err != nil {
			t.Fatalf("robotelos %s: %v\n%s", line, err, out)
		}
		return out
	}
	agent := resource(t, "agent.yaml", "kind: Agent\nmetadata:\n  name: support\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n")
	version := resource(t, "version.yaml", "kind: AgentRelease\nmetadata:\n  agent: support\n")
	rollout := func(spec string) string {
		return resource(t, "rollout.yaml", "kind: AgentRollout\nmetadata:\n  agent: support\n  environment: dev\nspec:\n"+spec)
	}
	must("apply -f " + agent + " --account " + acct)
	must("apply -f " + version + " --account " + acct)
	must("apply -f " + rollout("  version: 1\n") + " --account " + acct)
	// A second version: change the draft, then publish it.
	agent2 := resource(t, "agent2.yaml", "kind: Agent\nmetadata:\n  name: support\nspec:\n  model: "+tn.Deps.ModelVersionID+"\n  prompt: "+tn.Deps.PromptVersionID+"\n  temperature: 0.3\n")
	must("apply -f " + agent2 + " --account " + acct)
	must("apply -f " + version + " --account " + acct)

	canary := rollout("  version: 2\n  strategy:\n    type: canary\n    steps:\n      - percent: 5\n        pause: 10m\n      - percent: 50\n")
	if out := must("apply -f " + canary + " --account " + acct); !strings.Contains(out, "generation 2 changed") || !strings.Contains(out, "version 2 serves 5% of conversations") {
		t.Fatalf("apply a canary: %q", out)
	}
	if out := must("apply -f " + canary + " --account " + acct); !strings.Contains(out, "generation 2 unchanged") {
		t.Fatalf("apply the same canary again: %q", out)
	}
	out := must("get rollout support/dev --account " + acct)
	for _, want := range []string{"version: 1", "strategy: canary", "candidate: version 2 serves 5% of conversations (step 1)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("get rollout lacks %q:\n%s", want, out)
		}
	}
	if out := must("get revisions support/dev --account " + acct); !strings.Contains(out, "canary") {
		t.Fatalf("revisions: %q", out)
	}
	// What cannot be a strategy is refused with a message that says why.
	bad := rollout("  version: 2\n  strategy:\n    type: canary\n    steps:\n      - percent: 50\n      - percent: 5\n")
	if _, err := h.run(dev, "apply -f "+bad+" --account "+acct); err == nil || !strings.Contains(err.Error(), "does not rise") {
		t.Fatalf("falling steps = %v", err)
	}
	badPause := rollout("  version: 2\n  strategy:\n    type: canary\n    steps:\n      - percent: 5\n        pause: soon\n")
	if _, err := h.run(dev, "apply -f "+badPause+" --account "+acct); err == nil || !strings.Contains(err.Error(), "not a duration") {
		t.Fatalf("a pause that is not a duration = %v", err)
	}
	if _, err := h.run(dev, "apply -f "+rollout("  version: 2\n  strategy:\n    type: canary\n    stepz: []\n")+" --account "+acct); err == nil {
		t.Fatal("an unknown field in the strategy was accepted")
	}

	// A step with no pause waits for a person, who takes it with advance; the last step makes the candidate stable.
	if out := must("advance rollout support/dev --account " + acct); !strings.Contains(out, "version 2 serves 50% of conversations (step 2)") {
		t.Fatalf("advance: %q", out)
	}
	if _, err := h.run(dev, "advance rollout support/dev --generation 1 --account "+acct); err == nil || !strings.Contains(err.Error(), "Aborted") {
		t.Fatalf("advance on a stale generation = %v", err)
	}
	if out := must("advance rollout support/dev --account " + acct); !strings.Contains(out, "version 2 is now the stable version") {
		t.Fatalf("advance the last step: %q", out)
	}
	if _, err := h.run(dev, "advance rollout support/dev --account "+acct); err == nil || !strings.Contains(err.Error(), "FailedPrecondition") {
		t.Fatalf("advance with nothing to advance = %v", err)
	}
	if out := must("get rollout support/dev --account " + acct); strings.Contains(out, "candidate:") || !strings.Contains(out, "version: 2") {
		t.Fatalf("after advancing to the end: %q", out)
	}
	must("apply -f " + rollout("  version: 1\n") + " --account " + acct) // back to v1 for the blue/green below

	// Blue/green replaces the canary, and applying the stable version ends it.
	bg := rollout("  version: 2\n  strategy:\n    type: blueGreen\n    match: robotelos.io/channel=preview\n")
	if out := must("apply -f " + bg + " --account " + acct); !strings.Contains(out, "version 2 serves 100% of conversations matching robotelos.io/channel=preview") {
		t.Fatalf("apply a blue/green: %q", out)
	}
	if out := must("apply -f " + rollout("  version: 1\n") + " --account " + acct); !strings.Contains(out, "changed") {
		t.Fatalf("abort: %q", out)
	}
	if out := must("get rollout support/dev --account " + acct); strings.Contains(out, "candidate:") || !strings.Contains(out, "version: 1") {
		t.Fatalf("after the abort: %q", out)
	}
	// Applying the candidate with no strategy is the flip.
	must("apply -f " + bg + " --account " + acct)
	if out := must("apply -f " + rollout("  version: 2\n") + " --account " + acct); !strings.Contains(out, "changed") {
		t.Fatalf("flip: %q", out)
	}
	if out := must("get rollout support/dev --account " + acct); strings.Contains(out, "candidate:") || !strings.Contains(out, "version: 2") || !strings.Contains(out, "previous version: 1") {
		t.Fatalf("after the flip: %q", out)
	}
}

// A model from the command line, against the real services and the real intake: the value goes from a variable to the
// secret store and shows up as a stored credential, and nowhere else.
func TestAModelAndItsCredentialFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	var modelID string
	tn := h.s.NewTenant()
	acct, owner, reporter := tn.Account.ID, tn.Owner.UserID, tn.Reporter.UserID
	mux := http.NewServeMux()
	h.s.Intake.Register(mux, intakeCaller)
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	h.web = web.URL

	modelFile := func(extra string) string {
		return resource(t, "model.yaml", "kind: Model\nmetadata:\n  name: gpt\n"+extra+"spec:\n  type: chat\n  provider: openai\n  providerModelId: "+modelID+"\n  authStrategy: api_key\n")
	}
	modelID = "gpt-4.1"
	out, err := h.run(owner, "apply -f "+modelFile("")+" --account "+acct+" -o json")
	if err != nil {
		t.Fatalf("apply Model: %v\n%s", err, out)
	}
	var made []struct {
		ID        string `json:"id"`
		SecretRef string `json:"secretRef"`
		Version   int    `json:"version"`
	}
	if err := json.Unmarshal([]byte(out), &made); err != nil || len(made) != 1 || made[0].ID == "" || made[0].SecretRef != "secret://models/"+made[0].ID || made[0].Version != 1 {
		t.Fatalf("created = %s (%v)", out, err)
	}
	created := made[0]
	h.env["CLI_TEST_KEY"] = "sk-cli-integration-value"
	if out, err := h.run(owner, "model set-credential "+acct+" "+created.ID+" --credential-env CLI_TEST_KEY"); err != nil || strings.Contains(out, "sk-cli-integration-value") {
		t.Fatalf("set-credential: %v\n%s", err, out)
	}
	if v, err := h.s.Secrets.Get(h.s.Env.Ctx(), acct, created.SecretRef); err != nil || string(v) != "sk-cli-integration-value" {
		t.Fatalf("the store holds %q, %v", v, err)
	}
	if out, err := h.run(reporter, "model show "+acct+" "+created.ID); err != nil || !strings.Contains(out, "credential: stored") || strings.Contains(out, "sk-cli") {
		t.Fatalf("show = %v\n%s", err, out)
	}
	// A reporter may read and may not write, in the Control API and at the intake.
	if _, err := h.run(reporter, "model set-credential "+acct+" "+created.ID+" --credential-env CLI_TEST_KEY"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("a reporter's set-credential = %v, want a refusal", err)
	}
	if _, err := h.run(reporter, "model archive "+acct+" "+created.ID); err == nil || !strings.Contains(err.Error(), "PermissionDenied") {
		t.Fatalf("a reporter's archive = %v, want PermissionDenied", err)
	}
	// A file that names a version the model has left is refused before any write; one that names the stored version, or
	// none, goes through.
	modelID = "gpt-5"
	if out, err := h.run(owner, "apply -f "+modelFile("  generation: 1\n")+" --account "+acct); err != nil || !strings.Contains(out, "changed: was version 1") || !strings.Contains(out, "now version 2") {
		t.Fatalf("apply on generation 1: %v\n%s", err, out)
	}
	modelID = "gpt-6"
	if _, err := h.run(owner, "apply -f "+modelFile("  generation: 1\n")+" --account "+acct); err == nil || !strings.Contains(err.Error(), "generation is 1") || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("a stale generation = %v, want a refusal that names both versions", err)
	}
	if out, err := h.run(owner, "model show "+acct+" "+created.ID); err != nil || !strings.Contains(out, "model: gpt-5") {
		t.Fatalf("the refused apply changed the model: %v\n%s", err, out)
	}
	if _, err := h.run(owner, "apply -f "+modelFile("")+" --account "+acct); err != nil {
		t.Fatalf("apply without a generation: %v", err)
	}
	link, err := h.run(owner, "model credential-link "+acct+" "+created.ID)
	if err != nil || !strings.HasPrefix(strings.TrimSpace(link), "https://robotelos.test/api/v1/credential-links/") {
		t.Fatalf("link = %q, %v", link, err)
	}
	if out, err := h.run(owner, "delete model gpt --yes --account "+acct); err != nil {
		t.Fatalf("delete: %v\n%s", err, out)
	}
	if ok, _ := h.s.Secrets.Has(h.s.Env.Ctx(), acct, created.SecretRef); ok {
		t.Fatal("the credential outlived the model")
	}
}

// An MCP server from the command line, against the real services, the real database and a real MCP server: the
// credential travels to the intake only, the tools are discovered with the protocol, a call is on record, and a change
// names the version it was built on.
func TestAnMcpServerItsToolsAndItsCredentialFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner, reporter := tn.Account.ID, tn.Owner.UserID, tn.Reporter.UserID
	mux := http.NewServeMux()
	h.s.Intake.Register(mux, intakeCaller)
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	h.web = web.URL

	doc := writeRaw(t, "mcp.yaml", mcpServerDoc("mock", "api_key", [2]string{"dev", h.s.McpMock.URL + "/mcp"}))
	out, err := h.runArgs(owner, "apply", "-f", doc, "--account", acct, "-o", "json")
	if err != nil {
		t.Fatalf("apply McpServer: %v\n%s", err, out)
	}
	var applied []struct {
		ID           string   `json:"id"`
		Version      int      `json:"version"`
		Environments []string `json:"environments"`
	}
	if err := json.Unmarshal([]byte(out), &applied); err != nil || len(applied) == 0 || applied[0].ID == "" || applied[0].Version != 1 || len(applied[0].Environments) != 1 || applied[0].Environments[0] != "dev" {
		t.Fatalf("created = %s (%v)", out, err)
	}
	created := applied[0]
	bindingJSON, err := h.run(owner, "mcp-server binding show "+acct+" "+created.ID+" -o json")
	var binding struct {
		SecretRef string `json:"secretRef"`
		URL       string `json:"url"`
		Version   int    `json:"version"`
	}
	if err != nil || json.Unmarshal([]byte(bindingJSON), &binding) != nil || !strings.HasPrefix(binding.SecretRef, "secret://mcp-bindings/") || binding.URL != h.s.McpMock.URL+"/mcp" || binding.Version != 1 {
		t.Fatalf("binding = %s (%v)", bindingJSON, err)
	}
	// The server authenticates and its binding has no credential yet: it is not called.
	if _, err := h.run(owner, "mcp-server sync-tools "+acct+" "+created.ID); err == nil || !strings.Contains(err.Error(), "credential") {
		t.Fatalf("sync-tools without a credential = %v, want a refusal that names the credential", err)
	}
	h.env["CLI_TEST_MCP_KEY"] = "mcp-cli-integration-value"
	if out, err := h.run(owner, "mcp-server binding set-credential "+acct+" "+created.ID+" --credential-env CLI_TEST_MCP_KEY"); err != nil || strings.Contains(out, "mcp-cli-integration-value") {
		t.Fatalf("set-credential: %v\n%s", err, out)
	}
	if v, err := h.s.Secrets.Get(h.s.Env.Ctx(), acct, binding.SecretRef); err != nil || string(v) != "mcp-cli-integration-value" {
		t.Fatalf("the store holds %q, %v", v, err)
	}
	if _, err := h.run(reporter, "mcp-server binding set-credential "+acct+" "+created.ID+" --credential-env CLI_TEST_MCP_KEY"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("a reporter's set-credential = %v, want a refusal", err)
	}
	tools, err := h.run(owner, "mcp-server sync-tools "+acct+" "+created.ID)
	if err != nil || !strings.Contains(tools, "echo") || !strings.Contains(tools, "needs approval") {
		t.Fatalf("sync-tools = %v\n%s", err, tools)
	}
	var list struct {
		Tools []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"tools"`
	}
	raw, err := h.run(reporter, "mcp-tool list "+acct+" "+created.ID+" -o json")
	if err != nil || json.Unmarshal([]byte(raw), &list) != nil {
		t.Fatalf("mcp-tool list = %v\n%s", err, raw)
	}
	var echo, failing string
	for _, tool := range list.Tools {
		switch tool.Name {
		case "echo":
			echo = tool.ID
		case "fail":
			failing = tool.ID
		}
	}
	if echo == "" || failing == "" {
		t.Fatalf("tools = %s", raw)
	}
	called, err := h.run(owner, "mcp-tool call "+acct+" "+echo+` --arguments {"message":"hi"}`)
	if err != nil || !strings.Contains(called, "SUCCEEDED") || !strings.Contains(called, "hi") {
		t.Fatalf("mcp-tool call = %v\n%s", err, called)
	}
	if _, err := h.run(owner, "mcp-tool call "+acct+" "+failing); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("a tool that needs approval, not confirmed = %v", err)
	}
	if out, err := h.run(owner, "mcp-tool call "+acct+" "+failing+" --confirm"); err != nil || !strings.Contains(out, "FAILED") {
		t.Fatalf("a confirmed call of a tool that fails = %v\n%s", err, out)
	}
	if out, err := h.run(owner, "mcp-server check-health "+acct+" "+created.ID); err != nil || !strings.Contains(out, "status: healthy") {
		t.Fatalf("check-health = %v\n%s", err, out)
	}
	// A reporter reads and may not change; a change that names a stale version is refused and force goes through. The
	// sync made the second version of the server: its catalog.
	if _, err := h.run(reporter, "mcp-server archive "+acct+" "+created.ID); err == nil || !strings.Contains(err.Error(), "PermissionDenied") {
		t.Fatalf("a reporter's archive = %v, want PermissionDenied", err)
	}
	if _, err := h.run(owner, "mcp-server update "+acct+" "+created.ID+" --transport sse --expected-version 2"); err != nil {
		t.Fatalf("update on version 2: %v", err)
	}
	if _, err := h.run(owner, "mcp-server update "+acct+" "+created.ID+" --transport streamable_http --expected-version 2"); err == nil || !strings.Contains(err.Error(), "Aborted") {
		t.Fatalf("a stale update = %v, want Aborted", err)
	}
	if _, err := h.run(owner, "mcp-server update "+acct+" "+created.ID+" --transport streamable_http --expected-version 2 --force"); err != nil {
		t.Fatalf("a forced update: %v", err)
	}
	// The address is the binding's, with its own lock: a stale change is refused and does not touch the server.
	if _, err := h.run(owner, "mcp-server binding update "+acct+" "+created.ID+" --url "+h.s.McpMock.URL+"/sse --expected-version 1"); err != nil {
		t.Fatalf("binding update on version 1: %v", err)
	}
	if _, err := h.run(owner, "mcp-server binding update "+acct+" "+created.ID+" --url "+h.s.McpMock.URL+"/mcp --expected-version 1"); err == nil || !strings.Contains(err.Error(), "Aborted") {
		t.Fatalf("a stale binding update = %v, want Aborted", err)
	}
	if _, err := h.run(owner, "mcp-server binding create "+acct+" "+created.ID+" --environment stg --url "+h.s.McpMock.URL+"/mcp"); err != nil {
		t.Fatalf("binding create: %v", err)
	}
	if out, err := h.run(owner, "mcp-server binding list "+acct+" "+created.ID); err != nil || !strings.Contains(out, "dev") || !strings.Contains(out, "stg") {
		t.Fatalf("binding list = %v\n%s", err, out)
	}
	link, err := h.run(owner, "mcp-server binding credential-link "+acct+" "+created.ID+" --environment stg")
	if err != nil || !strings.HasPrefix(strings.TrimSpace(link), "https://robotelos.test/api/v1/credential-links/") {
		t.Fatalf("link = %q, %v", link, err)
	}
	if out, err := h.run(owner, "mcp-server binding delete "+acct+" "+created.ID+" --environment stg --yes"); err != nil {
		t.Fatalf("binding delete: %v\n%s", err, out)
	}
	if out, err := h.run(owner, "delete mcp-server mock --yes --account "+acct); err != nil {
		t.Fatalf("delete: %v\n%s", err, out)
	}
	if ok, _ := h.s.Secrets.Has(h.s.Env.Ctx(), acct, binding.SecretRef); ok {
		t.Fatal("the credential outlived the server")
	}
}

// promptDoc is a Prompt file; extra is more spec lines (each indented two spaces, ending in a newline).
func promptDoc(name, scope, generation, content, extra string) string {
	meta := "  name: " + name + "\n"
	if scope != "" {
		meta += "  scope: " + scope + "\n"
	}
	if generation != "" {
		meta += "  generation: " + generation + "\n"
	}
	return "apiVersion: robotelos.io/v1\nkind: Prompt\nmetadata:\n" + meta + "spec:\n  type: chat\n  content: " + content + "\n" + extra
}

// savedByApply decodes what `apply -o json` prints for one prompt: a list of the saved prompts.
type savedByApply struct {
	Prompt struct {
		ID           string `json:"id"`
		Version      int    `json:"version"`
		VersionCount int    `json:"versionCount"`
		UpdatedAt    string `json:"updatedAt"`
		Description  string `json:"description"`
	} `json:"prompt"`
}

func applyPromptJSON(t *testing.T, h *cliHarness, user, acct, doc string) savedByApply {
	t.Helper()
	out, err := h.runArgs(user, "apply", "-f", writeRaw(t, "prompt.yaml", doc), "--account", acct, "-o", "json")
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	var saved []savedByApply
	if err := json.Unmarshal([]byte(out), &saved); err != nil || len(saved) != 1 || saved[0].Prompt.ID == "" {
		t.Fatalf("apply -o json = %s (%v), want one saved prompt", out, err)
	}
	return saved[0]
}

// A prompt from the command line, against the real services and the real database: the generation check, the personal
// scope and the refusals of the database reach the person who typed the command.
func TestAPromptFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner, dev, reporter := tn.Account.ID, tn.Owner.UserID, tn.Developer.UserID, tn.Reporter.UserID
	applyFile := func(user, doc string) (string, error) {
		t.Helper()
		return h.runArgs(user, "apply", "-f", writeRaw(t, "prompt.yaml", doc), "--account", acct)
	}

	created := applyPromptJSON(t, h, owner, acct, promptDoc("greeter", "", "", "Hello", ""))
	if created.Prompt.Version != 1 {
		t.Fatalf("created = %+v", created)
	}
	id := created.Prompt.ID
	if out, err := h.run(reporter, "prompt show "+acct+" "+id); err != nil || !strings.Contains(out, "Hello") {
		t.Fatalf("a reporter's show = %v\n%s", err, out)
	}
	if _, err := applyFile(reporter, promptDoc("greeter", "", "", "Nope", "")); err == nil || !strings.Contains(err.Error(), "PermissionDenied") {
		t.Fatalf("a reporter's apply = %v, want PermissionDenied", err)
	}
	// A file based on the version the prompt has is applied: a new version.
	if out, err := applyFile(owner, promptDoc("greeter", "", "1", "Hi", "")); err != nil || !strings.Contains(out, "now version 2") {
		t.Fatalf("apply on generation 1 = %v\n%s", err, out)
	}
	// A file based on a version the prompt has left is refused with both numbers, and nothing is written.
	_, err := applyFile(owner, promptDoc("greeter", "", "1", "Hey", ""))
	if err == nil || !strings.Contains(err.Error(), "generation is 1") || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("a stale generation = %v, want a refusal that names generation 1 and version 2", err)
	}
	if out, err := h.run(owner, "prompt show "+acct+" "+id); err != nil || !strings.Contains(out, "Hi") || strings.Contains(out, "Hey") {
		t.Fatalf("show after the refused apply = %v\n%s", err, out)
	}
	// Without a generation the file is applied to whatever version is stored.
	if out, err := applyFile(owner, promptDoc("greeter", "", "", "Hey", "")); err != nil || !strings.Contains(out, "now version 3") {
		t.Fatalf("apply without a generation = %v\n%s", err, out)
	}
	if out, err := h.run(owner, "prompt versions "+acct+" "+id); err != nil || strings.Count(out, "\n") < 4 {
		t.Fatalf("versions = %v\n%s", err, out)
	}
	// A mode that leaves a contract nobody stated is refused before the call; a contract no answer can satisfy is refused
	// by the service, which names the node.
	if _, err := applyFile(owner, promptDoc("broken", "", "", "x", "  outputMode: enum\n")); err == nil || !strings.Contains(err.Error(), "output_enum_values") {
		t.Fatalf("an enum without values = %v, want a refusal naming output_enum_values", err)
	}
	unsatisfiable := "  outputMode: object\n  outputSchema:\n    type: object\n    required: [n]\n    properties:\n      n: {type: number, minimum: 5, maximum: 3}\n"
	if _, err := applyFile(owner, promptDoc("unsatisfiable", "", "", "x", unsatisfiable)); err == nil || !strings.Contains(err.Error(), "InvalidArgument") {
		t.Fatalf("a contract no answer can satisfy = %v, want InvalidArgument", err)
	}
	// A personal prompt belongs to its owner.
	personal := applyPromptJSON(t, h, dev, acct, promptDoc("notes", "personal", "", "mine", ""))
	if _, err := h.run(owner, "prompt show "+acct+" "+personal.Prompt.ID); err == nil || !strings.Contains(err.Error(), "NotFound") {
		t.Fatalf("another member's show of a personal prompt = %v, want NotFound", err)
	}
	copied, err := h.run(owner, "prompt duplicate "+acct+" "+id)
	if err != nil || !strings.Contains(copied, "greeter-2") {
		t.Fatalf("duplicate = %v\n%s", err, copied)
	}
	if out, err := h.run(owner, "delete prompt greeter --yes --account "+acct); err != nil {
		t.Fatalf("delete: %v\n%s", err, out)
	}
	if _, err := h.run(owner, "prompt show "+acct+" "+id); err == nil || !strings.Contains(err.Error(), "NotFound") {
		t.Fatalf("show after delete = %v, want NotFound", err)
	}
}

// Applying the same file twice stores nothing the second time, in the real database: the version and updated_at stay.
func TestApplyingThePromptFileTwiceKeepsTheVersionAndUpdatedAt(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	doc := promptDoc("twice", "", "", "Same text", "  description: says it twice\n")

	first := applyPromptJSON(t, h, owner, acct, doc)
	second := applyPromptJSON(t, h, owner, acct, doc)
	if first.Prompt.Version != 1 || second.Prompt.ID != first.Prompt.ID || second.Prompt.Version != 1 || second.Prompt.VersionCount != 1 {
		t.Fatalf("first = %+v, second = %+v, want one prompt that stayed at version 1", first, second)
	}
	if first.Prompt.UpdatedAt == "" || second.Prompt.UpdatedAt != first.Prompt.UpdatedAt {
		t.Fatalf("updated_at moved: %q -> %q", first.Prompt.UpdatedAt, second.Prompt.UpdatedAt)
	}
	if out, err := h.runArgs(owner, "apply", "-f", writeRaw(t, "prompt.yaml", doc), "--account", acct); err != nil || !strings.Contains(out, "prompt/twice unchanged version 1") {
		t.Fatalf("a third apply = %v\n%s", err, out)
	}
}

// A change of the description alone is not a new version but is a change: updated_at moves, the version stays.
func TestAPromptDescriptionChangeKeepsTheVersionAndMovesUpdatedAt(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID

	first := applyPromptJSON(t, h, owner, acct, promptDoc("described", "", "", "Same text", "  description: before\n"))
	second := applyPromptJSON(t, h, owner, acct, promptDoc("described", "", "", "Same text", "  description: after\n"))
	if second.Prompt.ID != first.Prompt.ID || second.Prompt.Version != 1 || second.Prompt.VersionCount != 1 || second.Prompt.Description != "after" {
		t.Fatalf("first = %+v, second = %+v, want the same prompt at version 1 with the new description", first, second)
	}
	if second.Prompt.UpdatedAt == "" || second.Prompt.UpdatedAt == first.Prompt.UpdatedAt {
		t.Fatalf("updated_at did not move: %q -> %q", first.Prompt.UpdatedAt, second.Prompt.UpdatedAt)
	}
}

// skillDoc is a Skill file; extra is more spec lines (each indented two spaces, ending in a newline).
func skillDoc(name, scope, generation, instructions, extra string) string {
	meta := "  name: " + name + "\n"
	if scope != "" {
		meta += "  scope: " + scope + "\n"
	}
	if generation != "" {
		meta += "  generation: " + generation + "\n"
	}
	return "apiVersion: robotelos.io/v1\nkind: Skill\nmetadata:\n" + meta + "spec:\n  instructions: " + instructions + "\n" + extra
}

// savedSkill is what `apply -o json` prints for one skill: the Skill itself.
type savedSkill struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Scope     string   `json:"scope"`
	Version   int      `json:"version"`
	UpdatedAt string   `json:"updatedAt"`
	ToolIDs   []string `json:"toolIds"`
}

func applySkillJSON(t *testing.T, h *cliHarness, user, acct, doc string) savedSkill {
	t.Helper()
	out, err := h.runArgs(user, "apply", "-f", writeRaw(t, "skill.yaml", doc), "--account", acct, "-o", "json")
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	var saved []savedSkill
	if err := json.Unmarshal([]byte(out), &saved); err != nil || len(saved) != 1 || saved[0].ID == "" {
		t.Fatalf("apply -o json = %s (%v), want one saved skill", out, err)
	}
	return saved[0]
}

// A skill from a file, against the real services and the real database: the generation check, the personal scope and
// the refusals of the database reach the person who typed the command.
func TestASkillFromTheCommandLine(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner, dev, reporter := tn.Account.ID, tn.Owner.UserID, tn.Developer.UserID, tn.Reporter.UserID

	created := applySkillJSON(t, h, owner, acct, skillDoc("refund-policy", "", "", "Explain", "  modality: both\n  channels: [web, phone]\n"))
	if created.Version != 1 || created.Scope != "team" {
		t.Fatalf("created = %+v", created)
	}
	id := created.ID
	if out, err := h.run(reporter, "skill show "+acct+" "+id); err != nil || !strings.Contains(out, "Explain") {
		t.Fatalf("a reporter's show = %v\n%s", err, out)
	}
	if _, err := h.runArgs(reporter, "apply", "-f", writeRaw(t, "skill.yaml", skillDoc("refund-policy", "", "", "Nope", "")), "--account", acct); err == nil || !strings.Contains(err.Error(), "PermissionDenied") {
		t.Fatalf("a reporter's apply = %v, want PermissionDenied", err)
	}
	// A file based on the version the skill is at is applied; one based on a version it has left is refused.
	if second := applySkillJSON(t, h, owner, acct, skillDoc("refund-policy", "", "1", "Hi", "")); second.ID != id || second.Version != 2 {
		t.Fatalf("second = %+v, want version 2 of the same skill", second)
	}
	if _, err := h.runArgs(owner, "apply", "-f", writeRaw(t, "skill.yaml", skillDoc("refund-policy", "", "1", "Hey", "")), "--account", acct); err == nil || !strings.Contains(err.Error(), "generation") || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("a stale generation = %v, want a refusal that names version 2", err)
	}
	if out, err := h.run(owner, "skill versions "+acct+" "+id); err != nil || strings.Count(out, "\n") < 3 {
		t.Fatalf("versions = %v\n%s", err, out)
	}
	// A personal skill belongs to its owner.
	personal := applySkillJSON(t, h, dev, acct, skillDoc("notes", "personal", "", "mine", ""))
	if personal.Scope != "personal" {
		t.Fatalf("personal = %+v", personal)
	}
	if _, err := h.run(owner, "skill show "+acct+" "+personal.ID); err == nil || !strings.Contains(err.Error(), "NotFound") {
		t.Fatalf("another member's show of a personal skill = %v, want NotFound", err)
	}
	// A skill name is unique in the account (#227): the owner's team file of the same name is refused with the service's
	// conflict text, though the personal skill is not theirs to see.
	if out, err := h.runArgs(owner, "apply", "-f", writeRaw(t, "skill.yaml", skillDoc("notes", "", "", "theirs", "")), "--account", acct); err == nil || !strings.Contains(err.Error(), "a skill with this name already exists") {
		t.Fatalf("a team skill of another member's personal name = %v\n%s", err, out)
	}
	copied, err := h.run(owner, "skill duplicate "+acct+" "+id)
	if err != nil || !strings.Contains(copied, "refund-policy-2") {
		t.Fatalf("duplicate = %v\n%s", err, copied)
	}
	if out, err := h.run(owner, "delete skill refund-policy --yes --account "+acct); err != nil {
		t.Fatalf("delete: %v\n%s", err, out)
	}
	if _, err := h.run(owner, "skill show "+acct+" "+id); err == nil || !strings.Contains(err.Error(), "NotFound") {
		t.Fatalf("show after delete = %v, want NotFound", err)
	}
}

func TestApplyingTheSkillFileTwiceKeepsTheVersionAndUpdatedAt(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	doc := skillDoc("twice", "", "", "Same text", "  description: d\n  examples: [one, two]\n  features: {contextDependent: true}\n")
	first := applySkillJSON(t, h, owner, acct, doc)
	second := applySkillJSON(t, h, owner, acct, doc)
	if second.ID != first.ID || second.Version != 1 || second.UpdatedAt != first.UpdatedAt {
		t.Fatalf("first = %+v, second = %+v, want the same version and updated_at", first, second)
	}
	if out, err := h.runArgs(owner, "apply", "-f", writeRaw(t, "skill.yaml", doc), "--account", acct); err != nil || !strings.Contains(out, "skill/twice unchanged version 1") {
		t.Fatalf("a third apply = %v\n%s", err, out)
	}
	// What the file leaves out is cleared; the channels and the modality fall back to their defaults.
	cleared := applySkillJSON(t, h, owner, acct, skillDoc("twice", "", "", "Same text", ""))
	if cleared.Version != 2 {
		t.Fatalf("cleared = %+v, want version 2", cleared)
	}
	var shown struct {
		Examples []string       `json:"examples"`
		Features map[string]any `json:"features"`
		Modality string         `json:"modality"`
		Channels []string       `json:"channels"`
	}
	if out, err := h.run(owner, "skill show "+acct+" "+first.ID+" -o json"); err != nil || json.Unmarshal([]byte(out), &shown) != nil || len(shown.Examples) != 0 || len(shown.Features) != 0 || shown.Modality != "text" || len(shown.Channels) != 1 || shown.Channels[0] != "web" {
		t.Fatalf("show = %v\n%s", err, out)
	}
}

// Tools are named by server and tool in the file and resolve to the stored ids; an unchanged apply keeps working after
// the server of a tool is archived, and a new tool of an archived server is refused.
func TestApplyingASkillResolvesToolsByNameAndKeepsThemAfterTheServerIsArchived(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID

	server := struct{ ID string }{ID: h.applyMcpServerID(owner, acct, mcpServerDoc("mock", "none", [2]string{"dev", h.s.McpMock.URL + "/mcp"}))}
	// A tool that was never synced is refused before anything is written.
	doc := skillDoc("caller", "", "", "Call tools", "  tools:\n    - {server: mock, tool: echo}\n")
	if _, err := h.runArgs(owner, "apply", "-f", writeRaw(t, "skill.yaml", doc), "--account", acct); err == nil || !strings.Contains(err.Error(), "sync-tools") {
		t.Fatalf("an unsynced tool = %v, want a refusal that points to sync-tools", err)
	}
	if out, err := h.run(owner, "skill list "+acct+" --query caller"); err != nil || strings.Contains(out, "caller") {
		t.Fatalf("a refused apply stored a skill: %v\n%s", err, out)
	}
	if out, err := h.run(owner, "mcp-server sync-tools "+acct+" "+server.ID); err != nil {
		t.Fatalf("sync-tools: %v\n%s", err, out)
	}
	var list struct {
		Tools []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"tools"`
	}
	raw, err := h.run(owner, "mcp-tool list "+acct+" "+server.ID+" -o json")
	if err != nil || json.Unmarshal([]byte(raw), &list) != nil {
		t.Fatalf("mcp-tool list = %v\n%s", err, raw)
	}
	ids := map[string]string{}
	for _, tool := range list.Tools {
		ids[tool.Name] = tool.ID
	}
	if ids["echo"] == "" || ids["fail"] == "" {
		t.Fatalf("tools = %s", raw)
	}

	first := applySkillJSON(t, h, owner, acct, doc)
	if len(first.ToolIDs) != 1 || first.ToolIDs[0] != ids["echo"] {
		t.Fatalf("stored tools = %v, want [%s]", first.ToolIDs, ids["echo"])
	}
	if out, err := h.run(owner, "mcp-server archive "+acct+" "+server.ID); err != nil {
		t.Fatalf("archive: %v\n%s", err, out)
	}
	if again := applySkillJSON(t, h, owner, acct, doc); again.Version != 1 || again.UpdatedAt != first.UpdatedAt || len(again.ToolIDs) != 1 || again.ToolIDs[0] != ids["echo"] {
		t.Fatalf("again = %+v, want the same skill unchanged after the server was archived", again)
	}
	more := skillDoc("caller", "", "", "Call tools", "  tools:\n    - {server: mock, tool: echo}\n    - {server: mock, tool: fail}\n")
	if _, err := h.runArgs(owner, "apply", "-f", writeRaw(t, "skill.yaml", more), "--account", acct); err == nil || !strings.Contains(err.Error(), "archived") || !strings.Contains(err.Error(), "fail") {
		t.Fatalf("a new tool of an archived server = %v, want a refusal that names it", err)
	}
}

// A Model file against the real service and the real database: a repeated apply stores nothing, a label-only change
// moves updated_at but not the version, the credential is not touched by an apply, and an archived model stays archived.
func TestApplyingAModelFileAgainstTheRealService(t *testing.T) {
	h := newCLIHarness(t)
	tn := h.s.NewTenant()
	acct, owner := tn.Account.ID, tn.Owner.UserID
	mux := http.NewServeMux()
	h.s.Intake.Register(mux, intakeCaller)
	web := httptest.NewServer(mux)
	t.Cleanup(web.Close)
	h.web = web.URL

	file := func(providerModelID, extraSpec string) string {
		return resource(t, "model.yaml", "kind: Model\nmetadata:\n  name: gpt\nspec:\n  type: chat\n  provider: openai\n  providerModelId: "+providerModelID+"\n  authStrategy: api_key\n"+extraSpec)
	}
	apply := func(path string) string {
		t.Helper()
		out, err := h.run(owner, "apply -f "+path+" --account "+acct)
		if err != nil {
			t.Fatalf("apply: %v\n%s", err, out)
		}
		return strings.TrimSpace(out)
	}
	type shown struct {
		ID        string `json:"id"`
		Version   int    `json:"version"`
		UpdatedAt string `json:"updatedAt"`
		IsActive  bool   `json:"isActive"`
	}
	show := func(id string) shown {
		t.Helper()
		out, err := h.run(owner, "model show "+acct+" "+id+" -o json")
		var s shown
		if err != nil || json.Unmarshal([]byte(out), &s) != nil {
			t.Fatalf("show: %v\n%s", err, out)
		}
		return s
	}

	if out := apply(file("gpt-4.1", "")); out != "model/gpt created version 1" {
		t.Fatalf("first apply = %q", out)
	}
	list, err := h.run(owner, "model list "+acct+" --query gpt -o json")
	var listed struct {
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	if err != nil || json.Unmarshal([]byte(list), &listed) != nil || len(listed.Models) != 1 {
		t.Fatalf("list = %v\n%s", err, list)
	}
	id := listed.Models[0].ID
	first := show(id)

	// The same file again stores nothing: the version and updated_at stay.
	if out := apply(file("gpt-4.1", "")); out != "model/gpt unchanged version 1" {
		t.Fatalf("second apply = %q", out)
	}
	if again := show(id); again.Version != first.Version || again.UpdatedAt != first.UpdatedAt {
		t.Fatalf("an unchanged apply moved the model: %+v -> %+v", first, again)
	}

	// A label-only change moves updated_at and keeps the version.
	out := apply(file("gpt-4.1", "  labels:\n    team: a\n"))
	if !strings.Contains(out, "changed: was version 1") || !strings.HasSuffix(out, "now version 1") {
		t.Fatalf("label apply = %q", out)
	}
	if labelled := show(id); labelled.Version != 1 || labelled.UpdatedAt == first.UpdatedAt {
		t.Fatalf("a label-only change: %+v -> %+v, want the same version and a later updated_at", first, labelled)
	}

	// The credential is set with its own command, and an apply, repeated or changing, leaves it alone.
	h.env["CLI_TEST_KEY"] = "sk-cli-apply-value"
	if out, err := h.run(owner, "model set-credential "+acct+" "+id+" --credential-env CLI_TEST_KEY"); err != nil {
		t.Fatalf("set-credential: %v\n%s", err, out)
	}
	apply(file("gpt-4.1", "  labels:\n    team: a\n"))
	if out := apply(file("gpt-5", "  labels:\n    team: a\n")); !strings.Contains(out, "now version 2") {
		t.Fatalf("a change of the model id = %q, want a new version", out)
	}
	secretRef := "secret://models/" + id
	if v, err := h.s.Secrets.Get(h.s.Env.Ctx(), acct, secretRef); err != nil || string(v) != "sk-cli-apply-value" {
		t.Fatalf("the store holds %q, %v after the applies", v, err)
	}
	if out, err := h.run(owner, "model show "+acct+" "+id); err != nil || !strings.Contains(out, "credential: stored") {
		t.Fatalf("show = %v\n%s", err, out)
	}

	// An archived model is found, updated, and stays archived.
	if out, err := h.run(owner, "model archive "+acct+" "+id); err != nil {
		t.Fatalf("archive: %v\n%s", err, out)
	}
	out = apply(file("gpt-6", "  labels:\n    team: a\n"))
	if !strings.Contains(out, "model/gpt changed") || !strings.Contains(out, "archived") {
		t.Fatalf("apply to an archived model = %q, want a change that says archived", out)
	}
	if archived := show(id); archived.IsActive || archived.ID != id {
		t.Fatalf("the archived model after the apply: %+v", archived)
	}
	if out, err := h.run(owner, "model list "+acct+" --query gpt -o json"); err != nil || strings.Contains(out, id) {
		t.Fatalf("the archived model is listed without --archived: %v\n%s", err, out)
	}
}

// intakeCaller authenticates a credential intake request as the server does: the bearer token is verified by the real
// authenticator against the test identity provider.
func intakeCaller(r *http.Request) (bearerauth.Caller, error) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return bearerauth.Caller{}, errors.New("authentication required")
	}
	caller, err := integrationIDP.authenticator.Principal(r.Context(), raw)
	if err != nil {
		return bearerauth.Caller{}, fmt.Errorf("authenticate the intake request: %w", err)
	}
	return caller, nil
}

// tokenFor signs a valid access token for subject, for code that has no testing.TB at hand.
func (p *testIdentityProvider) tokenFor(subject string) string {
	body, err := json.Marshal(p.claims(subject))
	if err != nil {
		panic("marshal the token claims: " + err.Error())
	}
	return oidctest.SignIDToken(p.key, "k", oidc.RS256, string(body))
}
