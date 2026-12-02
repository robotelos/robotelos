//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformtest_test

import (
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

func TestNewAccountSeedsTheFixedEnvironmentCatalog(t *testing.T) {
	env := platformtest.New(t)
	acct := env.NewAccount()

	got := platformtest.Value[string](env, `SELECT string_agg(environment_name || ':' || enabled::text, ',' ORDER BY sort_order) FROM environments WHERE account_id = $1`, acct.ID)
	if want := "dev:true,stg:false,prod:true"; got != want {
		t.Fatalf("environments = %q, want %q", got, want)
	}
	acct.EnableEnvironment("stg")
	if got := env.Count(`SELECT count(*) FROM environments WHERE account_id = $1 AND enabled`, acct.ID); got != 3 {
		t.Fatalf("enabled environments = %d, want 3", got)
	}
}

func TestEnvsAreIsolatedFromEachOther(t *testing.T) {
	a, b := platformtest.New(t), platformtest.New(t)
	a.NewAccount()
	if n := b.Count(`SELECT count(*) FROM accounts`); n != 0 {
		t.Fatalf("a second env sees %d accounts of the first", n)
	}
}

func TestPoolsAreBoundByRowLevelSecurity(t *testing.T) {
	env := platformtest.New(t)
	acct, other := env.NewAccount(), env.NewAccount()
	deps := acct.NewDependencies()
	if deps.ModelVersionID == "" || deps.PromptVersionID == "" || deps.SkillVersionID == "" || deps.ToolVersionID == "" {
		t.Fatalf("dependencies incomplete: %+v", deps)
	}
	other.NewDependencies()

	// With no account context the application role sees nothing.
	var n int
	if err := env.App.QueryRow(env.Ctx(), `SELECT count(*) FROM ai_model_versions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("robotelos_app without an account context sees %d rows, want 0", n)
	}
}

func TestFleetCredentialIsStoredHashed(t *testing.T) {
	env := platformtest.New(t)
	acct := env.NewAccount()
	fleet := env.NewFleet("nonprod", acct)

	if got := env.Count(`SELECT count(*) FROM fleet_registrations WHERE credential_hash = $1`, platformtest.HashToken(fleet.Token)); got != 1 {
		t.Fatalf("hashed credential rows = %d, want 1", got)
	}
	if got := env.Count(`SELECT count(*) FROM fleet_registrations WHERE credential_hash = $1`, fleet.Token); got != 0 {
		t.Fatal("the plaintext credential is stored")
	}
	if got := env.Count(`SELECT count(*) FROM fleet_account_grants WHERE fleet_id = $1 AND account_id = $2`, fleet.ID, acct.ID); got != 1 {
		t.Fatal("the fleet was not granted the account")
	}
}

func TestErrorCodeReadsTheSQLState(t *testing.T) {
	env := platformtest.New(t)
	acct := env.NewAccount()
	_, err := env.Admin.Exec(env.Ctx(), `INSERT INTO agents (account_id, name) VALUES ($1, 'Not Valid')`, acct.ID)
	if got := platformtest.ErrorCode(err); got != "23514" {
		t.Fatalf("ErrorCode = %q, want 23514 (check violation)", got)
	}
	if got := platformtest.ErrorCode(nil); got != "" {
		t.Fatalf("ErrorCode(nil) = %q", got)
	}
}
