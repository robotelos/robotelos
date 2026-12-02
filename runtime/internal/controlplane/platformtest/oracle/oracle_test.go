//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package oracle_test

import (
	"context"
	"database/sql"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/platformtest/oracle"
)

func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }

// The oracle's own test is five levels below the repository root.
const migrations = "../../../../../db/migrations"

// world is a database in which every rule holds: two accounts with their dependencies.
type world struct {
	env  *platformtest.Env
	db   *sql.DB
	a, b platformtest.Account
	// deps are the dependencies of account a.
	deps platformtest.Dependencies
}

func newWorld(t *testing.T) *world {
	t.Helper()
	env := platformtest.New(t, platformtest.WithMigrationsDir(migrations))
	w := &world{env: env, db: stdlib.OpenDBFromPool(env.Admin), a: env.NewAccount(), b: env.NewAccount()}
	t.Cleanup(func() { _ = w.db.Close() })
	w.deps = w.a.NewDependencies()
	w.b.NewDependencies()
	env.Exec(`UPDATE outbox_events SET processed_at = now() WHERE processed_at IS NULL`)
	return w
}

// scope is what the generator would say after creating one model in the account of the world.
func (w *world) scope() oracle.Scope {
	return oracle.Scope{Account: w.a.ID, Counts: []oracle.Count{{Table: "ai_models", Acknowledged: 1}}}
}

func (w *world) violated(t *testing.T, s oracle.Scope) []string {
	t.Helper()
	got, err := oracle.Run(context.Background(), w.db, s)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, v := range got {
		if !slices.Contains(ids, v.Rule) {
			ids = append(ids, v.Rule)
		}
	}
	return ids
}

