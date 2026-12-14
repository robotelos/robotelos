// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/platform/roles"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func quiet() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

func names(rs []roles.Role) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Name)
	}
	return out
}

// With nothing configured the process is the dispatch worker, as it was before roles existed.
func TestBuildDefaultsToTheDispatchWorker(t *testing.T) {
	rs, err := build(env(nil), quiet())
	if err != nil || len(rs) != 1 || rs[0].Name != "dispatch" {
		t.Fatalf("%v, %v", names(rs), err)
	}
}

// The gateway role's configuration is checked before anything starts, and its problems are
// reported as configuration errors, which the command turns into exit status 2.
func TestBuildChecksTheGatewayConfigurationAtStartup(t *testing.T) {
	_, err := build(env(map[string]string{"ROBOTELOS_DATAPLANE_ROLES": "gateway"}), quiet())
	var ce *ConfigError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "ROBOTELOS_GATEWAY_DATABASE_URL") {
		t.Fatalf("got %v, want a ConfigError that names the missing gateway setting", err)
	}
	_, err = build(env(map[string]string{"ROBOTELOS_DATAPLANE_ROLES": "bogus"}), quiet())
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "ROBOTELOS_DATAPLANE_ROLES") {
		t.Fatalf("got %v, want a ConfigError for the roles", err)
	}
}

// An old ROBOCOP_ name that is still set is a configuration error (exit status 2) that names the
// new name (ADR 0047, decision 4).
func TestBuildRefusesAnOldGatewayNameAsAConfigError(t *testing.T) {
	for _, tc := range []struct{ old, renamed string }{
		{"ROBOCOP_SSE_OWNER", "ROBOTELOS_SSE_OWNER"},
		{"ROBOCOP_SSE_PEER_DOMAIN", "ROBOTELOS_SSE_PEER_DOMAIN"},
		{"ROBOCOP_GATEWAY_PROCESS_QUEUE_BYTES", "ROBOTELOS_GATEWAY_PROCESS_QUEUE_BYTES"},
	} {
		t.Run(tc.old, func(t *testing.T) {
			e := map[string]string{
				"ROBOTELOS_DATAPLANE_ROLES":             "gateway",
				"ROBOTELOS_GATEWAY_DATABASE_URL":        "postgres://app@db/robotelos",
				"ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": "postgres://worker@db/robotelos",
				"ROBOTELOS_GATEWAY_TOKENS_FILE":         "/etc/robotelos/tokens.json",
				"ROBOTELOS_GATEWAY_AGENT":               "mock",
				tc.old:                                  "1",
			}
			rs, err := build(env(e), quiet())
			var ce *ConfigError
			if len(rs) != 0 || !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.renamed) {
				t.Fatalf("roles=%v, err=%v; want a ConfigError that names %s", names(rs), err, tc.renamed)
			}
		})
	}
}

func TestBuildLoadsTheGatewayFileBeforeStartingRoles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway.yaml")
	e := map[string]string{
		"ROBOTELOS_DATAPLANE_ROLES":             "dispatch,gateway",
		"ROBOTELOS_GATEWAY_CONFIG_FILE":         path,
		"ROBOTELOS_GATEWAY_DATABASE_URL":        "postgres://app@db/robotelos",
		"ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": "postgres://worker@db/robotelos",
	}
	rs, err := build(env(e), quiet())
	var ce *ConfigError
	if len(rs) != 0 || !errors.As(err, &ce) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: roles=%v, err=%v", names(rs), err)
	}
	raw := "ROBOTELOS_GATEWAY_AGENT: mock\nROBOTELOS_GATEWAY_TOKENS_FILE: tokens.json\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	rs, err = build(env(e), quiet())
	if err != nil || strings.Join(names(rs), ",") != "dispatch,gateway" {
		t.Fatalf("configured file: roles=%v, err=%v", names(rs), err)
	}
}

