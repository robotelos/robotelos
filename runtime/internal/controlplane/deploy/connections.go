// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// pinConnections records, for one generation of an environment, the connection of every MCP server the release in
// slot uses: the binding version that applies to the environment at this moment. A server without a binding that
// applies is refused, so a deployment never starts with a missing address. A generation that only changes the
// candidate copies the stable connections of the generation before it, because the new generation still serves them.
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

// carryStableConnections copies the stable connections of the previous generation to the new one.
func carryStableConnections(ctx context.Context, tx pgx.Tx, accountID, agentID string, env envRow, previous, generation int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO agent_rollout_connections (account_id, agent_id, environment_id, generation, slot, server_id,
			server_name, server_version_id, binding_id, binding_version_id, transport_type, auth_type, url, secret_ref)
		SELECT account_id, agent_id, environment_id, $5, slot, server_id, server_name, server_version_id, binding_id, binding_version_id,
			transport_type, auth_type, url, secret_ref
		FROM agent_rollout_connections
		WHERE account_id = $1 AND agent_id = $2 AND environment_id = $3 AND generation = $4 AND slot = 'stable'`,
		accountID, agentID, env.id, previous, generation)
	if err != nil {
		return fmt.Errorf("carry the stable connections to generation %d: %w", generation, err)
	}
	return nil
}
