// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/notify"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

func engineEnv() map[string]string {
	return map[string]string{
		"ROBOTELOS_DATAPLANE_ROLES":         "engine",
		"ROBOTELOS_ENGINE_DATABASE_URL":     "postgres://engine@db/robotelos",
		"ROBOTELOS_ENGINE_APP_DATABASE_URL": "postgres://app@db/robotelos",
		"ROBOTELOS_MODELS_OLLAMA_URL":       "http://127.0.0.1:11434",
		"ROBOTELOS_MODELS_NARRATOR":         "qwen3:8b",
		"ROBOTELOS_MODELS_PLANNER":          "qwen3:8b",
	}
}

func TestTheEngineConfigurationHasSensibleDefaults(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Zone != "UTC" || cfg.Lease != 75*time.Second || cfg.Poll != 100*time.Millisecond || cfg.Owner == "" {
		t.Errorf("%+v", cfg)
	}
	if cfg.Models.Planner.Name != "qwen3:8b" || cfg.Models.Interpreter.Name != "" {
		t.Errorf("the engine needs the planner and the narrator, not the interpreter: %+v", cfg.Models)
	}
}

func TestDatabaseURLsCarryTheLockBoundOfTheEnvironment(t *testing.T) {
	for _, c := range []struct{ set, want string }{{"2s", "2000"}, {"", "10000"}} {
		e := engineEnv()
		if c.set != "" {
			e["ROBOTELOS_DB_LOCK_TIMEOUT"] = c.set
		}
		cfg, err := LoadEngineConfig(env(e))
		if err != nil {
			t.Fatal(err)
		}
		for name, u := range map[string]string{"engine": cfg.DatabaseURL, "app": cfg.AppDatabaseURL} {
			if !strings.HasSuffix(u, "lock_timeout="+c.want) {
				t.Errorf("set %q: %s url = %q, want lock_timeout=%s", c.set, name, u, c.want)
			}
		}
	}
	for _, bad := range []string{"0", "500us", "garbage"} {
		e := engineEnv()
		e["ROBOTELOS_DB_LOCK_TIMEOUT"] = bad
		if _, err := LoadEngineConfig(env(e)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_LOCK_TIMEOUT") {
			t.Errorf("bound %q: %v", bad, err)
		}
	}
}

// The dispatch role builds its URL in build; the URL is only visible to the role, so the test covers
// the refusal of a bad value at start-up.
func TestDispatchRefusesABadLockBoundAtStartup(t *testing.T) {
	e := map[string]string{
		"ROBOTELOS_DATABASE_URL": "postgres://d@db/robotelos", "ROBOTELOS_SUBSTRATE_ADDRESS": "127.0.0.1:1",
		"ROBOTELOS_SUBSTRATE_CA_FILE": "ca.pem", "ROBOTELOS_SUBSTRATE_ATESPACE": "a", "ROBOTELOS_SUBSTRATE_TEMPLATE_ATESPACE": "t",
		"ROBOTELOS_SUBSTRATE_TEMPLATE_NAME": "n", "ROBOTELOS_SUBSTRATE_INGRESS_ADDRESS": "127.0.0.1:2", "ROBOTELOS_SUBSTRATE_TOKEN_FILE": "tok",
	}
	if rs, err := build(env(e), quiet()); err != nil || len(rs) != 1 {
		t.Fatalf("a complete dispatch environment: %v, %v", names(rs), err)
	}
	for _, bad := range []string{"0", "500us", "garbage"} {
		e["ROBOTELOS_DB_LOCK_TIMEOUT"] = bad
		_, err := build(env(e), quiet())
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DB_LOCK_TIMEOUT") {
			t.Errorf("bound %q: %v", bad, err)
		}
	}
}

func TestTheEngineConfigurationIsReadFromTheEnvironment(t *testing.T) {
	e := engineEnv()
	e["ROBOTELOS_ENGINE_ZONE"], e["ROBOTELOS_ENGINE_OWNER"], e["ROBOTELOS_ENGINE_LEASE"], e["ROBOTELOS_ENGINE_POLL"] = "Europe/Berlin", "engine-7", "90s", "250ms"
	cfg, err := LoadEngineConfig(env(e))
	if err != nil || cfg.Zone != "Europe/Berlin" || cfg.Owner != "engine-7" || cfg.Lease != 90*time.Second || cfg.Poll != 250*time.Millisecond {
		t.Errorf("%+v %v", cfg, err)
	}
}

// The environment of the process is stamped on every usage row (ADR 0041); it is optional, and a wrong one is named.
func TestTheEngineEnvironmentIsReadAndCheckedOrLeftEmpty(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil || cfg.Environment != "" {
		t.Fatalf("no environment: %+v %v", cfg, err)
	}
	for _, v := range []string{"dev", "stg", "prod", "local"} {
		e := engineEnv()
		e["ROBOTELOS_ENGINE_ENVIRONMENT"] = " " + v + " "
		if cfg, err := LoadEngineConfig(env(e)); err != nil || cfg.Environment != v {
			t.Errorf("%q: %+v %v", v, cfg, err)
		}
	}
	e := engineEnv()
	e["ROBOTELOS_ENGINE_ENVIRONMENT"] = "qa"
	if _, err := LoadEngineConfig(env(e)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_ENVIRONMENT") {
		t.Fatalf("an unknown environment must be named: %v", err)
	}
}

func TestEveryBadEngineSettingIsNamedAtOnce(t *testing.T) {
	e := engineEnv()
	e["ROBOTELOS_ENGINE_ZONE"], e["ROBOTELOS_ENGINE_LEASE"], e["ROBOTELOS_ENGINE_POLL"] = "Mars/Olympus", "soon", "-1s"
	delete(e, "ROBOTELOS_ENGINE_DATABASE_URL")
	_, err := LoadEngineConfig(env(e))
	if err == nil {
		t.Fatal("a bad configuration must be refused")
	}
	for _, want := range []string{"ROBOTELOS_ENGINE_ZONE", "ROBOTELOS_ENGINE_LEASE", "ROBOTELOS_ENGINE_POLL", "ROBOTELOS_ENGINE_DATABASE_URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error must name %s: %v", want, err)
		}
	}
}

