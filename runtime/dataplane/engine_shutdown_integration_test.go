//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/gateway"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/testkit"
)

// taggedEngineConfig is an engine configuration whose two database URLs carry an application_name unique to the test, so
// the test can count the connections the engine role left open.
func taggedEngineConfig(t *testing.T, engineURL, appURL string, extra map[string]string) (EngineConfig, string) {
	t.Helper()
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	tag := "engine_stop_" + hex.EncodeToString(b[:])
	m := engineEnv()
	m["ROBOTELOS_ENGINE_DATABASE_URL"] = pgtest.WithParams(t, engineURL, "application_name", tag)
	m["ROBOTELOS_ENGINE_APP_DATABASE_URL"] = pgtest.WithParams(t, appURL, "application_name", tag)
	maps.Copy(m, extra)
	cfg, err := LoadEngineConfig(env(m))
	if err != nil {
		t.Fatal(err)
	}
	return cfg, tag
}

// connectionsOf counts the server's connections that carry the tag.
func connectionsOf(t *testing.T, admin, tag string) int {
	t.Helper()
	db := pgtest.OpenDB(t, admin, 1)
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE application_name = $1`, tag).Scan(&n); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	return n
}

// requirePoolsClosed waits until no connection with the tag is left: a role that did not start must not leak its pools.
func requirePoolsClosed(t *testing.T, admin, tag string) {
	t.Helper()
	testkit.WaitFor(t, 10*time.Second, func() bool { return connectionsOf(t, admin, tag) == 0 }, "the engine role left connections ", tag, " open")
}

func runEngineFor(t *testing.T, cfg EngineConfig) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	return runEngine(ctx, cfg, quiet())
}

// An application database that cannot be reached stops the role, and the engine pool it already opened is closed.
func TestAnEngineWithoutItsApplicationDatabaseClosesTheEnginePool(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	unreachable := "postgres://robotelos_app@" + freeAddr(t) + "/robotelos?sslmode=disable&connect_timeout=5"
	cfg, tag := taggedEngineConfig(t, sd.Engine, unreachable, nil)
	err := runEngineFor(t, cfg)
	if err == nil || !strings.Contains(err.Error(), "application database") {
		t.Fatalf("got %v, want the application database named", err)
	}
	requirePoolsClosed(t, sd.Admin, tag)
}

// A database without a migration record stops the engine role before it builds anything, and both pools are closed.
func TestAnEngineOnAnUnmigratedDatabaseClosesItsPools(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg, tag := taggedEngineConfig(t, sd.Engine, pgtest.EmptySchema(t, pgtest.BaseURL(t)), nil)
	err := runEngineFor(t, cfg)
	if err == nil || !strings.Contains(err.Error(), "migration record") {
		t.Fatalf("got %v, want the missing migration record named", err)
	}
	requirePoolsClosed(t, sd.Admin, tag)
}

// Models that cannot be opened (here: a provider the configuration would refuse) stop the role, and both pools are closed.
func TestAnEngineWhoseModelsCannotBeOpenedClosesItsPools(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg, tag := taggedEngineConfig(t, sd.Engine, sd.App, nil)
	cfg.Models.Provider = "no-such-provider" // LoadEngineConfig refuses it; set here to reach the failure of models.Open
	err := runEngineFor(t, cfg)
	if err == nil || !strings.Contains(err.Error(), "no-such-provider") {
		t.Fatalf("got %v, want the unknown provider named", err)
	}
	requirePoolsClosed(t, sd.Admin, tag)
}

// An engine that cannot be assembled (here: a time zone the reminders cannot load) closes both pools it opened.
func TestAnEngineThatCannotBeAssembledClosesItsPools(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg, tag := taggedEngineConfig(t, sd.Engine, sd.App, nil)
	cfg.Zone = "Not/A_Zone" // LoadEngineConfig refuses it; set here to reach the failure of assemble
	err := runEngineFor(t, cfg)
	if err == nil || !strings.Contains(err.Error(), "reminders") {
		t.Fatalf("got %v, want the reminders to refuse the zone", err)
	}
	requirePoolsClosed(t, sd.Admin, tag)
}

// An engine whose health address is taken stops before its work loop, through the bounded stop, and closes both pools.
func TestAnEngineWhoseHealthAddressIsTakenClosesItsPools(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg, tag := taggedEngineConfig(t, sd.Engine, sd.App, map[string]string{"ROBOTELOS_ENGINE_HTTP_ADDR": takenAddr(t)})
	err := runEngineFor(t, cfg)
	if err == nil || !strings.Contains(err.Error(), "health") {
		t.Fatalf("got %v, want the health listener to fail on the taken port", err)
	}
	requirePoolsClosed(t, sd.Admin, tag)
}

// A clean run that is stopped closes both pools and returns no error.
func TestAStoppedEngineClosesItsPools(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	health := freeAddr(t)
	cfg, tag := taggedEngineConfig(t, sd.Engine, sd.App, map[string]string{"ROBOTELOS_ENGINE_HTTP_ADDR": health})
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- runEngine(ctx, cfg, quiet()) }()
	waitFor(t, "http://"+health+"/readyz")
	if connectionsOf(t, sd.Admin, tag) == 0 {
		t.Fatal("the running engine has no tagged connection: the tag does not reach the server")
	}
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("a clean stop returned %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the engine role did not stop")
	}
	requirePoolsClosed(t, sd.Admin, tag)
}

// The data database also holds the data chain, so a later version can be the newest recorded one. The engine still
// refuses a database that has not recorded the engine migration it needs, and names it.
func TestAnEngineRefusesADatabaseWithoutItsEngineVersionEvenBehindALaterVersion(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sd.Admin, 1)
	if _, err := admin.Exec(`DELETE FROM robotelos_schema_migrations WHERE version = $1`, gateway.RequiredSchemaVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`INSERT INTO robotelos_schema_migrations (version, name, checksum) VALUES ('20991231000000', '20991231000000_later_data.sql', 'x')`); err != nil {
		t.Fatal(err)
	}
	cfg, tag := taggedEngineConfig(t, sd.Engine, sd.App, nil)
	err := runEngineFor(t, cfg)
	if err == nil || !strings.Contains(err.Error(), gateway.RequiredSchemaVersion) {
		t.Fatalf("got %v, want the missing engine migration %s named", err, gateway.RequiredSchemaVersion)
	}
	requirePoolsClosed(t, sd.Admin, tag)
}

// With MCP targets the engine needs the serving pointers and the effective revisions on its database. A database
// without the data chain stops the role at start, and every pool it opened is closed.
func TestAnEngineWithMCPTargetsRefusesADatabaseWithoutTheDataChain(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg, tag := taggedEngineConfig(t, sd.Engine, sd.App, map[string]string{
		"ROBOTELOS_ENGINE_MCP_TARGETS": "https://mcp.example.com", "ROBOTELOS_ENGINE_ENVIRONMENT": "dev",
	})
	err := runEngineFor(t, cfg)
	if err == nil || !strings.Contains(err.Error(), "serving_releases") {
		t.Fatalf("got %v, want the role refused for the serving pointers", err)
	}
	requirePoolsClosed(t, sd.Admin, tag)
}

// With MCP targets on the data database (engine and data chains) the engine starts with the pool of the MCP calls, and a
// stop closes it with the other pools.
func TestAnEngineWithMCPTargetsStartsOnTheDataDatabaseAndClosesItsMCPPool(t *testing.T) {
	data := platformtest.NewSharedDataDB(t)
	health := freeAddr(t)
	cfg, tag := taggedEngineConfig(t, data.Login("robotelos_engine"), data.AppURL, map[string]string{
		"ROBOTELOS_ENGINE_HTTP_ADDR":   health,
		"ROBOTELOS_ENGINE_MCP_TARGETS": "https://mcp.example.com", "ROBOTELOS_ENGINE_ENVIRONMENT": "dev",
	})
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- runEngine(ctx, cfg, quiet()) }()
	waitFor(t, "http://"+health+"/readyz")
	if connectionsOf(t, pgtest.BaseURL(t), tag) == 0 {
		t.Fatal("the running engine has no tagged connection")
	}
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("a clean stop returned %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the engine role did not stop")
	}
	requirePoolsClosed(t, pgtest.BaseURL(t), tag)
}
