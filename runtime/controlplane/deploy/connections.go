// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// pinConnections records, for one generation of an environment, the connection of every MCP server the release in
// slot uses: the binding version that applies to the environment at this moment. A server without a binding that
// applies is refused, so a deployment never starts with a missing address.
//
// A release is pinned when it starts to serve in a slot: as a new candidate, or as a stable release that was neither
// the stable release nor the candidate before. From then on it keeps those connections: a generation that serves a
// release it already served (a step, a pause, a changed strategy, a completion, an abort) copies them from the
// generation before it (carryConnections), and a rollback copies them from the revision it returns to
// (restoreConnections). A changed binding therefore reaches an environment only with a release that starts to serve.
func pinConnections(ctx context.Context, tx pgx.Tx, accountID string, agentID string, env envRow, generation int64, slot, versionID string, overrides map[string]bindingPin) error {
	rows, err := tx.Query(ctx, `SELECT avs.server_id::text, s.name, avs.server_version_id::text, sv.transport_type, sv.auth_type
		FROM agent_version_servers avs
		JOIN mcp_servers s ON s.id = avs.server_id AND s.account_id = avs.account_id
		JOIN mcp_server_versions sv ON sv.id = avs.server_version_id AND sv.account_id = avs.account_id
		WHERE avs.agent_version_id = $1 AND avs.account_id = $2
		ORDER BY s.name`, versionID, accountID)
	if err != nil {
		return fmt.Errorf("read the MCP servers of the version: %w", err)
	}
	type pin struct{ serverID, name, serverVersionID, transport, auth string }
	var pins []pin
	for rows.Next() {
		var p pin
		if err := rows.Scan(&p.serverID, &p.name, &p.serverVersionID, &p.transport, &p.auth); err != nil {
			rows.Close()
			return fmt.Errorf("scan an MCP server of the version: %w", err)
		}
		pins = append(pins, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range pins {
		if o, ok := overrides[p.serverID]; ok {
			// A binding version the rollout names, or the one a rebind keeps.
			if err := insertConnection(ctx, tx, accountID, agentID, env, generation, slot, p.serverID, p.name, p.serverVersionID, o.bindingID, o.bindingVersionID, p.transport, p.auth, o.url, o.secretRef); err != nil {
				return err
			}
			continue
		}
		var bindingID *string
		if err := tx.QueryRow(ctx, `SELECT robotelos_mcp_resolve_binding($1, $2, $3)::text`, p.serverID, accountID, env.name).Scan(&bindingID); err != nil {
			return fmt.Errorf("resolve the binding of %s: %w", p.name, err)
		}
		if bindingID == nil {
			return core.Errorf(core.ErrFailedPrecondition, "the MCP server %s has no binding for %s and no default binding: bind it there or bind it for all environments", p.name, env.name)
		}
		var bindingVersionID, url, secretRef *string
		if err := tx.QueryRow(ctx, `SELECT b.current_version_id::text, bv.url, bv.secret_ref
			FROM mcp_server_bindings b LEFT JOIN mcp_server_binding_versions bv ON bv.id = b.current_version_id
			WHERE b.id = $1`, *bindingID).Scan(&bindingVersionID, &url, &secretRef); err != nil {
			return fmt.Errorf("read the binding of %s: %w", p.name, err)
		}
		if bindingVersionID == nil || url == nil || secretRef == nil {
			return core.Errorf(core.ErrFailedPrecondition, "the binding of %s in %s has no version yet", p.name, env.name)
		}
		if err := insertConnection(ctx, tx, accountID, agentID, env, generation, slot, p.serverID, p.name, p.serverVersionID, *bindingID, *bindingVersionID, p.transport, p.auth, *url, *secretRef); err != nil {
			return err
		}
	}
	return nil
}

// insertConnection writes one pinned connection.
func insertConnection(ctx context.Context, tx pgx.Tx, accountID, agentID string, env envRow, generation int64, slot, serverID, server, serverVersionID,
	bindingID, bindingVersionID, transport, auth, url, secretRef string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO agent_rollout_connections (account_id, agent_id, environment_id, generation, slot, server_id,
			server_name, server_version_id, binding_id, binding_version_id, transport_type, auth_type, url, secret_ref)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		accountID, agentID, env.id, generation, slot, serverID, server, serverVersionID, bindingID, bindingVersionID, transport, auth, url, secretRef); err != nil {
		return fmt.Errorf("pin the connection of %s: %w", server, err)
	}
	return nil
}

// writeConnections writes the connections of a new ACTIVE generation. It decides by the release, never by the kind of
// the change: a release that served before in the generation cur keeps what it was pinned with, any other is pinned
// now. A REVOKED generation pins nothing, so a release that serves again after a revoke is pinned anew.
func writeConnections(ctx context.Context, tx pgx.Tx, accountID string, in activation, cur Active, exists bool, generation int64) error {
	release := in.version.releaseID
	servedBefore := exists && cur.State == "ACTIVE"
	if in.candidate {
		// activate refuses a candidate without an ACTIVE stable release, so cur is that release: it keeps its connections.
		if err := carryConnections(ctx, tx, accountID, in.agentID, in.env, connectionSource{cur.Generation, "stable"}, generation, "stable", cur.VersionID); err != nil {
			return err
		}
		if cur.CandidateReleaseID == release {
			// The same candidate goes on (a step, a pause, a changed strategy, a degraded hold).
			return carryConnections(ctx, tx, accountID, in.agentID, in.env, connectionSource{cur.Generation, "candidate"}, generation, "candidate", in.version.versionID)
		}
		return pinConnections(ctx, tx, accountID, in.agentID, in.env, generation, "candidate", in.version.versionID, in.named)
	}
	switch {
	case in.kind == "rebind":
		// The release that serves gets the binding versions the rollout names; the servers it does not name keep theirs.
		return pinConnections(ctx, tx, accountID, in.agentID, in.env, generation, "stable", in.version.versionID, in.named)
	case servedBefore && cur.ReleaseID == release:
		// The stable release goes on alone (an abort).
		return carryConnections(ctx, tx, accountID, in.agentID, in.env, connectionSource{cur.Generation, "stable"}, generation, "stable", in.version.versionID)
	case in.restore != nil:
		// A rollback restores what the release had in the revision it returns to, or pins anew when that holds nothing.
		ok, err := restoreConnections(ctx, tx, accountID, in.agentID, in.env, *in.restore, generation, in.version.versionID)
		if err != nil || ok {
			return err
		}
	case servedBefore && cur.CandidateReleaseID == release:
		// The candidate becomes the stable release (a completion, a blue/green made stable, an approved promotion of it).
		return carryConnections(ctx, tx, accountID, in.agentID, in.env, connectionSource{cur.Generation, "candidate"}, generation, "stable", in.version.versionID)
	}
	return pinConnections(ctx, tx, accountID, in.agentID, in.env, generation, "stable", in.version.versionID, in.named)
}

// connectionSource is where the connections of a release are copied from: one slot of an earlier generation.
type connectionSource struct {
	generation int64
	slot       string
}

// serverCount is how many MCP servers a version uses: how many connections a generation that serves it must pin.
func serverCount(ctx context.Context, tx pgx.Tx, accountID, versionID string) (int64, error) {
	var n int64
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM agent_version_servers WHERE agent_version_id = $1 AND account_id = $2`, versionID, accountID).Scan(&n); err != nil {
		return 0, fmt.Errorf("count the MCP servers of the version: %w", err)
	}
	return n, nil
}

// copyConnections copies the connections of from into slot of generation and returns how many it copied.
func copyConnections(ctx context.Context, tx pgx.Tx, accountID, agentID string, env envRow, from connectionSource, generation int64, slot string) (int64, error) {
	tag, err := tx.Exec(ctx, `INSERT INTO agent_rollout_connections (account_id, agent_id, environment_id, generation, slot, server_id,
			server_name, server_version_id, binding_id, binding_version_id, transport_type, auth_type, url, secret_ref)
		SELECT account_id, agent_id, environment_id, $5, $6, server_id, server_name, server_version_id, binding_id, binding_version_id,
			transport_type, auth_type, url, secret_ref
		FROM agent_rollout_connections
		WHERE account_id = $1 AND agent_id = $2 AND environment_id = $3 AND generation = $4 AND slot = $7`,
		accountID, agentID, env.id, from.generation, generation, slot, from.slot)
	if err != nil {
		return 0, fmt.Errorf("copy the %s connections of generation %d to the %s slot of generation %d: %w", from.slot, from.generation, slot, generation, err)
	}
	return tag.RowsAffected(), nil
}

// carryConnections copies the connections a release already serves with into slot of the new generation. The copy
// must hold one connection per MCP server of the version: a row the caller cannot read (row-level security) would
// otherwise be left out without an error, and the generation would serve without it.
func carryConnections(ctx context.Context, tx pgx.Tx, accountID, agentID string, env envRow, from connectionSource, generation int64, slot, versionID string) error {
	want, err := serverCount(ctx, tx, accountID, versionID)
	if err != nil {
		return err
	}
	got, err := copyConnections(ctx, tx, accountID, agentID, env, from, generation, slot)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("carry the %s connections of generation %d to generation %d: copied %d of %d", from.slot, from.generation, generation, got, want)
	}
	return nil
}

// restoreConnections copies the connections a release had in an earlier revision into the stable slot of the new
// generation. It reports false, having written nothing, when that revision does not hold one connection per MCP
// server of the version (a revoke pins nothing); the caller then pins the binding as it is now.
func restoreConnections(ctx context.Context, tx pgx.Tx, accountID, agentID string, env envRow, from connectionSource, generation int64, versionID string) (bool, error) {
	want, err := serverCount(ctx, tx, accountID, versionID)
	if err != nil {
		return false, err
	}
	var have int64
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM agent_rollout_connections
		WHERE account_id = $1 AND agent_id = $2 AND environment_id = $3 AND generation = $4 AND slot = $5`,
		accountID, agentID, env.id, from.generation, from.slot).Scan(&have); err != nil {
		return false, fmt.Errorf("count the connections of generation %d: %w", from.generation, err)
	}
	if have != want {
		return false, nil
	}
	got, err := copyConnections(ctx, tx, accountID, agentID, env, from, generation, "stable")
	if err != nil {
		return false, err
	}
	if got != want {
		return false, fmt.Errorf("restore the connections of generation %d to generation %d: copied %d of %d", from.generation, generation, got, want)
	}
	return true, nil
}

