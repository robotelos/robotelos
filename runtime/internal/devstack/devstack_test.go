// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/gateway"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
)

func TestStateIsCreatedOnceAndReused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	first, err := LoadOrCreateState(dir)
	if err != nil {
		t.Fatal(err)
	}
	second, err := LoadOrCreateState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("a restart must keep the same secrets, or the data and the token stop matching")
	}
	if first.PostgresPassword == first.AppPassword || len(first.Token) < 32 {
		t.Fatalf("secrets must be distinct and long: %+v", first)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "state.json"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Fatalf("state must not be readable by others: %v", info.Mode().Perm())
		}
	}
}

func TestStateRefusesNonHexPasswords(t *testing.T) {
	st := State{PostgresPassword: "x'; DROP ROLE robotelos_app; --", AppPassword: "aa", WorkerPassword: "bb", Token: "cc"}
	if err := st.validate(); err == nil {
		t.Fatal("a password that is not hex must be refused, because it is written into SQL")
	}
	missing := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc"}
	if err := missing.validate(); err == nil {
		t.Fatal("a missing token must be refused")
	}
}

func TestTokensFileIsAcceptedByTheGateway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway-tokens.json")
	token := strings.Repeat("a1", 16)
	if err := writeSecret(path, tokensDocument(token)); err != nil {
		t.Fatal(err)
	}
	tokens, err := gateway.LoadTokens(path)
	if err != nil {
		t.Fatalf("the gateway must accept the token file it is given: %v", err)
	}
	p, ok := tokens[token]
	if !ok || p.ID != devPrincipalID || p.Account != devAccount {
		t.Fatalf("principal: %+v ok=%v", p, ok)
	}
}

func TestRoleStatementsCreateLoginRolesInTheGroups(t *testing.T) {
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", Token: "dd"}
	stmts := strings.Join(roleStatements(st), "\n")
	for _, want := range []string{
		"CREATE ROLE robotelos_dev_app",
		"NOBYPASSRLS PASSWORD 'bb'",
		"GRANT robotelos_app TO robotelos_dev_app",
		"CREATE ROLE robotelos_dev_worker",
		"GRANT robotelos_worker TO robotelos_dev_worker",
	} {
		if !strings.Contains(stmts, want) {
			t.Fatalf("role setup lacks %q:\n%s", want, stmts)
		}
	}
	if strings.Contains(stmts, "SUPERUSER") && !strings.Contains(stmts, "NOSUPERUSER") {
		t.Fatal("the gateway role must never be a superuser")
	}
}

func TestDockerRunPublishesOnLoopbackWithPersistentVolume(t *testing.T) {
	o := Options{StateDir: "/state/dev"}.withDefaults()
	args := strings.Join(dockerRunArgs(o), " ")
	for _, want := range []string{
		"--env-file", "-p 127.0.0.1:5433:5432", "-v robotelos-dev-pgdata:/var/lib/postgresql/data", "postgres:16-alpine",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("docker run lacks %q: %s", want, args)
		}
	}
	if strings.Contains(args, "POSTGRES_PASSWORD") {
		t.Fatal("the password must come from the env file, not the command line")
	}
}

