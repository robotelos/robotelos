//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The URLs the engine role's loader returns, not hand-built ones, give pools whose connections carry
// the configured bound (the generic DSN rewrite is covered in pglock).
func TestPoolsOpenedFromTheEngineLoaderCarryTheConfiguredLockBound(t *testing.T) {
	base := pgtest.BaseURL(t)
	e := engineEnv()
	e["ROBOTELOS_ENGINE_DATABASE_URL"], e["ROBOTELOS_ENGINE_APP_DATABASE_URL"] = base, base
	e["ROBOTELOS_DB_LOCK_TIMEOUT"] = "2s"
	cfg, err := LoadEngineConfig(env(e))
	if err != nil {
		t.Fatal(err)
	}
	for name, url := range map[string]string{"engine": cfg.DatabaseURL, "app": cfg.AppDatabaseURL} {
		pool, err := pgxpool.New(t.Context(), url)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Cleanup(pool.Close)
		var got string
		if err := pool.QueryRow(t.Context(), `SHOW lock_timeout`).Scan(&got); err != nil || got != "2s" {
			t.Errorf("%s pool: lock_timeout = %q, %v; want 2s", name, got, err)
		}
		db := pgtest.OpenDB(t, url, 1)
		if err := db.QueryRowContext(t.Context(), `SHOW lock_timeout`).Scan(&got); err != nil || got != "2s" {
			t.Errorf("%s database/sql: lock_timeout = %q, %v; want 2s", name, got, err)
		}
	}
}
