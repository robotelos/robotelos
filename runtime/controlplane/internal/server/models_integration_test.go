//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The accounts role offers the Models service on every installation, and the credential intake and the one-time links
// where a secret store is configured.
func TestTheAccountsRoleServesModelsAndTheIntakeOnlyWhereAStoreIsConfigured(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	pool, err := pgxpool.New(t.Context(), sd.App)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	without, in, closeAll, err := buildPlatform(t.Context(), accountsConfig{publicURL: "https://robotelos.test"}, pool, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	if without.Models == nil || in != nil || without.CredentialLinks != nil {
		t.Fatalf("without a store: models %v, intake %v, links %v; want the service and no intake", without.Models, in, without.CredentialLinks)
	}

	e := accountsEnv(t)
	e["ROBOTELOS_WEB_CREDENTIAL_KEY_FILE"] = credentialKeyFile(t)
	e["ROBOTELOS_WEB_SECRET_STORE_DIR"] = t.TempDir()
	e["ROBOTELOS_ENVIRONMENT"] = "test"
	cfg, err := loadAccountsConfig(env(e))
	if err != nil {
		t.Fatal(err)
	}
	with, in, closeAll2, err := buildPlatform(t.Context(), cfg, pool, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll2()
	if with.Models == nil || in == nil || with.CredentialLinks == nil {
		t.Fatalf("with a store: models %v, intake %v, links %v; want all three", with.Models, in, with.CredentialLinks)
	}
}