// The scope of a binding a rollout names: the binding of the environment, or the default binding of the server.
const (
	ScopeEnvironment = "environment"
	ScopeDefault     = "default"
)

// RolloutConnection names, for one MCP server of the release, the binding version the environment is to use (issue 448).
// Server is the server's name, BindingVersion the number of a version of the binding that applies to the environment,
// and Scope says which binding that is. A server the spec does not name keeps what its generation pins.
type RolloutConnection struct {
	Server         string
	BindingVersion int
	Scope          string
}

// validateConnections checks the named connections without the database.
func validateConnections(conns []RolloutConnection) error {
	seen := map[string]bool{}
	for i, c := range conns {
		if c.Server == "" {
			return core.Errorf(core.ErrInvalid, "connection %d names no server", i+1)
		}
		if c.BindingVersion < 1 || c.BindingVersion > math.MaxInt32 {
			return core.Errorf(core.ErrInvalid, "the connection of %s names no binding version (1 to %d)", c.Server, math.MaxInt32)
		}
		if c.Scope != ScopeEnvironment && c.Scope != ScopeDefault {
			return core.Errorf(core.ErrInvalid, "the connection of %s has scope %q: it is %q or %q", c.Server, c.Scope, ScopeEnvironment, ScopeDefault)
		}
		if seen[c.Server] {
			return core.Errorf(core.ErrFailedPrecondition, "the server %s is named twice", c.Server)
		}
		seen[c.Server] = true
	}
	return nil
}

