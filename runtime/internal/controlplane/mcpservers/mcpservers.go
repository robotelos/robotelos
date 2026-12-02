// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpservers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

// Service stores MCP servers over the restricted application database role and calls them through Client.
// core.InTx checks the caller's membership and permission first, for a clear error, and row level security repeats the
// account and the permission underneath. No database transaction is held while a server is being called.
type Service struct {
	pool   *pgxpool.Pool
	creds  Credentials
	client Client
}

// New constructs the service. creds may be nil where no secret store is configured: a server that authenticates then
// has no credential, and is not called.
func New(pool *pgxpool.Pool, creds Credentials, client Client) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	if client == nil {
		return nil, errors.New("MCP client is required")
	}
	return &Service{pool: pool, creds: creds, client: client}, nil
}

// Option changes how a change treats a server that has moved on.
type Option func(*options)

// options is the lock of core.VersionCheck: one rule for every resource changed in place.
type options struct{ core.VersionCheck }

// ExpectVersion states the version of the server the change was built on (Server.Version). Without it, and without
// Force, a caller inside the service changes the server as it is now; the API requires one or the other.
func ExpectVersion(version int32) Option {
	return func(o *options) { v := int64(version); o.Expected = &v }
}

// Force stores the change on top of the server as it is now, whatever version it was built on. It is the answer of a
// user who has seen a VERSION_CONFLICT and chooses to overwrite; it is never the default.
func Force() Option { return func(o *options) { o.Force = true } }

