// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/entityname"
)

const (
	maxNameLength = 64
)

// Service stores skills over the restricted application database role. core.InTx checks the caller's membership and
// permission first, for a clear error, and row level security repeats the account, the scope and the permission
// underneath: a personal skill is seen by its owner only, whoever else writes to the tables.
type Service struct {
	pool *pgxpool.Pool
}

// New constructs the service.
func New(pool *pgxpool.Pool) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &Service{pool: pool}, nil
}

// Option changes how a change treats a skill that has moved on.
type Option func(*options)

// options is the lock of core.VersionCheck: one rule for every resource changed in place.
type options struct{ core.VersionCheck }

// ExpectVersion states the version of the skill the change was built on (Skill.Version). Without it, and without
// Force, a caller inside the service changes the skill as it is now; the API requires one or the other.
func ExpectVersion(version int32) Option {
	return func(o *options) { v := int64(version); o.Expected = &v }
}

// Force stores the change on top of the skill as it is now, whatever version it was built on. It is the answer of a
// user who has seen a VERSION_CONFLICT and chooses to overwrite; it is never the default.
func Force() Option { return func(o *options) { o.Force = true } }

func optionsOf(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// check refuses a change built on a version the skill has left.
func (o options) check(current int32) error { return o.Check("skill", int64(current)) }

const selectSkill = `
	SELECT s.id::text, s.name, COALESCE(s.description, ''), s.scope, COALESCE(s.owner_user_id::text, ''),
	       v.version, v.id::text, (SELECT count(*) FROM skill_versions c WHERE c.skill_id = s.id),
	       v.content, v.modality, v.channels, v.examples, v.features, s.created_at, s.updated_at
	FROM skills s JOIN skill_versions v ON v.account_id = s.account_id AND v.id = `

func scanSkill(row pgx.Row) (Skill, error) {
	var (
		s        Skill
		features []byte
	)
	if err := row.Scan(&s.ID, &s.Name, &s.Description, &s.Scope, &s.OwnerUserID, &s.Version, &s.VersionID, &s.VersionCount,
		&s.Instructions, &s.Modality, &s.Channels, &s.Examples, &features, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return Skill{}, err
	}
	if err := json.Unmarshal(features, &s.Features); err != nil {
		return Skill{}, fmt.Errorf("decode skill features: %w", err)
	}
	if s.Examples == nil {
		s.Examples = []string{}
	}
	return s, nil
}

func notFound() error { return core.Errorf(core.ErrNotFound, "skill not found") }

// attachTools reads the tools each of the given versions allows. A version without any gets an empty list.
func attachTools(ctx context.Context, tx pgx.Tx, versionIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(versionIDs))
	for _, id := range versionIDs {
		out[id] = []string{}
	}
	if len(versionIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT skill_version_id::text, tool_id::text FROM skill_version_tools WHERE skill_version_id = ANY($1::uuid[]) ORDER BY tool_id`, versionIDs)
	if err != nil {
		return nil, fmt.Errorf("read allowed tools: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var version, tool string
		if err := rows.Scan(&version, &tool); err != nil {
			return nil, fmt.Errorf("scan allowed tool: %w", err)
		}
		out[version] = append(out[version], tool)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate allowed tools: %w", err)
	}
	return out, nil
}

// loadTools fills the allowed tools of skills that were read without them.
func loadTools(ctx context.Context, tx pgx.Tx, skills ...*Skill) error {
	ids := make([]string, len(skills))
	for i, sk := range skills {
		ids[i] = sk.VersionID
	}
	tools, err := attachTools(ctx, tx, ids)
	if err != nil {
		return err
	}
	for _, sk := range skills {
		sk.ToolIDs = tools[sk.VersionID]
	}
	return nil
}

// nameIndex is the unique index that makes a skill name unique in its account, team and personal alike
// (db/control/migrations/20261211090508_prompt_skill_account_names.sql, issue #227).
const nameIndex = "skills_account_name_idx"

// maxDuplicateAttempts bounds the search of Duplicate for a free name (the agents' bound).
const maxDuplicateAttempts = 20

// nameTaken turns what the database refuses a write for into the vocabulary of the control plane: the unique violation
// of the name index is ErrNameTaken (another unique violation, of a version number say, is not a name clash and is
// returned as it is), and a constraint that the protovalidate rules of the API would have caught (a caller inside
// the service does not pass through them) is an invalid argument.
func nameTaken(err error) error {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" && pgErr.ConstraintName == nameIndex {
		return ErrNameTaken
	}
	if core.PgCode(err) == "23514" {
		return core.Errorf(core.ErrInvalid, "the skill does not satisfy the rules of the database")
	}
	return err
}

// load reads a skill with its current version.
func load(ctx context.Context, tx pgx.Tx, id string) (Skill, error) {
	if !core.IsUUID(id) {
		return Skill{}, notFound()
	}
	s, err := scanSkill(tx.QueryRow(ctx, selectSkill+`s.current_version_id WHERE s.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Skill{}, notFound()
	}
	if err != nil {
		return Skill{}, fmt.Errorf("load skill: %w", err)
	}
	if err := loadTools(ctx, tx, &s); err != nil {
		return Skill{}, err
	}
	return s, nil
}

