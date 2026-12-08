// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package oracle

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// maxLines caps what one rule reports, so that a broken database gives a readable answer.
const maxLines = 20

// The rows a rule reads are those of the account in $1, or every account when $1 is NULL. Some tables keep the account id as text, so the comparison is on text.
const inScope = `($1::text IS NULL OR %s.account_id::text = $1::text)`

// versioned names the tables whose rows carry a counter that must equal the number of their version rows (CP-V1) and
// whose neighbouring versions must differ (CP-V2). Agents are not in the list: their `version` is the optimistic lock
// of the record, not a release number.
//
// catalog is the SQL of what a version owns in a child table, with %s for the alias of the version row. It joins the
// content CP-V2 compares: a sync that changes only the tools of an MCP server stores a version whose own row equals
// the one before, and that is a change. Models and prompts own no child table. The tables of the tools and of the
// bindings follow the same two rules: the database moves their counter and a version is written only for a changed
// definition hash or url.
var versioned = []struct{ table, versions, fk, catalog string }{
	{"ai_models", "ai_model_versions", "ai_model_id", ""},
	{"prompts", "prompt_versions", "prompt_id", ""},
	{
		"skills", "skill_versions", "skill_id",
		`SELECT coalesce(jsonb_agg(c.tool_id ORDER BY c.tool_id), '[]'::jsonb) FROM skill_version_tools c WHERE c.skill_version_id = %s.id`,
	},
	{
		"mcp_servers", "mcp_server_versions", "server_id",
		`SELECT coalesce(jsonb_agg(jsonb_build_array(c.tool_id, c.tool_version_id) ORDER BY c.tool_id), '[]'::jsonb) FROM mcp_server_version_tools c WHERE c.server_version_id = %s.id`,
	},
	{"mcp_tools", "mcp_tool_versions", "mcp_tool_id", ""},
	{"mcp_server_bindings", "mcp_server_binding_versions", "binding_id", ""},
}

// content is the jsonb a version says: its row without the columns that tell when and by whom it was made, and its
// catalog.
func content(alias, catalog string) string {
	c := `(to_jsonb(` + alias + `) - ARRAY[` + notContent + `])`
	if catalog == "" {
		return c
	}
	return c + ` || jsonb_build_object('catalog', (` + fmt.Sprintf(catalog, alias) + `))`
}

// Rules returns every rule, in the order of the plan.
func Rules() []Rule {
	return []Rule{
		{"CP-G1", "the rollout generations of an agent and environment run from 1 without a gap or a double", findG1},
		{"CP-G2", "the rollout row is at the generation of its newest revision", findG2},
		{"CP-V1", "the version counter of a versioned row equals the number of its version rows", findV1},
		{"CP-V2", "two neighbouring versions never have the same content", findV2},
		{"CP-A1", "every acknowledged create is stored, and the stored rows are at most the acknowledged and the ambiguous ones", findA1},
		{"CP-O1", "the outbox is drained: every event is processed", findO1},
		{"CP-T1", "no row refers to a row of another account", findT1},
	}
}

// Violation is one offending row of one rule.
type Violation struct{ Rule, Row string }

func (v Violation) String() string { return v.Rule + ": " + v.Row }

// Result is what one rule said. A rule that is neither skipped nor in error and has no violation holds.
type Result struct {
	ID         string
	Violations []string // the offending rows, at most maxLines per query of the rule
	Err        error    // the rule could not run, so it says nothing
	Skipped    bool     // named in Scope.Skip
}

// Results applies every rule and returns one result per rule, in their order. A rule that cannot run
// does not stop the rules after it.
func Results(ctx context.Context, q Querier, s Scope) []Result {
	var out []Result
	for _, r := range Rules() {
		res := Result{ID: r.ID, Skipped: slices.Contains(s.Skip, r.ID)}
		if !res.Skipped {
			res.Violations, res.Err = r.Find(ctx, q, s)
		}
		out = append(out, res)
	}
	return out
}

// Run applies every rule and returns the violations, rule by rule, or the first error.
func Run(ctx context.Context, q Querier, s Scope) ([]Violation, error) {
	var out []Violation
	for _, r := range Results(ctx, q, s) {
		if r.Err != nil {
			return nil, fmt.Errorf("rule %s: %w", r.ID, r.Err)
		}
		for _, l := range r.Violations {
			out = append(out, Violation{r.ID, l})
		}
	}
	return out, nil
}