func optionsOf(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// check refuses a change built on a version the server has left.
func (o options) check(current int32) error { return o.Check("MCP server", int64(current)) }

// checkBinding refuses a change built on a version the binding has left.
func (o options) checkBinding(current int32) error {
	return o.Check("MCP server binding", int64(current))
}

const selectServer = `
	SELECT s.id::text, s.name, COALESCE(s.title, ''), COALESCE(s.description, ''), v.transport_type, v.auth_type, v.auth_config,
	       v.forward_user_token, s.version, v.id::text,
	       (SELECT count(*) FROM mcp_tools t WHERE t.server_id = s.id AND t.account_id = s.account_id AND t.removed_at IS NULL),
	       COALESCE((SELECT array_agg(COALESCE(e.environment_name::text, 'all') ORDER BY COALESCE(e.environment_name::text, 'all'))
	                   FROM mcp_server_bindings b LEFT JOIN environments e ON e.id = b.environment_id AND e.account_id = b.account_id
	                  WHERE b.server_id = s.id AND b.account_id = s.account_id), '{}'),
	       s.archived_at, s.last_synced_at, s.created_at, s.updated_at
	FROM mcp_servers s JOIN mcp_server_versions v ON v.id = s.current_version_id AND v.account_id = s.account_id`

func scanServer(row pgx.Row) (Server, error) {
	var (
		sv  Server
		cfg []byte
	)
	if err := row.Scan(&sv.ID, &sv.Name, &sv.Title, &sv.Description, &sv.Transport, &sv.AuthType, &cfg,
		&sv.ForwardUserToken, &sv.Version, &sv.VersionID, &sv.ToolCount, &sv.Environments,
		&sv.ArchivedAt, &sv.LastSyncedAt, &sv.CreatedAt, &sv.UpdatedAt); err != nil {
		return Server{}, err
	}
	sv.AuthConfig = map[string]string{}
	if err := json.Unmarshal(cfg, &sv.AuthConfig); err != nil {
		return Server{}, fmt.Errorf("decode MCP server auth config: %w", err)
	}
	return sv, nil
}

func notFound() error { return core.Errorf(core.ErrNotFound, "MCP server not found") }

func (s *Service) load(ctx context.Context, tx pgx.Tx, id string) (Server, error) {
	if !core.IsUUID(id) {
		return Server{}, notFound()
	}
	sv, err := scanServer(tx.QueryRow(ctx, selectServer+` WHERE s.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Server{}, notFound()
	}
	if err != nil {
		return Server{}, fmt.Errorf("load MCP server: %w", err)
	}
	return sv, nil
}

// lock takes the row lock of the server in a statement of its own and returns its version. Locking in the joined read
// of the server would, after a wait, re-check the join against the version row seen before the wait, and report the
// server as missing when another writer moved current_version_id meanwhile. So: lock the row, then read it.
func lock(ctx context.Context, tx pgx.Tx, id string) (int32, error) {
	if !core.IsUUID(id) {
		return 0, notFound()
	}
	var version int32
	err := tx.QueryRow(ctx, `SELECT version FROM mcp_servers WHERE id = $1 FOR UPDATE`, id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, notFound()
	}
	if err != nil {
		return 0, fmt.Errorf("lock MCP server: %w", err)
	}
	return version, nil
}

// PageSpec is how the list of servers is ordered and paged: by name unless the request says otherwise, ended by the id.
var PageSpec = page.Spec[Server]{
	Fields: []page.Field[Server]{
		{Name: "name", Column: "s.name", Kind: page.Text, Value: func(sv Server) string { return sv.Name }},
		{Name: "updated_at", Column: "s.updated_at", Kind: page.Time, Value: func(sv Server) string { return page.TimeValue(sv.UpdatedAt) }},
		{Name: "created_at", Column: "s.created_at", Kind: page.Time, Value: func(sv Server) string { return page.TimeValue(sv.CreatedAt) }},
	},
	Default: "name",
	ID:      page.Field[Server]{Name: "id", Column: "s.id::text", Kind: page.Text, Value: func(sv Server) string { return sv.ID }},
}

// ToolPageSpec is how the tools of a server are ordered and paged: by name, ended by the id.
var ToolPageSpec = page.Spec[Tool]{
	Fields: []page.Field[Tool]{
		{Name: "name", Column: "t.name", Kind: page.Text, Value: func(tl Tool) string { return tl.Name }},
	},
	Default: "name",
	ID:      page.Field[Tool]{Name: "id", Column: "t.id::text", Kind: page.Text, Value: func(tl Tool) string { return tl.ID }},
}

// ListParams filters and pages the list of servers. Page comes from page.Begin with PageSpec.
type ListParams struct {
	IncludeArchived bool
	// Query matches the name or the description, ignoring case.
	Query string
	Page  page.Query[Server]
}

// ListResult is one page of servers, the token of the next one (empty at the end) and how many servers match.
type ListResult struct {
	Servers       []Server
	NextPageToken string
	Total         int
}

// List returns a page of the account's servers. Archived servers are left out unless IncludeArchived is set.
func (s *Service) List(ctx context.Context, actor core.Actor, params ListParams) (ListResult, error) {
	var result ListResult
	if params.Page.IsZero() {
		params.Page = page.First(PageSpec, page.DefaultSize)
	}
	err := core.InTx(ctx, s.pool, actor, core.PermMcpRead, func(ctx context.Context, tx pgx.Tx) error {
		like := page.Pattern(params.Query)
		const where = ` WHERE ($1 OR s.archived_at IS NULL) AND ($2 = '%%' OR s.name ILIKE $2 OR COALESCE(s.description, '') ILIKE $2)`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mcp_servers s`+where, params.IncludeArchived, like).Scan(&result.Total); err != nil {
			return fmt.Errorf("count MCP servers: %w", err)
		}
		after, args := params.Page.After(3)
		rows, err := tx.Query(ctx, selectServer+where+` AND `+after+` ORDER BY `+params.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, params.Page.Fetch()),
			append([]any{params.IncludeArchived, like}, args...)...)
		if err != nil {
			return fmt.Errorf("list MCP servers: %w", err)
		}
		defer rows.Close()
		var read []Server
		for rows.Next() {
			sv, err := scanServer(rows)
			if err != nil {
				return fmt.Errorf("scan MCP server: %w", err)
			}
			read = append(read, sv)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		result.Servers, result.NextPageToken = params.Page.Next(read)
		if result.Servers == nil {
			result.Servers = []Server{}
		}
		return nil
	})
	if err != nil {
		return ListResult{}, err
	}
	return result, nil
}

// Get returns one server of the account.
func (s *Service) Get(ctx context.Context, actor core.Actor, id string) (Server, error) {
	var sv Server
	err := core.InTx(ctx, s.pool, actor, core.PermMcpRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		sv, err = s.load(ctx, tx, id)
		return err
	})
	return sv, err
}

// nameTaken turns what the database refuses a write for into the vocabulary of the control plane: the unique violation
// of a name is a conflict, and a constraint that the protovalidate rules of the API would have caught (a caller inside
// the service does not pass through them) is an invalid argument, not an internal error.
func nameTaken(err error) error {
	switch core.PgCode(err) {
	case "23505":
		return core.Errorf(core.ErrConflict, "an MCP server with this name already exists")
	case "23514":
		return core.Errorf(core.ErrInvalid, "the MCP server does not satisfy the rules of the database")
	}
	return err
}

func jsonText(field string, v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", core.Errorf(core.ErrInvalid, "%s is not valid JSON", field)
	}
	return string(b), nil
}