// lock takes the row lock of the skill in a statement of its own and returns its version. Locking in the joined read
// of the skill would, after a wait, re-check the join against the version row seen before the wait, and report the
// skill as missing when another writer moved current_version_id meanwhile. So: lock the row, then read it.
func lock(ctx context.Context, tx pgx.Tx, id string) (int32, error) {
	if !core.IsUUID(id) {
		return 0, notFound()
	}
	var version int32
	err := tx.QueryRow(ctx, `SELECT version FROM skills WHERE id = $1 FOR UPDATE`, id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, notFound()
	}
	if err != nil {
		return 0, fmt.Errorf("lock skill: %w", err)
	}
	return version, nil
}

// PageSpec is how the list of skills is ordered and paged: by name unless the request says otherwise, ended by the id.
var PageSpec = page.Spec[Skill]{
	Fields: []page.Field[Skill]{
		{Name: "name", Column: "s.name", Kind: page.Text, Value: func(sk Skill) string { return sk.Name }},
		{Name: "updated_at", Column: "s.updated_at", Kind: page.Time, Value: func(sk Skill) string { return page.TimeValue(sk.UpdatedAt) }},
		{Name: "created_at", Column: "s.created_at", Kind: page.Time, Value: func(sk Skill) string { return page.TimeValue(sk.CreatedAt) }},
		{Name: "scope", Column: "s.scope", Kind: page.Text, Value: func(sk Skill) string { return sk.Scope }},
	},
	Default: "name",
	ID:      page.Field[Skill]{Name: "id", Column: "s.id::text", Kind: page.Text, Value: func(sk Skill) string { return sk.ID }},
}

// VersionPageSpec is how the versions of a skill are ordered and paged: the newest first, ended by the id.
var VersionPageSpec = page.Spec[Version]{
	Fields: []page.Field[Version]{
		{Name: "version", Column: "v.version", Kind: page.Int, Value: func(v Version) string { return page.IntValue(int(v.Version)) }},
	},
	Default: "version desc",
	ID:      page.Field[Version]{Name: "id", Column: "v.id::text", Kind: page.Text, Value: func(v Version) string { return v.ID }},
}

// ListParams filters and pages the list of skills. Page comes from page.Begin with PageSpec.
type ListParams struct {
	// Query matches the name or the description, ignoring case.
	Query string
	Scope string
	Page  page.Query[Skill]
}

// ListResult is one page of skills, the token of the next one (empty at the end) and how many skills match.
type ListResult struct {
	Skills        []Skill
	NextPageToken string
	Total         int
}