func TestBuildMakesTheRolesThatWereAskedFor(t *testing.T) {
	e := map[string]string{
		"ROBOTELOS_DATAPLANE_ROLES":             "gateway,dispatch",
		"ROBOTELOS_GATEWAY_DATABASE_URL":        "postgres://app@db/robotelos",
		"ROBOTELOS_GATEWAY_WORKER_DATABASE_URL": "postgres://worker@db/robotelos",
		"ROBOTELOS_GATEWAY_TOKENS_FILE":         "/etc/robotelos/tokens.json",
		"ROBOTELOS_MODELS_OLLAMA_URL":           "http://127.0.0.1:11434",
		"ROBOTELOS_MODELS_INTERPRETER":          "qwen3:8b",
		"ROBOTELOS_MODELS_NARRATOR":             "qwen3:8b",
	}
	rs, err := build(env(e), quiet())
	if err != nil || strings.Join(names(rs), ",") != "gateway,dispatch" {
		t.Fatalf("%v, %v", names(rs), err)
	}
	e["ROBOTELOS_DATAPLANE_ROLES"] = "gateway"
	rs, err = build(env(e), quiet())
	if err != nil || strings.Join(names(rs), ",") != "gateway" {
		t.Fatalf("%v, %v", names(rs), err)
	}
}

// Run refuses a bad configuration before it starts anything, and the error says why.
func TestRunRefusesABadConfigurationWithoutStartingAnything(t *testing.T) {
	err := Run(t.Context(), env(map[string]string{"ROBOTELOS_DATAPLANE_ROLES": "bogus"}), quiet())
	var ce *ConfigError
	if !errors.As(err, &ce) || errors.Unwrap(err) == nil {
		t.Fatalf("got %v, want a ConfigError that wraps its cause", err)
	}
}

// The engine role carries the engine of ADR 0002. Its configuration is checked before anything
// starts, and a missing model or database is a start-up error, not a role that pretends.
func TestBuildChecksTheEngineConfigurationAtStartup(t *testing.T) {
	_, err := build(env(map[string]string{"ROBOTELOS_DATAPLANE_ROLES": "engine"}), quiet())
	if _, ok := errors.AsType[*ConfigError](err); !ok {
		t.Fatalf("got %v, want a ConfigError", err)
	}
	for _, want := range []string{"ROBOTELOS_ENGINE_DATABASE_URL", "ROBOTELOS_ENGINE_APP_DATABASE_URL", "ROBOTELOS_MODELS_OLLAMA_URL", "ROBOTELOS_MODELS_NARRATOR", "ROBOTELOS_MODELS_PLANNER"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error must name %s: %v", want, err)
		}
	}
}

func TestBuildMakesTheEngineRoleFromACompleteConfiguration(t *testing.T) {
	rs, err := build(env(engineEnv()), quiet())
	if err != nil || strings.Join(names(rs), ",") != "engine" {
		t.Fatalf("%v, %v", names(rs), err)
	}
}

func TestBuildReadsTheEngineFileAndRejectsInvalidDispatchBeforeStartup(t *testing.T) {
	e := engineEnv()
	e["ROBOTELOS_DATAPLANE_ROLES"] = "engine,dispatch"
	path := filepath.Join(t.TempDir(), "engine.yaml")
	e["ROBOTELOS_ENGINE_CONFIG_FILE"] = path
	if err := os.WriteFile(path, []byte("ROBOTELOS_ENGINE_LEASE: 90s\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadEngineConfig(env(e))
	if err != nil || cfg.Lease != 90*time.Second {
		t.Fatalf("engine lease from file: %s, error=%v", cfg.Lease, err)
	}
	e["ROBOTELOS_DATABASE_URL"] = "postgres://dispatch@localhost/robotelos"
	rs, err := build(env(e), quiet())
	if len(rs) != 0 || err == nil || !strings.Contains(err.Error(), "ROBOTELOS_SUBSTRATE_ADDRESS") {
		t.Fatalf("invalid dispatch: roles=%v error=%v", rs, err)
	}
}