func TestParsePublishedPort(t *testing.T) {
	for in, want := range map[string]int{
		"127.0.0.1:5433":             5433,
		"127.0.0.1:5433\n[::1]:5433": 5433,
		"[::1]:6000":                 6000,
	} {
		got, err := parsePublishedPort(in)
		if err != nil || got != want {
			t.Fatalf("%q: got %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := parsePublishedPort("nonsense"); err == nil {
		t.Fatal("garbage must be an error")
	}
}

func TestGatewayConfigComesFromItsOwnLoader(t *testing.T) {
	o := Options{StateDir: t.TempDir()}.withDefaults()
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", Token: "dd"}
	cfg, err := gatewayConfig(o, st)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cfg.DatabaseURL, "robotelos_dev_app:bb@127.0.0.1:5433") {
		t.Fatalf("application URL: %s", cfg.DatabaseURL)
	}
	if !strings.Contains(cfg.WorkerDatabaseURL, "robotelos_dev_worker:cc@") {
		t.Fatalf("worker URL: %s", cfg.WorkerDatabaseURL)
	}
	if cfg.HTTPAddr != "127.0.0.1:8787" || cfg.GRPCAddr != "127.0.0.1:8788" || cfg.TokensFile != o.tokensFile() {
		t.Fatalf("addresses: %+v", cfg)
	}
}

func TestRegisterContextMakesTheLocalInstanceCurrent(t *testing.T) {
	dir := t.TempDir()
	o := Options{ConfigPath: filepath.Join(dir, "config"), StateDir: filepath.Join(dir, "dev")}.withDefaults()
	if err := writeSecret(o.tokenFile(), []byte("token-value-1\n")); err != nil {
		t.Fatal(err)
	}
	if err := registerContext(o); err != nil {
		t.Fatal(err)
	}
	f, err := cliconfig.Load(o.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	r, err := f.Resolve("", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "dev" || r.Server != "http://127.0.0.1:8787" {
		t.Fatalf("resolved: %+v", r)
	}
	tok, err := r.Token(func(string) string { return "" })
	if err != nil || tok != "token-value-1" {
		t.Fatalf("token: %q %v", tok, err)
	}
}

func TestDefaultStateDirSitsNextToTheConfig(t *testing.T) {
	got := DefaultStateDir(filepath.Join("home", ".robotelos", "config"))
	if got != filepath.Join("home", ".robotelos", "dev") {
		t.Fatalf("state dir: %s", got)
	}
}

// The local stack is the development mode: the gateway serves the mock agent unless the person
// asks for the goal agent and gives its models, as the deployed gateway would need them.
func TestTheLocalGatewayServesTheMockAgentUnlessAskedOtherwise(t *testing.T) {
	o := Options{StateDir: t.TempDir()}.withDefaults()
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", Token: "dd"}
	t.Cleanup(func() { lookupEnv = os.Getenv })

	lookupEnv = func(string) string { return "" }
	cfg, err := gatewayConfig(o, st)
	if err != nil || cfg.Agent != gateway.AgentMock {
		t.Fatalf("by default the development stack serves the mock: %q %v", cfg.Agent, err)
	}

	lookupEnv = func(k string) string {
		return map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal", "ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434", "ROBOTELOS_MODELS_INTERPRETER": "qwen3:8b", "ROBOTELOS_MODELS_NARRATOR": "qwen3:8b"}[k]
	}
	cfg, err = gatewayConfig(o, st)
	if err != nil || cfg.Agent != gateway.AgentGoal || cfg.Models.Interpreter.Name != "qwen3:8b" {
		t.Fatalf("the goal agent with its models: %+v %v", cfg, err)
	}

	lookupEnv = func(k string) string { return map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal"}[k] }
	if _, err := gatewayConfig(o, st); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_OLLAMA_URL") {
		t.Fatalf("the goal agent without models must be refused by name, not answered with the mock: %v", err)
	}
}

func TestTheStackKnowsAliceAndBobAsSeparateAccounts(t *testing.T) {
	token := strings.Repeat("a1", 16)
	users := devUsers(token)
	if len(users) != 2 || users[0].Name != "Alice" || users[1].Name != "Bob" {
		t.Fatalf("users: %+v", users)
	}
	if users[0].Token == users[1].Token || users[0].Token == token || users[1].Token == token {
		t.Fatal("each user needs a token of their own")
	}
	if again := devUsers(token); again[0].Token != users[0].Token {
		t.Fatal("the tokens must be the same on every start, or a running console breaks on restart")
	}
	if other := devUsers(strings.Repeat("b2", 16)); other[0].Token == users[0].Token {
		t.Fatal("the tokens must depend on the stack's secret")
	}

	path := filepath.Join(t.TempDir(), "gateway-tokens.json")
	if err := writeSecret(path, tokensDocument(token)); err != nil {
		t.Fatal(err)
	}
	tokens, err := gateway.LoadTokens(path)
	if err != nil {
		t.Fatal(err)
	}
	a, b := tokens[users[0].Token], tokens[users[1].Token]
	if a.Account == "" || a.Account == b.Account || a.ID == b.ID {
		t.Fatalf("Alice %+v and Bob %+v must not share an account or a participant", a, b)
	}
	if tokens[token].ID != devPrincipalID {
		t.Fatal("the developer token must keep working")
	}
}

func TestUsersFileHoldsTheTokensForTheConsole(t *testing.T) {
	token := strings.Repeat("a1", 16)
	var got []DevUser
	if err := json.Unmarshal(usersDocument(token), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Token != devUsers(token)[0].Token {
		t.Fatalf("users file: %+v", got)
	}
}

// The local stack serves the inspection, so a run of the evaluation against it can judge the
// criteria about the state of the system (slice S1a).
func TestTheLocalGatewayServesTheInspection(t *testing.T) {
	o := Options{StateDir: t.TempDir()}.withDefaults()
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", Token: "dd"}
	cfg, err := gatewayConfig(o, st)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Inspect {
		t.Fatal("the local gateway must serve the inspection")
	}
}

// The local stack states its target: the local environment, with simulated effects (B5a).
func TestTheLocalGatewayStatesItsTarget(t *testing.T) {
	o := Options{StateDir: t.TempDir()}.withDefaults()
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", Token: "dd"}
	cfg, err := gatewayConfig(o, st)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Environment != "local" || cfg.EffectsMode != "sandbox" {
		t.Fatalf("got environment %q, effects %q; want local, sandbox", cfg.Environment, cfg.EffectsMode)
	}
}
