// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/entityname"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/promptcontract"
)

const maxNameLength = 64

// Service stores prompts over the restricted application database role. core.InTx checks the caller's membership and
// permission first, for a clear error, and row level security repeats the account, the scope and the permission
// underneath: a personal prompt is seen by its owner only, whoever else writes to the tables.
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

// Option changes how a change treats a prompt that has moved on.
type Option func(*options)

// options is the lock of core.VersionCheck: one rule for every resource changed in place.
type options struct{ core.VersionCheck }

// ExpectVersion states the version of the prompt the change was built on (Prompt.Version). Without it, and without
// Force, a caller inside the service changes the prompt as it is now; the API requires one or the other.
func ExpectVersion(version int32) Option {
	return func(o *options) { v := int64(version); o.Expected = &v }
}

// Force stores the change on top of the prompt as it is now, whatever version it was built on. It is the answer of a
// user who has seen a VERSION_CONFLICT and chooses to overwrite; it is never the default.
func Force() Option { return func(o *options) { o.Force = true } }

func optionsOf(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// check refuses a change built on a version the prompt has left.
func (o options) check(current int32) error { return o.Check("prompt", int64(current)) }

const selectPrompt = `
	SELECT p.id::text, p.name, COALESCE(p.description, ''), p.prompt_type, p.scope, COALESCE(p.owner_user_id::text, ''), p.features,
	       v.version, v.id::text, (SELECT count(*) FROM prompt_versions c WHERE c.prompt_id = p.id),
	       v.content, v.args, v.messages, v.output_mode, v.output_schema, v.output_enum_values, v.output_examples, v.output_strict,
	       p.created_at, p.updated_at
	FROM prompts p JOIN prompt_versions v ON v.account_id = p.account_id AND v.id = `

func scanPrompt(row pgx.Row) (Prompt, error) {
	var (
		p                                         Prompt
		features, args, messages, schema, samples []byte
	)
	if err := row.Scan(&p.ID, &p.Name, &p.Description, &p.PromptType, &p.Scope, &p.OwnerUserID, &features,
		&p.Version, &p.VersionID, &p.VersionCount, &p.Content, &args, &messages, &p.OutputMode, &schema, &p.OutputEnumValues,
		&samples, &p.OutputStrict, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return Prompt{}, err
	}
	for _, field := range []struct {
		name string
		raw  []byte
		into any
	}{{"features", features, &p.Features}, {"args", args, &p.Args}, {"messages", messages, &p.Messages}, {"output schema", schema, &p.OutputSchema}, {"output examples", samples, &p.OutputExamples}} {
		if len(field.raw) == 0 {
			continue
		}
		if err := json.Unmarshal(field.raw, field.into); err != nil {
			return Prompt{}, fmt.Errorf("decode prompt %s: %w", field.name, err)
		}
	}
	return p, nil
}

// jsonValue encodes a value for a jsonb parameter; nil is SQL NULL.
func jsonValue(v any) (*string, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, core.Errorf(core.ErrInvalid, "a value is not valid JSON: %v", err)
	}
	text := string(b)
	if text == "null" {
		return nil, nil
	}
	return &text, nil
}

func notFound() error { return core.Errorf(core.ErrNotFound, "prompt not found") }

// nameIndex is the unique index that makes a prompt name unique in its account, team and personal alike
// (db/control/migrations/20261211090508_prompt_skill_account_names.sql, issue #227).
const nameIndex = "prompts_account_name_idx"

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
		return core.Errorf(core.ErrInvalid, "the prompt does not satisfy the rules of the database")
	}
	return err
}