// List returns a page of the skills the caller can see.
func (s *Service) List(ctx context.Context, actor core.Actor, params ListParams) (ListResult, error) {
	var result ListResult
	if params.Page.IsZero() {
		params.Page = page.First(PageSpec, page.DefaultSize)
	}
	err := core.InTx(ctx, s.pool, actor, core.PermSkillsRead, func(ctx context.Context, tx pgx.Tx) error {
		like := page.Pattern(params.Query)
		const where = ` WHERE ($1 = '%%' OR s.name ILIKE $1 OR COALESCE(s.description, '') ILIKE $1) AND ($2 = '' OR s.scope = $2)`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM skills s`+where, like, params.Scope).Scan(&result.Total); err != nil {
			return fmt.Errorf("count skills: %w", err)
		}
		after, args := params.Page.After(3)
		rows, err := tx.Query(ctx, selectSkill+`s.current_version_id`+where+` AND `+after+` ORDER BY `+params.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, params.Page.Fetch()),
			append([]any{like, params.Scope}, args...)...)
		if err != nil {
			return fmt.Errorf("list skills: %w", err)
		}
		defer rows.Close()
		var read []Skill
		for rows.Next() {
			sk, err := scanSkill(rows)
			if err != nil {
				return fmt.Errorf("scan skill: %w", err)
			}
			read = append(read, sk)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		result.Skills, result.NextPageToken = params.Page.Next(read)
		if result.Skills == nil {
			result.Skills = []Skill{}
		}
		pointers := make([]*Skill, len(result.Skills))
		for i := range result.Skills {
			pointers[i] = &result.Skills[i]
		}
		return loadTools(ctx, tx, pointers...)
	})
	if err != nil {
		return ListResult{}, err
	}
	return result, nil
}

// Get returns a skill with its current version, or with the given version number.
func (s *Service) Get(ctx context.Context, actor core.Actor, id string, version int32) (Skill, error) {
	var sk Skill
	err := core.InTx(ctx, s.pool, actor, core.PermSkillsRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if version == 0 {
			sk, err = load(ctx, tx, id)
			return err
		}
		if !core.IsUUID(id) {
			return notFound()
		}
		sk, err = scanSkill(tx.QueryRow(ctx, selectSkill+`(SELECT x.id FROM skill_versions x WHERE x.skill_id = s.id AND x.version = $2) WHERE s.id = $1`, id, version))
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound()
		}
		if err != nil {
			return fmt.Errorf("load skill version: %w", err)
		}
		return loadTools(ctx, tx, &sk)
	})
	if err != nil {
		return Skill{}, err
	}
	return sk, nil
}

// VersionsResult is one page of the versions of a skill, the token of the next one (empty at the end) and how many
// versions the skill has.
type VersionsResult struct {
	Versions      []Version
	NextPageToken string
	Total         int
}

// ListVersions returns a page of the versions of a skill; the newest come first unless the query orders otherwise.
func (s *Service) ListVersions(ctx context.Context, actor core.Actor, id string, query page.Query[Version]) (VersionsResult, error) {
	out := VersionsResult{Versions: []Version{}}
	err := core.InTx(ctx, s.pool, actor, core.PermSkillsRead, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := load(ctx, tx, id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM skill_versions WHERE skill_id = $1`, id).Scan(&out.Total); err != nil {
			return fmt.Errorf("count skill versions: %w", err)
		}
		after, args := query.After(2)
		rows, err := tx.Query(ctx, `
			SELECT v.id::text, v.skill_id::text, v.version, v.id = s.current_version_id, v.content, v.modality, v.channels, v.examples,
			       v.features, v.created_at, COALESCE(v.created_by::text, '')
			FROM skill_versions v JOIN skills s ON s.id = v.skill_id AND s.account_id = v.account_id
			WHERE v.skill_id = $1 AND `+after+` ORDER BY `+query.OrderBy()+fmt.Sprintf(` LIMIT %d`, query.Fetch()), append([]any{id}, args...)...)
		if err != nil {
			return fmt.Errorf("list skill versions: %w", err)
		}
		defer rows.Close()
		var read []Version
		for rows.Next() {
			var (
				v        Version
				features []byte
			)
			if err := rows.Scan(&v.ID, &v.SkillID, &v.Version, &v.IsCurrent, &v.Instructions, &v.Modality, &v.Channels, &v.Examples,
				&features, &v.CreatedAt, &v.CreatedBy); err != nil {
				return fmt.Errorf("scan skill version: %w", err)
			}
			if err := json.Unmarshal(features, &v.Features); err != nil {
				return fmt.Errorf("decode version features: %w", err)
			}
			if v.Examples == nil {
				v.Examples = []string{}
			}
			read = append(read, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		out.Versions, out.NextPageToken = query.Next(read)
		ids := make([]string, len(out.Versions))
		for i, v := range out.Versions {
			ids[i] = v.ID
		}
		tools, err := attachTools(ctx, tx, ids)
		if err != nil {
			return err
		}
		for i := range out.Versions {
			out.Versions[i].ToolIDs = tools[out.Versions[i].ID]
		}
		return nil
	})
	if err != nil {
		return VersionsResult{}, err
	}
	return out, nil
}

// Create stores a skill with its first version.
func (s *Service) Create(ctx context.Context, actor core.Actor, in Spec) (Skill, error) {
	if err := core.CheckNameIsNoID(in.Name); err != nil {
		return Skill{}, err
	}
	spec := in.normalize()
	if err := spec.validateTools(); err != nil {
		return Skill{}, err
	}
	var sk Skill
	err := core.InTx(ctx, s.pool, actor, core.PermSkillsManage, func(ctx context.Context, tx pgx.Tx) error {
		id, err := insert(ctx, tx, actor, spec, nil)
		if err != nil {
			return err
		}
		if sk, err = load(ctx, tx, id); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "skill.created", map[string]any{"skillId": id, "version": sk.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "skill.create", "skill", id, map[string]any{"name": spec.Name, "scope": spec.Scope, "version": sk.Version})
	})
	if err != nil {
		return Skill{}, err
	}
	return sk, nil
}

// insert stores a skill row and its version 1, and returns the skill id. keep are the tools that stay allowed although
// their server no longer offers them (a copy of a version that allowed them).
func insert(ctx context.Context, tx pgx.Tx, actor core.Actor, spec Spec, keep []string) (string, error) {
	owner := (*string)(nil)
	if spec.Scope == "personal" {
		owner = &actor.UserID
	}
	id := uuid.NewString()
	if _, err := tx.Exec(ctx, `
		INSERT INTO skills (id, account_id, name, description, scope, owner_user_id, created_by, updated_by)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, $7, $7)`,
		id, actor.AccountID, spec.Name, spec.Description, spec.Scope, owner, actor.UserID); err != nil {
		return "", nameTaken(fmt.Errorf("insert skill: %w", err))
	}
	if err := insertVersion(ctx, tx, actor, id, 1, spec, keep); err != nil {
		return "", nameTaken(err)
	}
	return id, nil
}

// insertVersion stores a version. The database makes it the current one and moves the skill's version number.
func insertVersion(ctx context.Context, tx pgx.Tx, actor core.Actor, skillID string, version int32, spec Spec, keep []string) error {
	if err := checkChannels(ctx, tx, actor.AccountID, spec.Channels); err != nil {
		return err
	}
	features, err := json.Marshal(spec.Features)
	if err != nil {
		return core.Errorf(core.ErrInvalid, "the features are not valid JSON: %v", err)
	}
	versionID := uuid.NewString()
	if _, err := tx.Exec(ctx, `
		INSERT INTO skill_versions (id, account_id, skill_id, version, content, modality, channels, examples, features, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10)`,
		versionID, actor.AccountID, skillID, version, spec.Instructions, spec.Modality, spec.Channels, spec.Examples,
		string(features), actor.UserID); err != nil {
		return fmt.Errorf("insert skill version: %w", err)
	}
	return linkTools(ctx, tx, actor.AccountID, versionID, spec.ToolIDs, keep)
}

// linkTools records the tools a version allows. A tool must belong to the account, still be offered by its server, and
// the server must not be archived; a tool that the version this one replaces allowed (keep) may stay although it is not,
// so that a save that states the same tools is not refused for what the server did meanwhile.
func linkTools(ctx context.Context, tx pgx.Tx, accountID, versionID string, toolIDs, keep []string) error {
	if len(toolIDs) == 0 {
		return nil
	}
	var usable int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM mcp_tools t JOIN mcp_servers s ON s.id = t.server_id AND s.account_id = t.account_id
		WHERE t.id = ANY($1::uuid[]) AND t.account_id = $2
		  AND (t.id = ANY($3::uuid[]) OR (t.removed_at IS NULL AND s.archived_at IS NULL))`, toolIDs, accountID, keep).Scan(&usable); err != nil {
		return fmt.Errorf("check allowed tools: %w", err)
	}
	if usable != len(toolIDs) {
		return core.Errorf(core.ErrInvalid, "every allowed tool must be a tool of this account that its server still offers")
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO skill_version_tools (account_id, skill_version_id, tool_id) SELECT $1, $2, unnest($3::uuid[])`, accountID, versionID, toolIDs); err != nil {
		return fmt.Errorf("allow tools: %w", err)
	}
	return nil
}

