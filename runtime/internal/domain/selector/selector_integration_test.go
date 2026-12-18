//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package selector_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"sort"
	"testing"

	"k8s.io/apimachinery/pkg/labels"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/domain/selector"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

// The rows PostgreSQL returns for a selector are exactly the rows the Kubernetes library accepts,
// for arbitrary label sets.
func TestPostgreSQLAgreesWithTheKubernetesSelectorLibrary(t *testing.T) {
	env := platformtest.New(t, platformtest.WithMigrationsDir(platformtest.MigrationsDir(t)))
	ctx := context.Background()
	if _, err := env.Admin.Exec(ctx, `CREATE TABLE selector_probe (id int PRIMARY KEY, labels jsonb NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	keys := []string{"team", "tier", "robotelos.io/env", "k"}
	values := []string{"a", "b", "c", ""}
	rng := rand.New(rand.NewPCG(7, 11))
	var rows []labels.Set
	for i := range 200 {
		set := labels.Set{}
		for _, k := range keys {
			if rng.IntN(2) == 0 {
				set[k] = values[rng.IntN(len(values))]
			}
		}
		raw, _ := json.Marshal(set)
		if _, err := env.Admin.Exec(ctx, `INSERT INTO selector_probe VALUES ($1, $2)`, i, raw); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, set)
	}
	for _, expr := range []string{
		"", "team=a", "team==b", "team!=a", "team in (a,b)", "team notin (a,b)", "tier", "!tier", "team=a,tier",
		"team=a,tier!=b,!k", "robotelos.io/env in (a,c),team notin (b)", "k=", "k in (a)", "team!=a,team!=b", "tier notin (a),k", "team in ()", "team notin ()",
	} {
		sel, err := selector.Parse(expr)
		if err != nil {
			t.Fatalf("Parse(%q): %v", expr, err)
		}
		ref, err := labels.Parse(expr)
		if err != nil {
			t.Fatal(err)
		}
		var want []int
		for i, set := range rows {
			if ref.Matches(set) {
				want = append(want, i)
			}
			if sel.Matches(set) != ref.Matches(set) {
				t.Errorf("%q over %v: Selector.Matches = %v, the library says %v", expr, set, sel.Matches(set), ref.Matches(set))
			}
		}
		clause, args, err := sel.SQL("labels", 1)
		if err != nil {
			t.Fatal(err)
		}
		res, err := env.Admin.Query(ctx, fmt.Sprintf(`SELECT id FROM selector_probe WHERE %s ORDER BY id`, clause), args...)
		if err != nil {
			t.Fatalf("%q: %v\n%s", expr, err, clause)
		}
		var got []int
		for res.Next() {
			var id int
			if err := res.Scan(&id); err != nil {
				t.Fatal(err)
			}
			got = append(got, id)
		}
		res.Close()
		sort.Ints(got)
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%q: PostgreSQL matched %v, the library %v", expr, got, want)
		}
	}
}

// A selector only narrows the rows the transaction may already see. With row level security on, even
// hostile selectors see nothing of another account, and the table survives.
func TestASelectorNeverSeesAnotherAccountsRows(t *testing.T) {
	env := platformtest.New(t, platformtest.WithMigrationsDir(platformtest.MigrationsDir(t)))
	ctx := context.Background()
	mine, theirs := env.NewAccount(), env.NewAccount()
	for _, q := range []string{
		`CREATE TABLE tenant_probe (id int PRIMARY KEY, account_id uuid NOT NULL, labels jsonb NOT NULL)`,
		`ALTER TABLE tenant_probe ENABLE ROW LEVEL SECURITY`,
		`ALTER TABLE tenant_probe FORCE ROW LEVEL SECURITY`,
		`CREATE POLICY account_isolation ON tenant_probe FOR ALL TO robotelos_app USING (account_id = (SELECT robotelos_account_id())) WITH CHECK (account_id = (SELECT robotelos_account_id()))`,
		`GRANT SELECT, INSERT ON tenant_probe TO robotelos_app`,
	} {
		if _, err := env.Admin.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for i, acct := range []string{mine.ID, theirs.ID, mine.ID, theirs.ID} {
		if _, err := env.Admin.Exec(ctx, `INSERT INTO tenant_probe VALUES ($1, $2, '{"team":"a","secret":"x"}')`, i, acct); err != nil {
			t.Fatal(err)
		}
	}
	query := func(expr string) ([]int, error) {
		sel, err := selector.Parse(expr)
		if err != nil {
			return nil, err
		}
		clause, args, err := sel.SQL("labels", 1)
		if err != nil {
			return nil, err
		}
		tx, err := env.App.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, mine.ID); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, `SELECT id FROM tenant_probe WHERE `+clause+` ORDER BY id`, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var ids []int
		for rows.Next() {
			var id int
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		return ids, rows.Err()
	}
	for _, expr := range []string{
		"", "team=a", "secret", "!nothing", "team!=zzz", "team notin (q)", "secret in (x)", "team=a,secret=x",
		"a=b) OR (1=1", "team=a'; DROP TABLE tenant_probe; --", "x=y OR team=a", "team in (a,b',c)",
	} {
		ids, err := query(expr)
		if err != nil {
			continue // a refused selector reads nothing
		}
		for _, id := range ids {
			if id%2 != 0 {
				t.Errorf("%q returned row %d of the other account", expr, id)
			}
		}
	}
	if ids, err := query(""); err != nil || len(ids) != 2 {
		t.Fatalf("the table or the policy is damaged: %v, %v", ids, err)
	}
}