// load reads a prompt with its current version.
func load(ctx context.Context, tx pgx.Tx, id string) (Prompt, error) {
	if !core.IsUUID(id) {
		return Prompt{}, notFound()
	}
	p, err := scanPrompt(tx.QueryRow(ctx, selectPrompt+`p.current_version_id WHERE p.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Prompt{}, notFound()
	}
	if err != nil {
		return Prompt{}, fmt.Errorf("load prompt: %w", err)
	}
	return p, nil
}

// lock takes the row lock of the prompt in a statement of its own and returns its version. Locking in the joined read
// of the prompt would, after a wait, re-check the join against the version row seen before the wait, and report the
// prompt as missing when another writer moved current_version_id meanwhile. So: lock the row, then read it.
func lock(ctx context.Context, tx pgx.Tx, id string) (int32, error) {
	if !core.IsUUID(id) {
		return 0, notFound()
	}
	var version int32
	err := tx.QueryRow(ctx, `SELECT version FROM prompts WHERE id = $1 FOR UPDATE`, id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, notFound()
	}
	if err != nil {
		return 0, fmt.Errorf("lock prompt: %w", err)
	}
	return version, nil
}

// PageSpec is how the list of prompts is ordered and paged: by name unless the request says otherwise, ended by the id.
var PageSpec = page.Spec[Prompt]{
	Fields: []page.Field[Prompt]{
		{Name: "name", Column: "p.name", Kind: page.Text, Value: func(p Prompt) string { return p.Name }},
		{Name: "updated_at", Column: "p.updated_at", Kind: page.Time, Value: func(p Prompt) string { return page.TimeValue(p.UpdatedAt) }},
		{Name: "created_at", Column: "p.created_at", Kind: page.Time, Value: func(p Prompt) string { return page.TimeValue(p.CreatedAt) }},
		{Name: "prompt_type", Column: "p.prompt_type", Kind: page.Text, Value: func(p Prompt) string { return p.PromptType }},
		{Name: "scope", Column: "p.scope", Kind: page.Text, Value: func(p Prompt) string { return p.Scope }},
	},
	Default: "name",
	ID:      page.Field[Prompt]{Name: "id", Column: "p.id::text", Kind: page.Text, Value: func(p Prompt) string { return p.ID }},
}

// VersionPageSpec is how the versions of a prompt are ordered and paged: the newest first, ended by the id.
var VersionPageSpec = page.Spec[Version]{
	Fields: []page.Field[Version]{
		{Name: "version", Column: "v.version", Kind: page.Int, Value: func(v Version) string { return page.IntValue(int(v.Version)) }},
	},
	Default: "version desc",
	ID:      page.Field[Version]{Name: "id", Column: "v.id::text", Kind: page.Text, Value: func(v Version) string { return v.ID }},
}

// ListParams filters and pages the list of prompts. Page comes from page.Begin with PageSpec.
type ListParams struct {
	// Query matches the name or the description, ignoring case.
	Query      string
	Scope      string
	PromptType string
	Page       page.Query[Prompt]
}

// ListResult is one page of prompts, the token of the next one (empty at the end) and how many prompts match.
type ListResult struct {
	Prompts       []Prompt
	NextPageToken string
	Total         int
}

// List returns a page of the prompts the caller can see.
func (s *Service) List(ctx context.Context, actor core.Actor, params ListParams) (ListResult, error) {
	var result ListResult
	if params.Page.IsZero() {
		params.Page = page.First(PageSpec, page.DefaultSize)
	}
	err := core.InTx(ctx, s.pool, actor, core.PermPromptsRead, func(ctx context.Context, tx pgx.Tx) error {
		like := page.Pattern(params.Query)
		const where = ` WHERE ($1 = '%%' OR p.name ILIKE $1 OR COALESCE(p.description, '') ILIKE $1) AND ($2 = '' OR p.scope = $2) AND ($3 = '' OR p.prompt_type = $3)`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM prompts p`+where, like, params.Scope, params.PromptType).Scan(&result.Total); err != nil {
			return fmt.Errorf("count prompts: %w", err)
		}
		after, args := params.Page.After(4)
		rows, err := tx.Query(ctx, selectPrompt+`p.current_version_id`+where+` AND `+after+` ORDER BY `+params.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, params.Page.Fetch()),
			append([]any{like, params.Scope, params.PromptType}, args...)...)
		if err != nil {
			return fmt.Errorf("list prompts: %w", err)
		}
		defer rows.Close()
		var read []Prompt
		for rows.Next() {
			p, err := scanPrompt(rows)
			if err != nil {
				return fmt.Errorf("scan prompt: %w", err)
			}
			read = append(read, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		result.Prompts, result.NextPageToken = params.Page.Next(read)
		if result.Prompts == nil {
			result.Prompts = []Prompt{}
		}
		return nil
	})
	if err != nil {
		return ListResult{}, err
	}
	return result, nil
}

// Get returns a prompt with its current version, or with the given version number.
func (s *Service) Get(ctx context.Context, actor core.Actor, id string, version int32) (Prompt, error) {
	var p Prompt
	err := core.InTx(ctx, s.pool, actor, core.PermPromptsRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if version == 0 {
			p, err = load(ctx, tx, id)
			return err
		}
		if !core.IsUUID(id) {
			return notFound()
		}
		p, err = scanPrompt(tx.QueryRow(ctx, selectPrompt+`(SELECT x.id FROM prompt_versions x WHERE x.prompt_id = p.id AND x.version = $2) WHERE p.id = $1`, id, version))
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound()
		}
		if err != nil {
			return fmt.Errorf("load prompt version: %w", err)
		}
		return nil
	})
	if err != nil {
		return Prompt{}, err
	}
	return p, nil
}