// Check applies every rule, fails the test for each violation and each rule that could not run, and
// returns what the rules said.
func Check(tb testing.TB, q Querier, s Scope) []Result {
	tb.Helper()
	results := Results(context.Background(), q, s)
	for _, r := range results {
		if r.Err != nil {
			tb.Errorf("control oracle: rule %s: %v", r.ID, r.Err)
		}
		for _, l := range r.Violations {
			tb.Errorf("control oracle %s", Violation{r.ID, l})
		}
	}
	return results
}

// Clean reports whether one rule finds nothing. Use it as the condition of a wait (CP-O1 after a load).
func Clean(ctx context.Context, q Querier, id string, s Scope) (bool, error) {
	for _, r := range Rules() {
		if r.ID == id {
			found, err := r.Find(ctx, q, s)
			return len(found) == 0, err
		}
	}
	return false, fmt.Errorf("no rule %s", id)
}

// lines runs a query and joins the columns of every row into one line.
func lines(ctx context.Context, q Querier, query string, args ...any) ([]string, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("columns: %w", err)
	}
	var out []string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		parts := make([]string, len(cols))
		for i, v := range vals {
			parts[i] = cols[i] + "=" + v.String
		}
		out = append(out, strings.Join(parts, " "))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows: %w", err)
	}
	return out, nil
}

func account(s Scope) any {
	if s.Account == "" {
		return nil
	}
	return s.Account
}

func findG1(ctx context.Context, q Querier, s Scope) ([]string, error) {
	return lines(ctx, q, `SELECT d.agent_id::text AS agent, d.environment_id::text AS environment, min(d.generation) AS first, max(d.generation) AS newest, count(*) AS revisions
		FROM agent_rollout_revisions d WHERE `+fmt.Sprintf(inScope, "d")+`
		GROUP BY d.account_id, d.agent_id, d.environment_id HAVING max(d.generation) <> count(*) OR min(d.generation) <> 1
		ORDER BY 1, 2 LIMIT `+strconv.Itoa(maxLines), account(s))
}

func findG2(ctx context.Context, q Querier, s Scope) ([]string, error) {
	return lines(ctx, q, `SELECT a.agent_id::text AS agent, a.environment_id::text AS environment, a.generation AS rollout,
			(SELECT max(d.generation) FROM agent_rollout_revisions d WHERE d.account_id = a.account_id AND d.agent_id = a.agent_id AND d.environment_id = a.environment_id) AS newest
		FROM agent_rollouts a WHERE `+fmt.Sprintf(inScope, "a")+` AND a.generation <>
			(SELECT max(d.generation) FROM agent_rollout_revisions d WHERE d.account_id = a.account_id AND d.agent_id = a.agent_id AND d.environment_id = a.environment_id)
		ORDER BY 1, 2 LIMIT `+strconv.Itoa(maxLines), account(s))
}