// bindingPin is one binding version of one server: what a generation pins, or what a rollout names.
type bindingPin struct {
	serverID, server                 string
	scope                            string
	bindingID, bindingVersionID      string
	bindingVersion                   int
	url, secretRef, currentVersionID string
}

// resolveNamed reads the binding versions a rollout names for the release versionID in env, by server id. A server the
// release does not use, a binding of the other scope and a version that does not exist are refused.
func resolveNamed(ctx context.Context, tx pgx.Tx, accountID string, env envRow, v versionRow, conns []RolloutConnection) (map[string]bindingPin, error) {
	if len(conns) == 0 {
		return nil, nil
	}
	out := make(map[string]bindingPin, len(conns))
	for _, c := range conns {
		p := bindingPin{server: c.Server, scope: c.Scope, bindingVersion: c.BindingVersion}
		var bindingID *string
		err := tx.QueryRow(ctx, `SELECT avs.server_id::text, robotelos_mcp_resolve_binding(avs.server_id, $2, $3)::text
			FROM agent_version_servers avs JOIN mcp_servers s ON s.id = avs.server_id AND s.account_id = avs.account_id
			WHERE avs.agent_version_id = $1 AND avs.account_id = $2 AND s.name = $4`, v.versionID, accountID, env.name, c.Server).Scan(&p.serverID, &bindingID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, core.Errorf(core.ErrFailedPrecondition, "release %d uses no MCP server named %s", v.number, c.Server)
		}
		if err != nil {
			return nil, fmt.Errorf("read the MCP server %s of the version: %w", c.Server, err)
		}
		if bindingID == nil {
			return nil, core.Errorf(core.ErrFailedPrecondition, "the MCP server %s has no binding for %s and no default binding", c.Server, env.name)
		}
		p.bindingID = *bindingID
		var isDefault bool
		var versionID, url, secretRef, current *string
		if err := tx.QueryRow(ctx, `SELECT b.environment_id IS NULL, b.current_version_id::text, bv.id::text, bv.url, bv.secret_ref
			FROM mcp_server_bindings b
			LEFT JOIN mcp_server_binding_versions bv ON bv.binding_id = b.id AND bv.account_id = b.account_id AND bv.version = $2
			WHERE b.id = $1`, p.bindingID, c.BindingVersion).Scan(&isDefault, &current, &versionID, &url, &secretRef); err != nil {
			return nil, fmt.Errorf("read the binding of %s: %w", c.Server, err)
		}
		applies := ScopeEnvironment
		if isDefault {
			applies = ScopeDefault
		}
		if applies != c.Scope {
			return nil, core.Errorf(core.ErrFailedPrecondition, "the binding of %s that applies in %s is the %s binding, not the %s one", c.Server, env.name, applies, c.Scope)
		}
		if versionID == nil || url == nil || secretRef == nil {
			return nil, core.Errorf(core.ErrFailedPrecondition, "the %s binding of %s has no version %d", c.Scope, c.Server, c.BindingVersion)
		}
		p.bindingVersionID, p.url, p.secretRef = *versionID, *url, *secretRef
		if current != nil {
			p.currentVersionID = *current
		}
		out[p.serverID] = p
	}
	return out, nil
}

