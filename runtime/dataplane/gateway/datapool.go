// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"container/list"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/releaseagent"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// rowQuerier is the one query shape the preflight checks need. The application pool is a *sql.DB and the data
// pool is a *pgxpool.Pool; sqlQuerier and poolQuerier adapt them.
type rowQuerier interface {
	queryRow(ctx context.Context, query string, dest ...any) error
}

type sqlQuerier struct{ db *sql.DB }

func (q sqlQuerier) queryRow(ctx context.Context, query string, dest ...any) error {
	if err := q.db.QueryRowContext(ctx, query).Scan(dest...); err != nil {
		return fmt.Errorf("query: %w", err)
	}
	return nil
}

type poolQuerier struct{ pool *pgxpool.Pool }

func (q poolQuerier) queryRow(ctx context.Context, query string, dest ...any) error {
	if err := q.pool.QueryRow(ctx, query).Scan(dest...); err != nil {
		return fmt.Errorf("query: %w", err)
	}
	return nil
}

// checkRole refuses a database role that bypasses row level security, because tenant isolation rests on it.
// what names the pool in the message ("application", "data").
func checkRole(ctx context.Context, q rowQuerier, what string, allowUnsafe bool) error {
	var user string
	var super, bypass bool
	if err := q.queryRow(ctx,
		`SELECT current_user, r.rolsuper, r.rolbypassrls FROM pg_roles r WHERE r.rolname = current_user`, &user, &super, &bypass); err != nil {
		return fmt.Errorf("check the %s role: %w", what, err)
	}
	if (super || bypass) && !allowUnsafe {
		return fmt.Errorf("the database role %q bypasses row level security (superuser: %v, bypassrls: %v), so tenants are not separated; "+
			"connect as a member of robotelos_app instead (see db/README.md), or set ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE=true for a local experiment", user, super, bypass)
	}
	return nil
}

// dataSchemaItem is a table or column the data database must have: name is how a refusal names it, present is a SQL
// expression that is true when it exists.
type dataSchemaItem struct{ name, present string }

func dataTable(table string) dataSchemaItem {
	return dataSchemaItem{name: table, present: fmt.Sprintf("to_regclass('%s') IS NOT NULL", table)}
}

// dataColumn looks in pg_attribute, not information_schema: information_schema hides what the role has no right on.
func dataColumn(table, column string) dataSchemaItem {
	return dataSchemaItem{name: table + "." + column, present: fmt.Sprintf(
		"EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = to_regclass('%s') AND attname = '%s' AND attnum > 0 AND NOT attisdropped)", table, column)}
}

// dataSchema is what the release agents need in the data database, including the effective revision of ADR 0049. Every
// role that connects finds each item, also one it has no right on.
var dataSchema = []dataSchemaItem{
	dataTable("conversation_releases"), dataTable("compiled_releases"), dataTable("serving_releases"),
	dataTable("effective_revisions"), dataTable("effective_revision_marks"),
	dataColumn("serving_releases", "effective_revision"), dataColumn("serving_releases", "candidate_effective_revision"),
	dataColumn("serving_releases", "revision_generation"), dataColumn("serving_releases", "revision_epoch"),
	dataColumn("conversation_releases", "effective_revision"),
}

// dataSchemaQuery asks for every item of dataSchema in one round trip.
var dataSchemaQuery = func() string {
	exprs := make([]string, len(dataSchema))
	for i, item := range dataSchema {
		exprs[i] = item.present
	}
	return "SELECT " + strings.Join(exprs, ", ")
}()

// checkDataSchema refuses a data database that is not migrated.
func checkDataSchema(ctx context.Context, q rowQuerier) error {
	present := make([]bool, len(dataSchema))
	dest := make([]any, len(dataSchema))
	for i := range present {
		dest[i] = &present[i]
	}
	if err := q.queryRow(ctx, dataSchemaQuery, dest...); err != nil {
		return fmt.Errorf("check the data database schema: %w", err)
	}
	var missing []string
	for i, ok := range present {
		if !ok {
			missing = append(missing, dataSchema[i].name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the data database lacks %s: run the migrations of db/data first", strings.Join(missing, ", "))
	}
	return nil
}

// redactedError is an error whose text has the secrets of a connection URL removed. It still unwraps to the cause.
type redactedError struct {
	msg   string
	cause error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.cause }

// redact returns err with the URL, its password and its user info removed from the text.
func redact(err error, rawURL string) error {
	msg := err.Error()
	secrets := []string{rawURL}
	if u, perr := url.Parse(rawURL); perr == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok && pw != "" {
			secrets = append(secrets, pw, url.QueryEscape(pw))
		}
	}
	for _, s := range secrets {
		msg = strings.ReplaceAll(msg, s, "***")
	}
	return &redactedError{msg: msg, cause: err}
}

// openDataPool connects the pool of the data database and checks that it answers. The URL is a secret: no error
// of this function contains it.
func openDataPool(ctx context.Context, rawURL string, conns int) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(rawURL)
	if err != nil {
		return nil, errors.New("the data database URL cannot be parsed (the URL is not shown)")
	}
	pc.MaxConns = int32(conns) //nolint:gosec // a pool size from the configuration, small
	pc.MaxConnLifetime = time.Hour
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(pctx, pc)
	if err != nil {
		return nil, fmt.Errorf("cannot connect: %w", redact(err, rawURL))
	}
	if err := pool.Ping(pctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("cannot connect: %w", redact(err, rawURL))
	}
	return pool, nil
}