// insertVersion stores a server version: the contract of spec and the catalog of tools the server offers now (the
// tools that are not removed, in their current versions). A change of the contract alone keeps the catalog.
func insertVersion(ctx context.Context, tx pgx.Tx, actor core.Actor, serverID string, version int32, spec Spec) error {
	cfg, err := jsonText("auth config", spec.AuthConfig)
	if err != nil {
		return err
	}
	versionID := uuid.NewString()
	if _, err := tx.Exec(ctx, `
		INSERT INTO mcp_server_versions (id, account_id, server_id, version, transport_type, auth_type, auth_config, forward_user_token, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9)`,
		versionID, actor.AccountID, serverID, version, spec.Transport, spec.AuthType, cfg, spec.ForwardUserToken, actor.UserID); err != nil {
		return fmt.Errorf("insert MCP server version: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO mcp_server_version_tools (account_id, server_version_id, tool_id, tool_version_id)
		SELECT t.account_id, $1, t.id, t.current_version_id FROM mcp_tools t
		 WHERE t.server_id = $2 AND t.account_id = $3 AND t.removed_at IS NULL AND t.current_version_id IS NOT NULL`,
		versionID, serverID, actor.AccountID); err != nil {
		return fmt.Errorf("store the catalog of an MCP server version: %w", err)
	}
	return nil
}

// Create stores a server with its first version and its first binding, which is required: an environment, or all for the
// default binding. The server has no tools until they are synced through a binding. The credential of a binding is
// written later, at the credential intake.
func (s *Service) Create(ctx context.Context, actor core.Actor, in Spec, initial *BindingSpec) (Server, error) {
	var sv Server
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		spec, err := in.normalize()
		if err != nil {
			return err
		}
		if initial == nil {
			return core.Errorf(core.ErrInvalid, "a server is created with its first binding: the environment it is for, or all for the default binding")
		}
		bind, err := initial.normalize()
		if err != nil {
			return err
		}
		id := uuid.NewString()
		if _, err := tx.Exec(ctx, `INSERT INTO mcp_servers (id, account_id, name, title, description, created_by, updated_by) VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $6)`,
			id, actor.AccountID, spec.Name, spec.Title, spec.Description, actor.UserID); err != nil {
			return nameTaken(fmt.Errorf("insert MCP server: %w", err))
		}
		if err := insertVersion(ctx, tx, actor, id, 1, spec); err != nil {
			return err
		}
		if err := insertBinding(ctx, tx, actor, id, bind); err != nil {
			return err
		}
		if sv, err = s.load(ctx, tx, id); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "mcp_server.created", map[string]any{"serverId": id, "version": sv.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "mcp_server.create", "mcp_server", id, map[string]any{"name": spec.Name, "version": sv.Version, "environments": sv.Environments})
	})
	return sv, err
}

// Update changes a server, if it is still at the version the caller built the change on (ExpectVersion) or Force is
// given. A change of the contract (transport, authentication, forwarding) is stored as the next version, with the
// catalog the server has; a new name, title or description is not. Stating what is stored changes nothing, so a retry is
// safe. The address and the credential are not the server's: see the bindings.
func (s *Service) Update(ctx context.Context, actor core.Actor, id string, in Spec, opts ...Option) (Server, error) {
	o := optionsOf(opts)
	var sv Server
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		stored, err := s.load(ctx, tx, id)
		if err != nil {
			return err
		}
		spec, err := in.normalize()
		if err != nil {
			return err
		}
		pinnedSame := stored.spec().pinned() == spec.pinned()
		if pinnedSame && spec.Name == stored.Name && spec.Title == stored.Title && spec.Description == stored.Description {
			sv = stored
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE mcp_servers SET name = $2, title = NULLIF($3, ''), description = NULLIF($4, ''), updated_at = now(), updated_by = $5 WHERE id = $1`,
			id, spec.Name, spec.Title, spec.Description, actor.UserID); err != nil {
			return nameTaken(fmt.Errorf("update MCP server: %w", err))
		}
		// Only a change of the contract makes a new version; the database moves the pointer and the number.
		if !pinnedSame {
			if err := insertVersion(ctx, tx, actor, id, version+1, spec); err != nil {
				return err
			}
		}
		if sv, err = s.load(ctx, tx, id); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "mcp_server.updated", map[string]any{"serverId": id, "version": sv.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "mcp_server.update", "mcp_server", id, map[string]any{"name": spec.Name, "version": sv.Version, "newVersion": !pinnedSame})
	})
	return sv, err
}

// Archive retires a server: it is hidden from the list and not called, but versions, bindings, tools and links stay.
func (s *Service) Archive(ctx context.Context, actor core.Actor, id string, opts ...Option) (Server, error) {
	return s.setArchived(ctx, actor, id, true, opts)
}

// Unarchive brings an archived server back.
func (s *Service) Unarchive(ctx context.Context, actor core.Actor, id string, opts ...Option) (Server, error) {
	return s.setArchived(ctx, actor, id, false, opts)
}