// readPins reads what one slot of a generation pins, by server id.
func readPins(ctx context.Context, tx pgx.Tx, agentID, envID string, generation int64, slot string) (map[string]bindingPin, []bindingPin, error) {
	rows, err := tx.Query(ctx, `SELECT c.server_id::text, c.server_name, CASE WHEN b.environment_id IS NULL THEN 'default' ELSE 'environment' END,
			c.binding_id::text, c.binding_version_id::text, bv.version, c.url, c.secret_ref
		FROM agent_rollout_connections c
		JOIN mcp_server_binding_versions bv ON bv.id = c.binding_version_id AND bv.account_id = c.account_id
		JOIN mcp_server_bindings b ON b.id = c.binding_id AND b.account_id = c.account_id
		WHERE c.agent_id = $1 AND c.environment_id = $2 AND c.generation = $3 AND c.slot = $4
		ORDER BY c.server_name`, agentID, envID, generation, slot)
	if err != nil {
		return nil, nil, fmt.Errorf("read the connections of generation %d: %w", generation, err)
	}
	defer rows.Close()
	byServer := map[string]bindingPin{}
	var ordered []bindingPin
	for rows.Next() {
		var p bindingPin
		if err := rows.Scan(&p.serverID, &p.server, &p.scope, &p.bindingID, &p.bindingVersionID, &p.bindingVersion, &p.url, &p.secretRef); err != nil {
			return nil, nil, fmt.Errorf("scan a connection of generation %d: %w", generation, err)
		}
		byServer[p.serverID] = p
		ordered = append(ordered, p)
	}
	return byServer, ordered, rows.Err()
}

// connectionPlan is what planActivation needs to decide about named connections: what is named, and what the current
// generation pins in each slot.
type connectionPlan struct {
	named             map[string]bindingPin
	stable, candidate map[string]bindingPin
}

// differs says whether a named binding version differs from what pins holds for its server.
func (p connectionPlan) differs(pins map[string]bindingPin) bool {
	for id, n := range p.named {
		if pins[id].bindingVersionID != n.bindingVersionID {
			return true
		}
	}
	return false
}

// differsFromCurrent says whether a named binding version is not the current version of its binding: what a release
// that starts to serve as a candidate would be pinned with.
func (p connectionPlan) differsFromCurrent() bool {
	for _, n := range p.named {
		if n.bindingVersionID != n.currentVersionID {
			return true
		}
	}
	return false
}

// changes lists, for the audit trail, each named server whose binding version differs from the stable pins: the server,
// the scope and the version before and after. It holds no address and no reference of a credential.
func (p connectionPlan) changes() []map[string]any {
	ids := make([]string, 0, len(p.named))
	for id := range p.named {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int { return strings.Compare(p.named[a].server, p.named[b].server) })
	var out []map[string]any
	for _, id := range ids {
		n, before := p.named[id], p.stable[id]
		if before.bindingVersionID == n.bindingVersionID {
			continue
		}
		out = append(out, map[string]any{"server": n.server, "scope": n.scope, "versionBefore": before.bindingVersion, "versionAfter": n.bindingVersion})
	}
	return out
}

// rebindOverrides is what a rebind pins: the stable pins of the current generation, with the named servers replaced.
func (p connectionPlan) rebindOverrides() map[string]bindingPin {
	out := make(map[string]bindingPin, len(p.stable)+len(p.named))
	for id, s := range p.stable {
		out[id] = s
	}
	for id, n := range p.named {
		out[id] = n
	}
	return out
}