// Update changes a skill, if it is still at the version the caller built the change on (ExpectVersion) or Force is
// given. A change of what a version holds (the instructions, the modality, the channels, the examples, the features)
// stores the next version; a change of the name, the description or the scope alone is saved without one and does not
// move the version, as a rename of a model does not; a spec that states what is stored already stores nothing (and
// writes no audit or outbox event), so a retry is safe.
func (s *Service) Update(ctx context.Context, actor core.Actor, id string, in Spec, opts ...Option) (Skill, error) {
	if err := core.CheckNameIsNoID(in.Name); err != nil {
		return Skill{}, err
	}
	o := optionsOf(opts)
	var saved Skill
	err := core.InTx(ctx, s.pool, actor, core.PermSkillsManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		stored, err := load(ctx, tx, id)
		if err != nil {
			return err
		}
		spec := in
		if spec.Scope == "" {
			spec.Scope = stored.Scope
		}
		spec = spec.normalize()
		if err := spec.validateTools(); err != nil {
			return err
		}
		storedSpec := stored.Spec()
		versionSame := spec.versionFingerprint() == storedSpec.versionFingerprint()
		if versionSame && spec.rowFingerprint() == storedSpec.rowFingerprint() {
			saved = stored
			return nil
		}
		owner := (*string)(nil)
		if spec.Scope == "personal" {
			owner = &actor.UserID
		}
		if _, err := tx.Exec(ctx, `
			UPDATE skills SET name = $2, description = NULLIF($3, ''), scope = $4, owner_user_id = $5, updated_at = now(), updated_by = $6
			WHERE id = $1`, id, spec.Name, spec.Description, spec.Scope, owner, actor.UserID); err != nil {
			return nameTaken(fmt.Errorf("update skill: %w", err))
		}
		// Only a change of what a version holds makes a new version, on top of the current one (a forced update builds
		// on the current version, not on the one the caller saw); the database moves the pointer and the number. The
		// name, the description and the scope are saved without one.
		if !versionSame {
			if err := insertVersion(ctx, tx, actor, id, version+1, spec, stored.ToolIDs); err != nil {
				return err
			}
		}
		if saved, err = load(ctx, tx, id); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "skill.updated", map[string]any{"skillId": id, "version": saved.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "skill.update", "skill", id, map[string]any{"name": spec.Name, "scope": spec.Scope, "version": saved.Version, "newVersion": !versionSame})
	})
	if err != nil {
		return Skill{}, err
	}
	return saved, nil
}

