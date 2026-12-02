// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/secretstore"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

// A binding is how a server is reached in one environment: an address and the reference of a credential. Every change
// of the address is a new, immutable binding version, and the binding's own lock number is the number of its current
// version. A change of a binding never reaches a running deployment: a deployment pins the binding version it was rolled
// out with, so an address or a credential moves environment by environment, through the rollout of the agents.

const selectBinding = `
	SELECT b.id::text, b.server_id::text, COALESCE(e.environment_name::text, 'all'), v.url, v.secret_ref, b.status, b.health_percentage,
	       b.version, v.id::text, b.created_at, b.updated_at
	FROM mcp_server_bindings b
	LEFT JOIN environments e ON e.id = b.environment_id AND e.account_id = b.account_id
	JOIN mcp_server_binding_versions v ON v.id = b.current_version_id AND v.account_id = b.account_id`

func scanBinding(row pgx.Row) (Binding, error) {
	var b Binding
	err := row.Scan(&b.ID, &b.ServerID, &b.Environment, &b.URL, &b.SecretRef, &b.Status, &b.HealthPercentage,
		&b.Version, &b.VersionID, &b.CreatedAt, &b.UpdatedAt)
	return b, err
}

func bindingNotFound(environment string) error {
	if environment == AllEnvironments {
		return core.Errorf(core.ErrNotFound, "the MCP server has no default binding")
	}
	return core.Errorf(core.ErrNotFound, "the MCP server has no binding in %s", environment)
}

// whereEnvironment is the condition that picks the binding of an environment, or the default binding for "all".
func whereEnvironment(environment string) (string, []any) {
	if environment == AllEnvironments {
		return `b.environment_id IS NULL`, nil
	}
	return `e.environment_name = $2`, []any{environment}
}

// resolve is the one rule of which binding applies to an environment: the binding of the environment, otherwise the
// default binding of the server, otherwise none, which is a failed precondition that names the environment. The rule is
// the database function robotelos_mcp_resolve_binding, so that a deployment will pin the binding the same way.
func (s *Service) resolve(ctx context.Context, tx pgx.Tx, serverID, accountID, environment string) (Binding, error) {
	var id *string
	if err := tx.QueryRow(ctx, `SELECT robotelos_mcp_resolve_binding($1, $2, $3)::text`, serverID, accountID, environment).Scan(&id); err != nil {
		return Binding{}, fmt.Errorf("resolve the MCP binding: %w", err)
	}
	if id == nil {
		return Binding{}, core.Errorf(core.ErrFailedPrecondition, "the MCP server has no binding for %s and no default binding: bind it there or bind it for all environments", environment)
	}
	b, err := scanBinding(tx.QueryRow(ctx, selectBinding+` WHERE b.id = $1`, *id))
	if err != nil {
		return Binding{}, fmt.Errorf("load the resolved MCP binding: %w", err)
	}
	return b, nil
}

func (s *Service) loadBinding(ctx context.Context, tx pgx.Tx, serverID, environment string) (Binding, error) {
	if !core.IsUUID(serverID) {
		return Binding{}, notFound()
	}
	cond, extra := whereEnvironment(environment)
	b, err := scanBinding(tx.QueryRow(ctx, selectBinding+` WHERE b.server_id = $1 AND `+cond, append([]any{serverID}, extra...)...))
	if errors.Is(err, pgx.ErrNoRows) {
		return Binding{}, bindingNotFound(environment)
	}
	if err != nil {
		return Binding{}, fmt.Errorf("load MCP binding: %w", err)
	}
	return b, nil
}

