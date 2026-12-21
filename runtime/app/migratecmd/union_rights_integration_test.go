//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migratecmd

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// rightsQuery lists every right of every Robotelos role on every table, view and sequence of the current schema.
const rightsQuery = `
SELECT c.relname, r.rolname, p.priv
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = current_schema()
CROSS JOIN pg_roles r
CROSS JOIN unnest(CASE WHEN c.relkind = 'S' THEN ARRAY['SELECT','UPDATE','USAGE']
	ELSE ARRAY['SELECT','INSERT','UPDATE','DELETE','TRUNCATE','REFERENCES','TRIGGER'] END) AS p(priv)
WHERE c.relkind IN ('r','p','v','m','S')
  AND (r.rolname LIKE 'robotelos\_%' OR r.rolname LIKE 'svc\_%')
  AND NOT r.rolsuper
  AND CASE WHEN c.relkind = 'S' THEN has_sequence_privilege(r.oid, c.oid, p.priv) ELSE has_table_privilege(r.oid, c.oid, p.priv) END`

// rights maps "table role PRIV" of the schema to true, and the tables seen.
func rights(t *testing.T, url string) (map[string]bool, map[string]bool) {
	t.Helper()
	conn := pgtest.OpenDB(t, url, 1)
	rows, err := conn.Query(rightsQuery)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out, tables := map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var table, role, priv string
		if err := rows.Scan(&table, &role, &priv); err != nil {
			t.Fatal(err)
		}
		out[table+" "+role+" "+priv] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	trows, err := conn.Query(`SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace AND n.nspname = current_schema() WHERE c.relkind IN ('r','p','v','m','S')`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = trows.Close() }()
	for trows.Next() {
		var table string
		if err := trows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		tables[table] = true
	}
	return out, tables
}

func migratedSchema(t *testing.T, chains ...string) string {
	t.Helper()
	vars := dbVars(t)
	for _, c := range chains {
		if _, err := runErr(t, vars, "up", c); err != nil {
			t.Fatalf("up %s: %v", c, err)
		}
	}
	return vars["ROBOTELOS_DATABASE_URL"]
}

// In the shared data database every role holds on each table exactly the rights it holds where that table's chain is
// alone: the engine chain's tables as in an engine database, the data chain's as in a data database. So the fleet
// agent's logins (robotelos_release_writer, robotelos_secret_revoker, robotelos_secret_intake) gain no right on an engine
// table, and the gateway's and the engine's logins (robotelos_app, robotelos_worker, robotelos_engine) none on a data
// table beyond what the data chain grants. Every right is compared, so an extra one fails.
func TestEachRoleHoldsTheSameRightsInTheSharedDataDatabase(t *testing.T) {
	t.Chdir(t.TempDir())
	engine, engineTables := rights(t, migratedSchema(t, "engine"))
	data, dataTables := rights(t, migratedSchema(t, "data"))
	union, unionTables := rights(t, migratedSchema(t, "engine", "data"))

	for table := range unionTables {
		if !engineTables[table] && !dataTables[table] {
			t.Errorf("the shared database has %s, which neither chain alone creates", table)
		}
	}
	// The ledger is in every database; in the shared one its rights are the engine chain's.
	want := func(key string) bool {
		table := strings.SplitN(key, " ", 2)[0]
		if engineTables[table] {
			return engine[key]
		}
		return data[key]
	}
	keys := map[string]bool{}
	for k := range union {
		keys[k] = true
	}
	for k := range engine {
		keys[k] = true
	}
	for k := range data {
		if !engineTables[strings.SplitN(k, " ", 2)[0]] {
			keys[k] = true
		}
	}
	for k := range keys {
		if union[k] != want(k) {
			t.Errorf("%s: %v in the shared database, %v where its chain is alone", k, union[k], want(k))
		}
	}
	// The fleet agent's roles hold nothing on an engine table.
	for k := range union {
		f := strings.Fields(k)
		if engineTables[f[0]] && !dataTables[f[0]] {
			for _, role := range []string{"robotelos_release_writer", "robotelos_secret_revoker", "robotelos_secret_intake"} {
				if f[1] == role {
					t.Errorf("%s holds %s on the engine table %s", role, f[2], f[0])
				}
			}
		}
	}
	if len(union) == 0 {
		t.Fatalf("no rights were read: %d tables", len(unionTables))
	}
}