// Duplicate copies the current version of a skill under the next free name ("name-2"). The whole version is copied. The
// copy is the caller's: a team skill is copied to a team skill, a personal one to a personal one of the caller (who is
// its owner, or could not see it).
func (s *Service) Duplicate(ctx context.Context, actor core.Actor, id string) (Skill, error) {
	// Names are unique in the account (#227). A name taken at the same moment, or by a personal skill of another member
	// that the caller cannot see, is retried with the names found taken added to the list; after maxDuplicateAttempts
	// the copy is refused with ErrNameTaken.
	var (
		copied Skill
		err    error
	)
	tried := map[string]bool{}
	for range maxDuplicateAttempts {
		var taken string
		copied, taken, err = s.duplicateOnce(ctx, actor, id, tried)
		if taken == "" {
			break
		}
		tried[taken] = true
	}
	return copied, err
}

func (s *Service) duplicateOnce(ctx context.Context, actor core.Actor, id string, tried map[string]bool) (Skill, string, error) {
	var (
		copied Skill
		taken  string
	)
	err := core.InTx(ctx, s.pool, actor, core.PermSkillsManage, func(ctx context.Context, tx pgx.Tx) error {
		stored, err := load(ctx, tx, id)
		if err != nil {
			return err
		}
		// Copies made at the same moment take their names one after the other: the lock, on every skill name of the account,
		// is held to the commit, so the next copy reads the name this one took. The list holds the names the caller can
		// see; a personal skill of another member is found by the unique index and retried by Duplicate.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, actor.AccountID+":skill-names"); err != nil {
			return fmt.Errorf("lock the skill names for a copy: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT name FROM skills`)
		if err != nil {
			return fmt.Errorf("list skill names: %w", err)
		}
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return fmt.Errorf("scan skill name: %w", err)
			}
			names = append(names, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate skill names: %w", err)
		}
		spec := stored.Spec()
		for name := range tried {
			names = append(names, name)
		}
		spec.Name = entityname.Duplicate(stored.Name, names, maxNameLength)
		newID, err := insert(ctx, tx, actor, spec, stored.ToolIDs)
		if errors.Is(err, ErrNameTaken) {
			taken = spec.Name
		}
		if err != nil {
			return err
		}
		if copied, err = load(ctx, tx, newID); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "skill.created", map[string]any{"skillId": newID, "version": copied.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "skill.duplicate", "skill", newID, map[string]any{"name": copied.Name, "from": id, "version": copied.Version})
	})
	if err != nil {
		return Skill{}, taken, err
	}
	return copied, "", nil
}