// releaseAgentCacheSize bounds the agents Resolve keeps. Resolve is called with ids a client chose, so the
// cache must not grow with them.
const releaseAgentCacheSize = 256

// releaseAgents builds and caches the agent of a control-plane agent id: a bounded least-recently-used cache.
// An evicted agent loses its circuit breaker state; the next turn of that agent starts with a closed breaker,
// which costs at most the failures it takes to open it again.
type releaseAgents struct {
	build func(agentID string) (server.Agent, error)
	max   int
	// personal reports whether an agent is personal (ADR 0063); nil: none is.
	personal func(agentID string) bool

	mu    sync.Mutex
	order *list.List // front is the most recently used; elements hold *releaseEntry
	byID  map[string]*list.Element
}

type releaseEntry struct {
	id   string
	spec server.AgentSpec
}

func newReleaseAgents(size int, build func(string) (server.Agent, error)) *releaseAgents {
	return &releaseAgents{build: build, max: max(size, 1), order: list.New(), byID: map[string]*list.Element{}}
}

func (r *releaseAgents) len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.order.Len()
}

// resolve returns the agent for id when id is a canonical (lower case, hyphenated) UUID. It is pure: it reads
// no database, so the server may call it for any id a client sends.
func (r *releaseAgents) resolve(id string) (server.AgentSpec, bool) {
	if u, err := uuid.Parse(id); err != nil || u.String() != id {
		return server.AgentSpec{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if el, ok := r.byID[id]; ok {
		r.order.MoveToFront(el)
		return el.Value.(*releaseEntry).spec, true
	}
	agent, err := r.build(id)
	if err != nil {
		return server.AgentSpec{}, false
	}
	spec := server.AgentSpec{ID: id, Version: "1", Display: "Released agent", Agent: agent, Personal: r.personal != nil && r.personal(id)}
	r.byID[id] = r.order.PushFront(&releaseEntry{id: id, spec: spec})
	for r.order.Len() > r.max {
		last := r.order.Back()
		r.order.Remove(last)
		delete(r.byID, last.Value.(*releaseEntry).id)
	}
	return spec, true
}

// releaseResolver wires the release agents over the data pool: the reader and the router (which pins the release
// of a conversation through the same pool), the config provider, and one guarded releaseagent per agent id. It
// returns nil, nil when there is no data pool, so that the server asks nobody.
func releaseResolver(cfg Config, pool *pgxpool.Pool, completer *models.Models, conversations store.Store, logger *slog.Logger) (func(string) (server.AgentSpec, bool), error) {
	if pool == nil {
		return nil, nil
	}
	// A nil *models.Models in the Completer interface is not a nil interface, so releaseagent.New cannot see it.
	if completer == nil {
		return nil, errors.New("release agents need the models: none are configured")
	}
	reader, err := releasestore.NewReader(pool)
	if err != nil {
		return nil, fmt.Errorf("release reader: %w", err)
	}
	router, err := split.NewRouter(reader, pool)
	if err != nil {
		return nil, fmt.Errorf("release router: %w", err)
	}
	provider, err := configprovider.New(router, configprovider.Sizes{})
	if err != nil {
		return nil, fmt.Errorf("config provider: %w", err)
	}
	build := func(agentID string) (server.Agent, error) {
		a, err := releaseagent.New(releaseagent.Config{
			Admitter: provider, Completer: completer, Conversations: conversations, Environment: cfg.Environment, AgentID: agentID,
			Personal: cfg.personal(agentID),
		})
		if err != nil {
			return nil, fmt.Errorf("release agent: %w", err)
		}
		return guard(a, logger), nil
	}
	// Fail at startup, not on the first turn, when the settings are not usable.
	if _, err := build(uuid.NewString()); err != nil {
		return nil, err
	}
	r := newReleaseAgents(releaseAgentCacheSize, build)
	r.personal = cfg.personal
	return r.resolve, nil
}

// dataVersionQuery asks whether the ledger recorded RequiredDataSchemaVersion. The version is a constant, not input.
const dataVersionQuery = `SELECT EXISTS (SELECT 1 FROM robotelos_schema_migrations WHERE version = '` + RequiredDataSchemaVersion + `')`

// checkDataVersion refuses a data database that has not recorded the newest data migration. It reads the ledger with
// the right the engine chain grants to robotelos_app; the data chain grants none. A ledger the login cannot read is a
// refusal, never a skipped check: the data database holds the engine chain and the data chain (ADR 0013).
func checkDataVersion(ctx context.Context, q rowQuerier) error {
	var recorded bool
	if err := q.queryRow(ctx, dataVersionQuery, &recorded); err != nil {
		return fmt.Errorf("the data database's migration record cannot be read, so the data migration %s cannot be checked; "+
			"the data database holds the engine chain and the data chain (robotelos-migrate up engine and up data) and the login "+
			"must be a member of robotelos_app: %w", RequiredDataSchemaVersion, err)
	}
	if !recorded {
		return fmt.Errorf("the data database has not recorded the data migration %s: run robotelos-migrate up data on it first", RequiredDataSchemaVersion)
	}
	return nil
}
