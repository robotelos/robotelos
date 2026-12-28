//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const (
	hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	idA   = "6e2c0f5a-1b3d-4c7e-9a8f-0d1e2f3a4b5c"
)

// controlVars is an empty schema with the engine and control chains applied, as the bootstrap step finds it.
func controlVars(t *testing.T) map[string]string {
	t.Helper()
	vars := dbVars(t)
	if out, err := runErr(t, vars, "up"); err != nil {
		t.Fatalf("up = %q, %v", out, err)
	}
	return vars
}

func count(t *testing.T, vars map[string]string, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pgtest.OpenDB(t, vars["ROBOTELOS_DATABASE_URL"], 1).QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestFleetsRegistersEachFleetAndARerunChangesNothing(t *testing.T) {
	vars := controlVars(t)
	args := []string{"fleets", "--fleet", "name=nonprod,class=nonprod,hash=" + hashA + ",id=" + idA, "--fleet", "name=dev,class=nonprod,hash=" + hashB + ",id="}
	for i := range 2 {
		if out, err := runErr(t, vars, args...); err != nil {
			t.Fatalf("run %d: %q, %v", i, out, err)
		}
	}
	if n := count(t, vars, `SELECT count(*) FROM fleets WHERE name = 'nonprod' AND id = $1 AND fleet_class = 'nonprod'`, idA); n != 1 {
		t.Fatalf("the fleet nonprod with its configured id: %d rows", n)
	}
	if n := count(t, vars, `SELECT count(*) FROM fleets`); n != 2 {
		t.Fatalf("fleets: %d rows, want 2", n)
	}
	if n := count(t, vars, `SELECT count(*) FROM fleet_revisions`); n != 2 {
		t.Fatalf("fleet_revisions: %d rows, want 2", n)
	}
	if n := count(t, vars, `SELECT count(*) FROM fleet_registrations r JOIN fleets f ON f.id = r.fleet_id
		WHERE (f.name = 'nonprod' AND r.credential_hash = $1) OR (f.name = 'dev' AND r.credential_hash = $2)`, hashA, hashB); n != 2 {
		t.Fatalf("fleet_registrations: %d matching rows, want 2", n)
	}
}

func TestFleetsRefusesAnotherIdAndWritesNothingOfTheCall(t *testing.T) {
	vars := controlVars(t)
	if out, err := runErr(t, vars, "fleets", "--fleet", "name=nonprod,class=nonprod,hash="+hashA+",id="+idA); err != nil {
		t.Fatalf("%q, %v", out, err)
	}
	other := "7f3d1a6b-2c4e-4d8f-8b9a-1e2f3a4b5c6d"
	r := runCLI(t, vars, "fleets", "--fleet", "name=prod,class=prod,hash="+hashB, "--fleet", "name=nonprod,class=nonprod,hash="+hashA+",id="+other)
	wantFailure(t, r, []string{"fleets"}, "the fleet nonprod exists with another id than the one configured")
	if n := count(t, vars, `SELECT count(*) FROM fleets WHERE name = 'prod'`); n != 0 {
		t.Fatalf("a refused call still registered the fleet prod: %d rows", n)
	}
}

func TestFleetsAndDevGrantsNeverPrintTheURL(t *testing.T) {
	const marker = "MARKER-PW-owner-4c1e"
	vars := map[string]string{"ROBOTELOS_DATABASE_URL": urlAs(t, pgtest.BaseURL(t), "robotelos_nobody", marker), "ROBOTELOS_ENVIRONMENT": "development"}
	for _, args := range [][]string{{"fleets", "--fleet", "name=a,class=nonprod,hash=" + hashA}, {"dev-grants"}} {
		r := runCLI(t, vars, args...)
		if r.code != 1 {
			t.Fatalf("%q: exit %d, want 1 (stdout %q, stderr %q)", args, r.code, r.stdout, r.stderr)
		}
		if strings.Contains(r.stdout+r.stderr, marker) || strings.Contains(r.stdout+r.stderr, "postgres://") {
			t.Fatalf("%q printed the URL or its password: %q %q", args, r.stdout, r.stderr)
		}
	}
}

func TestDevGrantsGivesEveryFleetToEveryAccountOnlyInDevelopment(t *testing.T) {
	vars := controlVars(t)
	if out, err := runErr(t, vars, "fleets", "--fleet", "name=nonprod,class=nonprod,hash="+hashA, "--fleet", "name=prod,class=prod,hash="+hashB); err != nil {
		t.Fatalf("%q, %v", out, err)
	}
	db := pgtest.OpenDB(t, vars["ROBOTELOS_DATABASE_URL"], 1)
	mustExec(t, db,
		`INSERT INTO robotelos_users (user_id, email) VALUES ('11111111-1111-4111-8111-111111111111', 'a@example.test'),
			('22222222-2222-4222-8222-222222222222', 'b@example.test')`,
		`INSERT INTO accounts (id, primary_owner_user_id, name, is_personal_account) VALUES
			('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', '11111111-1111-4111-8111-111111111111', 'A', true),
			('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', '22222222-2222-4222-8222-222222222222', 'B', true)`)
	for _, env := range []string{"", "production", "Development"} {
		v := map[string]string{"ROBOTELOS_DATABASE_URL": vars["ROBOTELOS_DATABASE_URL"], "ROBOTELOS_ENVIRONMENT": env}
		wantUsage(t, runCLI(t, v, "dev-grants"), []string{"dev-grants", env}, "ROBOTELOS_ENVIRONMENT=development")
		if n := count(t, vars, `SELECT count(*) FROM fleet_account_grants`); n != 0 {
			t.Fatalf("dev-grants outside development wrote %d grants", n)
		}
	}
	vars["ROBOTELOS_ENVIRONMENT"] = "development"
	for i := range 2 {
		if out, err := runErr(t, vars, "dev-grants"); err != nil {
			t.Fatalf("run %d: %q, %v", i, out, err)
		}
	}
	if n := count(t, vars, `SELECT count(*) FROM fleet_account_grants`); n != 4 {
		t.Fatalf("fleet_account_grants: %d rows, want 4 (2 fleets x 2 accounts)", n)
	}
}

func TestFleetsWithoutTheURLExitsBeforeWritingARow(t *testing.T) {
	vars := controlVars(t)
	for _, url := range []string{"", "absent"} {
		v := map[string]string{"ROBOTELOS_ENVIRONMENT": "development"}
		if url == "" {
			v["ROBOTELOS_DATABASE_URL"] = ""
		}
		wantUsage(t, runCLI(t, v, "fleets", "--fleet", "name=nonprod,class=nonprod,hash="+hashA), []string{"fleets", url}, "ROBOTELOS_DATABASE_URL is required")
		wantUsage(t, runCLI(t, v, "dev-grants"), []string{"dev-grants", url}, "ROBOTELOS_DATABASE_URL is required")
	}
	if n := count(t, vars, `SELECT count(*) FROM fleets`); n != 0 {
		t.Fatalf("fleets: %d rows without a URL", n)
	}
}