// VersionsResult is one page of the versions of a prompt, the token of the next one (empty at the end) and how many
// versions the prompt has.
type VersionsResult struct {
	Versions      []Version
	NextPageToken string
	Total         int
}

// ListVersions returns a page of the versions of a prompt; the newest come first unless the query orders otherwise.
func (s *Service) ListVersions(ctx context.Context, actor core.Actor, id string, query page.Query[Version]) (VersionsResult, error) {
	out := VersionsResult{Versions: []Version{}}
	err := core.InTx(ctx, s.pool, actor, core.PermPromptsRead, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := load(ctx, tx, id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM prompt_versions WHERE prompt_id = $1`, id).Scan(&out.Total); err != nil {
			return fmt.Errorf("count prompt versions: %w", err)
		}
		after, args := query.After(2)
		rows, err := tx.Query(ctx, `
			SELECT v.id::text, v.prompt_id::text, v.version, v.id = p.current_version_id, v.content, v.args, v.messages, v.output_mode,
			       v.output_schema, v.output_enum_values, v.output_examples, v.output_strict, v.created_at, COALESCE(v.created_by::text, '')
			FROM prompt_versions v JOIN prompts p ON p.id = v.prompt_id AND p.account_id = v.account_id
			WHERE v.prompt_id = $1 AND `+after+` ORDER BY `+query.OrderBy()+fmt.Sprintf(` LIMIT %d`, query.Fetch()), append([]any{id}, args...)...)
		if err != nil {
			return fmt.Errorf("list prompt versions: %w", err)
		}
		defer rows.Close()
		var read []Version
		for rows.Next() {
			var (
				v                              Version
				args, message, schema, samples []byte
			)
			if err := rows.Scan(&v.ID, &v.PromptID, &v.Version, &v.IsCurrent, &v.Content, &args, &message, &v.Mode,
				&schema, &v.OutputEnumValues, &samples, &v.OutputStrict, &v.CreatedAt, &v.CreatedBy); err != nil {
				return fmt.Errorf("scan prompt version: %w", err)
			}
			if err := json.Unmarshal(args, &v.Args); err != nil {
				return fmt.Errorf("decode version args: %w", err)
			}
			for _, field := range []struct {
				name string
				raw  []byte
				into any
			}{{"messages", message, &v.Messages}, {"output schema", schema, &v.OutputSchema}, {"output examples", samples, &v.OutputExamples}} {
				if len(field.raw) == 0 {
					continue
				}
				if err := json.Unmarshal(field.raw, field.into); err != nil {
					return fmt.Errorf("decode version %s: %w", field.name, err)
				}
			}
			read = append(read, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.Versions, out.NextPageToken = query.Next(read)
		if out.Versions == nil {
			out.Versions = []Version{}
		}
		return nil
	})
	if err != nil {
		return VersionsResult{}, err
	}
	return out, nil
}

// Create stores a prompt with its first version.
func (s *Service) Create(ctx context.Context, actor core.Actor, in Spec) (Saved, error) {
	if err := core.CheckNameIsNoID(in.Name); err != nil {
		return Saved{}, err
	}
	spec := in.normalize()
	warnings, err := spec.checkContract(nil)
	if err != nil {
		return Saved{}, err
	}
	var p Prompt
	err = core.InTx(ctx, s.pool, actor, core.PermPromptsManage, func(ctx context.Context, tx pgx.Tx) error {
		id, err := insert(ctx, tx, actor, spec)
		if err != nil {
			return err
		}
		if p, err = load(ctx, tx, id); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "prompt.created", map[string]any{"promptId": id, "version": p.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "prompt.create", "prompt", id, map[string]any{"name": spec.Name, "scope": spec.Scope, "type": spec.PromptType, "version": p.Version})
	})
	if err != nil {
		return Saved{}, err
	}
	return Saved{Prompt: p, Warnings: warnings}, nil
}

// insert stores a prompt row and its version 1, and returns the prompt id.
func insert(ctx context.Context, tx pgx.Tx, actor core.Actor, spec Spec) (string, error) {
	features, err := jsonValue(spec.Features)
	if err != nil {
		return "", err
	}
	owner := (*string)(nil)
	if spec.Scope == "personal" {
		owner = &actor.UserID
	}
	id := uuid.NewString()
	_, err = tx.Exec(ctx, `
		INSERT INTO prompts (id, account_id, name, description, prompt_type, features, scope, owner_user_id, created_by, updated_by)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6::jsonb, $7, $8, $9, $9)`,
		id, actor.AccountID, spec.Name, spec.Description, spec.PromptType, features, spec.Scope, owner, actor.UserID)
	if err != nil {
		return "", nameTaken(fmt.Errorf("insert prompt: %w", err))
	}
	if err := insertVersion(ctx, tx, actor, id, 1, spec); err != nil {
		return "", nameTaken(err)
	}
	return id, nil
}

// insertVersion stores a version. The database makes it the current one and moves the prompt's version number.
func insertVersion(ctx context.Context, tx pgx.Tx, actor core.Actor, promptID string, version int32, spec Spec) error {
	args, err := jsonValue(spec.Args)
	if err != nil {
		return err
	}
	messages, err := jsonValue(spec.Messages)
	if err != nil {
		return err
	}
	schema, err := jsonValue(spec.OutputSchema)
	if err != nil {
		return err
	}
	examples, err := jsonValue(spec.OutputExamples)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO prompt_versions (id, account_id, prompt_id, version, content, args, messages, output_mode, output_schema,
		                             output_enum_values, output_examples, output_strict, created_by)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9::jsonb, $10, $11::jsonb, $12, $13)`,
		uuid.NewString(), actor.AccountID, promptID, version, spec.Content, args, messages, spec.OutputMode, schema,
		spec.OutputEnumValues, examples, *spec.OutputStrict, actor.UserID); err != nil {
		return fmt.Errorf("insert prompt version: %w", err)
	}
	return nil
}

