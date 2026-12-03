// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
)

// Credentials is what the service asks of the secret store: whether a value exists, and to remove it with its
// model. It never reads a value. secretstore.Store satisfies it.
type Credentials interface {
	Has(ctx context.Context, accountID, ref string) (bool, error)
	Delete(ctx context.Context, accountID, ref string) error
}

// Service stores models over the restricted application database role. core.InTx checks the caller's membership and
// permission first, for a clear error, and row level security repeats the account and the permission underneath.
type Service struct {
	pool  *pgxpool.Pool
	creds Credentials
}

// New constructs the service. creds may be nil where no secret store is configured: no model then has a credential.
func New(pool *pgxpool.Pool, creds Credentials) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &Service{pool: pool, creds: creds}, nil
}

// Option changes how a change treats a model that has moved on.
type Option func(*options)

// options is the lock of core.VersionCheck: one rule for every resource changed in place.
type options struct{ core.VersionCheck }

// ExpectVersion states the version of the model the change was built on (Model.Version). Without it, and without
// Force, a caller inside the service changes the model as it is now; the API requires one or the other.
func ExpectVersion(version int32) Option {
	return func(o *options) { v := int64(version); o.Expected = &v }
}

// Force stores the change on top of the model as it is now, whatever version it was built on. It is the answer of a
// user who has seen a VERSION_CONFLICT and chooses to overwrite; it is never the default.
func Force() Option { return func(o *options) { o.Force = true } }