// A claim must outlast one model call, or another engine takes the run over while it waits.
func TestTheEngineLeaseMustOutlastTheModelTimeout(t *testing.T) {
	e := engineEnv()
	e["ROBOTELOS_ENGINE_LEASE"] = "74s"
	_, err := LoadEngineConfig(env(e))
	if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_LEASE must be at least 1m15s") {
		t.Errorf("a lease shorter than the model timeout plus 15s: %v", err)
	}
	e["ROBOTELOS_ENGINE_LEASE"] = "75s"
	if _, err := LoadEngineConfig(env(e)); err != nil {
		t.Errorf("75s: %v", err)
	}
}

// The engine is assembled from its parts: the domain capabilities, the platform capabilities of
// the report and the progress lines, and the models of planning and of the report.
func TestTheEngineIsAssembledWithTheDomainAndThePlatformCapabilities(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil {
		t.Fatal(err)
	}
	ms, err := models.Open(t.Context(), cfg.Models)
	if err != nil {
		t.Fatal(err)
	}
	built, services, err := assemble(cfg, &sql.DB{}, &sql.DB{}, ms, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer closeAssembled(built, services)()
	for _, want := range []string{capabilities.ReminderCreate, engine.ReportCapability, engine.ProgressCapability} {
		if !slices.Contains(built.Capabilities, want) {
			t.Errorf("%s is missing from %v", want, built.Capabilities)
		}
	}
	cfg.Zone = "Mars/Olympus"
	if _, _, err := assemble(cfg, &sql.DB{}, &sql.DB{}, ms, quiet()); err == nil {
		t.Error("an unknown zone must be refused when the engine is assembled")
	}
}

func TestTheTestCapabilitiesAreOffUnlessTheOperatorAsksAndMustBeABoolean(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil || cfg.TestCapabilities {
		t.Fatalf("they are off by default: %+v %v", cfg, err)
	}
	m := engineEnv()
	m["ROBOTELOS_ENGINE_TEST_CAPABILITIES"] = "true"
	if cfg, err = LoadEngineConfig(env(m)); err != nil || !cfg.TestCapabilities {
		t.Errorf("%+v %v", cfg, err)
	}
	m["ROBOTELOS_ENGINE_TEST_CAPABILITIES"] = "maybe"
	if _, err = LoadEngineConfig(env(m)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_TEST_CAPABILITIES") {
		t.Errorf("a malformed value is named: %v", err)
	}
}

// With the flag the engine can plan and run test.hold; without it the capability does not exist for
// the planner, whatever a person asks.
func TestTheEngineOffersTheHoldCapabilityOnlyWhenTheOperatorAsksForTestCapabilities(t *testing.T) {
	reg, providers, _, err := catalogAndProviders(EngineConfig{Zone: "UTC"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Lookup(capabilities.TestHold); ok {
		t.Error("the product catalog has no test.hold")
	}
	if _, ok := providers[capabilities.TestHold]; ok {
		t.Error("and no provider for it")
	}
	reg, providers, _, err = catalogAndProviders(EngineConfig{Zone: "UTC", TestCapabilities: true}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Lookup(capabilities.TestHold); !ok {
		t.Error("the test catalog has test.hold")
	}
	if _, ok := providers[capabilities.TestHold]; !ok {
		t.Error("and its provider")
	}
	for _, id := range []string{capabilities.TestRide, capabilities.TestWalk} {
		if _, ok := reg.Lookup(id); !ok {
			t.Errorf("the test catalog has %s", id)
		}
		if _, ok := providers[id]; !ok {
			t.Errorf("and the provider of %s", id)
		}
	}
}

func edKeyFile(t *testing.T) string {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(priv)
	path := filepath.Join(t.TempDir(), "engine-delegation.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTheEngineActsForUsersOnlyWhenItHasBothTheControlAPIAndItsKey(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil || cfg.AuthoringEnabled() {
		t.Fatalf("no setting = %+v, %v; want agent authoring off", cfg, err)
	}
	e := engineEnv()
	e["ROBOTELOS_ENGINE_CONTROLAPI_ADDR"], e["ROBOTELOS_ENGINE_DELEGATION_KEY_FILE"] = "127.0.0.1:8787", edKeyFile(t)
	cfg, err = LoadEngineConfig(env(e))
	if err != nil || !cfg.AuthoringEnabled() || cfg.ControlAPIAddr != "127.0.0.1:8787" || len(cfg.DelegationKey) == 0 {
		t.Fatalf("both set = %+v, %v; want agent authoring on", cfg, err)
	}
}

func TestOneOfTheTwoAuthoringSettingsAloneAndABadKeyAreRefusedAtStartup(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.pem")
	_ = os.WriteFile(bad, []byte("nope"), 0o600)
	for name, set := range map[string]map[string]string{
		"an address without a key":         {"ROBOTELOS_ENGINE_CONTROLAPI_ADDR": "127.0.0.1:8787"},
		"a key without an address":         {"ROBOTELOS_ENGINE_DELEGATION_KEY_FILE": edKeyFile(t)},
		"a key file that is not a key":     {"ROBOTELOS_ENGINE_CONTROLAPI_ADDR": "127.0.0.1:8787", "ROBOTELOS_ENGINE_DELEGATION_KEY_FILE": bad},
		"an address that is not host:port": {"ROBOTELOS_ENGINE_CONTROLAPI_ADDR": "not-an-address", "ROBOTELOS_ENGINE_DELEGATION_KEY_FILE": edKeyFile(t)},
	} {
		e := engineEnv()
		maps.Copy(e, set)
		if _, err := LoadEngineConfig(env(e)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_") {
			t.Errorf("%s: err = %v, want the setting named", name, err)
		}
	}
}

func TestAgentAuthoringIsOfferedAndRunnableOnlyWhenTheEngineIsConfiguredForIt(t *testing.T) {
	reg, providers, closeAll, err := catalogAndProviders(EngineConfig{Zone: "UTC"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	if _, ok := reg.Lookup(capabilities.AgentCreateDraft); ok {
		t.Error("the catalog offers agent.create_draft without a Control API")
	}
	if _, ok := providers[capabilities.AgentCreateDraft]; ok {
		t.Error("and a provider for it")
	}

	_, key, _ := ed25519.GenerateKey(rand.Reader)
	reg, providers, closeAll, err = catalogAndProviders(EngineConfig{Zone: "UTC", ControlAPIAddr: "127.0.0.1:9", DelegationKey: key}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	if _, ok := reg.Lookup(capabilities.AgentCreateDraft); !ok {
		t.Error("a configured engine does not offer agent.create_draft")
	}
	if _, ok := providers[capabilities.AgentCreateDraft]; !ok {
		t.Error("and has no provider for it")
	}
}

func TestTheEnginesKeyIdIsOptionalAndNamesItsKeyAtTheControlAPI(t *testing.T) {
	e := engineEnv()
	e["ROBOTELOS_ENGINE_CONTROLAPI_ADDR"], e["ROBOTELOS_ENGINE_DELEGATION_KEY_FILE"] = "127.0.0.1:8787", edKeyFile(t)
	cfg, err := LoadEngineConfig(env(e))
	if err != nil || cfg.DelegationKeyID != "" {
		t.Fatalf("no key id = %+v, %v; want none: a single-key Control API needs none", cfg.DelegationKeyID, err)
	}
	e["ROBOTELOS_ENGINE_DELEGATION_KEY_ID"] = " engine-eu-1 "
	if cfg, err = LoadEngineConfig(env(e)); err != nil || cfg.DelegationKeyID != "engine-eu-1" {
		t.Fatalf("key id = %q, %v; want engine-eu-1", cfg.DelegationKeyID, err)
	}
	// An id without the Control API settings is a mistake worth naming.
	only := engineEnv()
	only["ROBOTELOS_ENGINE_DELEGATION_KEY_ID"] = "engine-eu-1"
	if _, err := LoadEngineConfig(env(only)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_DELEGATION_KEY_ID") {
		t.Fatalf("an id alone = %v, want it named", err)
	}
}

// A capability the engine cannot run is not offered to the planner: a plan with a step nobody can send is a plan that fails after the
// person was told it was on its way. The table and the taxi are offered when a provider for them is configured, and not otherwise.
func TestACapabilityWithoutAProviderIsNotOffered(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg        EngineConfig
		table, cab bool
	}{
		"no provider":      {EngineConfig{Zone: "UTC"}, false, false},
		"a restaurant":     {EngineConfig{Zone: "UTC", RestaurantURL: "http://127.0.0.1:1"}, true, false},
		"a taxi service":   {EngineConfig{Zone: "UTC", TaxiURL: "http://127.0.0.1:1"}, false, true},
		"both":             {EngineConfig{Zone: "UTC", RestaurantURL: "http://127.0.0.1:1", TaxiURL: "http://127.0.0.1:2"}, true, true},
		"tests and a taxi": {EngineConfig{Zone: "UTC", KeepThings: true, TestCapabilities: true, TaxiURL: "http://127.0.0.1:2"}, false, true},
	} {
		reg, providers, _, err := catalogAndProviders(tc.cfg, nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_, hasTable := reg.Lookup(capabilities.RestaurantReserve)
		_, hasTaxi := reg.Lookup(capabilities.TaxiBook)
		if hasTable != tc.table || hasTaxi != tc.cab {
			t.Errorf("%s: the catalog offers the table %v and the taxi %v, want %v and %v", name, hasTable, hasTaxi, tc.table, tc.cab)
		}
		for _, d := range reg.List() {
			if _, has := providers[d.ID]; !has {
				t.Errorf("%s: %s is offered and has no provider", name, d.ID)
			}
		}
	}
}

func TestTheTaxiProviderIsConfiguredByItsOwnAddress(t *testing.T) {
	m := engineEnv()
	m["ROBOTELOS_ENGINE_TAXI_URL"] = "http://127.0.0.1:8793/"
	cfg, err := LoadEngineConfig(env(m))
	if err != nil || cfg.TaxiURL != "http://127.0.0.1:8793" {
		t.Errorf("taxi url %q (%v): the trailing slash goes", cfg.TaxiURL, err)
	}
}

// A question about a missing value waits for the answer a while; the operator can say how long, and a value that is no duration, or not
// positive, is named. Open slots themselves are not a setting: a plan with open values is always adopted and its steps wait for the answer.
func TestTheLifetimeOfAQuestionIsConfiguredAndCheck(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil || cfg.InputTTL != 0 {
		t.Fatalf("by default the engine's own lifetime applies: %v %v", cfg.InputTTL, err)
	}
	m := engineEnv()
	m["ROBOTELOS_ENGINE_INPUT_TTL"] = "45m"
	if cfg, err = LoadEngineConfig(env(m)); err != nil || cfg.InputTTL != 45*time.Minute {
		t.Errorf("a lifetime of a question: %+v %v", cfg, err)
	}
	m["ROBOTELOS_ENGINE_INPUT_TTL"] = "-1m"
	if _, err := LoadEngineConfig(env(m)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_INPUT_TTL") {
		t.Errorf("a lifetime that is not positive is named: %v", err)
	}
	m["ROBOTELOS_ENGINE_OPEN_SLOTS"] = "false"
	m["ROBOTELOS_ENGINE_INPUT_TTL"] = "5m"
	if _, err := LoadEngineConfig(env(m)); err != nil {
		t.Errorf("a setting that no longer exists is ignored, not an error: %v", err)
	}
}

// The budget of model calls of one run (robotelos/robotelos#771) is the engine's default unless the operator sets a positive number;
// anything else is named.
func TestTheBudgetOfModelCallsIsConfiguredAndChecked(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil || cfg.MaxModelCalls != 0 {
		t.Fatalf("by default the engine's own budget applies: %v %v", cfg.MaxModelCalls, err)
	}
	m := engineEnv()
	m["ROBOTELOS_ENGINE_MAX_MODEL_CALLS"] = "12"
	if cfg, err = LoadEngineConfig(env(m)); err != nil || cfg.MaxModelCalls != 12 {
		t.Errorf("a budget of 12: %d %v", cfg.MaxModelCalls, err)
	}
	for _, bad := range []string{"0", "-3", "many"} {
		m["ROBOTELOS_ENGINE_MAX_MODEL_CALLS"] = bad
		if _, err := LoadEngineConfig(env(m)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_MAX_MODEL_CALLS") {
			t.Errorf("a budget of %q is named: %v", bad, err)
		}
	}
}

// The reads of the platform (the models, prompts, skills, MCP servers, agents and deployments of the workspace) are capabilities of the planner
// exactly when the engine can reach the Control API for the person of a run: each one that is offered has a provider, and none without.
func TestThePlatformReadsAreOfferedAndRunnableOnlyWhenTheEngineIsConfiguredForTheControlAPI(t *testing.T) {
	ids := func(reg *taskplanner.Registry) []string {
		var out []string
		for _, d := range reg.List() {
			if strings.HasPrefix(d.ID, "platform.") {
				out = append(out, d.ID)
			}
		}
		return out
	}
	reg, providers, closeAll, err := catalogAndProviders(EngineConfig{Zone: "UTC"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	_ = providers
	if got := ids(reg); len(got) != 0 {
		t.Errorf("without a Control API the catalog offers %v", got)
	}

	_, key, _ := ed25519.GenerateKey(rand.Reader)
	reg, providers, closeAll, err = catalogAndProviders(EngineConfig{Zone: "UTC", ControlAPIAddr: "127.0.0.1:9", DelegationKey: key}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	offered := ids(reg)
	if len(offered) < 20 {
		t.Fatalf("a configured engine offers %d platform reads, want at least 20", len(offered))
	}
	for _, id := range offered {
		if _, ok := providers[id]; !ok {
			t.Errorf("%s is offered and has no provider", id)
		}
	}
	for id := range providers {
		if strings.HasPrefix(id, "platform.") {
			if _, ok := reg.Lookup(id); !ok {
				t.Errorf("%s has a provider and is not offered", id)
			}
		}
	}
}

// The cancel of a table is wired from the same address as the booking, and only for tests: the product catalog never offers it, with or
// without a restaurant, and the catalog for tests offers it only together with the booking whose table it ends, and only when things are kept.
func TestTheCancelOfATableIsOfferedOnlyForTestsAndOnlyWithTheRestaurant(t *testing.T) {
	const restaurant = "http://127.0.0.1:1"
	for name, tc := range map[string]struct {
		cfg   EngineConfig
		offer bool
	}{
		"product, a restaurant":    {EngineConfig{Zone: "UTC", KeepThings: true, RestaurantURL: restaurant}, false},
		"tests, no restaurant":     {EngineConfig{Zone: "UTC", KeepThings: true, TestCapabilities: true}, false},
		"tests, a restaurant":      {EngineConfig{Zone: "UTC", KeepThings: true, TestCapabilities: true, RestaurantURL: restaurant}, true},
		"tests, nothing is kept":   {EngineConfig{Zone: "UTC", TestCapabilities: true, RestaurantURL: restaurant}, false},
		"tests, a taxi only":       {EngineConfig{Zone: "UTC", KeepThings: true, TestCapabilities: true, TaxiURL: "http://127.0.0.1:2"}, false},
		"product, nothing offered": {EngineConfig{Zone: "UTC"}, false},
	} {
		reg, providers, _, err := catalogAndProviders(tc.cfg, nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_, offered := reg.Lookup(capabilities.RestaurantCancel)
		_, hasProvider := providers[capabilities.RestaurantCancel]
		if offered != tc.offer || (tc.offer && !hasProvider) {
			t.Errorf("%s: cancel offered %v (provider %v), want %v", name, offered, hasProvider, tc.offer)
		}
	}
}

// A ride is cancelled by the service that booked it, where the engine keeps things, and no model is shown the capability.
func TestCatalogAndProvidersServeTheTaxiCancelOnlyWhereThingsAreKept(t *testing.T) {
	const url = "http://127.0.0.1:9999"
	for name, tc := range map[string]struct {
		cfg   EngineConfig
		offer bool
	}{
		"things kept":        {EngineConfig{Zone: "UTC", TaxiURL: url, KeepThings: true}, true},
		"things not kept":    {EngineConfig{Zone: "UTC", TaxiURL: url}, false},
		"no taxi service":    {EngineConfig{Zone: "UTC", RestaurantURL: url, KeepThings: true}, false},
		"tests, things kept": {EngineConfig{Zone: "UTC", TaxiURL: url, KeepThings: true, TestCapabilities: true}, true},
	} {
		cfg := tc.cfg
		reg, providers, _, err := catalogAndProviders(cfg, nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		def, offered := reg.Lookup(capabilities.TaxiCancel)
		if _, served := providers[capabilities.TaxiCancel]; offered != tc.offer || served != tc.offer || (offered && !def.EngineOnly) {
			t.Errorf("%s: offered %v, served %v, for the engine only %v, want %v", name, offered, served, def.EngineOnly, tc.offer)
		}
		// What was cancelled while the engine kept things stays cancelled.
		if known, err := knownCapabilities(cfg); err != nil {
			t.Fatal(err)
		} else if _, ok := known.Lookup(capabilities.TaxiCancel); !ok {
			t.Errorf("%s: an earlier cancellation of a ride would not count", name)
		}
	}
}

// The engine calls no MCP server unless the operator lists it: unset, the rules refuse every URL.
func TestTheEngineListsNoMCPTargetUnlessTheOperatorDoes(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.MCPEgress.Empty() || cfg.MCPEgress.CheckURL("https://mcp.example.com/mcp") == nil {
		t.Errorf("no setting = %+v; want rules that refuse every URL", cfg.MCPEgress)
	}
	e := engineEnv()
	e["ROBOTELOS_ENGINE_MCP_TARGETS"] = " https://mcp.example.com, http://mcp.internal:8080 "
	e["ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW_HTTP"] = "true"
	e["ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW"] = "10.0.0.0/8"
	e["ROBOTELOS_ENGINE_ENVIRONMENT"] = "dev"
	cfg, err = LoadEngineConfig(env(e))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MCPEgress.CheckURL("http://mcp.internal:8080/mcp") != nil || cfg.MCPEgress.CheckURL("https://mcp.example.com/mcp") != nil ||
		cfg.MCPEgress.CheckURL("https://other.example.com/mcp") == nil || cfg.MCPEgress.Ranges() != "10.0.0.0/8" || !cfg.MCPEgress.AllowHTTP() {
		t.Errorf("the listed targets = %+v", cfg.MCPEgress)
	}
}

// A bad MCP egress setting stops the role at start, with the other problems.
func TestABadMCPEgressSettingIsRefusedAtStartup(t *testing.T) {
	for name, set := range map[string]map[string]string{
		"a target with a path":           {"ROBOTELOS_ENGINE_MCP_TARGETS": "https://mcp.example.com/mcp"},
		"a wildcard target":              {"ROBOTELOS_ENGINE_MCP_TARGETS": "https://*.example.com"},
		"an http target without http":    {"ROBOTELOS_ENGINE_MCP_TARGETS": "http://mcp.internal"},
		"a bad range":                    {"ROBOTELOS_ENGINE_MCP_TARGETS": "https://mcp.internal", "ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW": "10.0.0.0/33"},
		"ranges without a target":        {"ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW": "10.0.0.0/8"},
		"http without a target":          {"ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW_HTTP": "true"},
		"an http switch that is no bool": {"ROBOTELOS_ENGINE_MCP_TARGETS": "https://mcp.internal", "ROBOTELOS_ENGINE_MCP_EGRESS_ALLOW_HTTP": "maybe"},
	} {
		e := engineEnv()
		maps.Copy(e, set)
		e["ROBOTELOS_ENGINE_ZONE"] = "Mars/Olympus"
		_, err := LoadEngineConfig(env(e))
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_MCP_") || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_ZONE") {
			t.Errorf("%s: err = %v, want the MCP setting named with the other problems", name, err)
		}
	}
}

// MCP calls are for development only for now: with targets the engine names its environment, and it must be dev.
func TestMCPTargetsNeedTheEngineEnvironmentDev(t *testing.T) {
	for name, c := range map[string]struct {
		environment string
		ok          bool
	}{
		"no environment": {"", false},
		"prod":           {"prod", false},
		"stg":            {"stg", false},
		"dev":            {"dev", true},
	} {
		e := engineEnv()
		e["ROBOTELOS_ENGINE_MCP_TARGETS"] = "https://mcp.example.com"
		if c.environment != "" {
			e["ROBOTELOS_ENGINE_ENVIRONMENT"] = c.environment
		}
		cfg, err := LoadEngineConfig(env(e))
		if c.ok {
			if err != nil || cfg.Environment != "dev" {
				t.Errorf("%s: %v, environment %q", name, err, cfg.Environment)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_ENVIRONMENT") {
			t.Errorf("%s: err = %v, want the environment named", name, err)
		}
	}
	e := engineEnv()
	e["ROBOTELOS_ENGINE_ENVIRONMENT"] = "qa"
	if _, err := LoadEngineConfig(env(e)); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_ENGINE_ENVIRONMENT") {
		t.Errorf("an unknown environment: err = %v", err)
	}
	if cfg, err := LoadEngineConfig(env(engineEnv())); err != nil || cfg.Environment != "" {
		t.Errorf("without targets no environment is needed: %v, %q", err, cfg.Environment)
	}
}

// Without MCP targets the engine has no MCP provider; with them, assembleWith registers it under its tool kind.
func TestTheMCPProviderExistsOnlyWithTargets(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if mcp, err := openEngineMCP(t.Context(), cfg); mcp != nil || err != nil {
		t.Fatalf("without targets openEngineMCP = %v, %v; want nothing built", mcp, err)
	}
	ms, err := models.Open(t.Context(), cfg.Models)
	if err != nil {
		t.Fatal(err)
	}
	built, services, err := assemble(cfg, &sql.DB{}, &sql.DB{}, ms, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer closeAssembled(built, services)()
	if slices.Contains(built.Capabilities, steps.ToolKindMCP) {
		t.Errorf("without targets the engine has an MCP provider: %v", built.Capabilities)
	}
	withMCP, services2, err := assembleWith(cfg, &sql.DB{}, &sql.DB{}, ms, quiet(), &engineMCP{provider: capabilities.Hold{}, releases: nil})
	if err != nil {
		t.Fatal(err)
	}
	defer closeAssembled(withMCP, services2)()
	if !slices.Contains(withMCP.Capabilities, steps.ToolKindMCP) {
		t.Errorf("with MCP the engine has no provider under %s: %v", steps.ToolKindMCP, withMCP.Capabilities)
	}
}

// The schedule capabilities are offered exactly when the engine has their provider: a catalog never offers what it cannot run.
func TestTheEngineOffersTheScheduleCapabilitiesWithTheirProvider(t *testing.T) {
	ids := []string{capabilities.ScheduleList, capabilities.SchedulePause, capabilities.ScheduleResume, capabilities.ScheduleEnd}
	reg, providers, _, err := catalogAndProviders(EngineConfig{Zone: "UTC"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, ok := reg.Lookup(id); ok {
			t.Errorf("%s is offered without its provider", id)
		}
		if _, ok := providers[id]; ok {
			t.Errorf("%s has a provider that was not given", id)
		}
	}
	var schedules engine.Provider = &capabilities.Schedules{} // never called: the catalog only asks that there is a provider
	for _, cfg := range []EngineConfig{{Zone: "UTC"}, {Zone: "UTC", TestCapabilities: true}} {
		reg, providers, _, err = catalogAndProviders(cfg, nil, schedules)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			if _, ok := reg.Lookup(id); !ok || providers[id] != schedules {
				t.Errorf("%s is not offered with its provider (test capabilities %v)", id, cfg.TestCapabilities)
			}
		}
	}
}

// A simulated channel tells nobody: it is refused where a person would believe they had been told, and notifications are off unless
// channels are named, each with the kind of its adapter.
func TestTheNotifyChannelsNameTheirKindAndSimulatedIsForLocalAndDevOnly(t *testing.T) {
	cfg, err := LoadEngineConfig(env(engineEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.NotifyChannels) != 0 || cfg.NotifyInterval != 5*time.Second {
		t.Fatalf("by default: channels %v, interval %s; want none and 5s", cfg.NotifyChannels, cfg.NotifyInterval)
	}
	for _, environment := range []string{"", "stg", "prod"} {
		m := engineEnv()
		m["ROBOTELOS_ENGINE_NOTIFY_CHANNELS"] = "push=simulated"
		if environment != "" {
			m["ROBOTELOS_ENGINE_ENVIRONMENT"] = environment
		}
		if _, err := LoadEngineConfig(env(m)); err == nil || !strings.Contains(err.Error(), "reaches nobody") {
			t.Errorf("environment %q: %v, want the simulated channel refused", environment, err)
		}
	}
	for _, environment := range []string{"local", "dev"} {
		m := engineEnv()
		m["ROBOTELOS_ENGINE_ENVIRONMENT"] = environment
		m["ROBOTELOS_ENGINE_NOTIFY_CHANNELS"] = " push = simulated,, whatsapp=simulated "
		m["ROBOTELOS_ENGINE_NOTIFY_INTERVAL"] = "250ms"
		cfg, err := LoadEngineConfig(env(m))
		if err != nil {
			t.Fatalf("environment %q: %v", environment, err)
		}
		if len(cfg.NotifyChannels) != 2 || cfg.NotifyChannels["push"] != "simulated" || cfg.NotifyChannels["whatsapp"] != "simulated" ||
			cfg.NotifyInterval != 250*time.Millisecond {
			t.Errorf("environment %q: channels %v, interval %s", environment, cfg.NotifyChannels, cfg.NotifyInterval)
		}
	}
	for value, want := range map[string]string{
		"push":                          "channel=kind",
		"=simulated":                    "channel=kind",
		"push=apns":                     "the only kind",
		"push=simulated,push=simulated": "named twice",
	} {
		m := engineEnv()
		m["ROBOTELOS_ENGINE_ENVIRONMENT"] = "dev"
		m["ROBOTELOS_ENGINE_NOTIFY_CHANNELS"] = value
		if _, err := LoadEngineConfig(env(m)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", value, err, want)
		}
	}
	for value, want := range map[string]string{"soon": "positive duration", "10ms": "at least 50ms"} {
		m := engineEnv()
		m["ROBOTELOS_ENGINE_NOTIFY_INTERVAL"] = value
		if _, err := LoadEngineConfig(env(m)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("interval %q: %v, want %q", value, err, want)
		}
	}
}

// Without channels the engine role has no notifier; with them each channel gets the adapter of its kind and the read state and the
// questions are asked.
func TestTheEngineNotifierServesTheConfiguredChannels(t *testing.T) {
	if n := engineNotifier(EngineConfig{}, &sql.DB{}, nil, nil, quiet()); n != nil {
		t.Fatalf("without channels: %+v, want none", n)
	}
	n := engineNotifier(EngineConfig{NotifyChannels: map[string]string{"push": "simulated", "whatsapp": "simulated"}}, &sql.DB{}, nil, nil, quiet())
	if n == nil || len(n.Channels) != 2 || n.Reads == nil || n.Questions == nil {
		t.Fatalf("notifier %+v", n)
	}
	for name, ch := range n.Channels {
		if s, ok := ch.(*notify.Simulated); !ok || s.Name != name {
			t.Errorf("channel %s: %#v", name, ch)
		}
	}
}

// The notifier's loop survives ticks that fail, logs the failure once, and its stop returns once the loop has ended.
func TestTheNotifierLoopBacksOffAndStops(t *testing.T) {
	var buf safeBuffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	n := &notify.Notifications{DB: brokenDB(t)} // every tick fails
	before := runtime.NumGoroutine()
	stop := startNotifier(n, 50*time.Millisecond, logger)
	time.Sleep(400 * time.Millisecond) // ticks at 0, 100, 300 ms: one warning
	stop()
	stop() // a second stop is harmless
	if got := strings.Count(buf.String(), "tick failed"); got != 1 {
		t.Errorf("%d warnings, want one for the whole outage:\n%s", got, buf.String())
	}
	time.Sleep(50 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("goroutines %d after the stop, %d before", after, before)
	}
}

// brokenDB is a pool whose every query fails at once: nothing listens on its port.
func brokenDB(t *testing.T) *sql.DB {
	t.Helper()
	db := obs.OpenSQL("postgres://nobody@127.0.0.1:1/none?connect_timeout=1", obs.Providers{})
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// safeBuffer is a buffer that a logger in another goroutine may write while the test reads it.
type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Research is offered per source: none without one, and a setting that cannot work is named and never shows a key.
func TestResearchIsOfferedForTheSourcesThatAreConfigured(t *testing.T) {
	dir := t.TempDir()
	key, two := filepath.Join(dir, "key"), filepath.Join(dir, "two")
	if err := errors.Join(os.WriteFile(key, []byte("pplx-hush\n"), 0o600), os.WriteFile(two, []byte("pplx-hush pplx-hush"), 0o600)); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		set                    map[string]string
		web, comp, venue, docs bool
		photos, drafts, cal    bool
		problem                string
	}{
		"nothing":                 {},
		"a search":                {set: map[string]string{envEngineWebSearch: "perplexity", envEngineWebSearchKeyFile: key}, web: true},
		"offers":                  {set: map[string]string{envEngineOffersURL: "https://offers.example.com", envEngineOffersKeyFile: key}, comp: true},
		"both, limited":           {set: map[string]string{envEngineWebSearch: "perplexity", envEngineWebSearchKeyFile: key, envEngineOffersURL: "http://127.0.0.1:9", envEngineResearchPerRun: "3", envEngineResearchPerAccount: "9"}, web: true, comp: true},
		"places":                  {set: map[string]string{envEngineVenuesURL: "https://venues.example.com", envEngineVenuesKeyFile: key}, venue: true},
		"a places key alone":      {set: map[string]string{envEngineVenuesKeyFile: key}, problem: envEngineVenuesURL},
		"an open places address":  {set: map[string]string{envEngineVenuesURL: "http://venues.example.com"}, problem: envEngineVenuesURL},
		"documents":               {set: map[string]string{envEngineDocumentsURL: "https://documents.example.com", envEngineDocumentsKeyFile: key}, docs: true},
		"a documents key alone":   {set: map[string]string{envEngineDocumentsKeyFile: key}, problem: envEngineDocumentsURL},
		"an open documents store": {set: map[string]string{envEngineDocumentsURL: "http://documents.example.com"}, problem: envEngineDocumentsURL},
		"photos":                  {set: map[string]string{envEnginePhotosURL: "https://photos.example.com", envEnginePhotosKeyFile: key}, photos: true},
		"a photos key alone":      {set: map[string]string{envEnginePhotosKeyFile: key}, problem: envEnginePhotosURL},
		"an open photo reader":    {set: map[string]string{envEnginePhotosURL: "http://photos.example.com"}, problem: envEnginePhotosURL},
		"drafts":                  {set: map[string]string{envEngineDraftsURL: "https://drafts.example.com", envEngineDraftsKeyFile: key}, drafts: true},
		"a drafts key alone":      {set: map[string]string{envEngineDraftsKeyFile: key}, problem: envEngineDraftsURL},
		"an open draft writer":    {set: map[string]string{envEngineDraftsURL: "http://drafts.example.com"}, problem: envEngineDraftsURL},
		"a calendar":              {set: map[string]string{envEngineCalendarURL: "https://calendar.example.com", envEngineCalendarKeyFile: key}, cal: true},
		"a calendar key alone":    {set: map[string]string{envEngineCalendarKeyFile: key}, problem: envEngineCalendarURL},
		"an open calendar":        {set: map[string]string{envEngineCalendarURL: "http://calendar.example.com"}, problem: envEngineCalendarURL},
		"a service nobody made":   {set: map[string]string{envEngineWebSearch: "oracle"}, problem: envEngineWebSearch},
		"no key":                  {set: map[string]string{envEngineWebSearch: "perplexity"}, problem: envEngineWebSearchKeyFile},
		"no such file":            {set: map[string]string{envEngineWebSearch: "perplexity", envEngineWebSearchKeyFile: dir + "/none"}, problem: envEngineWebSearchKeyFile},
		"two keys in a file":      {set: map[string]string{envEngineWebSearch: "perplexity", envEngineWebSearchKeyFile: two}, problem: envEngineWebSearchKeyFile},
		"a key for nothing":       {set: map[string]string{envEngineWebSearchKeyFile: key}, problem: envEngineWebSearch},
		"an offers key alone":     {set: map[string]string{envEngineOffersKeyFile: key}, problem: envEngineOffersURL},
		"an open address":         {set: map[string]string{envEngineOffersURL: "http://offers.example.com"}, problem: envEngineOffersURL},
		"an open search":          {set: map[string]string{envEngineWebSearch: "perplexity", envEngineWebSearchKeyFile: key, envEngineWebSearchURL: "http://x.example.com"}, problem: envEngineWebSearchURL},
		"no requests at all":      {set: map[string]string{envEngineResearchPerRun: "0"}, problem: envEngineResearchPerRun},
	} {
		m := engineEnv()
		maps.Copy(m, tc.set)
		cfg, err := LoadEngineConfig(env(m))
		if tc.problem != "" {
			if err == nil || !strings.Contains(err.Error(), tc.problem) || strings.Contains(err.Error(), "hush") {
				t.Errorf("%s: %v, want a problem with %s", name, err, tc.problem)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if strings.Contains(fmt.Sprintf("%+v %#v", cfg, cfg.Research), "hush") {
			t.Errorf("%s: the key is printed with the configuration", name)
		}
		research, err := researchProviders(cfg, &sql.DB{}, quiet())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		reg, _, _, err := catalogAndProviders(cfg, nil, nil, research)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_, web := reg.Lookup(capabilities.WebSearch)
		_, comp := reg.Lookup(capabilities.OffersCompare)
		_, venue := reg.Lookup(capabilities.RestaurantSearch)
		_, docs := reg.Lookup(capabilities.DocumentsDates)
		if _, corrects := reg.Lookup(capabilities.DocumentsCorrect); corrects != docs {
			t.Errorf("%s: documents.correct %v, documents.dates %v: both come with the same source", name, corrects, docs)
		}
		if _, photos := reg.Lookup(capabilities.PhotosRead); photos != tc.photos {
			t.Errorf("%s: photos.read %v, want %v", name, photos, tc.photos)
		}
		if _, drafts := reg.Lookup(capabilities.DraftsWrite); drafts != tc.drafts {
			t.Errorf("%s: drafts.write %v, want %v", name, drafts, tc.drafts)
		}
		_, busy := reg.Lookup(capabilities.CalendarBusy)
		if _, keeps := reg.Lookup(capabilities.AppointmentRecord); busy != tc.cal || keeps != tc.cal {
			t.Errorf("%s: calendar.busy %v, appointment.record %v, want both %v: they come with the same calendar", name, busy, keeps, tc.cal)
		}
		if _, quotes := reg.Lookup(capabilities.QuotesRecord); !quotes {
			t.Errorf("%s: quotes.record needs no source and is always offered", name)
		}
		if web != tc.web || comp != tc.comp || venue != tc.venue || docs != tc.docs {
			t.Errorf("%s: web.search %v, offers.compare %v, restaurant.search %v, documents.dates %v, want %v, %v, %v and %v", name, web, comp, venue, docs, tc.web, tc.comp, tc.venue, tc.docs)
		}
	}
}

// Things hold what a person booked: they are kept only when asked for, and outside local and dev only with the period after which the
// retention command deletes them (ADR 0066 decision 6).
func TestThingsAreKeptOnRequestAndOutsideLocalAndDevOnlyWithAPeriod(t *testing.T) {
	for _, c := range []struct {
		value, environment string
		keeps              bool
		problem            string
		period             string
	}{
		{value: "true", environment: "prod", keeps: true, period: "2160h"},
		{value: "true", environment: "stg", keeps: true, period: "2160h"},
		{value: "true", environment: "prod", problem: "positive duration", period: "soon"},
		{value: "true", environment: "prod", problem: "positive duration", period: "-1h"},
		{"", "dev", false, "", ""},
		{"false", "prod", false, "", ""},
		{"true", "dev", true, "", ""},
		{"true", "local", true, "", ""},
		{"true", "", false, "ROBOTELOS_THINGS_RETENTION", ""},
		{"true", "stg", false, "ROBOTELOS_THINGS_RETENTION", ""},
		{"true", "prod", false, "ROBOTELOS_THINGS_RETENTION", ""},
		{"perhaps", "dev", false, "true or false", ""},
	} {
		m := engineEnv()
		m["ROBOTELOS_ENGINE_KEEP_THINGS"], m["ROBOTELOS_ENGINE_ENVIRONMENT"] = c.value, c.environment
		m["ROBOTELOS_THINGS_RETENTION"] = c.period
		cfg, err := LoadEngineConfig(env(m))
		if c.problem == "" && (err != nil || cfg.KeepThings != c.keeps) {
			t.Errorf("%q in %q: %v %v, want %v", c.value, c.environment, cfg.KeepThings, err, c.keeps)
		}
		if c.problem != "" && (err == nil || !strings.Contains(err.Error(), c.problem)) {
			t.Errorf("%q in %q: %v, want %q", c.value, c.environment, err, c.problem)
		}
	}
}

// The terms go into a question only when that is asked for, and the question is asked about kept things only.
func TestTermsAreUsedOnRequestOnly(t *testing.T) {
	for _, c := range []struct {
		keep, terms, problem string
		uses                 bool
	}{
		{"true", "", "", false},
		{"true", "false", "", false},
		{"true", "true", "", true},
		{"", "true", "KEEP_THINGS", false},
		{"true", "perhaps", "ROBOTELOS_ENGINE_TERMS must be true or false", false},
	} {
		m := engineEnv()
		m["ROBOTELOS_ENGINE_ENVIRONMENT"], m["ROBOTELOS_ENGINE_KEEP_THINGS"], m["ROBOTELOS_ENGINE_TERMS"] = "dev", c.keep, c.terms
		cfg, err := LoadEngineConfig(env(m))
		if c.problem == "" && (err != nil || cfg.Terms != c.uses) {
			t.Errorf("%+v: %v %v", c, cfg.Terms, err)
		}
		if c.problem != "" && (err == nil || !strings.Contains(err.Error(), c.problem)) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// The model's pick of an earlier thing is stored without a question only when that is asked for, and there are no picks without things.
func TestReferencesAreTrustedOnRequestOnly(t *testing.T) {
	for _, c := range []struct {
		keep, trust, problem string
		trusts               bool
	}{
		{"true", "", "", false},
		{"true", "false", "", false},
		{"true", "true", "", true},
		{"", "true", "KEEP_THINGS", false},
		{"true", "perhaps", "true or false", false},
	} {
		m := engineEnv()
		m["ROBOTELOS_ENGINE_ENVIRONMENT"], m["ROBOTELOS_ENGINE_KEEP_THINGS"], m["ROBOTELOS_ENGINE_TRUST_REFERENCES"] = "dev", c.keep, c.trust
		cfg, err := LoadEngineConfig(env(m))
		if c.problem == "" && (err != nil || cfg.TrustReferences != c.trusts) {
			t.Errorf("%+v: %v %v", c, cfg.TrustReferences, err)
		}
		if c.problem != "" && (err == nil || !strings.Contains(err.Error(), c.problem)) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// How many runs an engine works on side by side (robotelos/robotelos#1054): several with a hosted model, one with a model server that the
// operator runs, unless the operator says otherwise. A number out of range is named.
func TestTheNumberOfWorkersIsConfiguredAndChecked(t *testing.T) {
	const setting = "ROBOTELOS_ENGINE_WORKERS"
	m := engineEnv()
	if cfg, err := LoadEngineConfig(env(m)); err != nil || cfg.Workers != 1 {
		t.Errorf("with a model server of the operator: %d workers, %v, want 1", cfg.Workers, err)
	}
	m[setting] = "6"
	if cfg, err := LoadEngineConfig(env(m)); err != nil || cfg.Workers != 6 {
		t.Errorf("as configured: %d workers, %v, want 6", cfg.Workers, err)
	}
	for _, bad := range []string{"0", "-1", "33", "many"} {
		m[setting] = bad
		if _, err := LoadEngineConfig(env(m)); err == nil || !strings.Contains(err.Error(), setting) {
			t.Errorf("%s: %v, want a refusal that names the setting", bad, err)
		}
	}
}
