// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package postgres implements the Runtime command, event, projection, and
// dispatch-outbox store on PostgreSQL.
package postgres

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	// Registers the pgx database/sql driver.
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	"github.com/robotelos/robotelos/runtime/internal/migrate"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/persistence"
)

// Store keeps executions in PostgreSQL. With one connection pool it works as a
// single role (the owner, or a superuser in tests). In a deployment with row
// level security it uses two: db for the role bound to one account (admission
// and reads) and worker for the role that claims across accounts.
type Store struct {
	db     *sql.DB
	worker *sql.DB // nil: db does the claiming too
}

// Option configures Open.
type Option func(*openOptions)

type openOptions struct{ workerURL string }

// WithWorkerDatabaseURL makes Claim, Complete, MarkUnknown and Release use a
// separate pool connected as the robotelos_worker role.
func WithWorkerDatabaseURL(url string) Option { return func(o *openOptions) { o.workerURL = url } }

func openPool(ctx context.Context, url string) (*sql.DB, error) {
	db := obs.OpenSQL(url, obs.Providers{})
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping PostgreSQL: %w", err)
	}
	return db, nil
}

func Open(ctx context.Context, databaseURL string, options ...Option) (*Store, error) {
	if databaseURL == "" {
		return nil, errors.New("PostgreSQL database URL is required")
	}
	var o openOptions
	for _, opt := range options {
		opt(&o)
	}
	db, err := openPool(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if o.workerURL != "" {
		if s.worker, err = openPool(ctx, o.workerURL); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("worker pool: %w", err)
		}
	}
	return s, nil
}

func (s *Store) Close() error {
	err := s.db.Close()
	if s.worker != nil {
		err = errors.Join(err, s.worker.Close())
	}
	return err
}

// claimDB is the pool for work across accounts.
func (s *Store) claimDB() *sql.DB {
	if s.worker != nil {
		return s.worker
	}
	return s.db
}