// lockBinding takes the row lock of a binding in a statement of its own and returns its id and version.
func lockBinding(ctx context.Context, tx pgx.Tx, accountID, serverID, environment string) (string, int32, error) {
	if !core.IsUUID(serverID) {
		return "", 0, notFound()
	}
	var (
		id      string
		version int32
		err     error
	)
	if environment == AllEnvironments {
		err = tx.QueryRow(ctx, `SELECT b.id::text, b.version FROM mcp_server_bindings b WHERE b.server_id = $1 AND b.account_id = $2 AND b.environment_id IS NULL FOR UPDATE`,
			serverID, accountID).Scan(&id, &version)
	} else {
		err = tx.QueryRow(ctx, `
			SELECT b.id::text, b.version FROM mcp_server_bindings b
			 WHERE b.server_id = $1 AND b.environment_id = (SELECT e.id FROM environments e WHERE e.account_id = $3 AND e.environment_name = $2)
			   FOR UPDATE`, serverID, environment, accountID).Scan(&id, &version)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, bindingNotFound(environment)
	}
	if err != nil {
		return "", 0, fmt.Errorf("lock MCP binding: %w", err)
	}
	return id, version, nil
}

func (s *Service) bindingWithCredential(ctx context.Context, actor core.Actor, b Binding) (Binding, error) {
	if s.creds == nil {
		return b, nil
	}
	has, err := s.creds.Has(ctx, actor.AccountID, b.SecretRef)
	if err != nil {
		return Binding{}, fmt.Errorf("look up the credential of the MCP binding %s: %w", b.ID, err)
	}
	b.HasCredential = has
	return b, nil
}