func (s *Service) setArchived(ctx context.Context, actor core.Actor, id string, archived bool, opts []Option) (Server, error) {
	o := optionsOf(opts)
	var sv Server
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		if sv, err = s.load(ctx, tx, id); err != nil {
			return err
		}
		if (sv.ArchivedAt != nil) == archived {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE mcp_servers SET archived_at = CASE WHEN $2 THEN now() ELSE NULL END, updated_at = now(), updated_by = $3 WHERE id = $1`,
			id, archived, actor.UserID); err != nil {
			return fmt.Errorf("set MCP server archived state: %w", err)
		}
		if sv, err = s.load(ctx, tx, id); err != nil {
			return err
		}
		event, action := "mcp_server.archived", "mcp_server.archive"
		if !archived {
			event, action = "mcp_server.unarchived", "mcp_server.unarchive"
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, event, map[string]any{"serverId": id}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, action, "mcp_server", id, map[string]any{"name": sv.Name, "version": sv.Version})
	})
	return sv, err
}

// Delete removes the server with its versions, its bindings, its tools, its health checks, its test calls and the
// credentials of its bindings. It is refused while a skill version allows one of its tools, an agent release pins one of
// their versions or a deployment pins a binding version: archive the server instead.
func (s *Service) Delete(ctx context.Context, actor core.Actor, id string, opts ...Option) error {
	o := optionsOf(opts)
	var refs []string
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		refs = nil
		version, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		sv, err := s.load(ctx, tx, id)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id::text FROM mcp_server_bindings WHERE server_id = $1`, id)
		if err != nil {
			return fmt.Errorf("list the bindings of the MCP server: %w", err)
		}
		for rows.Next() {
			var bid string
			if err := rows.Scan(&bid); err != nil {
				rows.Close()
				return fmt.Errorf("scan a binding of the MCP server: %w", err)
			}
			refs = append(refs, SecretRefOf(bid))
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate the bindings of the MCP server: %w", err)
		}
		// The versions are immutable and go only with their server: the guards on them look for this setting. What an
		// agent version pins, a skill version allows or a deployment pins fails on its RESTRICT key, whatever the setting says.
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.deleting_mcp_server', $1, true)`, id); err != nil {
			return fmt.Errorf("mark the MCP server as being deleted: %w", err)
		}
		steps := []struct{ sql, what, pinned string }{
			{`DELETE FROM mcp_server_binding_versions WHERE binding_id IN (SELECT id FROM mcp_server_bindings WHERE server_id = $1)`, "delete MCP binding versions", "a deployment pins a binding of this MCP server: archive the server instead of deleting it"},
			{`DELETE FROM mcp_server_bindings WHERE server_id = $1`, "delete MCP bindings", ""},
			{`DELETE FROM mcp_server_versions WHERE server_id = $1`, "delete MCP server versions", "an agent release pins a version of this MCP server: archive the server instead of deleting it"},
			{`DELETE FROM mcp_tool_versions WHERE mcp_tool_id IN (SELECT id FROM mcp_tools WHERE server_id = $1)`, "delete MCP tool versions", "an agent release pins a tool of this MCP server: archive the server instead of deleting it"},
			{`DELETE FROM mcp_tools WHERE server_id = $1`, "delete MCP tools", "a skill version allows a tool of this MCP server: archive the server instead of deleting it"},
			{`DELETE FROM mcp_servers WHERE id = $1`, "delete MCP server", ""},
		}
		for _, st := range steps {
			if _, err := tx.Exec(ctx, st.sql, id); err != nil {
				if core.PgCode(err) == "23503" && st.pinned != "" {
					return core.Errorf(core.ErrFailedPrecondition, "%s", st.pinned)
				}
				return fmt.Errorf("%s: %w", st.what, err)
			}
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "mcp_server.deleted", map[string]any{"serverId": id}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "mcp_server.delete", "mcp_server", id, map[string]any{"name": sv.Name, "version": sv.Version})
	})
	if err != nil {
		return err
	}
	if s.creds != nil {
		for _, ref := range refs {
			if err := s.creds.Delete(ctx, actor.AccountID, ref); err != nil {
				return fmt.Errorf("the MCP server was deleted but a credential of its bindings could not be removed: %w", err)
			}
		}
	}
	return nil
}

const selectTool = `
	SELECT t.id::text, COALESCE(t.server_id::text, ''), t.server_name, t.name, COALESCE(v.title, ''), COALESCE(v.description, ''),
	       v.input_schema, v.output_schema, v.annotations, v.needs_approval, v.needs_auth, v.version, v.id::text, t.removed_at
	FROM mcp_tools t JOIN mcp_tool_versions v ON v.id = t.current_version_id AND v.account_id = t.account_id`