// Update changes a prompt, if it is still at the version the caller built the change on (ExpectVersion) or Force is
// given. A change of what a version holds (the template, its arguments, the messages, the output contract) stores the
// next version; a change of the name, the description, the type, the feature flags or the scope alone is saved without
// one and does not move the version, as a rename of a model does not; a spec that states what is stored already stores
// nothing (and writes no audit or outbox event), so a retry is safe.
func (s *Service) Update(ctx context.Context, actor core.Actor, id string, in Spec, opts ...Option) (Saved, error) {
	if err := core.CheckNameIsNoID(in.Name); err != nil {
		return Saved{}, err
	}
	o := optionsOf(opts)
	var saved Saved
	err := core.InTx(ctx, s.pool, actor, core.PermPromptsManage, func(ctx context.Context, tx pgx.Tx) error {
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
		// A personality keeps its type; a type that is not named is the stored one.
		spec := in
		if spec.PromptType == "" {
			spec.PromptType = stored.PromptType
		}
		if stored.PromptType == "personality" && spec.PromptType != "personality" {
			return core.Errorf(core.ErrInvalid, "a personality prompt keeps its type")
		}
		if spec.Scope == "" {
			spec.Scope = stored.Scope
		}
		spec = spec.normalize()
		strict := stored.OutputStrict
		var schema any
		if stored.OutputSchema != nil {
			schema = stored.OutputSchema
		}
		warnings, err := spec.checkContract(&promptcontract.Previous{Mode: stored.OutputMode, Schema: schema, Strict: &strict})
		if err != nil {
			return err
		}
		storedSpec := stored.Spec()
		versionSame := spec.versionFingerprint() == storedSpec.versionFingerprint()
		if versionSame && spec.rowFingerprint() == storedSpec.rowFingerprint() {
			saved = Saved{Prompt: stored, Warnings: warnings}
			return nil
		}
		features, err := jsonValue(spec.Features)
		if err != nil {
			return err
		}
		owner := (*string)(nil)
		if spec.Scope == "personal" {
			owner = &actor.UserID
		}
		if _, err := tx.Exec(ctx, `
			UPDATE prompts SET name = $2, description = NULLIF($3, ''), prompt_type = $4, features = $5::jsonb, scope = $6,
			                   owner_user_id = $7, updated_at = now(), updated_by = $8
			WHERE id = $1`, id, spec.Name, spec.Description, spec.PromptType, features, spec.Scope, owner, actor.UserID); err != nil {
			return nameTaken(fmt.Errorf("update prompt: %w", err))
		}
		// Only a change of what a version holds makes a new version, on top of the current one (a forced update builds
		// on the current version, not on the one the caller saw); the database moves the pointer and the number. The
		// name, the description, the type, the feature flags and the scope are saved without one.
		if !versionSame {
			if err := insertVersion(ctx, tx, actor, id, version+1, spec); err != nil {
				return err
			}
		}
		updated, err := load(ctx, tx, id)
		if err != nil {
			return err
		}
		saved = Saved{Prompt: updated, Warnings: warnings}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "prompt.updated", map[string]any{"promptId": id, "version": updated.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "prompt.update", "prompt", id, map[string]any{"name": spec.Name, "scope": spec.Scope, "version": updated.Version, "newVersion": !versionSame})
	})
	if err != nil {
		return Saved{}, err
	}
	return saved, nil
}