// insertBinding stores a binding and its first version, which holds the reference of the binding's credential.
func insertBinding(ctx context.Context, tx pgx.Tx, actor core.Actor, serverID string, spec BindingSpec) error {
	id := uuid.NewString()
	query, args := `
		INSERT INTO mcp_server_bindings (id, account_id, server_id, environment_id, created_by, updated_by)
		SELECT $1, e.account_id, $2, e.id, $4, $4 FROM environments e WHERE e.account_id = $5 AND e.environment_name = $3`,
		[]any{id, serverID, spec.Environment, actor.UserID, actor.AccountID}
	if spec.Environment == AllEnvironments {
		query = `INSERT INTO mcp_server_bindings (id, account_id, server_id, environment_id, created_by, updated_by) VALUES ($1, $4, $2, NULL, $3, $3)`
		args = []any{id, serverID, actor.UserID, actor.AccountID}
	}
	tag, err := tx.Exec(ctx, query, args...)
	if core.PgCode(err) == "23505" {
		if spec.Environment == AllEnvironments {
			return core.Errorf(core.ErrConflict, "the MCP server already has a default binding: change that binding")
		}
		return core.Errorf(core.ErrConflict, "the MCP server is already bound in %s: change that binding", spec.Environment)
	}
	if err != nil {
		return fmt.Errorf("insert MCP binding: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return core.Errorf(core.ErrNotFound, "the account has no environment %s", spec.Environment)
	}
	return insertBindingVersion(ctx, tx, actor, id, 1, spec.URL)
}

func insertBindingVersion(ctx context.Context, tx pgx.Tx, actor core.Actor, bindingID string, version int32, url string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO mcp_server_binding_versions (id, account_id, binding_id, version, url, secret_ref, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		uuid.NewString(), actor.AccountID, bindingID, version, url, SecretRefOf(bindingID), actor.UserID); err != nil {
		if core.PgCode(err) == "23514" {
			return core.Errorf(core.ErrInvalid, "the address does not satisfy the rules of the database")
		}
		return fmt.Errorf("insert MCP binding version: %w", err)
	}
	return nil
}

// Resolution says which binding applies to an environment, by the one rule of resolution.
type Resolution struct {
	Environment      string
	BindingID        string
	BindingVersion   int32
	BindingVersionID string
	Via              string // specific, default or none
}

// ListBindings returns the bindings of a server (the default binding first, then by environment), and for each
// environment the binding that applies to it.
func (s *Service) ListBindings(ctx context.Context, actor core.Actor, serverID string) ([]Binding, []Resolution, error) {
	var (
		out         []Binding
		resolutions []Resolution
	)
	err := core.InTx(ctx, s.pool, actor, core.PermMcpRead, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, serverID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, selectBinding+` WHERE b.server_id = $1 ORDER BY e.sort_order NULLS FIRST, e.environment_name`, serverID)
		if err != nil {
			return fmt.Errorf("list MCP bindings: %w", err)
		}
		defer rows.Close()
		out = nil
		for rows.Next() {
			b, err := scanBinding(rows)
			if err != nil {
				return fmt.Errorf("scan MCP binding: %w", err)
			}
			out = append(out, b)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		resolutions = nil
		for _, env := range Environments {
			b, err := s.resolve(ctx, tx, serverID, actor.AccountID, env)
			switch {
			case errors.Is(err, core.ErrFailedPrecondition):
				resolutions = append(resolutions, Resolution{Environment: env, Via: "none"})
			case err != nil:
				return err
			default:
				via := "default"
				if b.Environment == env {
					via = "specific"
				}
				resolutions = append(resolutions, Resolution{Environment: env, BindingID: b.ID, BindingVersion: b.Version, BindingVersionID: b.VersionID, Via: via})
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for i := range out {
		if out[i], err = s.bindingWithCredential(ctx, actor, out[i]); err != nil {
			return nil, nil, err
		}
	}
	return out, resolutions, nil
}

// GetBinding returns the binding of a server in one environment (dev when the environment is empty).
func (s *Service) GetBinding(ctx context.Context, actor core.Actor, serverID, environment string) (Binding, error) {
	if environment == "" {
		environment = DefaultEnvironment
	}
	var b Binding
	err := core.InTx(ctx, s.pool, actor, core.PermMcpRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		b, err = s.loadBinding(ctx, tx, serverID, environment)
		return err
	})
	if err != nil {
		return Binding{}, err
	}
	return s.bindingWithCredential(ctx, actor, b)
}

// CreateBinding binds a server in an environment that it is not bound in. The credential is set at the intake.
func (s *Service) CreateBinding(ctx context.Context, actor core.Actor, serverID string, in BindingSpec) (Binding, error) {
	var b Binding
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		spec, err := in.normalize()
		if err != nil {
			return err
		}
		sv, err := s.load(ctx, tx, serverID)
		if err != nil {
			return err
		}
		if sv.ArchivedAt != nil {
			return ErrArchived
		}
		if err := insertBinding(ctx, tx, actor, serverID, spec); err != nil {
			return err
		}
		if b, err = s.loadBinding(ctx, tx, serverID, spec.Environment); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "mcp_binding.created", map[string]any{"serverId": serverID, "environment": b.Environment, "version": b.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "mcp_binding.create", "mcp_server", serverID, map[string]any{"environment": b.Environment, "version": b.Version})
	})
	if err != nil {
		return Binding{}, err
	}
	return s.bindingWithCredential(ctx, actor, b)
}

// UpdateBinding changes the address of a binding, if it is still at the version the caller built the change on
// (ExpectVersion) or Force is given. A new address is stored as the next binding version, and a deployment keeps the
// version it pinned until it is rolled out again. Stating the stored address changes nothing, so a retry is safe.
func (s *Service) UpdateBinding(ctx context.Context, actor core.Actor, serverID string, in BindingSpec, opts ...Option) (Binding, error) {
	o := optionsOf(opts)
	var b Binding
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		spec, err := in.normalize()
		if err != nil {
			return err
		}
		if _, err := lock(ctx, tx, serverID); err != nil { // the server row first, then the binding, in every writer
			return err
		}
		id, version, err := lockBinding(ctx, tx, actor.AccountID, serverID, spec.Environment)
		if err != nil {
			return err
		}
		if err := o.checkBinding(version); err != nil {
			return err
		}
		stored, err := s.loadBinding(ctx, tx, serverID, spec.Environment)
		if err != nil {
			return err
		}
		if stored.URL == spec.URL {
			b = stored
			return nil
		}
		if err := insertBindingVersion(ctx, tx, actor, id, version+1, spec.URL); err != nil {
			return err
		}
		if b, err = s.loadBinding(ctx, tx, serverID, spec.Environment); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "mcp_binding.updated", map[string]any{"serverId": serverID, "environment": b.Environment, "version": b.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "mcp_binding.update", "mcp_server", serverID, map[string]any{"environment": b.Environment, "version": b.Version})
	})
	if err != nil {
		return Binding{}, err
	}
	return s.bindingWithCredential(ctx, actor, b)
}