func scanTool(row pgx.Row) (Tool, error) {
	var (
		tl           Tool
		in, out, ann []byte
	)
	if err := row.Scan(&tl.ID, &tl.ServerID, &tl.ServerName, &tl.Name, &tl.Title, &tl.Description, &in, &out, &ann,
		&tl.NeedsApproval, &tl.NeedsAuth, &tl.Version, &tl.VersionID, &tl.RemovedAt); err != nil {
		return Tool{}, err
	}
	for _, p := range []struct {
		raw []byte
		dst *map[string]any
	}{{in, &tl.InputSchema}, {out, &tl.OutputSchema}, {ann, &tl.Annotations}} {
		if len(p.raw) > 0 {
			if err := json.Unmarshal(p.raw, p.dst); err != nil {
				return Tool{}, fmt.Errorf("decode MCP tool JSON: %w", err)
			}
		}
	}
	return tl, nil
}

// ToolsParams filters and pages the tools of a server. Page comes from page.Begin with ToolPageSpec.
type ToolsParams struct {
	ServerID string
	// Query matches the name or the description, ignoring case.
	Query string
	Page  page.Query[Tool]
}

// ToolsResult is one page of the tools a server offers, the token of the next one (empty at the end) and how many match.
type ToolsResult struct {
	Tools         []Tool
	NextPageToken string
	Total         int
}

