// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/internal/repo"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func valid() map[string]string {
	return map[string]string{
		"ROBOTELOS_GATEWAY_DATABASE_URL":        "postgres://app@db/robotelos",
		"ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": "postgres://worker@db/robotelos",
		"ROBOTELOS_GATEWAY_TOKENS_FILE":         "/etc/robotelos/tokens.json",
		"ROBOTELOS_MODELS_OLLAMA_URL":           "http://127.0.0.1:11434",
		"ROBOTELOS_MODELS_INTERPRETER":          "qwen3:8b",
		"ROBOTELOS_MODELS_NARRATOR":             "qwen3:8b",
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8787" || cfg.GRPCAddr != ":8788" || cfg.Workers != 8 || cfg.TurnLease != 30*time.Second || cfg.MaxTurnAttempts != 3 || cfg.MaxConns != 20 {
		t.Fatalf("defaults: %+v", cfg)
	}
}

func TestLoadConfigLayersFileAndEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	raw := `ROBOTELOS_GATEWAY_WORKERS: 4
ROBOTELOS_GATEWAY_GRPC_ADDR: "off"
ROBOTELOS_GATEWAY_TURN_LEASE: 45s
ROBOTELOS_GATEWAY_INSPECT: true
ROBOTELOS_GATEWAY_ALLOWED_ORIGINS: example.test,*.partner.test
`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	e := valid()
	e["ROBOTELOS_GATEWAY_CONFIG_FILE"] = path
	e["ROBOTELOS_GATEWAY_WORKERS"] = "12"
	e["ROBOTELOS_GATEWAY_TURN_LEASE"] = ""
	e["ROBOTELOS_GATEWAY_INSPECT"] = "false"
	cfg, err := LoadConfig(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Workers != 12 || cfg.GRPCAddr != "" || cfg.TurnLease != 45*time.Second || cfg.Inspect ||
		cfg.HTTPAddr != ":8787" || !slices.Equal(cfg.AllowedOrigins, []string{"example.test", "*.partner.test"}) {
		t.Fatalf("unexpected effective settings: workers=%d grpc=%q lease=%s inspect=%v http=%q origins=%v",
			cfg.Workers, cfg.GRPCAddr, cfg.TurnLease, cfg.Inspect, cfg.HTTPAddr, cfg.AllowedOrigins)
	}
}

func TestLoadConfigFileAcceptsTheProcessBudgetKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	if err := os.WriteFile(path, []byte("ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES: 1048576\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := valid()
	e["ROBOTELOS_GATEWAY_CONFIG_FILE"] = path
	cfg, err := LoadConfig(env(e))
	if err != nil || cfg.ProcessQueueBytes != 1048576 {
		t.Fatalf("process queue bytes = %d, err=%v", cfg.ProcessQueueBytes, err)
	}
}

// The old ROBOCOP_ file key and the two peer settings are not keys of the gateway file (ADR 0047,
// decision 4): the peer settings are environment-only.
func TestLoadConfigFileRefusesOldAndEnvironmentOnlyKeys(t *testing.T) {
	for _, key := range []string{"ROBOCOP_GATEWAY_PROCESS_QUEUE_BYTES", "ROBOTELOS_SSE_OWNER", "ROBOTELOS_SSE_PEER_DOMAIN"} {
		t.Run(key, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "gateway.yaml")
			if err := os.WriteFile(path, []byte(key+": x1048576\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			e := valid()
			e["ROBOTELOS_GATEWAY_CONFIG_FILE"] = path
			_, err := LoadConfig(env(e))
			if err == nil || !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "not a setting for this service") {
				t.Fatalf("file key %s: got %v, want it refused as not a setting for this service", key, err)
			}
		})
	}
}

// An old ROBOCOP_ name that is still set stops the start and names the new name, without echoing
// the value (ADR 0047, decision 4).
func TestLoadConfigRefusesTheOldRoboCoPNames(t *testing.T) {
	for old, renamed := range map[string]string{
		"ROBOCOP_SSE_OWNER":                   "ROBOTELOS_SSE_OWNER",
		"ROBOCOP_SSE_PEER_DOMAIN":             "ROBOTELOS_SSE_PEER_DOMAIN",
		"ROBOCOP_GATEWAY_PROCESS_QUEUE_BYTES": "ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES",
	} {
		t.Run(old, func(t *testing.T) {
			e := valid()
			e[old] = "s3cr3t-old-value"
			_, err := LoadConfig(env(e))
			if err == nil || !strings.Contains(err.Error(), old) || !strings.Contains(err.Error(), renamed) {
				t.Fatalf("%s set: got %v, want an error naming %s and %s", old, err, old, renamed)
			}
			if strings.Contains(err.Error(), "s3cr3t-old-value") {
				t.Fatalf("the error must not echo the value: %v", err)
			}
		})
	}
}