// beginTenant starts a transaction bound to one account for row level security.
// The setting is transaction-local, so a pooled connection never carries it over.
func (s *Store) beginTenant(ctx context.Context, tenantID string) (*sql.Tx, error) {
	if tenantID == "" {
		return nil, errors.New("tenant id is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "SELECT set_config('robotelos.account_id', $1, true)", tenantID); err != nil {
		_ = tx.Rollback()
		return nil, fmt.Errorf("bind transaction to the account: %w", err)
	}
	return tx, nil
}

// Migrate applies the SQL migrations that have not run yet, with version tracking (see package
// migrate). dir is one migrations directory, or several chains as a path list (the engine's and the
// control plane's, for an installation that keeps them in one database). The caller runs it only
// from the Runtime migration command.
func (s *Store) Migrate(ctx context.Context, dir string) error {
	migrations, err := migrate.LoadDirs(filepath.SplitList(dir)...)
	if err != nil {
		return err
	}
	return migrate.Apply(ctx, s.db, migrations)
}

// MigrateFS applies the migrations under dir of fsys, such as the ones embedded in the robotelos CLI.
func (s *Store) MigrateFS(ctx context.Context, fsys fs.FS, dir string) error {
	migrations, err := migrate.LoadInstanceFS(fsys, dir)
	if err != nil {
		return err
	}
	return migrate.Apply(ctx, s.db, migrations)
}

// Exec runs SQL statements that are not migrations, such as the role setup of a local stack.
// It runs without arguments, so the statements must not contain user input.
func (s *Store) Exec(ctx context.Context, statement string) error {
	if _, err := s.db.ExecContext(ctx, statement); err != nil {
		return fmt.Errorf("exec statement: %w", err)
	}
	return nil
}

// MigrationStatus compares the migration files in dir (a directory or a path list) with the database
// without changing it.
func (s *Store) MigrationStatus(ctx context.Context, dir string) (migrate.Report, error) {
	migrations, err := migrate.LoadDirs(filepath.SplitList(dir)...)
	if err != nil {
		return migrate.Report{}, err
	}
	return migrate.Inspect(ctx, s.db, migrations)
}

func (s *Store) Admit(ctx context.Context, input persistence.NewExecution) (persistence.Execution, error) {
	assignment, err := json.Marshal(input.Assignment)
	if err != nil {
		return persistence.Execution{}, fmt.Errorf("encode dispatch assignment: %w", err)
	}
	tx, err := s.beginTenant(ctx, input.TenantID)
	if err != nil {
		return persistence.Execution{}, fmt.Errorf("begin admission transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var created time.Time
	err = tx.QueryRowContext(ctx, `
		INSERT INTO robotelos_executions
			(tenant_id, execution_id, command_id, request_hash, agent_version_ref, state)
		VALUES ($1, $2, $3, $4, $5, 'ACCEPTED')
		ON CONFLICT (tenant_id, command_id) DO NOTHING
		RETURNING created_at`, input.TenantID, input.ExecutionID, input.CommandID,
		input.RequestHash, input.AgentVersionRef).Scan(&created)
	if errors.Is(err, sql.ErrNoRows) {
		var view persistence.Execution
		var previousHash []byte
		err = tx.QueryRowContext(ctx, `
			SELECT execution_id, command_id, agent_version_ref, state, outcome_certainty,
			       result, created_at, updated_at, request_hash
			FROM robotelos_executions WHERE tenant_id = $1 AND command_id = $2`,
			input.TenantID, input.CommandID).Scan(
			&view.ExecutionID, &view.CommandID, &view.AgentVersionRef, &view.State,
			&view.OutcomeCertainty, newJSONScanner(func(m map[string]any) { view.Result = m }), &view.CreatedAt,
			&view.UpdatedAt, &previousHash)
		if err != nil {
			return persistence.Execution{}, fmt.Errorf("read idempotent command receipt: %w", err)
		}
		if !equalBytes(previousHash, input.RequestHash) {
			return persistence.Execution{}, persistence.ErrCommandReuse
		}
		view.TenantID = input.TenantID
		if err := tx.Commit(); err != nil {
			return persistence.Execution{}, fmt.Errorf("finish idempotent admission: %w", err)
		}
		return view, nil
	}
	if err != nil {
		return persistence.Execution{}, fmt.Errorf("insert accepted execution: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_dispatch_outbox (dispatch_id, tenant_id, execution_id, assignment)
		VALUES ($1, $2, $3, $4)`, input.Assignment.DispatchID, input.TenantID,
		input.ExecutionID, assignment); err != nil {
		return persistence.Execution{}, fmt.Errorf("persist dispatch intent: %w", err)
	}
	if err := insertEvent(ctx, tx, input.TenantID, input.ExecutionID, 1, "ExecutionAccepted", map[string]any{
		"commandId": input.CommandID, "agentVersionRef": input.AgentVersionRef,
	}); err != nil {
		return persistence.Execution{}, err
	}
	if err := insertEvent(ctx, tx, input.TenantID, input.ExecutionID, 2, "DispatchRequested", map[string]any{
		"dispatchId": input.Assignment.DispatchID,
	}); err != nil {
		return persistence.Execution{}, err
	}
	if err := tx.Commit(); err != nil {
		if isUniqueViolation(err) {
			return persistence.Execution{}, persistence.ErrCommandReuse
		}
		return persistence.Execution{}, fmt.Errorf("commit accepted execution and dispatch intent: %w", err)
	}
	return persistence.Execution{
		TenantID: input.TenantID, ExecutionID: input.ExecutionID,
		CommandID: input.CommandID, AgentVersionRef: input.AgentVersionRef,
		State: execution.StateAccepted, OutcomeCertainty: "KNOWN", CreatedAt: created,
		UpdatedAt: created,
	}, nil
}

func (s *Store) Claim(ctx context.Context, lease time.Duration) (persistence.DispatchClaim, error) {
	if lease <= 0 {
		return persistence.DispatchClaim{}, errors.New("dispatch lease must be positive")
	}
	tx, err := s.claimDB().BeginTx(ctx, nil)
	if err != nil {
		return persistence.DispatchClaim{}, fmt.Errorf("begin dispatch claim: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var claim persistence.DispatchClaim
	var assignmentJSON []byte
	err = tx.QueryRowContext(ctx, `
		SELECT dispatch_id, tenant_id, execution_id, assignment
		FROM robotelos_dispatch_outbox
		WHERE status = 'PENDING' OR (status = 'LEASED' AND lease_until < now())
		ORDER BY created_at, dispatch_id
		LIMIT 1
		FOR UPDATE SKIP LOCKED`).Scan(&claim.DispatchID, &claim.TenantID, &claim.ExecutionID, &assignmentJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return persistence.DispatchClaim{}, persistence.ErrNoDispatch
	}
	if err != nil {
		return persistence.DispatchClaim{}, fmt.Errorf("select dispatch intent: %w", err)
	}
	claim.Token, err = randomToken()
	if err != nil {
		return persistence.DispatchClaim{}, fmt.Errorf("create dispatch lease token: %w", err)
	}
	if err := json.Unmarshal(assignmentJSON, &claim.Assignment); err != nil {
		return persistence.DispatchClaim{}, fmt.Errorf("decode dispatch assignment: %w", err)
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE robotelos_dispatch_outbox
		SET status = 'LEASED', claim_token = $2, lease_until = now() + ($3 * interval '1 second'),
		    claim_count = claim_count + 1
		WHERE dispatch_id = $1`, claim.DispatchID, claim.Token, lease.Seconds())
	if err != nil {
		return persistence.DispatchClaim{}, fmt.Errorf("lease dispatch intent: %w", err)
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return persistence.DispatchClaim{}, persistence.ErrNoDispatch
	}
	if err := tx.Commit(); err != nil {
		return persistence.DispatchClaim{}, fmt.Errorf("commit dispatch lease: %w", err)
	}
	return claim, nil
}

func (s *Store) Complete(ctx context.Context, claim persistence.DispatchClaim, receipt execution.Receipt) error {
	return s.finish(ctx, claim, string(execution.StateSucceeded), "KNOWN", receipt.Result, "ExecutionSucceeded", nil)
}

func (s *Store) MarkUnknown(ctx context.Context, claim persistence.DispatchClaim, reason string) error {
	return s.finish(ctx, claim, string(execution.StateUnknown), "UNKNOWN", nil, "ExecutionOutcomeUnknown", &reason)
}

func (s *Store) finish(ctx context.Context, claim persistence.DispatchClaim, state, certainty string, resultValue map[string]any, eventType string, reason *string) error {
	tx, err := s.claimDB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin receipt transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	resultJSON, err := json.Marshal(resultValue)
	if err != nil {
		return fmt.Errorf("encode receipt result: %w", err)
	}
	update, err := tx.ExecContext(ctx, `
		UPDATE robotelos_dispatch_outbox
		SET status = CASE WHEN $3 = 'UNKNOWN' THEN 'UNKNOWN' ELSE 'COMPLETED' END,
		    claim_token = NULL, lease_until = NULL, last_error = $4
		WHERE dispatch_id = $1 AND claim_token = $2 AND status = 'LEASED'`,
		claim.DispatchID, claim.Token, certainty, reason)
	if err != nil {
		return fmt.Errorf("finalize dispatch outbox: %w", err)
	}
	if count, _ := update.RowsAffected(); count != 1 {
		return persistence.ErrLeaseLost
	}
	update, err = tx.ExecContext(ctx, `
		UPDATE robotelos_executions SET state = $3, outcome_certainty = $4,
			result = NULLIF($5::jsonb, 'null'::jsonb), updated_at = now()
		WHERE tenant_id = $1 AND execution_id = $2`, claim.TenantID, claim.ExecutionID,
		state, certainty, resultJSON)
	if err != nil {
		return fmt.Errorf("update execution projection: %w", err)
	}
	if count, _ := update.RowsAffected(); count != 1 {
		return persistence.ErrNotFound
	}
	eventPayload := map[string]any{"dispatchId": claim.DispatchID, "certainty": certainty}
	if reason != nil {
		eventPayload["reason"] = *reason
	}
	if err := insertEvent(ctx, tx, claim.TenantID, claim.ExecutionID, 3, eventType, eventPayload); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit validated receipt projection: %w", err)
	}
	return nil
}

func (s *Store) Release(ctx context.Context, claim persistence.DispatchClaim, message string) error {
	result, err := s.claimDB().ExecContext(ctx, `
		UPDATE robotelos_dispatch_outbox
		SET status = 'PENDING', claim_token = NULL, lease_until = NULL, last_error = $3
		WHERE dispatch_id = $1 AND claim_token = $2 AND status = 'LEASED'`,
		claim.DispatchID, claim.Token, truncate(message, 1024))
	if err != nil {
		return fmt.Errorf("release dispatch lease: %w", err)
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return persistence.ErrLeaseLost
	}
	return nil
}

func (s *Store) Get(ctx context.Context, tenantID string, id execution.ExecutionID) (persistence.Execution, error) {
	var view persistence.Execution
	var resultJSON []byte
	tx, err := s.beginTenant(ctx, tenantID)
	if err != nil {
		return persistence.Execution{}, fmt.Errorf("begin execution read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx, `
		SELECT tenant_id, execution_id, command_id, agent_version_ref, state,
		       outcome_certainty, result, created_at, updated_at
		FROM robotelos_executions WHERE tenant_id = $1 AND execution_id = $2`, tenantID, id).Scan(
		&view.TenantID, &view.ExecutionID, &view.CommandID, &view.AgentVersionRef,
		&view.State, &view.OutcomeCertainty, &resultJSON, &view.CreatedAt, &view.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return persistence.Execution{}, persistence.ErrNotFound
	}
	if err != nil {
		return persistence.Execution{}, fmt.Errorf("query execution projection: %w", err)
	}
	if len(resultJSON) != 0 && string(resultJSON) != "null" {
		if err := json.Unmarshal(resultJSON, &view.Result); err != nil {
			return persistence.Execution{}, fmt.Errorf("decode execution result: %w", err)
		}
	}
	return view, nil
}

func insertEvent(ctx context.Context, tx *sql.Tx, tenantID string, id execution.ExecutionID, sequence int, kind string, payload any) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode %s event: %w", kind, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_execution_events (tenant_id, execution_id, sequence, event_type, payload)
		VALUES ($1, $2, $3, $4, $5)`, tenantID, id, sequence, kind, encoded); err != nil {
		return fmt.Errorf("insert %s event: %w", kind, err)
	}
	return nil
}

type jsonScanner struct{ set func(map[string]any) }

func newJSONScanner(set func(map[string]any)) *jsonScanner { return &jsonScanner{set: set} }

func (j *jsonScanner) Scan(src any) error {
	if src == nil {
		return nil
	}
	var data []byte
	switch value := src.(type) {
	case []byte:
		data = value
	case string:
		data = []byte(value)
	default:
		return fmt.Errorf("scan JSON result from %T", src)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return fmt.Errorf("decode JSON result: %w", err)
	}
	j.set(decoded)
	return nil
}

func equalBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := range a {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}

func randomToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func truncate(s string, limit int) string {
	if len(s) > limit {
		return s[:limit]
	}
	return s
}

// DryRunMigrations checks migrations in one transaction that is always rolled back. See migrate.DryRun.
func (s *Store) DryRunMigrations(ctx context.Context, migrations []migrate.Migration) error {
	return migrate.DryRun(ctx, s.db, migrations)
}

// Repair records a migration as applied, or forgets a record, without running any migration SQL.
// See migrate.Repair.
func (s *Store) Repair(ctx context.Context, migrations []migrate.Migration, version string, status migrate.RepairStatus) error {
	return migrate.Repair(ctx, s.db, migrations, version, status)
}

// ApplyMigrations applies already loaded migrations, so that a caller can choose the chain itself. See migrate.Apply.
func (s *Store) ApplyMigrations(ctx context.Context, migrations []migrate.Migration) error {
	return migrate.Apply(ctx, s.db, migrations)
}

// InspectMigrations compares already loaded migrations with the database without changing it. See migrate.Inspect.
func (s *Store) InspectMigrations(ctx context.Context, migrations []migrate.Migration) (migrate.Report, error) {
	return migrate.Inspect(ctx, s.db, migrations)
}

// RoleAttributes reads what pg_roles says about a role, so that a caller can refuse to join a login role to a
// role that is not a plain NOLOGIN group. exists is false for an unknown role.
func (s *Store) RoleAttributes(ctx context.Context, name string) (exists, canLogin, superuser, bypassRLS bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT rolcanlogin, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = $1`, name).
		Scan(&canLogin, &superuser, &bypassRLS)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, false, false, nil
	}
	if err != nil {
		return false, false, false, false, fmt.Errorf("read role %s: %w", name, err)
	}
	return true, canLogin, superuser, bypassRLS, nil
}