func optionsOf(opts []Option) options {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// check refuses a change built on a version the model has left.
func (o options) check(current int32) error { return o.Check("model", int64(current)) }

const selectModel = `
	SELECT m.id::text, m.name, m.model_type, v.provider, v.provider_model_id, v.auth_strategy, v.auth_config, m.labels,
	       m.is_active, v.context_window, v.max_output_tokens, v.capabilities,
	       m.version, v.id::text, COALESCE(v.secret_ref, ''), m.created_at, m.updated_at
	FROM ai_models m JOIN ai_model_versions v ON v.id = m.current_version_id AND v.account_id = m.account_id`

func scanModel(row pgx.Row) (Model, error) {
	var (
		m              Model
		cfg, labelsRaw []byte
	)
	if err := row.Scan(&m.ID, &m.Name, &m.ModelType, &m.Provider, &m.ProviderModelID, &m.AuthStrategy, &cfg, &labelsRaw,
		&m.IsActive, &m.ContextWindow, &m.MaxOutputTokens, &m.Capabilities,
		&m.Version, &m.VersionID, &m.SecretRef, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return Model{}, err
	}
	if err := json.Unmarshal(cfg, &m.AuthConfig); err != nil {
		return Model{}, fmt.Errorf("decode model auth config: %w", err)
	}
	if err := json.Unmarshal(labelsRaw, &m.Labels); err != nil {
		return Model{}, fmt.Errorf("decode model labels: %w", err)
	}
	if m.Capabilities == nil {
		m.Capabilities = []string{}
	}
	return m, nil
}

func (s *Service) load(ctx context.Context, tx pgx.Tx, modelID string) (Model, error) {
	if !core.IsUUID(modelID) {
		return Model{}, core.Errorf(core.ErrNotFound, "model not found")
	}
	m, err := scanModel(tx.QueryRow(ctx, selectModel+` WHERE m.id = $1`, modelID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Model{}, core.Errorf(core.ErrNotFound, "model not found")
	}
	if err != nil {
		return Model{}, fmt.Errorf("load model: %w", err)
	}
	return m, nil
}

// lock takes the row lock of the model in a statement of its own and returns its version. Locking in the joined read
// of the model would, after a wait, re-check the join against the version row seen before the wait, and report the
// model as missing when another writer moved current_version_id meanwhile. So: lock the row, then read it.
func lock(ctx context.Context, tx pgx.Tx, modelID string) (int32, error) {
	if !core.IsUUID(modelID) {
		return 0, core.Errorf(core.ErrNotFound, "model not found")
	}
	var version int32
	err := tx.QueryRow(ctx, `SELECT version FROM ai_models WHERE id = $1 FOR UPDATE`, modelID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, core.Errorf(core.ErrNotFound, "model not found")
	}
	if err != nil {
		return 0, fmt.Errorf("lock model: %w", err)
	}
	return version, nil
}

// withCredentials fills in HasCredential from the secret store, outside the database transaction.
func (s *Service) withCredentials(ctx context.Context, accountID string, ms ...Model) error {
	if s.creds == nil {
		return nil
	}
	for i := range ms {
		if ms[i].SecretRef == "" {
			continue
		}
		has, err := s.creds.Has(ctx, accountID, ms[i].SecretRef)
		if err != nil {
			return fmt.Errorf("look up the credential of model %s: %w", ms[i].ID, err)
		}
		ms[i].HasCredential = has
	}
	return nil
}

// PageSpec is how the list of models is ordered and paged: by name unless the request says otherwise, ended by the id.
var PageSpec = page.Spec[Model]{
	Fields: []page.Field[Model]{
		{Name: "name", Column: "m.name", Kind: page.Text, Value: func(m Model) string { return m.Name }},
		{Name: "provider", Column: "v.provider", Kind: page.Text, Value: func(m Model) string { return m.Provider }},
		{Name: "updated_at", Column: "m.updated_at", Kind: page.Time, Value: func(m Model) string { return page.TimeValue(m.UpdatedAt) }},
		{Name: "created_at", Column: "m.created_at", Kind: page.Time, Value: func(m Model) string { return page.TimeValue(m.CreatedAt) }},
	},
	Default: "name",
	ID:      page.Field[Model]{Name: "id", Column: "m.id::text", Kind: page.Text, Value: func(m Model) string { return m.ID }},
}

// ListParams filters and pages the list of models. Page comes from page.Begin with PageSpec.
type ListParams struct {
	IncludeArchived bool
	// Query matches the name, the provider or the provider's model id, ignoring case.
	Query string
	Page  page.Query[Model]
}

// ListResult is one page of models, the token of the next one (empty at the end) and how many models match.
type ListResult struct {
	Models        []Model
	NextPageToken string
	Total         int
}

// List returns a page of the account's models. Archived models are left out unless IncludeArchived is set.
func (s *Service) List(ctx context.Context, actor core.Actor, params ListParams) (ListResult, error) {
	var out []Model
	var total int
	var token string
	if params.Page.IsZero() {
		params.Page = page.First(PageSpec, page.DefaultSize)
	}
	err := core.InTx(ctx, s.pool, actor, core.PermModelsRead, func(ctx context.Context, tx pgx.Tx) error {
		like := page.Pattern(params.Query)
		const filter = ` WHERE ($1 OR m.is_active) AND ($2 = '%%' OR m.name ILIKE $2 OR v.provider ILIKE $2 OR v.provider_model_id ILIKE $2)`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ai_models m JOIN ai_model_versions v ON v.id = m.current_version_id AND v.account_id = m.account_id`+filter,
			params.IncludeArchived, like).Scan(&total); err != nil {
			return fmt.Errorf("count models: %w", err)
		}
		after, args := params.Page.After(3)
		rows, err := tx.Query(ctx, selectModel+filter+` AND `+after+` ORDER BY `+params.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, params.Page.Fetch()),
			append([]any{params.IncludeArchived, like}, args...)...)
		if err != nil {
			return fmt.Errorf("list models: %w", err)
		}
		defer rows.Close()
		out = nil
		for rows.Next() {
			m, err := scanModel(rows)
			if err != nil {
				return fmt.Errorf("scan model: %w", err)
			}
			out = append(out, m)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out, token = params.Page.Next(out)
		return nil
	})
	if err != nil {
		return ListResult{}, err
	}
	if err := s.withCredentials(ctx, actor.AccountID, out...); err != nil {
		return ListResult{}, err
	}
	return ListResult{Models: out, NextPageToken: token, Total: total}, nil
}

// Get returns one model of the account.
func (s *Service) Get(ctx context.Context, actor core.Actor, modelID string) (Model, error) {
	var m Model
	err := core.InTx(ctx, s.pool, actor, core.PermModelsRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		m, err = s.load(ctx, tx, modelID)
		return err
	})
	if err != nil {
		return Model{}, err
	}
	ms := []Model{m}
	if err := s.withCredentials(ctx, actor.AccountID, ms...); err != nil {
		return Model{}, err
	}
	return ms[0], nil
}

// nameTaken turns what the database refuses a write for into the vocabulary of the control plane: the unique violation
// of a name is a conflict, and a constraint that the protovalidate rules of the API would have caught (a caller inside
// the service does not pass through them) is an invalid argument, not an internal error.
func nameTaken(err error) error {
	switch core.PgCode(err) {
	case "23505":
		return core.Errorf(core.ErrConflict, "a model with this name already exists")
	case "23514":
		return core.Errorf(core.ErrInvalid, "the model does not satisfy the rules of the database")
	}
	return err
}

// Create stores a model with its first version. The version carries the reference of the model's credential; the
// value is written later, at the credential intake.
func (s *Service) Create(ctx context.Context, actor core.Actor, in Spec) (Model, error) {
	var m Model
	err := core.InTx(ctx, s.pool, actor, core.PermModelsManage, func(ctx context.Context, tx pgx.Tx) error {
		spec, err := in.normalize()
		if err != nil {
			return err
		}
		labels, err := jsonText("labels", spec.Labels)
		if err != nil {
			return err
		}
		modelID := uuid.NewString()
		if _, err := tx.Exec(ctx, `INSERT INTO ai_models (id, account_id, name, model_type, labels, created_by, updated_by) VALUES ($1, $2, $3, $4, $5::jsonb, $6, $6)`,
			modelID, actor.AccountID, spec.Name, spec.ModelType, labels, actor.UserID); err != nil {
			return nameTaken(fmt.Errorf("insert model: %w", err))
		}
		if err := insertVersion(ctx, tx, actor, modelID, 1, spec); err != nil {
			return err
		}
		if m, err = s.load(ctx, tx, modelID); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "model.created", map[string]any{"modelId": modelID, "version": m.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "model.create", "model", modelID, map[string]any{"name": spec.Name, "provider": spec.Provider, "version": m.Version})
	})
	if err != nil {
		return Model{}, err
	}
	return s.finish(ctx, actor, m)
}

func (s *Service) finish(ctx context.Context, actor core.Actor, m Model) (Model, error) {
	ms := []Model{m}
	if err := s.withCredentials(ctx, actor.AccountID, ms...); err != nil {
		return Model{}, err
	}
	return ms[0], nil
}

// Update changes a model, if it is still at the version the caller built the change on (ExpectVersion) or Force is
// given. A change of the pinned configuration (provider, provider_model_id, auth, limits, capabilities) is stored as the next
// version; a rename or new labels are not, and neither is a rotation of the credential, which is not a change of the
// model at all. Stating what is stored changes nothing, so a retry is safe.
func (s *Service) Update(ctx context.Context, actor core.Actor, modelID string, in Spec, opts ...Option) (Model, error) {
	o := optionsOf(opts)
	var m Model
	err := core.InTx(ctx, s.pool, actor, core.PermModelsManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, modelID)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		stored, pinned, err := readStored(ctx, tx, modelID)
		if err != nil {
			return err
		}
		// A type that is not named is the stored one, so an update cannot turn an image model into a chat
		// model by leaving the field out; the provider is checked against that type too.
		if in.ModelType == "" {
			in.ModelType = stored.ModelType
		}
		spec, err := in.normalize()
		if err != nil {
			return err
		}
		pinnedSame := pinned.matches(spec)
		if pinnedSame && spec.Name == stored.Name && spec.ModelType == stored.ModelType && maps.Equal(spec.Labels, stored.Labels) {
			m = stored
			return nil
		}
		labels, err := jsonText("labels", spec.Labels)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_models SET name = $2, model_type = $3, labels = $4::jsonb, updated_at = now(), updated_by = $5 WHERE id = $1`,
			modelID, spec.Name, spec.ModelType, labels, actor.UserID); err != nil {
			return nameTaken(fmt.Errorf("update model: %w", err))
		}
		// Only a change of what the version pins makes a new version; the database moves the pointer and the number.
		if !pinnedSame {
			if err := insertVersion(ctx, tx, actor, modelID, version+1, spec); err != nil {
				return err
			}
		}
		if m, err = s.load(ctx, tx, modelID); err != nil {
			return err
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "model.updated", map[string]any{"modelId": modelID, "version": m.Version}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "model.update", "model", modelID, map[string]any{"name": spec.Name, "version": m.Version, "newVersion": !pinnedSame})
	})
	if err != nil {
		return Model{}, err
	}
	return s.finish(ctx, actor, m)
}

// readStored reads the model as the caller last saw it: its name, type and labels and what its current version pins.
func readStored(ctx context.Context, tx pgx.Tx, modelID string) (Model, versionConfig, error) {
	var (
		m              Model
		pinned         versionConfig
		labelsRaw, cfg []byte
	)
	err := tx.QueryRow(ctx, `
		SELECT m.id::text, m.name, m.model_type, m.labels, m.is_active, m.version, v.id::text, COALESCE(v.secret_ref, ''), m.created_at, m.updated_at,
		       v.provider, v.provider_model_id, v.auth_strategy, v.auth_config, v.context_window, v.max_output_tokens, v.capabilities
		FROM ai_models m JOIN ai_model_versions v ON v.id = m.current_version_id AND v.account_id = m.account_id
		WHERE m.id = $1`, modelID).Scan(&m.ID, &m.Name, &m.ModelType, &labelsRaw, &m.IsActive, &m.Version, &m.VersionID, &m.SecretRef, &m.CreatedAt, &m.UpdatedAt,
		&pinned.Provider, &pinned.ProviderModelID, &pinned.AuthStrategy, &cfg, &pinned.ContextWindow, &pinned.MaxOutputTokens, &pinned.Capabilities)
	if errors.Is(err, pgx.ErrNoRows) {
		return Model{}, versionConfig{}, core.Errorf(core.ErrNotFound, "model not found")
	}
	if err != nil {
		return Model{}, versionConfig{}, fmt.Errorf("read current model version: %w", err)
	}
	if err := json.Unmarshal(labelsRaw, &m.Labels); err != nil {
		return Model{}, versionConfig{}, fmt.Errorf("decode model labels: %w", err)
	}
	pinned.AuthConfig = string(cfg)
	m.Provider, m.ProviderModelID, m.AuthStrategy = pinned.Provider, pinned.ProviderModelID, pinned.AuthStrategy
	m.ContextWindow, m.MaxOutputTokens, m.Capabilities = pinned.ContextWindow, pinned.MaxOutputTokens, pinned.Capabilities
	if m.Capabilities == nil {
		m.Capabilities = []string{}
	}
	if err := json.Unmarshal(cfg, &m.AuthConfig); err != nil {
		return Model{}, versionConfig{}, fmt.Errorf("decode model auth config: %w", err)
	}
	return m, pinned, nil
}

// Archive makes the model inactive. Existing versions and references stay.
func (s *Service) Archive(ctx context.Context, actor core.Actor, modelID string, opts ...Option) (Model, error) {
	return s.setActive(ctx, actor, modelID, false, opts)
}

// Unarchive makes an archived model active again.
func (s *Service) Unarchive(ctx context.Context, actor core.Actor, modelID string, opts ...Option) (Model, error) {
	return s.setActive(ctx, actor, modelID, true, opts)
}

func (s *Service) setActive(ctx context.Context, actor core.Actor, modelID string, active bool, opts []Option) (Model, error) {
	o := optionsOf(opts)
	var m Model
	err := core.InTx(ctx, s.pool, actor, core.PermModelsManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, modelID)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		if m, err = s.load(ctx, tx, modelID); err != nil {
			return err
		}
		if m.IsActive == active {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE ai_models SET is_active = $2, updated_at = now(), updated_by = $3 WHERE id = $1`, modelID, active, actor.UserID); err != nil {
			return fmt.Errorf("set model active state: %w", err)
		}
		if m, err = s.load(ctx, tx, modelID); err != nil {
			return err
		}
		event, action := "model.archived", "model.archive"
		if active {
			event, action = "model.unarchived", "model.unarchive"
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, event, map[string]any{"modelId": modelID}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, action, "model", modelID, map[string]any{"name": m.Name, "version": m.Version})
	})
	if err != nil {
		return Model{}, err
	}
	return s.finish(ctx, actor, m)
}

// Delete removes the model, its versions and its credential. It is refused while an agent version pins one of the
// versions (and with it any release built from that agent version): archive the model instead.
func (s *Service) Delete(ctx context.Context, actor core.Actor, modelID string, opts ...Option) error {
	o := optionsOf(opts)
	// The reference is always the model's own, not the current version's: a model moved from api_key to none holds no
	// reference now, but the credential of its earlier versions may still be in the store. Deleting it is idempotent.
	ref := SecretRefOf(modelID)
	err := core.InTx(ctx, s.pool, actor, core.PermModelsManage, func(ctx context.Context, tx pgx.Tx) error {
		version, err := lock(ctx, tx, modelID)
		if err != nil {
			return err
		}
		if err := o.check(version); err != nil {
			return err
		}
		m, err := s.load(ctx, tx, modelID)
		if err != nil {
			return err
		}
		// The versions of a model are immutable and go only with the model: the guard on them looks for this setting.
		// What an agent version pins fails on its RESTRICT key, whatever the setting says.
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.deleting_model', $1, true)`, modelID); err != nil {
			return fmt.Errorf("mark the model as being deleted: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ai_model_versions WHERE ai_model_id = $1`, modelID); err != nil {
			if core.PgCode(err) == "23503" {
				return core.Errorf(core.ErrFailedPrecondition, "an agent release uses this model: archive it instead of deleting it")
			}
			return fmt.Errorf("delete model versions: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ai_models WHERE id = $1`, modelID); err != nil {
			return fmt.Errorf("delete model: %w", err)
		}
		if err := core.AppendOutbox(ctx, tx, actor.AccountID, "model.deleted", map[string]any{"modelId": modelID}); err != nil {
			return err
		}
		return core.Audit(ctx, tx, actor, "model.delete", "model", modelID, map[string]any{"name": m.Name, "version": m.Version})
	})
	if err != nil {
		return err
	}
	if s.creds != nil && ref != "" {
		if err := s.creds.Delete(ctx, actor.AccountID, ref); err != nil {
			return fmt.Errorf("the model was deleted but its credential could not be removed: %w", err)
		}
	}
	return nil
}

func insertVersion(ctx context.Context, tx pgx.Tx, actor core.Actor, modelID string, version int32, spec Spec) error {
	cfg, err := jsonText("auth config", spec.AuthConfig)
	if err != nil {
		return err
	}
	// A model with no credential holds no reference: secret_ref is NULL, which the database requires of auth strategy none.
	var secretRef *string
	if spec.AuthStrategy != AuthStrategyNone {
		ref := SecretRefOf(modelID)
		secretRef = &ref
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO ai_model_versions (id, account_id, ai_model_id, version, provider, provider_model_id, auth_strategy, auth_config,
		                               context_window, max_output_tokens, capabilities, secret_ref, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, $11, $12, $13)`,
		uuid.NewString(), actor.AccountID, modelID, version, spec.Provider, spec.ProviderModelID, spec.AuthStrategy, cfg,
		spec.ContextWindow, spec.MaxOutputTokens, spec.Capabilities, secretRef, actor.UserID)
	if err != nil {
		return fmt.Errorf("insert model version: %w", err)
	}
	return nil
}

// jsonText encodes a value for a jsonb parameter.
func jsonText(field string, v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", core.Errorf(core.ErrInvalid, "%s is not valid JSON", field)
	}
	return string(b), nil
}
