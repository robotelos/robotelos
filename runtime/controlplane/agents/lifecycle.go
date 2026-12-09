// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/entityname"
)

// Metadata is what the record of an agent holds besides its draft and its versions. A change of it is not a new version
// and does not move the version a change is built on: two members who rename an agent at the same moment do not conflict,
// the later one wins. The scope is not here: it never changes.
type Metadata struct {
	Name        string
	Description string
	Category    string
	// Visibility is internal or public. Empty keeps the stored value, so an update that only renames an agent cannot
	// withdraw it. A personal agent is never public: it is never deployed, so nothing could serve it.
	Visibility string
}

// lockAgent takes the row lock of the agent in a statement of its own and returns its version. Locking in a joined read
// would, after a wait, re-check the join against rows seen before the wait; so: lock the row, then read it.
func lockAgent(ctx context.Context, tx pgx.Tx, id string) (int32, error) {
	if !core.IsUUID(id) {
		return 0, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	var version int32
	err := tx.QueryRow(ctx, `SELECT version FROM agents WHERE id = $1 FOR UPDATE`, id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	if err != nil {
		return 0, fmt.Errorf("lock agent: %w", err)
	}
	return version, nil
}

// UpdateAgent changes the description, the category and the visibility of an agent (its name never changes and must be
// sent as it is stored), if it is still at the version the caller
// built the change on (ExpectVersion) or Force is given. The values replace the stored ones. Sending what is stored
// changes nothing, so a retry is safe.
func (s *Service) UpdateAgent(ctx context.Context, actor core.Actor, id string, in Metadata, opts ...Option) (Agent, error) {
	o := optionsOf(opts)
	var out Agent
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsUpdate, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lockAgent(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := o.Check("agent", int64(version)); err != nil {
			return err
		}
		if !ValidName(in.Name) {
			return core.Errorf(core.ErrInvalid, "agent names are 1 to 64 lower-case letters, digits and single hyphens")
		}
		if _, err := checkMetadata(in.Description, in.Category, ""); err != nil {
			return err
		}
		stored, err := loadAgent(ctx, tx, id)
		if err != nil {
			return err
		}
		if in.Name != stored.Name {
			return core.Errorf(core.ErrFailedPrecondition, "the name of an agent never changes: it is the address of the agent in A2A, as the id is; make a new agent to use another name")
		}
		visibility, err := checkVisibility(in.Visibility, stored)
		if err != nil {
			return err
		}
		if stored.Name == in.Name && stored.Description == in.Description && stored.Category == in.Category && stored.Visibility == visibility {
			out = stored
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE agents SET name = $2, description = NULLIF($3, ''), category = NULLIF($4, ''), visibility = $6, updated_at = now(), updated_by = $5
			WHERE id = $1`, id, in.Name, in.Description, in.Category, actor.UserID, visibility); err != nil {
			return mapWriteError(err, "agent")
		}
		if out, err = loadAgent(ctx, tx, id); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "agent.updated", map[string]any{"agentId": id, "name": out.Name}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "agent.update", "agent", id, map[string]any{
			"name": out.Name, "from": stored.Name, "version": out.Version,
			"visibility": out.Visibility, "visibilityFrom": stored.Visibility,
		})
	})
	return out, err
}

// checkVisibility returns the visibility an update stores: the requested one, or the stored one when none is named.
func checkVisibility(requested string, stored Agent) (string, error) {
	switch requested {
	case "":
		return stored.Visibility, nil
	case VisibilityInternal:
		return requested, nil
	case VisibilityPublic:
		if stored.Scope == ScopePersonal {
			return "", core.Errorf(core.ErrInvalid, "a personal agent cannot be public: it is never deployed")
		}
		return requested, nil
	}
	return "", core.Errorf(core.ErrInvalid, "the visibility of an agent is internal or public")
}

// Duplicate copies an agent as it is being worked on: the working draft, whole, with its pins, under the next free name
// ("name-2"). The copy has a draft and no version. It is a team agent, or a personal agent of the caller when personal is
// set: that is how a personal agent is shared with the team (a team agent from it), and how a team agent becomes the
// caller's own to try things on. A personal agent that pins the caller's personal prompts or skills cannot become a team
// agent: the copy is refused, naming the pin.
func (s *Service) Duplicate(ctx context.Context, actor core.Actor, id string, personal bool) (Agent, Draft, error) {
	var (
		agent Agent
		draft Draft
		err   error
	)
	// A name taken at the same moment, or by a personal agent of another member that the caller cannot see, is retried
	// with the names that were found taken added to the list.
	tried := map[string]bool{}
	for range 20 {
		var taken string
		agent, draft, taken, err = s.duplicateOnce(ctx, actor, id, personal, tried)
		if taken == "" {
			break
		}
		tried[taken] = true
	}
	return agent, draft, err
}

func (s *Service) duplicateOnce(ctx context.Context, actor core.Actor, id string, personal bool, tried map[string]bool) (Agent, Draft, string, error) {
	var (
		copied Agent
		draft  Draft
		taken  string
	)
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsCreate, func(ctx context.Context, tx pgx.Tx) error {
		source, err := loadAgent(ctx, tx, id)
		if err != nil {
			return err
		}
		sourceDraft, err := loadDraft(ctx, tx, id)
		if err != nil {
			return err
		}
		scope := ScopeTeam
		if personal {
			scope = ScopePersonal
		}
		// Copies made at the same moment take their names one after the other: the lock is held to the commit.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, actor.AccountID+":agent-names"); err != nil {
			return fmt.Errorf("lock the agent names for a copy: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT name FROM agents`)
		if err != nil {
			return fmt.Errorf("list agent names: %w", err)
		}
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return fmt.Errorf("scan agent name: %w", err)
			}
			names = append(names, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate agent names: %w", err)
		}
		for name := range tried {
			names = append(names, name)
		}
		name := entityname.Duplicate(source.Name, names, 64)
		owner := (*string)(nil)
		if scope == ScopePersonal {
			owner = &actor.UserID
		}
		spec := sourceDraft.Spec
		spec.Servers = append([]ServerPin(nil), spec.Servers...)
		pins, err := s.checkSpec(ctx, tx, scope, nil, spec)
		if err != nil {
			return err
		}
		spec.Servers = pins.pins()
		err = tx.QueryRow(ctx, `INSERT INTO agents (account_id, name, description, category, scope, owner_user_id, created_by, updated_by)
			VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, $6, $7, $7) RETURNING id`,
			actor.AccountID, name, source.Description, source.Category, scope, owner, actor.UserID).Scan(&copied.ID)
		if core.PgCode(err) == "23505" {
			taken = name
			return core.Errorf(core.ErrConflict, "the name %s is taken", name)
		}
		if err != nil {
			return mapWriteError(err, "agent")
		}
		var draftID string
		if err := insertDraft(ctx, tx, actor, copied.ID, spec, &draftID); err != nil {
			return err
		}
		if err := replaceLinks(ctx, tx, actor, draftID, Spec{}, spec); err != nil {
			return err
		}
		if err := replaceServerPins(ctx, tx, actor, draftID, nil, pins); err != nil {
			return err
		}
		if copied, err = loadAgent(ctx, tx, copied.ID); err != nil {
			return err
		}
		if draft, err = loadDraft(ctx, tx, copied.ID); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "agent.created", map[string]any{"agentId": copied.ID, "name": copied.Name, "scope": scope}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "agent.duplicate", "agent", copied.ID, map[string]any{"name": copied.Name, "from": id, "scope": scope})
	})
	if taken != "" {
		return Agent{}, Draft{}, taken, nil
	}
	return copied, draft, "", err
}