// corrupt runs statements as the database owner with the triggers and foreign keys off (session_replication_role =
// replica, which needs a superuser: with ROBOTELOS_TEST_DATABASE_URL, name a superuser), which is how a bug that the
// constraints did not catch would have left the rows.
func (w *world) corrupt(t *testing.T, statements ...string) {
	t.Helper()
	ctx := w.env.Ctx()
	tx, err := w.env.Admin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	for _, s := range statements {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatalf("corruption %q: %v", s, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func revision(account, agent, env string, generation int) string {
	return `INSERT INTO agent_rollout_revisions (account_id, agent_id, agent_version_id, release_id, environment_id, environment_name, generation)
		VALUES ('` + account + `', '` + agent + `', '` + uuid.NewString() + `', '` + uuid.NewString() + `', '` + env + `', 'dev', ` + itoa(generation) + `)`
}

func itoa(n int) string { return strconv.Itoa(n) }

// corruptions: one per rule. Each leaves every other rule satisfied.
var corruptions = []struct {
	rule    string
	corrupt func(t *testing.T, w *world)
}{
	{"CP-G1", func(t *testing.T, w *world) { // generations 1 and 3: the 2 is missing
		agent, env := uuid.NewString(), uuid.NewString()
		w.corrupt(t, revision(w.a.ID, agent, env, 1), revision(w.a.ID, agent, env, 3))
	}},
	{"CP-G2", func(t *testing.T, w *world) { // the rollout row stayed at 1 while a second revision was written
		agent, env := uuid.NewString(), uuid.NewString()
		w.corrupt(t, revision(w.a.ID, agent, env, 1), revision(w.a.ID, agent, env, 2),
			`INSERT INTO agent_rollouts (account_id, agent_id, agent_version_id, release_id, environment_id, environment_name, generation)
			VALUES ('`+w.a.ID+`', '`+agent+`', '`+uuid.NewString()+`', '`+uuid.NewString()+`', '`+env+`', 'dev', 1)`)
	}},
	{"CP-V1", func(t *testing.T, w *world) { // the counter of a model says 4, one version row exists
		w.corrupt(t, `UPDATE ai_models SET version = 4 WHERE account_id = '`+w.a.ID+`'`)
	}},
	{"CP-V2", func(t *testing.T, w *world) { // a second prompt version with the content of the first: a save without a change
		w.corrupt(t,
			`INSERT INTO prompt_versions (prompt_id, account_id, version, content, status)
				SELECT prompt_id, account_id, 2, content, status FROM prompt_versions WHERE account_id = '`+w.a.ID+`'`,
			`UPDATE prompts SET version = 2 WHERE account_id = '`+w.a.ID+`'`)
	}},
	{"CP-A1", func(t *testing.T, w *world) { // an acknowledged create is gone
		w.corrupt(t,
			`DELETE FROM ai_model_versions WHERE account_id = '`+w.a.ID+`'`,
			`DELETE FROM ai_models WHERE account_id = '`+w.a.ID+`'`)
	}},
	{"CP-O1", func(t *testing.T, w *world) { // an event nobody handled
		w.corrupt(t, `INSERT INTO outbox_events (account_id, event_type) VALUES ('`+w.a.ID+`', 'agent.deployed')`)
	}},
	{"CP-T1", func(t *testing.T, w *world) { // a conversation member of one account in a conversation of the other
		w.corrupt(t,
			`INSERT INTO robotelos_conversations (conversation_id, account_id) VALUES ('c-`+w.b.ID+`', '`+w.b.ID+`')`,
			`INSERT INTO robotelos_conversation_members (conversation_id, participant_id, account_id, kind, role, membership)
				VALUES ('c-`+w.b.ID+`', 'p-1', '`+w.a.ID+`', 'user', 'owner', 'active')`)
	}},
}

func TestTheControlOracleNamesEveryCorruption(t *testing.T) {
	have := map[string]bool{}
	for _, r := range oracle.Rules() {
		have[r.ID] = true
		if r.Sentence == "" {
			t.Errorf("rule %s has no sentence", r.ID)
		}
	}
	for _, c := range corruptions {
		t.Run(c.rule, func(t *testing.T) {
			if !have[c.rule] {
				t.Fatalf("rule %s does not exist", c.rule)
			}
			w := newWorld(t)
			if got := w.violated(t, w.scope()); len(got) != 0 {
				t.Fatalf("the world is not clean before the corruption: %v", got)
			}
			c.corrupt(t, w)
			if got := w.violated(t, w.scope()); !slices.Equal(got, []string{c.rule}) {
				t.Fatalf("rules violated = %v, want exactly [%s]", got, c.rule)
			}
		})
	}
	if len(have) != len(corruptions) {
		t.Errorf("%d rules but %d corruptions: every rule needs one", len(have), len(corruptions))
	}
}

func TestTheScopeNarrowsTheRulesToOneAccount(t *testing.T) {
	w := newWorld(t)
	w.corrupt(t, `UPDATE ai_models SET version = 4 WHERE account_id = '`+w.b.ID+`'`)
	if got := w.violated(t, oracle.Scope{Account: w.a.ID}); len(got) != 0 {
		t.Fatalf("a corruption in another account is reported for account a: %v", got)
	}
	if got := w.violated(t, oracle.Scope{}); !slices.Equal(got, []string{"CP-V1"}) {
		t.Fatalf("without a scope: violated = %v, want [CP-V1]", got)
	}
}

func TestTheStoredRowsMayExceedTheAcknowledgedOnesByTheAmbiguousOnes(t *testing.T) {
	w := newWorld(t) // one model stored in account a
	c := oracle.Count{Table: "ai_models"}
	for _, tc := range []struct {
		name         string
		ack, ambig   int64
		wantViolated bool
	}{
		{"exact", 1, 0, false},
		{"one ambiguous that did not commit", 1, 1, false},
		{"one ambiguous that committed", 0, 1, false},
		{"an acknowledged create is missing", 2, 0, true},
		{"a row nobody was told about", 0, 0, true},
	} {
		c.Acknowledged, c.Ambiguous = tc.ack, tc.ambig
		got := w.violated(t, oracle.Scope{Account: w.a.ID, Counts: []oracle.Count{c}})
		if (len(got) > 0) != tc.wantViolated {
			t.Errorf("%s: violated = %v, want violated %v", tc.name, got, tc.wantViolated)
		}
	}
	if _, err := oracle.Run(context.Background(), w.db, oracle.Scope{Counts: []oracle.Count{{Table: "ai_models; DROP TABLE accounts"}}}); err == nil {
		t.Error("a table name that is not an identifier was accepted")
	}
}

func TestCleanTellsWhenARuleHasNothingToReport(t *testing.T) {
	w := newWorld(t)
	ok, err := oracle.Clean(context.Background(), w.db, "CP-O1", oracle.Scope{})
	if err != nil || !ok {
		t.Fatalf("Clean(CP-O1) = %v, %v, want true", ok, err)
	}
	w.corrupt(t, `INSERT INTO outbox_events (event_type) VALUES ('x')`)
	if ok, _ := oracle.Clean(context.Background(), w.db, "CP-O1", oracle.Scope{}); ok {
		t.Fatal("Clean(CP-O1) is true with an unprocessed event")
	}
	if _, err := oracle.Clean(context.Background(), w.db, "CP-ZZ", oracle.Scope{}); err == nil {
		t.Fatal("an unknown rule id was accepted")
	}
}

func TestASkippedRuleIsNotApplied(t *testing.T) {
	w := newWorld(t)
	w.corrupt(t, `INSERT INTO outbox_events (event_type) VALUES ('x')`)
	if got := w.violated(t, oracle.Scope{Skip: []string{"CP-O1"}}); len(got) != 0 {
		t.Fatalf("violated = %v with CP-O1 skipped, want none", got)
	}
}

// clone writes the row of a version table again as the next version, with every column the same, in the statements
// that corruption runs.
func clone(table, id, newID string, version int) []string {
	tmp := "clone_" + uuid.NewString()[:8]
	tmp = "t" + tmp[5:]
	return []string{
		`CREATE TEMP TABLE ` + tmp + ` ON COMMIT DROP AS SELECT * FROM ` + table + ` WHERE id = '` + id + `'`,
		`UPDATE ` + tmp + ` SET id = '` + newID + `', version = ` + strconv.Itoa(version),
		`INSERT INTO ` + table + ` SELECT * FROM ` + tmp,
	}
}

// A save of an MCP server or a skill that changes only its catalog of tools stores a version whose own row is the
// same as the one before. That is a change, not a save without one: CP-V2 must compare the catalog too.
func TestTheContentOfAVersionIncludesItsCatalogOfTools(t *testing.T) {
	for _, tc := range []struct {
		name string
		// statements make a second version, by cloning the first and then changing or not changing its catalog.
		statements   func(w *world, v2 string) []string
		wantViolated bool
	}{
		{"an MCP server version with the same row and another catalog", func(w *world, v2 string) []string {
			return append(clone("mcp_server_versions", w.deps.ServerVersionID, v2, 2), `UPDATE mcp_servers SET version = 2 WHERE id = '`+w.deps.ServerID+`'`)
		}, false},
		{"an MCP server version with the same row and the same catalog", func(w *world, v2 string) []string {
			return append(clone("mcp_server_versions", w.deps.ServerVersionID, v2, 2),
				`UPDATE mcp_servers SET version = 2 WHERE id = '`+w.deps.ServerID+`'`,
				`INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id)
					SELECT account_id, '`+v2+`', tool_id, tool_version_id FROM mcp_server_version_tools WHERE server_version_id = '`+w.deps.ServerVersionID+`'`)
		}, true},
		{"a skill version with the same row and another set of allowed tools", func(w *world, v2 string) []string {
			return append(clone("skill_versions", w.deps.SkillVersionID, v2, 2),
				`UPDATE skills SET version = 2 WHERE account_id = '`+w.a.ID+`'`,
				`INSERT INTO skill_version_tools (account_id, skill_version_id, tool_id) VALUES ('`+w.a.ID+`', '`+v2+`', '`+w.deps.ToolID+`')`)
		}, false},
		{"a skill version with the same row and the same allowed tools", func(w *world, v2 string) []string {
			return append(clone("skill_versions", w.deps.SkillVersionID, v2, 2), `UPDATE skills SET version = 2 WHERE account_id = '`+w.a.ID+`'`)
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.corrupt(t, tc.statements(w, uuid.NewString())...)
			want := []string(nil)
			if tc.wantViolated {
				want = []string{"CP-V2"}
			}
			if got := w.violated(t, oracle.Scope{Account: w.a.ID}); !slices.Equal(got, want) {
				t.Fatalf("violated = %v, want %v", got, want)
			}
		})
	}
}

// The tools of an MCP server and the bindings of its environments are versioned tables too, with the same two rules.
func TestTheRulesOfVersionsAlsoCoverToolsAndBindings(t *testing.T) {
	w := newWorld(t)
	if got := w.violated(t, oracle.Scope{Account: w.a.ID}); len(got) != 0 {
		t.Fatalf("the world is not clean: %v", got)
	}
	for _, tc := range []struct{ name, rule, statement string }{
		{"tool counter", "CP-V1", `UPDATE mcp_tools SET version = 7 WHERE id = '` + w.deps.ToolID + `'`},
		{"binding counter", "CP-V1", `UPDATE mcp_server_bindings SET version = 7 WHERE account_id = '` + w.a.ID + `'`},
	} {
		w.corrupt(t, tc.statement)
		if got := w.violated(t, oracle.Scope{Account: w.a.ID}); !slices.Equal(got, []string{tc.rule}) {
			t.Fatalf("%s: violated = %v, want [%s]", tc.name, got, tc.rule)
		}
		w.corrupt(t, strings.Replace(tc.statement, "= 7", "= 1", 1))
	}
	// Two neighbouring tool versions with the same definition.
	v2 := uuid.NewString()
	w.corrupt(t, append(clone("mcp_tool_versions", w.deps.ToolVersionID, v2, 2), `UPDATE mcp_tools SET version = 2 WHERE id = '`+w.deps.ToolID+`'`)...)
	if got := w.violated(t, oracle.Scope{Account: w.a.ID}); !slices.Equal(got, []string{"CP-V2"}) {
		t.Fatalf("tool versions: violated = %v, want [CP-V2]", got)
	}
}

// A rule that cannot run says so and nothing else: the rules after it are still applied.
func TestARuleThatCannotRunDoesNotHideTheLaterRules(t *testing.T) {
	w := newWorld(t)
	w.corrupt(t, `INSERT INTO outbox_events (event_type) VALUES ('x')`)
	s := oracle.Scope{Counts: []oracle.Count{{Table: "not a table"}}, Skip: []string{"CP-V2"}}
	got := oracle.Results(context.Background(), w.db, s)
	if len(got) != len(oracle.Rules()) {
		t.Fatalf("%d results for %d rules", len(got), len(oracle.Rules()))
	}
	for i, r := range got {
		if r.ID != oracle.Rules()[i].ID {
			t.Errorf("result %d is of %s, want %s", i, r.ID, oracle.Rules()[i].ID)
		}
		if (r.Err != nil) != (r.ID == "CP-A1") {
			t.Errorf("%s: error %v", r.ID, r.Err)
		}
		if (len(r.Violations) > 0) != (r.ID == "CP-O1") {
			t.Errorf("%s: violations %v", r.ID, r.Violations)
		}
		if r.Skipped != (r.ID == "CP-V2") {
			t.Errorf("%s: skipped %v", r.ID, r.Skipped)
		}
	}
	// Run keeps its answer: an error, and no partial list that reads as complete.
	if v, err := oracle.Run(context.Background(), w.db, s); err == nil || v != nil {
		t.Errorf("Run = %v, %v, want no violations and the error", v, err)
	}
}