// ListTools returns a page of the tools the server offers now.
func (s *Service) ListTools(ctx context.Context, actor core.Actor, params ToolsParams) (ToolsResult, error) {
	var result ToolsResult
	if params.Page.IsZero() {
		params.Page = page.First(ToolPageSpec, page.DefaultSize)
	}
	err := core.InTx(ctx, s.pool, actor, core.PermMcpRead, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, params.ServerID); err != nil {
			return err
		}
		like := page.Pattern(params.Query)
		const where = ` WHERE t.server_id = $1 AND t.removed_at IS NULL AND ($2 = '%%' OR t.name ILIKE $2 OR COALESCE(v.title, '') ILIKE $2 OR COALESCE(v.description, '') ILIKE $2)`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM mcp_tools t JOIN mcp_tool_versions v ON v.id = t.current_version_id AND v.account_id = t.account_id`+where,
			params.ServerID, like).Scan(&result.Total); err != nil {
			return fmt.Errorf("count MCP tools: %w", err)
		}
		after, args := params.Page.After(3)
		rows, err := tx.Query(ctx, selectTool+where+` AND `+after+` ORDER BY `+params.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, params.Page.Fetch()),
			append([]any{params.ServerID, like}, args...)...)
		if err != nil {
			return fmt.Errorf("list MCP tools: %w", err)
		}
		defer rows.Close()
		var read []Tool
		for rows.Next() {
			tl, err := scanTool(rows)
			if err != nil {
				return fmt.Errorf("scan MCP tool: %w", err)
			}
			read = append(read, tl)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		result.Tools, result.NextPageToken = params.Page.Next(read)
		if result.Tools == nil {
			result.Tools = []Tool{}
		}
		return nil
	})
	if err != nil {
		return ToolsResult{}, err
	}
	return result, nil
}

func (s *Service) listTools(ctx context.Context, tx pgx.Tx, serverID string) ([]Tool, error) {
	if _, err := s.load(ctx, tx, serverID); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectTool+` WHERE t.server_id = $1 AND t.removed_at IS NULL ORDER BY t.name`, serverID)
	if err != nil {
		return nil, fmt.Errorf("list MCP tools: %w", err)
	}
	defer rows.Close()
	var out []Tool
	for rows.Next() {
		tl, err := scanTool(rows)
		if err != nil {
			return nil, fmt.Errorf("scan MCP tool: %w", err)
		}
		out = append(out, tl)
	}
	return out, rows.Err()
}

// GetTool returns one tool, also one the server no longer offers: a skill or an agent release may still use it.
func (s *Service) GetTool(ctx context.Context, actor core.Actor, toolID string) (Tool, error) {
	var tl Tool
	err := core.InTx(ctx, s.pool, actor, core.PermMcpRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		tl, err = s.loadTool(ctx, tx, toolID)
		return err
	})
	return tl, err
}

func (s *Service) loadTool(ctx context.Context, tx pgx.Tx, toolID string) (Tool, error) {
	if !core.IsUUID(toolID) {
		return Tool{}, core.Errorf(core.ErrNotFound, "MCP tool not found")
	}
	tl, err := scanTool(tx.QueryRow(ctx, selectTool+` WHERE t.id = $1`, toolID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Tool{}, core.Errorf(core.ErrNotFound, "MCP tool not found")
	}
	if err != nil {
		return Tool{}, fmt.Errorf("load MCP tool: %w", err)
	}
	return tl, nil
}

// SyncTools asks the server, reached through its binding in the environment, for its tools and stores them. A tool
// version is stored only when the definition changed; a tool the server no longer offers is marked removed and kept, so
// the skill versions and agent releases that use it stay valid. When the catalog changed, the server gets a new version
// that fixes it; a sync that finds nothing new stores no version.
func (s *Service) SyncTools(ctx context.Context, actor core.Actor, serverID, environment string) ([]Tool, error) {
	sv, bind, target, err := s.targetOf(ctx, actor, serverID, environment)
	if err != nil {
		return nil, err
	}
	found, err := s.client.Discover(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("discover tools of %s in %s: %w", sv.Name, bind.Environment, err)
	}
	var tools []Tool
	err = core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, serverID)
		if err != nil {
			return err
		}
		now, err := s.load(ctx, tx, serverID)
		if err != nil {
			return err
		}
		if now.ArchivedAt != nil {
			return ErrArchived
		}
		if version != sv.Version {
			return core.Errorf(core.ErrFailedPrecondition, "the MCP server was changed while its tools were being asked for: sync again")
		}
		offered, added := map[string]bool{}, 0
		for _, t := range found.Tools {
			offered[t.Name] = true
			stored, err := storeTool(ctx, tx, actor, serverID, t)
			if err != nil {
				return err
			}
			if stored {
				added++
			}
		}
		rows, err := tx.Query(ctx, `SELECT name FROM mcp_tools WHERE server_id = $1 AND removed_at IS NULL`, serverID)
		if err != nil {
			return fmt.Errorf("list stored MCP tools: %w", err)
		}
		var gone []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				return fmt.Errorf("scan stored MCP tool: %w", err)
			}
			if !offered[n] {
				gone = append(gone, n)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate stored MCP tools: %w", err)
		}
		if len(gone) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE mcp_tools SET removed_at = now(), updated_at = now() WHERE server_id = $1 AND name = ANY($2)`, serverID, gone); err != nil {
				return fmt.Errorf("mark MCP tools removed: %w", err)
			}
		}
		// The catalog changed when the tools that are offered now, in their current versions, are not the catalog of the
		// current server version: then the server gets a new version that fixes the new catalog.
		var changed bool
		if err := tx.QueryRow(ctx, `
			WITH cur AS (SELECT tool_id, tool_version_id FROM mcp_server_version_tools WHERE server_version_id = $2),
			     now AS (SELECT t.id AS tool_id, t.current_version_id AS tool_version_id FROM mcp_tools t
			              WHERE t.server_id = $1 AND t.removed_at IS NULL AND t.current_version_id IS NOT NULL)
			SELECT EXISTS (SELECT * FROM (SELECT * FROM cur EXCEPT SELECT * FROM now) a)
			    OR EXISTS (SELECT * FROM (SELECT * FROM now EXCEPT SELECT * FROM cur) b)`, serverID, sv.VersionID).Scan(&changed); err != nil {
			return fmt.Errorf("compare the catalog of the MCP server: %w", err)
		}
		if changed {
			if err := insertVersion(ctx, tx, actor, serverID, version+1, sv.spec()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE mcp_servers SET last_synced_at = now() WHERE id = $1`, serverID); err != nil {
			return fmt.Errorf("record MCP sync: %w", err)
		}
		if tools, err = s.listTools(ctx, tx, serverID); err != nil {
			return err
		}
		if changed {
			if err := core.AppendOutbox(ctx, tx, actor.AccountID, "mcp_server.catalog_changed", map[string]any{"serverId": serverID, "version": version + 1}); err != nil {
				return err
			}
		}
		return core.Audit(ctx, tx, actor, "mcp_server.sync_tools", "mcp_server", serverID,
			map[string]any{"name": sv.Name, "environment": bind.Environment, "tools": len(tools), "newToolVersions": added, "removed": len(gone), "newServerVersion": changed})
	})
	return tools, err
}

// definitionDoc is the document of a tool version that the release compiler reads: what an agent needs to offer the
// tool to a model.
func definitionDoc(t mcpclient.Tool, needsApproval bool) map[string]any {
	doc := map[string]any{"name": t.Name, "inputSchema": nonNil(t.InputSchema), "needsApproval": needsApproval}
	if t.Title != "" {
		doc["title"] = t.Title
	}
	if t.Description != "" {
		doc["description"] = t.Description
	}
	if t.OutputSchema != nil {
		doc["outputSchema"] = t.OutputSchema
	}
	return doc
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// storeTool stores one tool of a sync and reports whether it stored a new version of it.
func storeTool(ctx context.Context, tx pgx.Tx, actor core.Actor, serverID string, t mcpclient.Tool) (bool, error) {
	needsApproval := !t.ReadOnly // the MCP standard has no approval field: a tool that does not say read only needs one
	hash := definitionHash(t, needsApproval)
	var (
		toolID, currentHash string
		removed             bool
		version             int32
	)
	err := tx.QueryRow(ctx, `
		SELECT t.id::text, v.definition_hash, t.removed_at IS NOT NULL, v.version
		FROM mcp_tools t JOIN mcp_tool_versions v ON v.id = t.current_version_id AND v.account_id = t.account_id
		WHERE t.server_id = $1 AND t.name = $2`, serverID, t.Name).Scan(&toolID, &currentHash, &removed, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		toolID = uuid.NewString()
		if _, err := tx.Exec(ctx, `INSERT INTO mcp_tools (id, account_id, server_id, name, created_by) VALUES ($1, $2, $3, $4, $5)`, toolID, actor.AccountID, serverID, t.Name, actor.UserID); err != nil {
			return false, fmt.Errorf("insert MCP tool: %w", err)
		}
		currentHash, version = "", 0
	} else if err != nil {
		return false, fmt.Errorf("read MCP tool: %w", err)
	}
	if currentHash == hash {
		if removed {
			if _, err := tx.Exec(ctx, `UPDATE mcp_tools SET removed_at = NULL, updated_at = now() WHERE id = $1`, toolID); err != nil {
				return false, fmt.Errorf("restore MCP tool: %w", err)
			}
		}
		return false, nil
	}
	var out *string
	if t.OutputSchema != nil {
		o, err := jsonText("output schema", t.OutputSchema)
		if err != nil {
			return false, err
		}
		out = &o
	}
	input, err := jsonText("input schema", nonNil(t.InputSchema))
	if err != nil {
		return false, err
	}
	annotations, err := jsonText("annotations", map[string]any{"readOnlyHint": t.ReadOnly, "destructiveHint": t.Destructive})
	if err != nil {
		return false, err
	}
	definition, err := jsonText("definition", definitionDoc(t, needsApproval))
	if err != nil {
		return false, err
	}
	// The database moves the pointer and the number of the tool.
	if _, err := tx.Exec(ctx, `
		INSERT INTO mcp_tool_versions (id, account_id, mcp_tool_id, version, definition, title, description, input_schema, output_schema, annotations,
		                               needs_approval, definition_hash, created_by)
		VALUES ($1, $2, $3, $4, $5::jsonb, NULLIF($6, ''), NULLIF($7, ''), $8::jsonb, $9::jsonb, $10::jsonb, $11, $12, $13)`,
		uuid.NewString(), actor.AccountID, toolID, version+1, definition, t.Title, t.Description, input, out, annotations, needsApproval, hash, actor.UserID); err != nil {
		return false, fmt.Errorf("insert MCP tool version: %w", err)
	}
	if removed {
		if _, err := tx.Exec(ctx, `UPDATE mcp_tools SET removed_at = NULL, updated_at = now() WHERE id = $1`, toolID); err != nil {
			return false, fmt.Errorf("restore MCP tool: %w", err)
		}
	}
	return true, nil
}

// CheckHealth asks the server, through its binding in the environment, whether it answers, records the check and updates
// the status of the binding: healthy when the last ten checks all passed, unhealthy when none did, degraded in between.
func (s *Service) CheckHealth(ctx context.Context, actor core.Actor, serverID, environment string) (Binding, error) {
	sv, bind, target, err := s.targetOf(ctx, actor, serverID, environment)
	if err != nil {
		return Binding{}, err
	}
	latency, callErr := s.client.CheckHealth(ctx, target)
	var out Binding
	err = core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		// The binding row is locked while its status is recomputed, so two checks do not overwrite each other.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM mcp_server_bindings WHERE id = $1 FOR UPDATE`, bind.ID); err != nil {
			return fmt.Errorf("lock MCP binding: %w", err)
		}
		status, msg := "healthy", (*string)(nil)
		if callErr != nil {
			status = "unhealthy"
			m := callErr.Error()
			msg = &m
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO mcp_server_health_checks (id, account_id, binding_id, binding_version_id, server_version_id, status, latency_ms, error, checked_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			uuid.NewString(), actor.AccountID, bind.ID, bind.VersionID, sv.VersionID, status, latency.Milliseconds(), msg, actor.UserID); err != nil {
			return fmt.Errorf("record MCP health check: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			WITH last AS (SELECT status FROM mcp_server_health_checks WHERE binding_id = $1 ORDER BY checked_at DESC, id LIMIT 10),
			     pct AS (SELECT (100 * count(*) FILTER (WHERE status = 'healthy') / count(*))::int AS p FROM last)
			UPDATE mcp_server_bindings SET health_percentage = pct.p,
			       status = CASE WHEN pct.p = 100 THEN 'healthy' WHEN pct.p = 0 THEN 'unhealthy' ELSE 'degraded' END
			FROM pct WHERE id = $1`, bind.ID); err != nil {
			return fmt.Errorf("update MCP binding health: %w", err)
		}
		var err error
		out, err = s.loadBinding(ctx, tx, serverID, bind.Environment)
		return err
	})
	if err != nil {
		return Binding{}, err
	}
	return s.bindingWithCredential(ctx, actor, out)
}

// CallTool runs a tool once as a test, through the binding in the environment. The attempt is stored as PENDING and
// committed before the server is called; afterwards it becomes SUCCEEDED or FAILED when the outcome is known, and UNKNOWN
// when it is not (a timeout or a broken connection: the effect may have happened). A tool that needs approval is not
// called without confirm. The audit trail records that the tool ran, never with what.
func (s *Service) CallTool(ctx context.Context, actor core.Actor, toolID, environment string, arguments map[string]any, confirm bool) (Attempt, error) {
	if arguments == nil {
		arguments = map[string]any{}
	}
	if environment == "" {
		environment = DefaultEnvironment
	}
	var tool Tool
	err := core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		tool, err = s.loadTool(ctx, tx, toolID)
		return err
	})
	if err != nil {
		return Attempt{}, err
	}
	sv, bind, target, err := s.targetOf(ctx, actor, tool.ServerID, environment)
	if err != nil {
		return Attempt{}, err
	}
	switch {
	case tool.RemovedAt != nil:
		return Attempt{}, core.Errorf(core.ErrNotFound, "MCP tool not found: its server no longer offers it")
	case tool.NeedsApproval && !confirm:
		return Attempt{}, ErrApprovalRequired
	}
	argText, err := jsonText("arguments", arguments)
	if err != nil {
		return Attempt{}, err
	}
	att := Attempt{
		ID: uuid.NewString(), ToolID: toolID, Environment: environment, ServerVersionID: sv.VersionID, BindingVersionID: bind.VersionID,
		Status: "PENDING", Approved: tool.NeedsApproval && confirm, Arguments: arguments,
	}
	// The attempt is committed before the server is called: whatever happens next, it is on record.
	err = core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO mcp_tool_call_attempts (id, account_id, tool_id, tool_version_id, server_version_id, binding_version_id, environment, requested_by, status, arguments, approved)
			SELECT $1, t.account_id, t.id, t.current_version_id, $2, $3, $4, $5, 'PENDING', $6::jsonb, $7 FROM mcp_tools t WHERE t.id = $8 AND t.removed_at IS NULL
			RETURNING created_at`, att.ID, sv.VersionID, bind.VersionID, environment, actor.UserID, argText, att.Approved, toolID).Scan(&att.CreatedAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Attempt{}, core.Errorf(core.ErrNotFound, "MCP tool not found: its server no longer offers it")
	}
	if err != nil {
		return Attempt{}, fmt.Errorf("store MCP call attempt: %w", err)
	}

	res, callErr := s.client.CallTool(ctx, target, tool.Name, arguments)
	att.applyOutcome(res, callErr)
	// The outcome is recorded even if the caller went away.
	done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	now := time.Now().UTC()
	att.FinishedAt = &now
	if err := s.record(done, actor, sv, tool, att); err != nil {
		return att, fmt.Errorf("record outcome of MCP call %s (the attempt stays as it is): %w", att.ID, err)
	}
	return att, nil
}

func (s *Service) record(ctx context.Context, actor core.Actor, sv Server, tool Tool, att Attempt) error {
	return core.InTx(ctx, s.pool, actor, core.PermMcpManage, func(ctx context.Context, tx pgx.Tx) error {
		var result *string
		if att.Result != nil {
			r, err := jsonText("result", att.Result)
			if err != nil {
				return err
			}
			result = &r
		}
		var errText *string
		if att.Error != "" {
			errText = &att.Error
		}
		if _, err := tx.Exec(ctx, `UPDATE mcp_tool_call_attempts SET status = $2, result = $3::jsonb, error = $4, finished_at = $5 WHERE id = $1`,
			att.ID, att.Status, result, errText, att.FinishedAt); err != nil {
			return fmt.Errorf("update MCP call attempt: %w", err)
		}
		return core.Audit(ctx, tx, actor, "mcp_tool.call", "mcp_tool", tool.ID,
			map[string]any{"server": sv.Name, "tool": tool.Name, "environment": att.Environment, "attemptId": att.ID, "status": att.Status, "approved": att.Approved})
	})
}