// Duplicate copies the current version of a prompt under the next free name ("name-2"). The whole version is
// copied: arguments, messages, features and the output contract. The copy is the caller's: a team prompt is copied
// to a team prompt, a personal one to a personal one of the caller (who is its owner, or could not see it).
func (s *Service) Duplicate(ctx context.Context, actor core.Actor, id string) (Prompt, error) {
	// Names are unique in the account (#227). A name taken at the same moment, or by a personal prompt of another member
	// that the caller cannot see, is retried with the names found taken added to the list; after maxDuplicateAttempts
	// the copy is refused with ErrNameTaken.
	var (
		copied Prompt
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

func (s *Service) duplicateOnce(ctx context.Context, actor core.Actor, id string, tried map[string]bool) (Prompt, string, error) {
	var (
		copied Prompt
		taken  string
	)
	err := core.InTx(ctx, s.pool, actor, core.PermPromptsManage, func(ctx context.Context, tx pgx.Tx) error {
		stored, err := load(ctx, tx, id)
		if err != nil {
			return err
		}
		// Copies made at the same moment take their names one after the other: the lock, on every prompt name of the account,
		// is held to the commit, so the next copy reads the name this one took. The list holds the names the caller can
		// see; a personal prompt of another member is found by the unique index and retried by Duplicate.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, actor.AccountID+":prompt-names"); err != nil {
			return fmt.Errorf("lock the prompt names for a copy: %w", err)
		}
		rows, err := tx.Query(ctx, `SELECT name FROM prompts`)
		if err != nil {
			return fmt.Errorf("list prompt names: %w", err)
		}
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return fmt.Errorf("scan prompt name: %w", err)
			}
			names = append(names, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate prompt names: %w", err)
		}
		spec := stored.Spec()
		for name := range tried {
			names = append(names, name)
		}
		spec.Name = entityname.Duplicate(stored.Name, names, maxNameLength)
		newID, err := insert(ctx, tx, actor, spec)
		if errors.Is(err, ErrNameTaken) {
			taken = spec.Name
		}
		if err != nil {
			return err
		}
		if copied, err = load(ctx, tx, newID); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "prompt.created", map[string]any{"promptId": newID, "version": copied.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "prompt.duplicate", "prompt", newID, map[string]any{"name": copied.Name, "from": id, "version": copied.Version})
	})
	if err != nil {
		return Prompt{}, taken, err
	}
	return copied, "", nil
}

// Delete removes a prompt and all its versions, if it is still at the version the caller decided on (ExpectVersion) or
// Force is given. It is refused while an agent version pins one of the versions.
func (s *Service) Delete(ctx context.Context, actor core.Actor, id string, opts ...Option) error {
	o := optionsOf(opts)
	return core.InTx(ctx, s.pool, actor, core.PermPromptsManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		p, err := load(ctx, tx, id)
		if err != nil {
			return err
		}
		// The versions of a prompt are immutable and go only with the prompt: the guard on them looks for this setting.
		// What an agent version pins fails on its RESTRICT key, whatever the setting says.
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.deleting_prompt', $1, true)`, id); err != nil {
			return fmt.Errorf("mark the prompt as being deleted: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM prompt_versions WHERE prompt_id = $1`, id); err != nil {
			if core.IsForeignKeyViolation(err) {
				return core.Errorf(core.ErrFailedPrecondition, "an agent release uses this prompt: remove it from the agent first")
			}
			return fmt.Errorf("delete prompt versions: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM prompts WHERE id = $1`, id); err != nil {
			return fmt.Errorf("delete prompt: %w", err)
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "prompt.deleted", map[string]any{"promptId": id}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "prompt.delete", "prompt", id, map[string]any{"name": p.Name, "scope": p.Scope, "version": p.Version})
	})
}