func findV1(ctx context.Context, q Querier, s Scope) ([]string, error) {
	var out []string
	for _, v := range versioned {
		got, err := lines(ctx, q, fmt.Sprintf(`SELECT '%[1]s' AS "table", r.id::text AS row, r.version AS counter, (SELECT count(*) FROM %[2]s v WHERE v.%[3]s = r.id) AS versions
			FROM %[1]s r WHERE `+fmt.Sprintf(inScope, "r")+` AND r.version <> (SELECT count(*) FROM %[2]s v WHERE v.%[3]s = r.id)
			ORDER BY r.id LIMIT %[4]d`, v.table, v.versions, v.fk, maxLines), account(s))
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// notContent are the columns that say when and by whom a version was made, not what it says.
const notContent = `'id', 'version', 'created_at', 'updated_at', 'created_by', 'updated_by'`

func findV2(ctx context.Context, q Querier, s Scope) ([]string, error) {
	var out []string
	for _, v := range versioned {
		got, err := lines(ctx, q, fmt.Sprintf(`SELECT '%[1]s' AS "table", n.%[2]s::text AS owner, p.version AS older, n.version AS newer
			FROM %[1]s n JOIN %[1]s p ON p.%[2]s = n.%[2]s AND p.version = (SELECT max(x.version) FROM %[1]s x WHERE x.%[2]s = n.%[2]s AND x.version < n.version)
			WHERE `+fmt.Sprintf(inScope, "n")+` AND %[3]s = %[4]s
			ORDER BY 2, 4 LIMIT %[5]d`, v.versions, v.fk, content("p", v.catalog), content("n", v.catalog), maxLines), account(s))
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

var tableName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func findA1(ctx context.Context, q Querier, s Scope) ([]string, error) {
	var out []string
	for _, c := range s.Counts {
		if !tableName.MatchString(c.Table) {
			return nil, fmt.Errorf("table name %q is not a plain identifier", c.Table)
		}
		stored, err := count(ctx, q, fmt.Sprintf(`SELECT count(*) FROM %s t WHERE `+fmt.Sprintf(inScope, "t"), c.Table), account(s))
		if err != nil {
			return nil, fmt.Errorf("count %s: %w", c.Table, err)
		}
		lo, hi := c.Before+c.Acknowledged, c.Before+c.Acknowledged+c.Ambiguous
		if stored < lo || stored > hi {
			out = append(out, fmt.Sprintf("table=%s stored=%d want between %d (before plus every acknowledged create) and %d (plus the ambiguous ones)", c.Table, stored, lo, hi))
		}
	}
	return out, nil
}

func count(ctx context.Context, q Querier, query string, args ...any) (int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var n int64
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, fmt.Errorf("scan: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("rows: %w", err)
	}
	return n, nil
}

// findO1 ignores the account: the outbox is one queue for every account, and a worker drains it as a whole.
func findO1(ctx context.Context, q Querier, _ Scope) ([]string, error) {
	return lines(ctx, q, `SELECT id::text AS event, event_type, account_id::text AS account, attempts, coalesce(last_error, '') AS last_error
		FROM outbox_events WHERE processed_at IS NULL ORDER BY id LIMIT `+strconv.Itoa(maxLines))
}

// findT1 reads the foreign keys from the catalog: for every key between two tables that both have an account_id, and
// that does not carry the account_id itself, the two rows must be of the same account. A key that carries account_id
// is made consistent by the database.
func findT1(ctx context.Context, q Querier, s Scope) ([]string, error) {
	keys, err := foreignKeys(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, k := range keys {
		on := make([]string, len(k.child))
		for i := range k.child {
			on[i] = "c." + k.child[i] + " = p." + k.parent[i]
		}
		got, err := lines(ctx, q, fmt.Sprintf(`SELECT '%[1]s' AS "table", '%[2]s' AS refers_to, c.%[4]s::text AS row, c.account_id::text AS row_account, p.account_id::text AS target_account
			FROM %[1]s c JOIN %[2]s p ON %[3]s WHERE `+fmt.Sprintf(inScope, "c")+` AND c.account_id::text <> p.account_id::text
			LIMIT %[5]d`, k.childTable, k.parentTable, strings.Join(on, " AND "), k.child[0], maxLines), account(s))
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

type foreignKey struct {
	childTable, parentTable string
	child, parent           []string
}

func foreignKeys(ctx context.Context, q Querier) ([]foreignKey, error) {
	rows, err := q.QueryContext(ctx, `SELECT quote_ident(cl.relname), quote_ident(pl.relname),
			(SELECT string_agg(quote_ident(a.attname), ',' ORDER BY k.ord) FROM unnest(c.conkey) WITH ORDINALITY k(attnum, ord) JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.attnum),
			(SELECT string_agg(quote_ident(a.attname), ',' ORDER BY k.ord) FROM unnest(c.confkey) WITH ORDINALITY k(attnum, ord) JOIN pg_attribute a ON a.attrelid = c.confrelid AND a.attnum = k.attnum)
		FROM pg_constraint c
		JOIN pg_class cl ON cl.oid = c.conrelid AND NOT cl.relispartition JOIN pg_namespace cn ON cn.oid = cl.relnamespace
		JOIN pg_class pl ON pl.oid = c.confrelid
		WHERE c.contype = 'f' AND cn.nspname = current_schema() AND pl.relnamespace = cn.oid AND c.conparentid = 0
		  AND EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.conrelid AND a.attname = 'account_id' AND NOT a.attisdropped)
		  AND EXISTS (SELECT 1 FROM pg_attribute a WHERE a.attrelid = c.confrelid AND a.attname = 'account_id' AND NOT a.attisdropped)
		ORDER BY 1, 2, 3`)
	if err != nil {
		return nil, fmt.Errorf("foreign keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []foreignKey
	for rows.Next() {
		var k foreignKey
		var child, parent string
		if err := rows.Scan(&k.childTable, &k.parentTable, &child, &parent); err != nil {
			return nil, fmt.Errorf("foreign keys: %w", err)
		}
		k.child, k.parent = strings.Split(child, ","), strings.Split(parent, ",")
		carries := false
		for _, c := range k.child {
			carries = carries || c == "account_id"
		}
		if !carries {
			out = append(out, k)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("foreign keys: %w", err)
	}
	return out, nil
}