// Delete removes a skill and all its versions, if it is still at the version the caller decided on (ExpectVersion) or
// Force is given. It is refused while an agent version pins one of the versions.
func (s *Service) Delete(ctx context.Context, actor core.Actor, id string, opts ...Option) error {
	o := optionsOf(opts)
	return core.InTx(ctx, s.pool, actor, core.PermSkillsManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		sk, err := load(ctx, tx, id)
		if err != nil {
			return err
		}
		// The versions of a skill are immutable and go only with the skill: the guard on them looks for this setting.
		// What an agent version pins fails on its RESTRICT key, whatever the setting says.
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.deleting_skill', $1, true)`, id); err != nil {
			return fmt.Errorf("mark the skill as being deleted: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM skill_versions WHERE skill_id = $1`, id); err != nil {
			if core.IsForeignKeyViolation(err) {
				return core.Errorf(core.ErrFailedPrecondition, "an agent release uses this skill: remove it from the agent first")
			}
			return fmt.Errorf("delete skill versions: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM skills WHERE id = $1`, id); err != nil {
			return fmt.Errorf("delete skill: %w", err)
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "skill.deleted", map[string]any{"skillId": id}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "skill.delete", "skill", id, map[string]any{"name": sk.Name, "scope": sk.Scope, "version": sk.Version})
	})
}

// checkChannels refuses a version that names a channel the account has not configured, or has switched off: the
// channels of a skill are the enabled workspace channels (the Channels page). It runs when a version is stored, so a
// version that exists stays readable after its channel is switched off, and a change that stores no version is not
// refused for it.
func checkChannels(ctx context.Context, tx pgx.Tx, account string, channels []string) error {
	rows, err := tx.Query(ctx, `SELECT channel_key FROM workspace_channels WHERE account_id = $1 AND enabled AND channel_key = ANY($2)`, account, channels)
	if err != nil {
		return fmt.Errorf("read workspace channels: %w", err)
	}
	enabled := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return fmt.Errorf("read workspace channel: %w", err)
		}
		enabled[key] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read workspace channels: %w", err)
	}
	var missing []string
	for _, c := range channels {
		if !enabled[c] {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return core.Errorf(core.ErrInvalid, "the channels %s are not enabled for this workspace; configure them under Channels", strings.Join(missing, ", "))
	}
	return nil
}
