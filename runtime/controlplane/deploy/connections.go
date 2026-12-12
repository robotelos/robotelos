// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"fmt"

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
func pinConnections(ctx context.Context, tx pgx.Tx, accountID string, agentID string, env envRow, generation int64, slot, versionID string) error {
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
		if _, err := tx.Exec(ctx, `INSERT INTO agent_rollout_connections (account_id, agent_id, environment_id, generation, slot, server_id,
				server_name, server_version_id, binding_id, binding_version_id, transport_type, auth_type, url, secret_ref)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
			accountID, agentID, env.id, generation, slot, p.serverID, p.name, p.serverVersionID, *bindingID, *bindingVersionID,
			p.transport, p.auth, *url, *secretRef); err != nil {
			return fmt.Errorf("pin the connection of %s: %w", p.name, err)
		}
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
		return pinConnections(ctx, tx, accountID, in.agentID, in.env, generation, "candidate", in.version.versionID)
	}
	switch {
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
	return pinConnections(ctx, tx, accountID, in.agentID, in.env, generation, "stable", in.version.versionID)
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
