// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadFromAppliesLocalDefaults(t *testing.T) {
	cfg, err := LoadFrom(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddress != ":8080" || cfg.RuntimeGRPCAddress != "127.0.0.1:8082" || cfg.DatabaseURL != "" ||
		cfg.Substrate.Enabled() || cfg.Substrate.HarnessPort != 9090 {
		t.Fatalf("defaults wrong: %+v", cfg)
	}
}

func TestLoadFromReadsTheGivenEnvironmentOnly(t *testing.T) {
	t.Setenv("ROBOTELOS_HTTP_ADDR", ":1") // the process environment must not leak into LoadFrom
	cfg, err := LoadFrom(env(map[string]string{
		"ROBOTELOS_HTTP_ADDR": ":9", "ROBOTELOS_RUNTIME_GRPC_ADDR": ":10", "ROBOTELOS_DATABASE_URL": "postgres://x",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddress != ":9" || cfg.RuntimeGRPCAddress != ":10" || cfg.DatabaseURL != "postgres://x" {
		t.Fatalf("not read from the given environment: %+v", cfg)
	}
}

func TestLoadFromChecksTheSubstrateSettings(t *testing.T) {
	if _, err := LoadFrom(env(map[string]string{"ROBOTELOS_SUBSTRATE_ADDRESS": "x:1"})); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_SUBSTRATE_CA_FILE") {
		t.Fatalf("got %v, want the missing settings named", err)
	}
	if _, err := LoadFrom(env(map[string]string{"ROBOTELOS_SUBSTRATE_HARNESS_PORT": "http"})); err == nil {
		t.Fatal("a port that is not a number must be refused")
	}
}

func TestLoadReadsTheProcessEnvironment(t *testing.T) {
	t.Setenv("ROBOTELOS_HTTP_ADDR", ":7")
	cfg, err := Load()
	if err != nil || cfg.HTTPAddress != ":7" {
		t.Fatalf("%+v, %v", cfg, err)
	}
}
