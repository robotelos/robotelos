//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package platformtest is the Test SDK of the control plane. It gives a test a real
// PostgreSQL (never an in-memory store): a private schema with every migration applied,
// connection pools for each database role the control plane really uses, and builders for
// accounts, members, dependencies, fleets and agents, so that a test says what it is about
// and not how the rows are made.
//
//	env := platformtest.New(t)
//	acct := env.NewAccount()
//	deps := acct.NewDependencies()
//	fleet := env.NewFleet("nonprod", acct)
//
// Fixtures are written as the database owner, which bypasses row level security; the code
// under test must connect through env.App, env.Control or env.Fleet, which are bound by it.
// platformtest imports no control plane service, so any service's tests can use it.
// platformtest/stack wires the services together for end-to-end tests, and
// platformtest/fakes holds the fakes that need no database.
package platformtest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/internal/pgdsn"
	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// MigrationsDir is the absolute path of db/migrations.
func MigrationsDir(tb testing.TB) string {
	tb.Helper()
	return repo.Path(tb, "db", "migrations")
}

// Env is one isolated, migrated schema and the pools to reach it.
type Env struct {
	T      testing.TB
	Schema pgtest.Schema
	// Admin is the database owner: for fixtures and for assertions that must see every row.
	Admin *pgxpool.Pool
	// App is robotelos_app: the Control API, bound by row level security on robotelos.account_id.
	App *pgxpool.Pool
	// Control is robotelos_control: workers and platform administration, across accounts.
	Control *pgxpool.Pool
	// Fleet is robotelos_fleet: the fleet coordinator, scoped by robotelos.fleet_id.
	Fleet *pgxpool.Pool
}

// Option adjusts New.
type Option func(*config)

type config struct {
	migrationsDir string
	maxConns      int32
}

// WithMigrationsDir names another migrations directory (for a chain other than db/migrations).
func WithMigrationsDir(dir string) Option { return func(c *config) { c.migrationsDir = dir } }

// WithMaxConns sets the pool size of each role (default 8). Load tests raise it.
func WithMaxConns(n int32) Option { return func(c *config) { c.maxConns = n } }

// Run is pgtest.Run: one PostgreSQL container for the whole test binary. Call it from TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(platformtest.Run(m)) }
func Run(m *testing.M) int { return pgtest.Run(m) }

// New creates a private schema with every migration applied and opens a pool per role.
func New(t testing.TB, opts ...Option) *Env {
	t.Helper()
	cfg := config{migrationsDir: MigrationsDir(t), maxConns: 8}
	for _, o := range opts {
		o(&cfg)
	}
	schema := pgtest.NewSchema(t, pgtest.BaseURL(t), cfg.migrationsDir)
	e := &Env{T: t, Schema: schema}
	e.Admin = openPool(t, schema.Admin, 4)
	e.App = openPool(t, schema.App, cfg.maxConns)
	e.Control = openPool(t, schema.Control, cfg.maxConns)
	e.Fleet = openPool(t, schema.Fleet, cfg.maxConns)
	return e
}

func openPool(t testing.TB, url string, maxConns int32) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse pool config: %v", err)
	}
	cfg.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Ctx returns a context that ends with the test, bounded to one minute.
func (e *Env) Ctx() context.Context {
	e.T.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	e.T.Cleanup(cancel)
	return ctx
}

// Exec runs a statement as the database owner and fails the test on error.
func (e *Env) Exec(sql string, args ...any) {
	e.T.Helper()
	if _, err := e.Admin.Exec(e.Ctx(), sql, args...); err != nil {
		e.T.Fatalf("exec %q: %v", firstLine(sql), err)
	}
}

// Count returns the single integer a query selects, as the database owner.
func (e *Env) Count(sql string, args ...any) int64 {
	e.T.Helper()
	var n int64
	if err := e.Admin.QueryRow(e.Ctx(), sql, args...).Scan(&n); err != nil {
		e.T.Fatalf("count %q: %v", firstLine(sql), err)
	}
	return n
}

