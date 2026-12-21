//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The data database holds the data chain beside the engine chain, so a later data migration can be the newest recorded
// version. The gateway must still refuse a database that lacks the engine migration it needs.
func TestTheGatewayRefusesADatabaseWithoutItsEngineVersionEvenBehindALaterVersion(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	admin := pgtest.OpenDB(t, sd.Admin, 1)
	if _, err := admin.Exec(`DELETE FROM robotelos_schema_migrations WHERE version = $1`, RequiredSchemaVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`INSERT INTO robotelos_schema_migrations (version, name, checksum) VALUES ('20991231000000', '20991231000000_later_data.sql', 'x')`); err != nil {
		t.Fatal(err)
	}
	_, err := Start(ctx(t), config(t, sd), logger())
	if err == nil || !strings.Contains(err.Error(), RequiredSchemaVersion) {
		t.Fatalf("got %v, want a refusal that names %s", err, RequiredSchemaVersion)
	}
}

// A data database with the engine chain alone lacks the data tables: the gateway refuses it before it reads the ledger.
func TestTheGatewayRefusesADataDatabaseWithTheEngineChainAlone(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	engineOnly := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.Agent, cfg.Environment, cfg.DataDatabaseURL = AgentGoal, "dev", engineOnly.App
	_, err := Start(ctx(t), cfg, logger())
	if err == nil || !strings.Contains(err.Error(), "lacks") {
		t.Fatalf("got %v, want the engine-only data database refused", err)
	}
}

// A data database with the data chain alone gives the gateway's login no right on the ledger: a named refusal.
func TestTheGatewayRefusesADataDatabaseWithTheDataChainAlone(t *testing.T) {
	data := platformtest.NewDataDB(t)
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.Agent, cfg.Environment, cfg.DataDatabaseURL = AgentGoal, "dev", data.AppURL
	_, err := Start(ctx(t), cfg, logger())
	if err == nil || !strings.Contains(err.Error(), RequiredDataSchemaVersion) || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("got %v, want the unreadable ledger refused, naming %s", err, RequiredDataSchemaVersion)
	}
}

// A shared data database whose ledger lacks the newest data migration has the data tables but has not recorded the
// version the gateway needs: the gateway refuses it by name.
func TestTheGatewayRefusesASharedDataDatabaseWithoutItsDataVersion(t *testing.T) {
	data := platformtest.NewSharedDataDB(t)
	if _, err := data.Admin.Exec(ctx(t), `DELETE FROM robotelos_schema_migrations WHERE version = $1`, RequiredDataSchemaVersion); err != nil {
		t.Fatal(err)
	}
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	cfg := config(t, sd)
	cfg.Agent, cfg.Environment, cfg.DataDatabaseURL = AgentGoal, "dev", data.AppURL
	_, err := Start(ctx(t), cfg, logger())
	if err == nil || !strings.Contains(err.Error(), "has not recorded") || !strings.Contains(err.Error(), RequiredDataSchemaVersion) {
		t.Fatalf("got %v, want the missing data migration %s refused", err, RequiredDataSchemaVersion)
	}
}