func TestLoadConfigReadsTheRenamedSettingsFromTheEnvironment(t *testing.T) {
	e := valid()
	e["ROBOTELOS_SSE_OWNER"] = "gateway-0"
	e["ROBOTELOS_SSE_PEER_DOMAIN"] = "gateway-peers.data.svc.cluster.local"
	e["ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES"] = "1048576"
	cfg, err := LoadConfig(env(e))
	if err != nil || cfg.SSEOwner != "gateway-0" || cfg.SSEPeerDomain != "gateway-peers.data.svc.cluster.local" || cfg.ProcessQueueBytes != 1048576 {
		t.Fatalf("owner=%q domain=%q queue=%d err=%v", cfg.SSEOwner, cfg.SSEPeerDomain, cfg.ProcessQueueBytes, err)
	}
}

func TestLoadConfigRejectsInvalidFile(t *testing.T) {
	for _, tc := range []struct{ name, yaml, want string }{
		{"malformed YAML", "ROBOTELOS_GATEWAY_WORKERS: [", "ROBOTELOS_GATEWAY_CONFIG_FILE"},
		{"duplicate key", "ROBOTELOS_GATEWAY_WORKERS: 3\nROBOTELOS_GATEWAY_WORKERS: 4", "already defined"},
		{"second document", "ROBOTELOS_GATEWAY_WORKERS: 3\n---\nROBOTELOS_GATEWAY_GRPC_ADDR: off", "single YAML document"},
		{"broken trailing document", "ROBOTELOS_GATEWAY_WORKERS: 3\n---\n[", "decode trailing YAML"},
		{"unknown key", "ROBOTELOS_GATEWAY_WORKRES: 3", "ROBOTELOS_GATEWAY_WORKRES"},
		{"non-gateway key", "ROBOTELOS_MODELS_INTERPRETER: model", "ROBOTELOS_MODELS_INTERPRETER"},
		{"collection", "ROBOTELOS_GATEWAY_WORKERS: [4]", "scalar"},
		{"null", "ROBOTELOS_GATEWAY_WORKERS: null", "scalar"},
		{"invalid setting", "ROBOTELOS_GATEWAY_WORKERS: 0", "must be a positive whole number"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "gateway.yaml")
			if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			e := valid()
			e["ROBOTELOS_GATEWAY_CONFIG_FILE"] = path
			_, err := LoadConfig(env(e))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestLoadConfigReportsEveryProblemAtOnce(t *testing.T) {
	_, err := LoadConfig(env(map[string]string{
		"ROBOTELOS_GATEWAY_WORKERS":    "many",
		"ROBOTELOS_GATEWAY_TURN_LEASE": "soon",
	}))
	if err == nil {
		t.Fatal("an invalid configuration must be refused")
	}
	for _, want := range []string{"ROBOTELOS_GATEWAY_WORKERS", "ROBOTELOS_GATEWAY_TURN_LEASE", "ROBOTELOS_GATEWAY_DATABASE_URL", "ROBOTELOS_GATEWAY_WORKER_DATABASE_URL", "ROBOTELOS_GATEWAY_TOKENS_FILE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error should name %s: %v", want, err)
		}
	}
}

func TestGRPCCanBeSwitchedOff(t *testing.T) {
	m := valid()
	m["ROBOTELOS_GATEWAY_GRPC_ADDR"] = "off"
	cfg, err := LoadConfig(env(m))
	if err != nil || cfg.GRPCAddr != "" {
		t.Fatalf("grpc off: %q %v", cfg.GRPCAddr, err)
	}
}

func TestLoadTokens(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := write("good.json", `{"tokens":{"a-long-secret":{"id":"par_a","account":"acct_1","display":"A"}}}`)
	tokens, err := LoadTokens(good)
	if err != nil || tokens["a-long-secret"].Account != "acct_1" {
		t.Fatalf("good file: %+v %v", tokens, err)
	}
	for name, text := range map[string]string{
		"empty":       `{"tokens":{}}`,
		"short token": `{"tokens":{"x":{"id":"par_a","account":"acct_1"}}}`,
		"no account":  `{"tokens":{"a-long-secret":{"id":"par_a"}}}`,
		"unknown key": `{"tokens":{"a-long-secret":{"id":"par_a","account":"a","role":"admin"}}}`,
		"not json":    `tokens`,
	} {
		if _, err := LoadTokens(write(name+".json", text)); err == nil {
			t.Errorf("%s: the file must be refused", name)
		}
	}
	if _, err := LoadTokens(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("a missing file must be an error")
	}
}

