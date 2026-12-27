// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/voicecatalog"
)

// The scopes of an agent. A personal agent is seen and changed by its owner only; a team agent by the account's members.
const (
	ScopeTeam     = "team"
	ScopePersonal = "personal"
)

const (
	maxDescriptionLength = 2000
	maxCategoryLength    = 64
)

// checkMetadata applies the rules of what an agent record holds besides its name, and returns the scope to store (team
// when none is named).
func checkMetadata(description, category, scope string) (string, error) {
	if len([]rune(description)) > maxDescriptionLength {
		return "", core.Errorf(core.ErrInvalid, "a description has at most %d characters", maxDescriptionLength)
	}
	if len([]rune(category)) > maxCategoryLength {
		return "", core.Errorf(core.ErrInvalid, "a category has at most %d characters", maxCategoryLength)
	}
	switch scope {
	case "":
		return ScopeTeam, nil
	case ScopeTeam, ScopePersonal:
		return scope, nil
	}
	return "", core.Errorf(core.ErrInvalid, "the scope of an agent is team or personal")
}

// resolvedPins are the server pins of a spec after they were checked against what exists: the version of every server and
// the id of every tool, which the rows of the links need.
type resolvedPins []resolvedPin

type resolvedPin struct {
	ServerPin
	toolIDs []string
}

// pins is the form a Spec holds, sorted by server so that the same pins compare equal.
func (r resolvedPins) pins() []ServerPin {
	out := make([]ServerPin, 0, len(r))
	for _, p := range r {
		out = append(out, p.ServerPin)
	}
	return out
}

// checkSpec checks everything about a spec that depends on what exists and on who sees it, and returns the pins of its MCP
// servers resolved. prev are the pins the draft holds now: a server pinned without a version keeps the version it has
// there. scope is the scope of the agent: a team agent pins team prompts and skills only.
func (s *Service) checkSpec(ctx context.Context, tx pgx.Tx, scope string, prev []ServerPin, spec Spec) (resolvedPins, error) {
	if err := checkScopedPins(ctx, tx, scope, spec); err != nil {
		return nil, err
	}
	if err := checkVoices(ctx, tx, spec); err != nil {
		return nil, err
	}
	pins, err := resolvePins(ctx, tx, prev, spec)
	if err != nil {
		return nil, err
	}
	if _, err := resolveCapabilities(ctx, tx, spec.Capabilities, pins.pins()); err != nil {
		return nil, err
	}
	return pins, nil
}