// DeleteBinding removes the binding of a server in an environment with its versions, its health checks and its
// credential. It is refused while a deployment pins one of its versions.
func (s *Service) DeleteBinding(ctx context.Context, actor core.Actor, serverID, environment string, opts ...Option) error {
	o := optionsOf(opts)
	if environment == "" {
		environment = DefaultEnvironment
	}
	var ref string
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := lock(ctx, tx, serverID); err != nil {
			return err
		}
		id, version, err := lockBinding(ctx, tx, actor.AccountID, serverID, environment)
		if err != nil {
			return err
		}
		if err := o.checkBinding(version); err != nil {
			return err
		}
		ref = SecretRefOf(id)
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.deleting_mcp_binding', $1, true)`, id); err != nil {
			return fmt.Errorf("mark the MCP binding as being deleted: %w", err)
		}
		for _, st := range []struct{ sql, what string }{
			{`DELETE FROM mcp_server_binding_versions WHERE binding_id = $1`, "delete MCP binding versions"},
			{`DELETE FROM mcp_server_bindings WHERE id = $1`, "delete MCP binding"},
		} {
			if _, err := tx.Exec(ctx, st.sql, id); err != nil {
				if core.PgCode(err) == "23503" {
					return core.Errorf(core.ErrFailedPrecondition, "a deployment pins this binding of the MCP server in %s: roll it out again first", environment)
				}
				return fmt.Errorf("%s: %w", st.what, err)
			}
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "mcp_binding.deleted", map[string]any{"serverId": serverID, "environment": environment}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "mcp_binding.delete", "mcp_server", serverID, map[string]any{"environment": environment, "version": version})
	})
	if err != nil {
		return err
	}
	if s.creds != nil {
		if err := s.creds.Delete(ctx, actor.AccountID, ref); err != nil {
			return fmt.Errorf("the MCP binding was deleted but its credential could not be removed: %w", err)
		}
	}
	return nil
}

// target builds what one call needs, from the server's contract, the binding and the credential in the secret store.
// The value is opened for this call, and never stored or logged.
func (s *Service) target(ctx context.Context, accountID string, sv Server, b Binding) (mcpclient.Target, error) {
	t := mcpclient.Target{URL: b.URL, Transport: sv.Transport, Headers: map[string]string{}}
	if sv.AuthType == "none" {
		return t, nil
	}
	if s.creds == nil {
		return t, core.Errorf(core.ErrFailedPrecondition, "this server authenticates, and no secret store is configured to read its credential from")
	}
	value, err := s.creds.Get(ctx, accountID, b.SecretRef)
	if errors.Is(err, secretstore.ErrNotFound) {
		return t, core.Errorf(core.ErrFailedPrecondition, "this server authenticates and its binding (%s) has no credential yet: set the credential first", b.Environment)
	}
	if err != nil {
		return t, fmt.Errorf("read the credential of the MCP binding %s: %w", b.ID, err)
	}
	t.Headers = authHeaders(sv.AuthType, sv.AuthConfig, string(value))
	return t, nil
}

// targetOf reads a server that may be called and its binding in the environment (dev when empty), and builds the call
// target. No transaction is open afterwards.
func (s *Service) targetOf(ctx context.Context, actor core.Actor, serverID, environment string) (Server, Binding, mcpclient.Target, error) {
	if environment == "" {
		environment = DefaultEnvironment
	}
	if !slices.Contains(Environments, environment) {
		return Server{}, Binding{}, mcpclient.Target{}, core.Errorf(core.ErrInvalid, "a call is made in dev, stg or prod: the default binding applies to them, it is not an environment")
	}
	var (
		sv Server
		b  Binding
	)
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if sv, err = s.load(ctx, tx, serverID); err != nil {
			return err
		}
		b, err = s.resolve(ctx, tx, serverID, actor.AccountID, environment)
		return err
	})
	if err != nil {
		return Server{}, Binding{}, mcpclient.Target{}, err
	}
	if sv.ArchivedAt != nil {
		return Server{}, Binding{}, mcpclient.Target{}, ErrArchived
	}
	t, err := s.target(ctx, actor.AccountID, sv, b)
	return sv, b, t, err
}