// Value returns the single value a query selects, as the database owner.
func Value[T any](e *Env, sql string, args ...any) T {
	e.T.Helper()
	var v T
	if err := e.Admin.QueryRow(e.Ctx(), sql, args...).Scan(&v); err != nil {
		e.T.Fatalf("value %q: %v", firstLine(sql), err)
	}
	return v
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// User is a member of an account.
type User struct {
	ID    string
	Email string
	Role  string
}

// Account is a tenant with its seeded environments (dev and prod enabled, stg disabled).
type Account struct {
	env   *Env
	ID    string
	Owner User
}

// NewAccount creates a team account owned by a fresh user. The database seeds the
// environments, as it does in production.
func (e *Env) NewAccount() Account {
	e.T.Helper()
	owner := e.newUser()
	id := uuid.NewString()
	e.Exec(`INSERT INTO accounts (id, primary_owner_user_id, name, slug) VALUES ($1, $2, $3, $4)`,
		id, owner.ID, "acct-"+id[:8], "acct-"+id[:8])
	e.Exec(`INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, 'owner')`, owner.ID, id)
	owner.Role = "owner"
	return Account{env: e, ID: id, Owner: owner}
}

func (e *Env) newUser() User {
	e.T.Helper()
	id := uuid.NewString()
	u := User{ID: id, Email: id[:8] + "@example.test"}
	e.Exec(`INSERT INTO robotelos_users (user_id, email) VALUES ($1, $2)`, u.ID, u.Email)
	return u
}

// NewMember adds a user with the given role (owner, maintainer, developer, reporter, operator).
func (a Account) NewMember(role string) User {
	a.env.T.Helper()
	u := a.env.newUser()
	a.env.Exec(`INSERT INTO accounts_memberships (user_id, account_id, account_role) VALUES ($1, $2, $3)`, u.ID, a.ID, role)
	u.Role = role
	return u
}

// EnableEnvironment turns a seeded environment on (stg is off by default).
func (a Account) EnableEnvironment(name string) {
	a.env.T.Helper()
	a.env.Exec(`UPDATE environments SET enabled = true WHERE account_id = $1 AND environment_name = $2`, a.ID, name)
}

// EnvironmentID returns the id of one of the account's environments.
func (a Account) EnvironmentID(name string) string {
	a.env.T.Helper()
	return Value[string](a.env, `SELECT id::text FROM environments WHERE account_id = $1 AND environment_name = $2`, a.ID, name)
}

// Dependencies are one version of each kind of dependency an agent can use.
type Dependencies struct {
	ModelVersionID  string
	PromptVersionID string
	SkillVersionID  string
	// The tool of the dependencies is on a server of its own: ServerID, with the version ServerVersionID whose catalog
	// holds the tool ToolName in the version ToolVersionID. An agent pins the server version and names the tool.
	ToolVersionID   string
	ServerID        string
	ServerVersionID string
	ToolID          string
	ToolName        string
}

// Tool is a tool on a server of its own, as a fixture: the server, its version 1 and the tool in the catalog of that
// version.
type Tool struct {
	ServerID        string
	ServerVersionID string
	ToolID          string
	ToolVersionID   string
	Name            string
}

// ServerPin is how an agent spec names the tool: the server, the version and the tool's name.
func (t Tool) ServerPin() (serverID, serverVersionID string, tools []string) {
	return t.ServerID, t.ServerVersionID, []string{t.Name}
}

// NewDependencies creates a model, a prompt, a skill and a tool, each with version 1.
func (a Account) NewDependencies() Dependencies {
	a.env.T.Helper()
	suffix := uuid.NewString()[:8]
	tool := a.NewTool("tool-"+suffix, `{"name":"lookup","inputSchema":{"type":"object"}}`)
	return Dependencies{
		ModelVersionID:  a.NewModelVersion("model-"+suffix, "openai", "fake-1"),
		PromptVersionID: a.NewPromptVersion("prompt-"+suffix, "You are a helpful assistant."),
		SkillVersionID:  a.NewSkillVersion("skill-"+suffix, "Answer in the customer's language."),
		ToolVersionID:   tool.ToolVersionID,
		ServerID:        tool.ServerID,
		ServerVersionID: tool.ServerVersionID,
		ToolID:          tool.ToolID,
		ToolName:        tool.Name,
	}
}

// NewModelVersion creates a model with one version and returns the version id.
func (a Account) NewModelVersion(name, provider, model string) string {
	a.env.T.Helper()
	modelID, versionID := uuid.NewString(), uuid.NewString()
	a.env.Exec(`INSERT INTO ai_models (id, account_id, name) VALUES ($1, $2, $3)`, modelID, a.ID, name)
	a.env.Exec(`INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id, auth_strategy) VALUES ($1, $2, $3, 1, $4, $5, 'api_key')`,
		versionID, modelID, a.ID, provider, model)
	return versionID
}

// NewOllamaModelVersion creates an Ollama model (auth strategy none) with one version and returns the version id. A
// react agent is published only on such a model (releaseadmit.CheckPublish); the default model of NewDependencies stays
// openai for the goal_task tests.
func (a Account) NewOllamaModelVersion(name, model string) string {
	a.env.T.Helper()
	modelID, versionID := uuid.NewString(), uuid.NewString()
	a.env.Exec(`INSERT INTO ai_models (id, account_id, name) VALUES ($1, $2, $3)`, modelID, a.ID, name)
	a.env.Exec(`INSERT INTO ai_model_versions (id, ai_model_id, account_id, version, provider, provider_model_id, auth_strategy) VALUES ($1, $2, $3, 1, 'ollama', $4, 'none')`,
		versionID, modelID, a.ID, model)
	return versionID
}

// NewPromptVersion creates a prompt with one version and returns the version id.
func (a Account) NewPromptVersion(name, content string) string {
	a.env.T.Helper()
	id, versionID := uuid.NewString(), uuid.NewString()
	a.env.Exec(`INSERT INTO prompts (id, account_id, name) VALUES ($1, $2, $3)`, id, a.ID, name)
	a.env.Exec(`INSERT INTO prompt_versions (id, prompt_id, account_id, version, content) VALUES ($1, $2, $3, 1, $4)`,
		versionID, id, a.ID, content)
	return versionID
}

// NewSkillVersion creates a skill with one version and returns the version id.
func (a Account) NewSkillVersion(name, content string) string {
	a.env.T.Helper()
	id, versionID := uuid.NewString(), uuid.NewString()
	a.env.Exec(`INSERT INTO skills (id, account_id, name) VALUES ($1, $2, $3)`, id, a.ID, name)
	a.env.Exec(`INSERT INTO skill_versions (id, skill_id, account_id, version, content) VALUES ($1, $2, $3, 1, $4)`,
		versionID, id, a.ID, content)
	return versionID
}

// NewTool creates a tool, on a server of its own, with one version, in the catalog of the first version of the server.
func (a Account) NewTool(name, definition string) Tool {
	a.env.T.Helper()
	t := a.NewUnboundTool(name, definition)
	// A default binding (every environment) with an address, so that an agent using the tool can be deployed.
	a.BindDefault(t.ServerID, "https://"+t.ServerID[:8]+".fixture.test/mcp")
	return t
}

// NewUnboundTool is NewTool without a binding: a server nothing is bound to yet.
func (a Account) NewUnboundTool(name, definition string) Tool {
	a.env.T.Helper()
	t := Tool{ServerID: uuid.NewString(), ServerVersionID: uuid.NewString(), ToolID: uuid.NewString(), ToolVersionID: uuid.NewString(), Name: name}
	a.env.Exec(`INSERT INTO mcp_servers (id, account_id, name) VALUES ($1, $2, $3)`, t.ServerID, a.ID, "fixture-"+t.ServerID[:8])
	a.env.Exec(`INSERT INTO mcp_server_versions (id, server_id, account_id, version) VALUES ($1, $2, $3, 1)`, t.ServerVersionID, t.ServerID, a.ID)
	a.env.Exec(`INSERT INTO mcp_tools (id, account_id, server_id, name) VALUES ($1, $2, $3, $4)`, t.ToolID, a.ID, t.ServerID, name)
	a.env.Exec(`INSERT INTO mcp_tool_versions (id, mcp_tool_id, account_id, version, definition, definition_hash) VALUES ($1, $2, $3, 1, $4::jsonb, $5)`,
		t.ToolVersionID, t.ToolID, a.ID, definition, "fixture-"+t.ToolVersionID)
	a.env.Exec(`INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id) VALUES ($1, $2, $3, $4)`,
		a.ID, t.ServerVersionID, t.ToolID, t.ToolVersionID)
	return t
}

// BindDefault gives a server a default binding (every environment) with the address url, as the MCP servers service
// writes it: the binding, its version 1 and the current version. It returns the binding's id.
func (a Account) BindDefault(serverID, url string) string {
	a.env.T.Helper()
	bindingID, versionID := uuid.NewString(), uuid.NewString()
	a.env.Exec(`INSERT INTO mcp_server_bindings (id, account_id, server_id, environment_id) VALUES ($1, $2, $3, NULL)`, bindingID, a.ID, serverID)
	a.env.Exec(`INSERT INTO mcp_server_binding_versions (id, account_id, binding_id, version, url, secret_ref) VALUES ($1, $2, $3, 1, $4, $5)`,
		versionID, a.ID, bindingID, url, "secret://mcp-bindings/"+bindingID)
	a.env.Exec(`UPDATE mcp_server_bindings SET current_version_id = $2 WHERE id = $1`, bindingID, versionID)
	return bindingID
}

// Fleet is a registered fleet and the credential its agent would present.
type Fleet struct {
	ID    string
	Name  string
	Class string
	// Token is the plaintext enrollment credential. Only its hash is in the database.
	Token string
}

// NewFleet registers a fleet of class "nonprod" or "prod", grants it the accounts, and
// returns the credential. Its desired-state revision starts at 0.
func (e *Env) NewFleet(class string, granted ...Account) Fleet {
	e.T.Helper()
	f := Fleet{ID: uuid.NewString(), Class: class, Token: "fleet-" + uuid.NewString()}
	f.Name = class + "-" + f.ID[:8]
	e.Exec(`INSERT INTO fleets (id, name, fleet_class) VALUES ($1, $2, $3)`, f.ID, f.Name, f.Class)
	e.Exec(`INSERT INTO fleet_revisions (fleet_id) VALUES ($1)`, f.ID)
	e.Exec(`INSERT INTO fleet_registrations (fleet_id, credential_hash) VALUES ($1, $2)`, f.ID, HashToken(f.Token))
	for _, a := range granted {
		e.Exec(`INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES ($1, $2)`, f.ID, a.ID)
	}
	return f
}

// Grant gives the fleet access to one more account.
func (e *Env) Grant(f Fleet, a Account) {
	e.T.Helper()
	e.Exec(`INSERT INTO fleet_account_grants (fleet_id, account_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, f.ID, a.ID)
}

// HashToken is how an enrollment credential is stored: SHA-256, hex.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// OutboxEvents returns the event types appended for an account, oldest first.
func (e *Env) OutboxEvents(accountID string) []string {
	e.T.Helper()
	rows, err := e.Admin.Query(e.Ctx(), `SELECT event_type FROM outbox_events WHERE account_id = $1 ORDER BY id`, accountID)
	if err != nil {
		e.T.Fatalf("outbox: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			e.T.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		e.T.Fatal(err)
	}
	return out
}

// AuditActions returns the audited actions of an account, oldest first.
func (e *Env) AuditActions(accountID string) []string {
	e.T.Helper()
	rows, err := e.Admin.Query(e.Ctx(), `SELECT action FROM audit_events WHERE account_id = $1 ORDER BY id`, accountID)
	if err != nil {
		e.T.Fatalf("audit: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			e.T.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		e.T.Fatal(err)
	}
	return out
}

// ErrorCode returns the SQLSTATE of a PostgreSQL error, or "".
func ErrorCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// Bounded opens a pool on url whose connections carry the lock bound (and the default idle-in-transaction bound) as startup parameters, the way a
// production process does with ROBOTELOS_DB_LOCK_TIMEOUT. Use it to shorten the wait of one test.
func (e *Env) Bounded(url string, bound time.Duration) *pgxpool.Pool {
	e.T.Helper()
	dsn, err := pgdsn.WithBoundsDSN(url, bound, pgdsn.DefaultIdleInTransactionTimeout)
	if err != nil {
		e.T.Fatal(err)
	}
	return openPool(e.T, dsn, 4)
}