// checkVoices refuses voice settings whose effective model and voice of a language the platform does not allow: a voice
// that is not approved or no longer offered, or one of another provider than the model. The database shows the caller the
// approved, available voices only. A catalog that was never synced accepts any settings, so a fresh installation can save.
func checkVoices(ctx context.Context, tx pgx.Tx, spec Spec) error {
	if len(spec.VoiceSettings) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT provider, provider_voice_id FROM voice_catalog`)
	if err != nil {
		return fmt.Errorf("read the voice catalog: %w", err)
	}
	selectable, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (voicecatalog.SelectableVoice, error) {
		var v voicecatalog.SelectableVoice
		return v, row.Scan(&v.Provider, &v.ProviderVoiceID)
	})
	if err != nil {
		return fmt.Errorf("read the voice catalog: %w", err)
	}
	problems := voicecatalog.ValidateProfiles(spec.VoiceSettings, selectable)
	if len(problems) == 0 {
		return nil
	}
	parts := make([]string, len(problems))
	for i, p := range problems {
		parts[i] = fmt.Sprintf("%s: %s (%s)", p.Language, p.Reason, p.Voice)
	}
	return core.Errorf(core.ErrInvalid, "the voice settings cannot be saved: %s", strings.Join(parts, "; "))
}

// checkScopedPins refuses a prompt, a personality or a skill that the caller cannot see, and a personal one pinned by a
// team agent. The database refuses the same, in a trigger; this is the clear message before it.
func checkScopedPins(ctx context.Context, tx pgx.Tx, scope string, spec Spec) error {
	for _, p := range []struct {
		kind, id, query string
	}{
		{"prompt", spec.PromptVersionID, `SELECT p.scope FROM prompt_versions v JOIN prompts p ON p.id = v.prompt_id AND p.account_id = v.account_id WHERE v.id = $1`},
		{"personality", spec.PersonalityVersionID, `SELECT p.scope FROM prompt_versions v JOIN prompts p ON p.id = v.prompt_id AND p.account_id = v.account_id WHERE v.id = $1`},
	} {
		if p.id == "" {
			continue
		}
		if err := checkScopedPin(ctx, tx, scope, p.kind, p.id, p.query); err != nil {
			return err
		}
	}
	for _, id := range spec.SkillVersionIDs {
		if err := checkScopedPin(ctx, tx, scope, "skill", id,
			`SELECT s.scope FROM skill_versions v JOIN skills s ON s.id = v.skill_id AND s.account_id = v.account_id WHERE v.id = $1`); err != nil {
			return err
		}
	}
	return nil
}

func checkScopedPin(ctx context.Context, tx pgx.Tx, scope, kind, id, query string) error {
	var pinned string
	err := tx.QueryRow(ctx, query, id).Scan(&pinned)
	if errors.Is(err, pgx.ErrNoRows) {
		// Another member's personal item is not visible either: it is refused as one that does not exist.
		return core.Errorf(core.ErrInvalid, "the %s version %s does not exist in this account", kind, id)
	}
	if err != nil {
		return fmt.Errorf("look up the %s version: %w", kind, err)
	}
	if scope == ScopeTeam && pinned == ScopePersonal {
		return core.Errorf(core.ErrInvalid, "a team agent pins team %ss only: the %s version %s is personal", kind, kind, id)
	}
	return nil
}

// resolvePins turns the server pins of a spec into pins on versions that exist, and adds the servers that a pinned skill
// allows tools of. A pin names a server and, when it has to, a version of it; the tools are taken from the catalog of that
// version.
func resolvePins(ctx context.Context, tx pgx.Tx, prev []ServerPin, spec Spec) (resolvedPins, error) {
	held := map[string]string{} // the version of each server the draft pins now
	for _, p := range prev {
		held[p.ServerID] = p.ServerVersionID
	}
	wanted := map[string]*resolvedPin{}
	var order []string
	for _, in := range spec.Servers {
		if _, dup := wanted[in.ServerID]; dup {
			return nil, core.Errorf(core.ErrInvalid, "the MCP server %s is pinned twice: name its tools in one pin", in.ServerID)
		}
		wanted[in.ServerID] = &resolvedPin{ServerID: in.ServerID, ServerVersionID: in.ServerVersionID, Tools: in.Tools}
		order = append(order, in.ServerID)
	}
	// What a skill allows: every server it names is pinned, with no tool of its own when the spec did not name one.
	allowed, err := skillTools(ctx, tx, spec.SkillVersionIDs)
	if err != nil {
		return nil, err
	}
	for _, t := range allowed {
		if _, ok := wanted[t.serverID]; !ok {
			wanted[t.serverID] = &resolvedPin{ServerID: t.serverID}
			order = append(order, t.serverID)
		}
	}
	out := make(resolvedPins, 0, len(order))
	for _, id := range order {
		pin := wanted[id]
		var name string
		var archived bool
		var current *string
		err := tx.QueryRow(ctx, `SELECT name, archived_at IS NOT NULL, current_version_id::text FROM mcp_servers WHERE id = $1`, id).Scan(&name, &archived, &current)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, core.Errorf(core.ErrInvalid, "the MCP server %s does not exist in this account", id)
		}
		if err != nil {
			return nil, fmt.Errorf("look up the MCP server: %w", err)
		}
		versionID := pin.ServerVersionID
		if versionID == "" {
			versionID = held[id]
		}
		if versionID == "" {
			if current == nil {
				return nil, core.Errorf(core.ErrInvalid, "the MCP server %q has no version to pin", name)
			}
			versionID = *current
		}
		if archived && held[id] != versionID {
			return nil, core.Errorf(core.ErrInvalid, "the MCP server %q is archived: it cannot be pinned any more", name)
		}
		var number int
		err = tx.QueryRow(ctx, `SELECT version FROM mcp_server_versions WHERE id = $1 AND server_id = $2`, versionID, id).Scan(&number)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, core.Errorf(core.ErrInvalid, "the version %s is not a version of the MCP server %q", versionID, name)
		}
		if err != nil {
			return nil, fmt.Errorf("look up the server version: %w", err)
		}
		catalog, err := catalogOf(ctx, tx, versionID)
		if err != nil {
			return nil, err
		}
		names := slices.Clone(pin.Tools)
		sort.Strings(names)
		names = slices.Compact(names)
		ids := make([]string, 0, len(names))
		for _, tool := range names {
			toolID, ok := catalog[tool]
			if !ok {
				return nil, core.Errorf(core.ErrInvalid, "the tool %q is not in the catalog of version %d of the MCP server %q", tool, number, name)
			}
			ids = append(ids, toolID)
		}
		for _, t := range allowed {
			if t.serverID == id {
				if _, ok := catalog[t.name]; !ok {
					return nil, core.Errorf(core.ErrInvalid, "a skill allows the tool %q of the MCP server %q, which is not in the catalog of version %d that this agent pins", t.name, name, number)
				}
			}
		}
		out = append(out, resolvedPin{
			ServerID: id, ServerVersionID: versionID, Tools: names, ServerName: name, ServerVersion: number,
			toolIDs: ids,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ServerID < out[j].ServerID })
	return out, nil
}

type allowedTool struct{ serverID, name string }

// skillTools reads the tools the given skill versions allow, with the server of each.
func skillTools(ctx context.Context, tx pgx.Tx, skillVersionIDs []string) ([]allowedTool, error) {
	if len(skillVersionIDs) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT t.server_id::text, t.name FROM skill_version_tools l
		JOIN mcp_tools t ON t.id = l.tool_id AND t.account_id = l.account_id
		WHERE l.skill_version_id = ANY($1::uuid[]) AND t.server_id IS NOT NULL ORDER BY 1, 2`, skillVersionIDs)
	if err != nil {
		return nil, fmt.Errorf("read the tools the skills allow: %w", err)
	}
	defer rows.Close()
	var out []allowedTool
	for rows.Next() {
		var t allowedTool
		if err := rows.Scan(&t.serverID, &t.name); err != nil {
			return nil, fmt.Errorf("scan an allowed tool: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// catalogOf returns the tools of a server version by name.
func catalogOf(ctx context.Context, tx pgx.Tx, serverVersionID string) (map[string]string, error) {
	rows, err := tx.Query(ctx, `SELECT t.name, t.id::text FROM mcp_server_version_tools c
		JOIN mcp_tools t ON t.id = c.tool_id AND t.account_id = c.account_id WHERE c.server_version_id = $1`, serverVersionID)
	if err != nil {
		return nil, fmt.Errorf("read the catalog of a server version: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, id string
		if err := rows.Scan(&name, &id); err != nil {
			return nil, fmt.Errorf("scan a catalog tool: %w", err)
		}
		out[name] = id
	}
	return out, rows.Err()
}

// replaceServerPins makes the pins of the draft match next. Nothing is written when they already do.
func replaceServerPins(ctx context.Context, tx pgx.Tx, actor core.Actor, draftID string, prev []ServerPin, next resolvedPins) error {
	if samePins(prev, next.pins()) {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM agent_version_tools WHERE agent_version_id = $1`, draftID); err != nil {
		return mapWriteError(err, "tool pin")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM agent_version_servers WHERE agent_version_id = $1`, draftID); err != nil {
		return mapWriteError(err, "server pin")
	}
	for _, p := range next {
		if _, err := tx.Exec(ctx, `INSERT INTO agent_version_servers (agent_version_id, account_id, server_id, server_version_id, added_by)
			VALUES ($1, $2, $3, $4, $5)`, draftID, actor.AccountID, p.ServerID, p.ServerVersionID, actor.UserID); err != nil {
			return mapWriteError(err, "server pin")
		}
		for _, toolID := range p.toolIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO agent_version_tools (agent_version_id, account_id, server_version_id, tool_id, added_by)
				VALUES ($1, $2, $3, $4, $5)`, draftID, actor.AccountID, p.ServerVersionID, toolID, actor.UserID); err != nil {
				return mapWriteError(err, "tool pin")
			}
		}
	}
	return nil
}

// loadServerPins reads the pins of a version, sorted by server, with the names of the tools and the number of the pinned
// version.
func loadServerPins(ctx context.Context, tx pgx.Tx, agentVersionID string) ([]ServerPin, error) {
	rows, err := tx.Query(ctx, `SELECT p.server_id::text, p.server_version_id::text, srv.name, v.version,
			COALESCE(array_agg(t.name ORDER BY t.name) FILTER (WHERE t.name IS NOT NULL), '{}')
		FROM agent_version_servers p
		JOIN mcp_servers srv ON srv.id = p.server_id AND srv.account_id = p.account_id
		JOIN mcp_server_versions v ON v.id = p.server_version_id AND v.account_id = p.account_id
		LEFT JOIN agent_version_tools l ON l.agent_version_id = p.agent_version_id AND l.server_version_id = p.server_version_id
		LEFT JOIN mcp_tools t ON t.id = l.tool_id AND t.account_id = l.account_id
		WHERE p.agent_version_id = $1
		GROUP BY p.server_id, p.server_version_id, srv.name, v.version ORDER BY p.server_id`, agentVersionID)
	if err != nil {
		return nil, fmt.Errorf("read the server pins: %w", err)
	}
	defer rows.Close()
	var out []ServerPin
	for rows.Next() {
		var p ServerPin
		if err := rows.Scan(&p.ServerID, &p.ServerVersionID, &p.ServerName, &p.ServerVersion, &p.Tools); err != nil {
			return nil, fmt.Errorf("scan a server pin: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// samePins compares two lists of pins, as the database holds them: sorted by server, the tools by name.
func samePins(a, b []ServerPin) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ServerID != b[i].ServerID || a[i].ServerVersionID != b[i].ServerVersionID || !slices.Equal(a[i].Tools, b[i].Tools) {
			return false
		}
	}
	return true
}