// newestVersion is the version of the newest file in the chain directory under db.
func newestVersion(t *testing.T, chain ...string) string {
	t.Helper()
	files, err := filepath.Glob(repo.Path(t, append(append([]string{"db"}, chain...), "*.sql")...))
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations of %v: %v %v", chain, files, err)
	}
	re := regexp.MustCompile(`^(\d{14})_`)
	var versions []string
	for _, f := range files {
		if m := re.FindStringSubmatch(filepath.Base(f)); m != nil {
			versions = append(versions, m[1])
		}
	}
	sort.Strings(versions)
	return versions[len(versions)-1]
}

// RequiredSchemaVersion must be the newest migration of the engine chain, or the gateway would start on a schema that
// lacks something it uses. Its database is the data database, which holds the engine chain and the data chain and no
// control chain; the newest control migration says nothing about it.
func TestRequiredSchemaVersionIsTheNewestEngineMigration(t *testing.T) {
	if got := newestVersion(t, "migrations"); got != RequiredSchemaVersion {
		t.Fatalf("RequiredSchemaVersion is %s but the newest engine migration is %s: update gateway.RequiredSchemaVersion", RequiredSchemaVersion, got)
	}
}

// RequiredDataSchemaVersion must be the newest migration of the data chain: the gateway's data pool refuses a database
// that has not recorded it.
func TestRequiredDataSchemaVersionIsTheNewestDataMigration(t *testing.T) {
	if got := newestVersion(t, "data", "migrations"); got != RequiredDataSchemaVersion {
		t.Fatalf("RequiredDataSchemaVersion is %s but the newest data migration is %s: update gateway.RequiredDataSchemaVersion", RequiredDataSchemaVersion, got)
	}
}

func TestJWTConfigurationIsValidated(t *testing.T) {
	m := valid()
	delete(m, "ROBOTELOS_GATEWAY_TOKENS_FILE")
	if _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "authentication is required") {
		t.Fatalf("no authentication at all must be refused: %v", err)
	}
	m["ROBOTELOS_GATEWAY_JWT_JWKS_URL"] = "https://idp.example.com/jwks"
	if _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "ISSUER") {
		t.Fatalf("JWT needs an issuer and an audience: %v", err)
	}
	m["ROBOTELOS_GATEWAY_JWT_ISSUER"], m["ROBOTELOS_GATEWAY_JWT_AUDIENCE"] = "https://idp.example.com", "robotelos"
	m["ROBOTELOS_GATEWAY_ENVIRONMENT"], m["ROBOTELOS_GATEWAY_FLEET_ID"] = "dev", gatewayFleet
	if _, err := LoadConfig(env(m)); err != nil {
		t.Fatalf("a complete JWT configuration is valid: %v", err)
	}
	m["ROBOTELOS_GATEWAY_JWT_SECRET_FILE"] = "/run/secret"
	if _, err := LoadConfig(env(m)); err == nil {
		t.Fatal("a secret and a JWKS URL together must be refused")
	}
}