// Delete removes an agent with its draft, its versions and its releases, if it is still at the version the caller decided
// on (ExpectVersion) or Force is given. It is refused while a rollout, a deployment or a promotion refers to one of the
// versions, and while another agent uses one of them as a sub-agent.
func (s *Service) Delete(ctx context.Context, actor core.Actor, id string, opts ...Option) error {
	o := optionsOf(opts)
	return core.InTx(ctx, s.pool, actor, core.PermAgentsUpdate, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lockAgent(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := o.Check("agent", int64(version)); err != nil {
			return err
		}
		a, err := loadAgent(ctx, tx, id)
		if err != nil {
			return err
		}
		// A published release holds still, with one exception: the agent they belong to is being deleted.
		// What a rollout, a deployment, a promotion or a sub-agent link of another agent pins fails on its own RESTRICT
		// key, whatever the setting says.
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.deleting_agent', $1, true)`, id); err != nil {
			return fmt.Errorf("mark the agent as being deleted: %w", err)
		}
		inUse := core.Errorf(core.ErrFailedPrecondition, "a rollout, a deployment or a promotion of this agent, or a sub-agent link of another agent, still uses one of its releases: remove it first")
		if _, err := tx.Exec(ctx, `UPDATE agents SET current_version_id = NULL WHERE id = $1`, id); err != nil {
			return fmt.Errorf("unset the current release: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_releases WHERE agent_id = $1`, id); err != nil {
			if core.IsForeignKeyViolation(err) {
				return inUse
			}
			return fmt.Errorf("delete the releases: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agent_versions WHERE agent_id = $1`, id); err != nil {
			if core.IsForeignKeyViolation(err) {
				return inUse
			}
			return fmt.Errorf("delete the release versions: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM agents WHERE id = $1`, id); err != nil {
			if core.IsForeignKeyViolation(err) {
				return inUse
			}
			return fmt.Errorf("delete the agent: %w", err)
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "agent.deleted", map[string]any{"agentId": id}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "agent.delete", "agent", id, map[string]any{"name": a.Name, "scope": a.Scope, "version": a.Version})
	})
}
