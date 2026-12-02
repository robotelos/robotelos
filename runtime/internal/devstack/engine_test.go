// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A state made before the engine was part of the stack has no password for it: it gets one, and keeps every other secret, so that the data
// and the token of a stack that exists stay as they are.
func TestAStateWithoutAnEnginePasswordGetsOneAndKeepsTheRest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dev")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"postgres_password":"aa","app_password":"bb","worker_password":"cc","token":"dd"}`
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := LoadOrCreateState(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.PostgresPassword != "aa" || st.AppPassword != "bb" || st.WorkerPassword != "cc" || st.Token != "dd" {
		t.Errorf("an existing secret was changed: %+v", st)
	}
	if len(st.EnginePassword) < 32 || !hexRe.MatchString(st.EnginePassword) {
		t.Errorf("the engine password: %q", st.EnginePassword)
	}
	again, err := LoadOrCreateState(dir)
	if err != nil || again != st {
		t.Errorf("the new password must be kept: %+v %v", again, err)
	}
	fresh, err := LoadOrCreateState(filepath.Join(t.TempDir(), "new"))
	if err != nil || fresh.EnginePassword == "" || fresh.EnginePassword == fresh.AppPassword {
		t.Errorf("a new state has its own engine password: %+v %v", fresh, err)
	}
}

func TestTheEngineHasALoginRoleInItsGroup(t *testing.T) {
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", EnginePassword: "ee", Token: "dd"}
	stmts := strings.Join(roleStatements(st), "\n")
	for _, want := range []string{"CREATE ROLE robotelos_dev_engine", "NOBYPASSRLS PASSWORD 'ee'", "GRANT robotelos_engine TO robotelos_dev_engine"} {
		if !strings.Contains(stmts, want) {
			t.Errorf("role setup lacks %q:\n%s", want, stmts)
		}
	}
}

// The engine of the local stack works with what the gateway works with: the same database, the sandbox for the table and the taxi, the
// capabilities for tests (the ride that waits for a yes, when asked for), and the models the operator gave. A goal agent without models is refused by name.
func TestTheLocalEngineIsConfiguredLikeTheGatewayAndBooksIntoTheSandbox(t *testing.T) {
	o := Options{StateDir: t.TempDir()}.withDefaults()
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", EnginePassword: "ee", Token: "dd"}
	t.Cleanup(func() { lookupEnv = os.Getenv })
	lookupEnv = func(k string) string {
		return map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal", "ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434", "ROBOTELOS_MODELS_INTERPRETER": "qwen3:8b", "ROBOTELOS_MODELS_NARRATOR": "qwen3:8b", "ROBOTELOS_MODELS_PLANNER": "qwen3:8b", "ROBOTELOS_ENGINE_ZONE": "Europe/Berlin"}[k]
	}
	cfg, err := engineConfig(o, st, "http://127.0.0.1:8793")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cfg.DatabaseURL, "robotelos_dev_engine:ee@127.0.0.1:5433") || !strings.Contains(cfg.AppDatabaseURL, "robotelos_dev_app:bb@127.0.0.1:5433") {
		t.Errorf("database URLs: %s %s", cfg.DatabaseURL, cfg.AppDatabaseURL)
	}
	if cfg.RestaurantURL != "http://127.0.0.1:8793" || cfg.TaxiURL != "http://127.0.0.1:8793" || cfg.TestCapabilities {
		t.Errorf("sandbox and test capabilities: %+v", cfg)
	}
	if cfg.Zone != "Europe/Berlin" || cfg.Models.Planner.Name != "qwen3:8b" || cfg.Owner == "" {
		t.Errorf("zone, models and owner: %+v", cfg)
	}
	lookupEnv = func(k string) string { return map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal"}[k] }
	if _, err := engineConfig(o, st, ""); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_MODELS_OLLAMA_URL") {
		t.Errorf("an engine without models is refused by name: %v", err)
	}
}

// The lifetime of a question that the operator chose reaches the engine of the local stack.
func TestTheLifetimeOfAQuestionReachesTheLocalEngine(t *testing.T) {
	o := Options{StateDir: t.TempDir()}.withDefaults()
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", EnginePassword: "ee", Token: "dd"}
	t.Cleanup(func() { lookupEnv = os.Getenv })
	base := map[string]string{"ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434", "ROBOTELOS_MODELS_NARRATOR": "m", "ROBOTELOS_MODELS_PLANNER": "m", "ROBOTELOS_MODELS_INTERPRETER": "m"}
	lookupEnv = func(k string) string { return base[k] }
	if cfg, err := engineConfig(o, st, ""); err != nil || cfg.InputTTL != 0 {
		t.Fatalf("the engine's own lifetime unless asked: %+v %v", cfg.InputTTL, err)
	}
	base["ROBOTELOS_ENGINE_INPUT_TTL"] = "20m"
	if cfg, err := engineConfig(o, st, ""); err != nil || cfg.InputTTL.Minutes() != 20 {
		t.Errorf("a lifetime: %+v %v", cfg.InputTTL, err)
	}
}

// The capabilities for tests (test.ride books "a taxi") are not offered next to the real ones unless the operator asks: a planner that
// picks one books nothing in the sandbox, and the read-back would judge the run wrongly (found by the review of the capability catalog).
func TestTheCapabilitiesForTestsAreOfferedOnlyWhenTheOperatorAsksForThem(t *testing.T) {
	o := Options{StateDir: t.TempDir()}.withDefaults()
	st := State{PostgresPassword: "aa", AppPassword: "bb", WorkerPassword: "cc", EnginePassword: "ee", Token: "dd"}
	t.Cleanup(func() { lookupEnv = os.Getenv })
	base := map[string]string{"ROBOTELOS_GATEWAY_AGENT": "goal", "ROBOTELOS_MODELS_OLLAMA_URL": "http://127.0.0.1:11434", "ROBOTELOS_MODELS_INTERPRETER": "m", "ROBOTELOS_MODELS_NARRATOR": "m", "ROBOTELOS_MODELS_PLANNER": "m"}
	lookupEnv = func(k string) string { return base[k] }
	if cfg, err := engineConfig(o, st, ""); err != nil || cfg.TestCapabilities {
		t.Fatalf("not asked for, offered: %+v %v", cfg, err)
	}
	base["ROBOTELOS_ENGINE_TEST_CAPABILITIES"] = "true"
	if cfg, err := engineConfig(o, st, ""); err != nil || !cfg.TestCapabilities {
		t.Fatalf("asked for, not offered: %+v %v", cfg, err)
	}
}