func TestAuthenticatorAcceptsBothKindsOfToken(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	tokens := filepath.Join(dir, "tokens.json")
	if err := os.WriteFile(secret, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tokens, []byte(`{"tokens":{"dev-token-1":{"id":"par_dev","account":"acct_dev"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := (Config{JWTSecretFile: secret, JWTIssuer: "i", JWTAudience: "a", Environment: "dev", FleetID: gatewayFleet, TokensFile: tokens}).Authenticator()
	if err != nil {
		t.Fatal(err)
	}
	if p, err := a.Authenticate(t.Context(), "dev-token-1"); err != nil || p.ID != "par_dev" {
		t.Fatalf("%+v %v", p, err)
	}
	if _, err := a.Authenticate(t.Context(), "not-a-token"); err == nil {
		t.Fatal("an unknown token must be refused")
	}
	if _, err := (Config{}).Authenticator(); err == nil {
		t.Fatal("no providers must be an error")
	}
}

// A malformed value is reported by name, not silently replaced by its default.
func TestMalformedValuesAreRefusedByName(t *testing.T) {
	m := valid()
	m["ROBOTELOS_GATEWAY_MAX_CONNS"] = "0"
	m["ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT"] = "-5s"
	m["ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE"] = "maybe"
	_, err := LoadConfig(env(m))
	if err == nil {
		t.Fatal("malformed values must be refused")
	}
	for _, want := range []string{"ROBOTELOS_GATEWAY_MAX_CONNS", "ROBOTELOS_GATEWAY_SHUTDOWN_TIMEOUT", "ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error should name %s: %v", want, err)
		}
	}
}

func TestUnsafeDatabaseRoleIsOffUnlessAsked(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.AllowUnsafeDatabaseRole {
		t.Fatalf("default: %v %v", cfg.AllowUnsafeDatabaseRole, err)
	}
	m := valid()
	m["ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE"] = "true"
	if cfg, err = LoadConfig(env(m)); err != nil || !cfg.AllowUnsafeDatabaseRole {
		t.Fatalf("asked: %v %v", cfg.AllowUnsafeDatabaseRole, err)
	}
}

// The profiler listener is off unless asked for, accepts a loopback address, and refuses any other
// at startup, naming the variable: profiles hold memory and stacks.
func TestDiagnosticsAddressIsValidated(t *testing.T) {
	with := func(kv ...string) map[string]string {
		m := valid()
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.DiagAddr != "" {
		t.Fatalf("default: %q, %v: want the listener off", cfg.DiagAddr, err)
	}
	cfg, err = LoadConfig(env(with("ROBOTELOS_GATEWAY_DIAG_ADDR", "127.0.0.1:6060")))
	if err != nil || cfg.DiagAddr != "127.0.0.1:6060" || cfg.DiagAllowRemote {
		t.Fatalf("loopback: %+v, %v", cfg, err)
	}
	_, err = LoadConfig(env(with("ROBOTELOS_GATEWAY_DIAG_ADDR", ":6060")))
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_DIAG_ADDR") || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("a public address must be refused by name: %v", err)
	}
	cfg, err = LoadConfig(env(with("ROBOTELOS_GATEWAY_DIAG_ADDR", ":6060", "ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE", "true")))
	if err != nil || !cfg.DiagAllowRemote || cfg.DiagAddr != ":6060" {
		t.Fatalf("explicitly allowed: %+v, %v", cfg, err)
	}
	if _, err = LoadConfig(env(with("ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE", "maybe"))); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE") {
		t.Fatalf("a malformed flag must be refused by name: %v", err)
	}
}

// The allowed origins are a comma separated list. They are checked when the configuration is
// loaded, and a bad one is refused by the name of the variable.
func TestAllowedOriginsAreValidated(t *testing.T) {
	with := func(v string) map[string]string {
		m := valid()
		m["ROBOTELOS_GATEWAY_ALLOWED_ORIGINS"] = v
		return m
	}
	cfg, err := LoadConfig(env(valid()))
	if err != nil || len(cfg.AllowedOrigins) != 0 {
		t.Fatalf("default: %v, %v: want no allowed origin", cfg.AllowedOrigins, err)
	}
	cfg, err = LoadConfig(env(with(" app.example.com , *.partner.test ,https://secure.example.org")))
	if err != nil || strings.Join(cfg.AllowedOrigins, "|") != "app.example.com|*.partner.test|https://secure.example.org" {
		t.Fatalf("%v, %v", cfg.AllowedOrigins, err)
	}
	for _, bad := range []string{"*", "app.example.com,*", "a,,b", "[x", "https://*"} {
		_, err := LoadConfig(env(with(bad)))
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_ALLOWED_ORIGINS") {
			t.Errorf("%q: got %v, want an error naming ROBOTELOS_GATEWAY_ALLOWED_ORIGINS", bad, err)
		}
	}
}

// The limits per principal are off by default of the config (zero selects the server's defaults);
// a number sets one, "off" switches it off, and anything else is refused by name.
func TestPrincipalLimitsAreConfigurable(t *testing.T) {
	with := func(kv ...string) map[string]string {
		m := valid()
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.MaxConnectionsPerPrincipal != 0 || cfg.MaxSubscriptionsPerConnection != 0 || cfg.CommandRate != 0 || cfg.CommandBurst != 0 {
		t.Fatalf("default: %+v, %v: want zeros, which select the server defaults", cfg, err)
	}
	cfg, err = LoadConfig(env(with(
		"ROBOTELOS_GATEWAY_MAX_CONNECTIONS_PER_PRINCIPAL", "5", "ROBOTELOS_GATEWAY_MAX_SUBSCRIPTIONS_PER_CONNECTION", "7",
		"ROBOTELOS_GATEWAY_COMMAND_RATE", "2.5", "ROBOTELOS_GATEWAY_COMMAND_BURST", "9")))
	if err != nil || cfg.MaxConnectionsPerPrincipal != 5 || cfg.MaxSubscriptionsPerConnection != 7 || cfg.CommandRate != 2.5 || cfg.CommandBurst != 9 {
		t.Fatalf("%+v, %v", cfg, err)
	}
	cfg, err = LoadConfig(env(with(
		"ROBOTELOS_GATEWAY_MAX_CONNECTIONS_PER_PRINCIPAL", "off", "ROBOTELOS_GATEWAY_MAX_SUBSCRIPTIONS_PER_CONNECTION", "OFF", "ROBOTELOS_GATEWAY_COMMAND_RATE", "off")))
	if err != nil || cfg.MaxConnectionsPerPrincipal != -1 || cfg.MaxSubscriptionsPerConnection != -1 || cfg.CommandRate != -1 {
		t.Fatalf("off: %+v, %v: want -1, which switches the limit off", cfg, err)
	}
	for _, name := range []string{
		"ROBOTELOS_GATEWAY_MAX_CONNECTIONS_PER_PRINCIPAL", "ROBOTELOS_GATEWAY_MAX_SUBSCRIPTIONS_PER_CONNECTION",
		"ROBOTELOS_GATEWAY_COMMAND_RATE", "ROBOTELOS_GATEWAY_COMMAND_BURST",
	} {
		for _, bad := range []string{"many", "0", "-3", "1e999"} {
			if _, err := LoadConfig(env(with(name, bad))); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: got %v, want an error naming the variable", name, bad, err)
			}
		}
	}
	if _, err := LoadConfig(env(with("ROBOTELOS_GATEWAY_COMMAND_BURST", "off"))); err == nil {
		t.Error("a burst cannot be switched off: switch the rate off")
	}
}

func TestProcessQueueBudgetIsConfigurable(t *testing.T) {
	with := func(value string) map[string]string {
		m := valid()
		m["ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES"] = value
		return m
	}
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.ProcessQueueBytes != 0 {
		t.Fatalf("default: process queue bytes = %d, err=%v; want server default", cfg.ProcessQueueBytes, err)
	}
	cfg, err = LoadConfig(env(with("1048576")))
	if err != nil || cfg.ProcessQueueBytes != 1048576 {
		t.Fatalf("explicit: process queue bytes = %d, err=%v", cfg.ProcessQueueBytes, err)
	}
	cfg, err = LoadConfig(env(with("0")))
	if err != nil || cfg.ProcessQueueBytes != 0 {
		t.Fatalf("zero: process queue bytes = %d, err=%v; want server default", cfg.ProcessQueueBytes, err)
	}
	cfg, err = LoadConfig(env(with("off")))
	if err != nil || cfg.ProcessQueueBytes != -1 {
		t.Fatalf("off: process queue bytes = %d, err=%v", cfg.ProcessQueueBytes, err)
	}
	for _, value := range []string{"many", "-3", "1e999"} {
		if _, err := LoadConfig(env(with(value))); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES") {
			t.Errorf("value %q: got %v, want named validation error", value, err)
		}
	}
}

func TestTheEndUserIdentityNeedsJWTAuthenticationAndNamedClaims(t *testing.T) {
	m := valid()
	m["ROBOTELOS_GATEWAY_JWT_LABEL_CLAIMS"] = "tier, region"
	if _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "LABEL_CLAIMS") {
		t.Fatalf("label claims without JWT authentication must be refused: %v", err)
	}
	m["ROBOTELOS_GATEWAY_JWT_JWKS_URL"] = "https://idp.example.com/jwks"
	m["ROBOTELOS_GATEWAY_JWT_ISSUER"], m["ROBOTELOS_GATEWAY_JWT_AUDIENCE"] = "https://idp.example.com", "robotelos"
	m["ROBOTELOS_GATEWAY_ENVIRONMENT"], m["ROBOTELOS_GATEWAY_FLEET_ID"] = "dev", gatewayFleet
	cfg, err := LoadConfig(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.JWTLabelClaims, ","); got != "tier,region" {
		t.Fatalf("claims = %q, want tier,region", got)
	}
	m["ROBOTELOS_GATEWAY_JWT_LABEL_CLAIMS"] = "tier,,region"
	if _, err := LoadConfig(env(m)); err == nil {
		t.Fatal("an empty claim name must be refused")
	}
}

func TestIdentityAuthenticationIsOffUnlessClaimsAreNamed(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "secret")
	if err := os.WriteFile(secret, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := Config{JWTSecretFile: secret, JWTIssuer: "i", JWTAudience: "a", Environment: "dev", FleetID: gatewayFleet}
	if id, err := base.IdentityAuthenticator(); err != nil || id != nil {
		t.Fatalf("without label claims: %v, %v; want none", id, err)
	}
	base.JWTLabelClaims = []string{"tier"}
	id, err := base.IdentityAuthenticator()
	if err != nil || id == nil {
		t.Fatalf("with label claims: %v, %v", id, err)
	}
}

// The gateway's agent is the goal agent unless the mock is asked for by name. A gateway
// without the models of the goal agent does not start; it does not fall back to the mock.
func TestTheGoalAgentIsTheDefaultAndNeedsItsModels(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Agent != AgentGoal || cfg.Models.OllamaURL != "http://127.0.0.1:11434" || cfg.Models.Interpreter.Name != "qwen3:8b" || cfg.Models.Narrator.Name != "qwen3:8b" {
		t.Errorf("%+v", cfg)
	}
	m := valid()
	delete(m, "ROBOTELOS_MODELS_OLLAMA_URL")
	delete(m, "ROBOTELOS_MODELS_INTERPRETER")
	_, err = LoadConfig(env(m))
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_OLLAMA_URL") || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_INTERPRETER") {
		t.Errorf("a gateway without models must be refused, and name what is missing: %v", err)
	}
}

func TestTheMockAgentIsKeptForDevelopmentAndNeedsNoModels(t *testing.T) {
	m := valid()
	delete(m, "ROBOTELOS_MODELS_OLLAMA_URL")
	delete(m, "ROBOTELOS_MODELS_INTERPRETER")
	delete(m, "ROBOTELOS_MODELS_NARRATOR")
	m["ROBOTELOS_GATEWAY_AGENT"] = "mock"
	cfg, err := LoadConfig(env(m))
	if err != nil || cfg.Agent != AgentMock {
		t.Fatalf("%+v %v", cfg, err)
	}
	m["ROBOTELOS_GATEWAY_AGENT"] = "concierge"
	if _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_AGENT") {
		t.Errorf("an unknown agent must be refused by name: %v", err)
	}
}

func TestTheInspectionOfConversationsIsOffUnlessAskedAndMustBeABoolean(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.Inspect {
		t.Fatalf("it is off by default: %+v %v", cfg, err)
	}
	m := valid()
	m["ROBOTELOS_GATEWAY_INSPECT"] = "true"
	if cfg, err = LoadConfig(env(m)); err != nil || !cfg.Inspect {
		t.Errorf("%+v %v", cfg, err)
	}
	m["ROBOTELOS_GATEWAY_INSPECT"] = "maybe"
	if _, err = LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_INSPECT") {
		t.Errorf("a malformed value is named: %v", err)
	}
}

// The gateway shows the interpreter the ids of the capabilities for orientation and counts them in the inspection. An
// engine that can create agent drafts offers agent.create_draft, so the gateway of the same deployment must know it, or a
// request to create an agent would be taken for something nobody can do.
func TestTheGatewayKnowsTheAuthoringCapabilityOnlyWhenTheDeploymentOffersIt(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.AuthoringCapability {
		t.Fatalf("default = %+v, %v; want the authoring capability off", cfg, err)
	}
	if slices.Contains(capabilityIDs(cfg), "agent.create_draft") || slices.Contains(inspectionIDs(cfg), "agent.create_draft") {
		t.Fatal("agent.create_draft is shown without the setting")
	}
	on := valid()
	on["ROBOTELOS_GATEWAY_AUTHORING_CAPABILITY"] = "true"
	cfg, err = LoadConfig(env(on))
	if err != nil || !cfg.AuthoringCapability {
		t.Fatalf("on = %+v, %v", cfg, err)
	}
	if !slices.Contains(capabilityIDs(cfg), "agent.create_draft") || !slices.Contains(inspectionIDs(cfg), "agent.create_draft") {
		t.Fatal("the setting does not show agent.create_draft to the interpreter and the inspection")
	}
	if !slices.Contains(capabilityIDs(cfg), "reminder.create") {
		t.Fatal("the product capabilities must stay")
	}
	on["ROBOTELOS_GATEWAY_AUTHORING_CAPABILITY"] = "maybe"
	if _, err := LoadConfig(env(on)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_AUTHORING_CAPABILITY") {
		t.Fatalf("a malformed value = %v, want it named", err)
	}
}

// The target the gateway states is optional: unset means it says nothing. A value is checked
// when the configuration loads, and a bad one is refused by the name of the variable.
func TestTargetStatementIsOptionalAndValidated(t *testing.T) {
	with := func(kv ...string) map[string]string {
		m := valid()
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.Environment != "" || cfg.EffectsMode != "" {
		t.Fatalf("default: %+v, %v: want nothing stated", cfg, err)
	}
	cfg, err = LoadConfig(env(with("ROBOTELOS_GATEWAY_ENVIRONMENT", "stg", "ROBOTELOS_GATEWAY_EFFECTS", "sandbox")))
	if err != nil || cfg.Environment != "stg" || cfg.EffectsMode != "sandbox" {
		t.Fatalf("set: %+v, %v", cfg, err)
	}
	for _, c := range [][2]string{{"ROBOTELOS_GATEWAY_ENVIRONMENT", "production"}, {"ROBOTELOS_GATEWAY_EFFECTS", "fake"}} {
		_, err := LoadConfig(env(with(c[0], c[1])))
		if err == nil || !strings.Contains(err.Error(), c[0]) {
			t.Errorf("%s=%q: got %v, want an error naming %s", c[0], c[1], err, c[0])
		}
	}
}

const dataURL = "postgres://robotelos_agent:s3cr3t-pw@data-db/robotelos_data"

func TestDataURLIsOptionalAndOffByDefault(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.DataDatabaseURL != "" {
		t.Fatalf("unset must stay off: %q %v", cfg.DataDatabaseURL, err)
	}
}

func TestDataURLNeedsAnEnvironmentAndTheGoalAgent(t *testing.T) {
	e := valid()
	e["ROBOTELOS_GATEWAY_DATA_URL"] = dataURL
	_, err := LoadConfig(env(e))
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_ENVIRONMENT") {
		t.Fatalf("a data URL without an environment must be refused: %v", err)
	}
	e["ROBOTELOS_GATEWAY_ENVIRONMENT"] = "dev"
	cfg, err := LoadConfig(env(e))
	if err != nil || cfg.DataDatabaseURL != dataURL+"?idle_in_transaction_session_timeout=10000&lock_timeout=10000" || cfg.Environment != "dev" {
		t.Fatalf("valid: %+v %v", cfg, err)
	}
	e["ROBOTELOS_GATEWAY_AGENT"] = "mock"
	_, err = LoadConfig(env(e))
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_DATA_URL") || !strings.Contains(err.Error(), "goal") {
		t.Fatalf("a data URL with the mock agent must be refused: %v", err)
	}
	if strings.Contains(err.Error(), "s3cr3t-pw") {
		t.Fatalf("the error must not echo the URL: %v", err)
	}
}

func TestGatewaySSERoutingUsesConfiguredPodAndPeerDomain(t *testing.T) {
	settings := valid()
	settings["ROBOTELOS_SSE_OWNER"] = "gateway-0"
	settings["ROBOTELOS_SSE_PEER_DOMAIN"] = "gateway-peers.data.svc.cluster.local"
	cfg, err := LoadConfig(env(settings))
	if err != nil {
		t.Fatal(err)
	}
	if routing, err := cfg.sseRouting(); err != nil || routing == nil {
		t.Fatalf("valid peer route: routing enabled = %v, error = %v", routing != nil, err)
	}
	cfg.HTTPAddr = ":0"
	if _, err := cfg.sseRouting(); err == nil {
		t.Fatal("routing accepted an ephemeral HTTP listen port")
	}
}

func TestDatabaseURLsCarryTheLockBoundOfTheEnvironment(t *testing.T) {
	for _, c := range []struct{ set, want string }{{"2s", "2000"}, {"", "10000"}} {
		e := valid()
		e["ROBOTELOS_GATEWAY_ENVIRONMENT"], e["ROBOTELOS_GATEWAY_DATA_URL"] = "dev", dataURL
		if c.set != "" {
			e["ROBOTELOS_DB_LOCK_TIMEOUT"] = c.set
		}
		cfg, err := LoadConfig(env(e))
		if err != nil {
			t.Fatal(err)
		}
		for name, u := range map[string]string{"app": cfg.DatabaseURL, "worker": cfg.WorkerDatabaseURL, "data": cfg.DataDatabaseURL} {
			if !strings.HasSuffix(u, "lock_timeout="+c.want) {
				t.Errorf("set %q: %s url = %q, want lock_timeout=%s", c.set, name, u, c.want)
			}
		}
	}
	for _, bad := range []string{"0", "500us", "garbage"} {
		e := valid()
		e["ROBOTELOS_DB_LOCK_TIMEOUT"] = bad
		if _, err := LoadConfig(env(e)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_LOCK_TIMEOUT") {
			t.Fatalf("bound %q: %v", bad, err)
		}
	}
}

// ADR 0047, decision 1 (issue #482): the four boolean settings are trimmed before strconv.ParseBool; unset, empty or
// only spaces keeps the default (off); a value that does not parse is refused by the name of the variable.
func TestBooleanSettingsAreTrimmedAndEmptyMeansTheDefault(t *testing.T) {
	read := map[string]func(Config) bool{
		"ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE": func(c Config) bool { return c.AllowUnsafeDatabaseRole },
		"ROBOTELOS_GATEWAY_INSPECT":                    func(c Config) bool { return c.Inspect },
		"ROBOTELOS_GATEWAY_A2A":                        func(c Config) bool { return c.A2A },
		"ROBOTELOS_GATEWAY_DIAG_ALLOW_REMOTE":          func(c Config) bool { return c.DiagAllowRemote },
	}
	for name, get := range read {
		for v, want := range map[string]bool{" true ": true, "\tTRUE": true, "1 ": true, " t": true, " false ": false, " 0": false, "   ": false, "": false} {
			m := valid()
			if name == "ROBOTELOS_GATEWAY_A2A" {
				m = a2aEnv() // A2A switched on needs its data URL, environment and public URL
			}
			m[name] = v
			if cfg, err := LoadConfig(env(m)); err != nil || get(cfg) != want {
				t.Errorf("%s=%q: %v, %v; want %v", name, v, get(cfg), err, want)
			}
		}
		for _, v := range []string{"yes", " yes ", "TRUE1", "on"} {
			m := valid()
			m[name] = v
			if _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: err = %v; want a refusal that names the variable", name, v, err)
			}
		}
	}
}

// The signed observation ingress (ADR 0052 decision 3) is off unless a keys file is named.
func TestTheObservationIngressIsOffUnlessAKeysFileIsNamed(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.ObservationKeysFile != "" {
		t.Fatalf("it is off by default: %q %v", cfg.ObservationKeysFile, err)
	}
	m := valid()
	m["ROBOTELOS_GATEWAY_OBSERVATION_KEYS_FILE"] = "/run/secrets/observation-keys.json"
	if cfg, err = LoadConfig(env(m)); err != nil || cfg.ObservationKeysFile != "/run/secrets/observation-keys.json" {
		t.Errorf("%q %v", cfg.ObservationKeysFile, err)
	}
}

// ADR 0063, robotelos/robotelos#593: the personal agents are named by id, and they need the environment, which is part of an assistant.
func TestPersonalAgentsAreNamedAndNeedTheEnvironment(t *testing.T) {
	m := valid()
	m["ROBOTELOS_GATEWAY_ENVIRONMENT"] = "stg"
	m["ROBOTELOS_GATEWAY_PERSONAL_AGENTS"] = " concierge , 6f1c2b8e-0000-4000-8000-000000000001"
	cfg, err := LoadConfig(env(m))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.personal("concierge") || !cfg.personal("6f1c2b8e-0000-4000-8000-000000000001") || cfg.personal("mock") {
		t.Errorf("personal agents %q", cfg.PersonalAgents)
	}
	if cfg, err := LoadConfig(env(valid())); err != nil || len(cfg.PersonalAgents) != 0 {
		t.Errorf("unset: %q, %v; want none", cfg.PersonalAgents, err)
	}
	for name, change := range map[string]func(map[string]string){
		"an empty id":        func(m map[string]string) { m["ROBOTELOS_GATEWAY_PERSONAL_AGENTS"] = "concierge,," },
		"no environment set": func(m map[string]string) { delete(m, "ROBOTELOS_GATEWAY_ENVIRONMENT") },
	} {
		m := valid()
		m["ROBOTELOS_GATEWAY_ENVIRONMENT"] = "stg"
		m["ROBOTELOS_GATEWAY_PERSONAL_AGENTS"] = "concierge"
		change(m)
		if _, err := LoadConfig(env(m)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_PERSONAL_AGENTS") {
			t.Errorf("%s: %v; want a refusal that names the variable", name, err)
		}
	}
}

// The installation's rate of new goals per person (ADR 0065 decision 6) is a whole number from 1 to 120; unset leaves the engine's default.
func TestTheRateOfNewGoalsIsReadWithinItsBounds(t *testing.T) {
	cfg, err := LoadConfig(env(valid()))
	if err != nil || cfg.GoalAdmissionsPerMinute != 0 {
		t.Fatalf("unset: %d %v", cfg.GoalAdmissionsPerMinute, err)
	}
	for v, want := range map[string]int{"1": 1, "30": 30, "120": 120} {
		e := valid()
		e["ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE"] = v
		if cfg, err := LoadConfig(env(e)); err != nil || cfg.GoalAdmissionsPerMinute != want {
			t.Errorf("%s: %d %v", v, cfg.GoalAdmissionsPerMinute, err)
		}
	}
	for _, v := range []string{"0", "121", "-3", "ten", "2.5"} {
		e := valid()
		e["ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE"] = v
		if _, err := LoadConfig(env(e)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_GOAL_ADMISSIONS_PER_MINUTE") {
			t.Errorf("%s was taken: %v", v, err)
		}
	}
}
