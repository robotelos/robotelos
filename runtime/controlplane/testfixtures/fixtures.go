// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package testfixtures stores the simulated personas and users used by the test UI.
package testfixtures

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/core/page"
)

type Persona struct {
	ID, Name, Description, Scope, OwnerUserID      string
	Language, Tone, KnowledgeLevel, EmotionalState string
	BehaviorModifiers                              []string
	TTSVoice, SpokenLanguage                       string
	Traits                                         []string
	Speech                                         PersonaSpeech
	Version                                        int32
	CreatedAt, UpdatedAt                           time.Time
}

type PersonaSpec struct {
	Name, Description, Scope, Language, Tone, KnowledgeLevel, EmotionalState string
	BehaviorModifiers                                                        []string
	TTSVoice, SpokenLanguage                                                 string
	Traits                                                                   []string
	Speech                                                                   PersonaSpeech
}

// PersonaSpeech says how a persona speaks. It is the jsonb column speech; a zero field is unset and not stored.
type PersonaSpeech struct {
	Style           string   `json:"style,omitempty"`
	Fillers         []string `json:"fillers,omitempty"`
	SelfCorrections []string `json:"self_corrections,omitempty"`
	PauseMS         int32    `json:"pause_ms,omitempty"`
	Rate            float64  `json:"rate,omitempty"`
}

type MockUser struct {
	ID, Name, Description, UserID, ActorKind, Scope, OwnerUserID, LinkedAuthUserID string
	Version                                                                        int32
	CreatedAt, UpdatedAt                                                           time.Time
}

type MockUserSpec struct{ Name, Description, UserID, ActorKind, Scope, LinkedAuthUserID string }

type Service struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	return &Service{pool: pool}, nil
}

type Option func(*core.VersionCheck)

func ExpectVersion(v int32) Option {
	return func(c *core.VersionCheck) { n := int64(v); c.Expected = &n }
}

func Force() Option { return func(c *core.VersionCheck) { c.Force = true } }
func versionCheck(opts []Option) core.VersionCheck {
	var c core.VersionCheck
	for _, o := range opts {
		o(&c)
	}
	return c
}

var PersonaPageSpec = page.Spec[Persona]{
	Fields: []page.Field[Persona]{
		{Name: "name", Column: "p.name", Kind: page.Text, Value: func(p Persona) string { return p.Name }},
		{Name: "updated_at", Column: "p.updated_at", Kind: page.Time, Value: func(p Persona) string { return page.TimeValue(p.UpdatedAt) }},
		{Name: "created_at", Column: "p.created_at", Kind: page.Time, Value: func(p Persona) string { return page.TimeValue(p.CreatedAt) }},
		{Name: "tone", Column: "p.tone", Kind: page.Text, Value: func(p Persona) string { return p.Tone }},
		{Name: "scope", Column: "p.scope", Kind: page.Text, Value: func(p Persona) string { return p.Scope }},
	}, Default: "name", ID: page.Field[Persona]{Name: "id", Column: "p.id::text", Kind: page.Text, Value: func(p Persona) string { return p.ID }},
}

var MockUserPageSpec = page.Spec[MockUser]{
	Fields: []page.Field[MockUser]{
		{Name: "name", Column: "u.name", Kind: page.Text, Value: func(u MockUser) string { return u.Name }},
		{Name: "updated_at", Column: "u.updated_at", Kind: page.Time, Value: func(u MockUser) string { return page.TimeValue(u.UpdatedAt) }},
		{Name: "created_at", Column: "u.created_at", Kind: page.Time, Value: func(u MockUser) string { return page.TimeValue(u.CreatedAt) }},
		{Name: "user_id", Column: "u.user_id", Kind: page.Text, Value: func(u MockUser) string { return u.UserID }},
		{Name: "scope", Column: "u.scope", Kind: page.Text, Value: func(u MockUser) string { return u.Scope }},
	}, Default: "name", ID: page.Field[MockUser]{Name: "id", Column: "u.id::text", Kind: page.Text, Value: func(u MockUser) string { return u.ID }},
}

type PersonaListParams struct {
	Query, Tone, KnowledgeLevel, EmotionalState, BehaviorModifier, Scope string
	Page                                                                 page.Query[Persona]
}
type PersonaListResult struct {
	Personas      []Persona
	NextPageToken string
	Total         int
}
type MockUserListParams struct {
	Query, Scope string
	Page         page.Query[MockUser]
}
type MockUserListResult struct {
	MockUsers     []MockUser
	NextPageToken string
	Total         int
}

const (
	personaCols  = `id::text,name,COALESCE(description,''),scope,COALESCE(owner_user_id::text,''),language,tone,knowledge_level,emotional_state,behavior_modifiers,COALESCE(tts_voice,''),COALESCE(spoken_language,''),traits,speech,version,created_at,updated_at`
	mockUserCols = `id::text,name,COALESCE(description,''),user_id,actor_kind,scope,COALESCE(owner_user_id::text,''),COALESCE(linked_auth_user_id::text,''),version,created_at,updated_at`
)

func scanPersona(row pgx.Row) (Persona, error) {
	var p Persona
	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.Scope, &p.OwnerUserID, &p.Language, &p.Tone, &p.KnowledgeLevel, &p.EmotionalState, &p.BehaviorModifiers, &p.TTSVoice, &p.SpokenLanguage, &p.Traits, &p.Speech, &p.Version, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func scanMockUser(row pgx.Row) (MockUser, error) {
	var u MockUser
	err := row.Scan(&u.ID, &u.Name, &u.Description, &u.UserID, &u.ActorKind, &u.Scope, &u.OwnerUserID, &u.LinkedAuthUserID, &u.Version, &u.CreatedAt, &u.UpdatedAt)
	return u, err
}

func (s *Service) ListPersonas(ctx context.Context, actor core.Actor, q PersonaListParams) (out PersonaListResult, err error) {
	if q.Page.IsZero() {
		q.Page = page.First(PersonaPageSpec, page.DefaultSize)
	}
	err = core.InTx(ctx, s.pool, actor, core.PermPersonasRead, func(ctx context.Context, tx pgx.Tx) error {
		like := page.Pattern(q.Query)
		where := ` WHERE ($1='%%' OR p.name ILIKE $1 OR COALESCE(p.description,'') ILIKE $1) AND ($2='' OR p.tone=$2) AND ($3='' OR p.knowledge_level=$3) AND ($4='' OR p.emotional_state=$4) AND ($5='' OR $5=ANY(p.behavior_modifiers)) AND ($6='' OR p.scope=$6)`
		if e := tx.QueryRow(ctx, `SELECT count(*) FROM personas p`+where, like, q.Tone, q.KnowledgeLevel, q.EmotionalState, q.BehaviorModifier, q.Scope).Scan(&out.Total); e != nil {
			return fmt.Errorf("count personas: %w", e)
		}
		after, args := q.Page.After(7)
		rows, e := tx.Query(ctx, `SELECT `+personaCols+` FROM personas p`+where+` AND `+after+` ORDER BY `+q.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, q.Page.Fetch()), append([]any{like, q.Tone, q.KnowledgeLevel, q.EmotionalState, q.BehaviorModifier, q.Scope}, args...)...)
		if e != nil {
			return fmt.Errorf("list personas: %w", e)
		}
		defer rows.Close()
		var all []Persona
		for rows.Next() {
			p, e := scanPersona(rows)
			if e != nil {
				return e
			}
			all = append(all, p)
		}
		if e := rows.Err(); e != nil {
			return e
		}
		out.Personas, out.NextPageToken = q.Page.Next(all)
		if out.Personas == nil {
			out.Personas = []Persona{}
		}
		return nil
	})
	return out, err
}

func (s *Service) GetPersona(ctx context.Context, actor core.Actor, id string) (p Persona, err error) {
	err = core.InTx(ctx, s.pool, actor, core.PermPersonasRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		p, e = loadPersona(ctx, tx, actor.AccountID, id)
		return e
	})
	return
}

func loadPersona(ctx context.Context, tx pgx.Tx, account, id string) (Persona, error) {
	if !core.IsUUID(id) {
		return Persona{}, core.Errorf(core.ErrNotFound, "persona not found")
	}
	p, e := scanPersona(tx.QueryRow(ctx, `SELECT `+personaCols+` FROM personas WHERE account_id=$1 AND id=$2`, account, id))
	if errors.Is(e, pgx.ErrNoRows) {
		return Persona{}, core.Errorf(core.ErrNotFound, "persona not found")
	}
	if e != nil {
		return Persona{}, fmt.Errorf("load persona: %w", e)
	}
	return p, nil
}

func (s *Service) CreatePersona(ctx context.Context, actor core.Actor, spec PersonaSpec) (p Persona, err error) {
	spec = normalizePersona(spec)
	if err = validatePersona(spec); err != nil {
		return
	}
	err = core.InTx(ctx, s.pool, actor, core.PermPersonasManage, func(ctx context.Context, tx pgx.Tx) error {
		owner := scopeOwner(actor, spec.Scope)
		var e error
		p, e = scanPersona(tx.QueryRow(ctx, `INSERT INTO personas(account_id,scope,owner_user_id,name,description,language,tone,knowledge_level,emotional_state,behavior_modifiers,tts_voice,spoken_language,created_by,updated_by,traits,speech) VALUES($1,$2,$3,$4,NULLIF($5,''),$6,$7,$8,$9,$10,NULLIF($11,''),NULLIF($12,''),$13,$13,$14,$15) RETURNING `+personaCols, actor.AccountID, spec.Scope, owner, spec.Name, spec.Description, spec.Language, spec.Tone, spec.KnowledgeLevel, spec.EmotionalState, spec.BehaviorModifiers, spec.TTSVoice, spec.SpokenLanguage, actor.UserID, spec.Traits, spec.Speech))
		if e != nil {
			return fixtureWriteError(e, "persona")
		}
		return record(ctx, tx, actor, "persona.create", "persona", p.ID, map[string]any{"name": p.Name, "scope": p.Scope})
	})
	return
}

// UpdatePersona replaces the persona with spec; only an empty scope or language keeps the stored value. The scope is
// fixed when the persona is created: a spec that names another one is refused, with force too, and nothing is written;
// to move a persona, delete it and create it again. Saving what is already stored changes nothing, writes no audit
// record and ignores the expected version, so a retry is safe.
func (s *Service) UpdatePersona(ctx context.Context, actor core.Actor, id string, spec PersonaSpec, opts ...Option) (p Persona, err error) {
	check := versionCheck(opts)
	err = core.InTx(ctx, s.pool, actor, core.PermPersonasManage, func(ctx context.Context, tx pgx.Tx) error {
		current, e := lockVersion(ctx, tx, "personas", actor.AccountID, id)
		if e != nil {
			return e
		}
		stored, e := loadPersona(ctx, tx, actor.AccountID, id)
		if e != nil {
			return e
		}
		next := spec // InTx may run this again, so the caller's spec stays as it came
		if next.Scope == "" {
			next.Scope = stored.Scope
		}
		if next.Scope != stored.Scope {
			return core.Errorf(core.ErrInvalid, "the scope of a persona cannot change: %q is %s, the update says %s; delete it and create it again to move it", stored.Name, stored.Scope, next.Scope)
		}
		if next.Language == "" {
			next.Language = stored.Language
		}
		next = normalizePersona(next)
		if e := validatePersona(next); e != nil {
			return e
		}
		if samePersona(specOf(stored), next) {
			p = stored
			return nil
		}
		if e := check.Check("persona", int64(current)); e != nil {
			return e
		}
		// The scope and the owner stay as stored.
		p, e = scanPersona(tx.QueryRow(ctx, `UPDATE personas SET name=$3,description=NULLIF($4,''),language=$5,tone=$6,knowledge_level=$7,emotional_state=$8,behavior_modifiers=$9,tts_voice=NULLIF($10,''),spoken_language=NULLIF($11,''),version=version+1,updated_at=now(),updated_by=$12,traits=$13,speech=$14 WHERE account_id=$1 AND id=$2 RETURNING `+personaCols, actor.AccountID, id, next.Name, next.Description, next.Language, next.Tone, next.KnowledgeLevel, next.EmotionalState, next.BehaviorModifiers, next.TTSVoice, next.SpokenLanguage, actor.UserID, next.Traits, next.Speech))
		if e != nil {
			return fixtureWriteError(e, "persona")
		}
		return record(ctx, tx, actor, "persona.update", "persona", p.ID, map[string]any{"name": p.Name, "scope": p.Scope, "version": p.Version, "ownerUserId": p.OwnerUserID})
	})
	return
}

func (s *Service) DeletePersona(ctx context.Context, actor core.Actor, id string, opts ...Option) error {
	return s.delete(ctx, actor, "personas", id, "persona", core.PermPersonasManage, opts...)
}

func (s *Service) ListMockUsers(ctx context.Context, actor core.Actor, q MockUserListParams) (out MockUserListResult, err error) {
	if q.Page.IsZero() {
		q.Page = page.First(MockUserPageSpec, page.DefaultSize)
	}
	err = core.InTx(ctx, s.pool, actor, core.PermTestsRead, func(ctx context.Context, tx pgx.Tx) error {
		like := page.Pattern(q.Query)
		where := ` WHERE ($1='%%' OR u.name ILIKE $1 OR u.user_id ILIKE $1 OR COALESCE(u.description,'') ILIKE $1) AND ($2='' OR u.scope=$2)`
		if e := tx.QueryRow(ctx, `SELECT count(*) FROM mock_users u`+where, like, q.Scope).Scan(&out.Total); e != nil {
			return fmt.Errorf("count mock users: %w", e)
		}
		after, args := q.Page.After(3)
		rows, e := tx.Query(ctx, `SELECT `+mockUserCols+` FROM mock_users u`+where+` AND `+after+` ORDER BY `+q.Page.OrderBy()+fmt.Sprintf(` LIMIT %d`, q.Page.Fetch()), append([]any{like, q.Scope}, args...)...)
		if e != nil {
			return fmt.Errorf("list mock users: %w", e)
		}
		defer rows.Close()
		var all []MockUser
		for rows.Next() {
			u, e := scanMockUser(rows)
			if e != nil {
				return e
			}
			all = append(all, u)
		}
		if e := rows.Err(); e != nil {
			return e
		}
		out.MockUsers, out.NextPageToken = q.Page.Next(all)
		if out.MockUsers == nil {
			out.MockUsers = []MockUser{}
		}
		return nil
	})
	return
}

func (s *Service) GetMockUser(ctx context.Context, actor core.Actor, id string) (u MockUser, err error) {
	err = core.InTx(ctx, s.pool, actor, core.PermTestsRead, func(ctx context.Context, tx pgx.Tx) error {
		var e error
		u, e = loadMockUser(ctx, tx, actor.AccountID, id)
		return e
	})
	return
}

func loadMockUser(ctx context.Context, tx pgx.Tx, account, id string) (MockUser, error) {
	if !core.IsUUID(id) {
		return MockUser{}, core.Errorf(core.ErrNotFound, "mock user not found")
	}
	u, e := scanMockUser(tx.QueryRow(ctx, `SELECT `+mockUserCols+` FROM mock_users WHERE account_id=$1 AND id=$2`, account, id))
	if errors.Is(e, pgx.ErrNoRows) {
		return MockUser{}, core.Errorf(core.ErrNotFound, "mock user not found")
	}
	if e != nil {
		return MockUser{}, fmt.Errorf("load mock user: %w", e)
	}
	return u, nil
}

func (s *Service) CreateMockUser(ctx context.Context, actor core.Actor, spec MockUserSpec) (u MockUser, err error) {
	spec = normalizeMockUser(spec)
	if err = validateMockUser(spec); err != nil {
		return
	}
	err = core.InTx(ctx, s.pool, actor, core.PermTestsManage, func(ctx context.Context, tx pgx.Tx) error {
		if e := checkLinkedPrincipal(ctx, tx, actor.AccountID, spec.LinkedAuthUserID); e != nil {
			return e
		}
		owner := scopeOwner(actor, spec.Scope)
		var e error
		u, e = scanMockUser(tx.QueryRow(ctx, `INSERT INTO mock_users(account_id,scope,owner_user_id,name,description,user_id,actor_kind,linked_auth_user_id,created_by,updated_by) VALUES($1,$2,$3,$4,NULLIF($5,''),$6,$7,NULLIF($8,'')::uuid,$9,$9) RETURNING `+mockUserCols, actor.AccountID, spec.Scope, owner, spec.Name, spec.Description, spec.UserID, spec.ActorKind, spec.LinkedAuthUserID, actor.UserID))
		if e != nil {
			return fixtureWriteError(e, "mock user")
		}
		return record(ctx, tx, actor, "mock_user.create", "mock_user", u.ID, map[string]any{"name": u.Name, "scope": u.Scope, "actor_kind": u.ActorKind})
	})
	return
}

// UpdateMockUser replaces the mock user with spec; only an empty scope or actor kind keeps the stored value. Saving
// what is already stored changes nothing, writes no audit record and ignores the expected version, so a retry is safe.
func (s *Service) UpdateMockUser(ctx context.Context, actor core.Actor, id string, spec MockUserSpec, opts ...Option) (u MockUser, err error) {
	check := versionCheck(opts)
	err = core.InTx(ctx, s.pool, actor, core.PermTestsManage, func(ctx context.Context, tx pgx.Tx) error {
		current, e := lockVersion(ctx, tx, "mock_users", actor.AccountID, id)
		if e != nil {
			return e
		}
		stored, e := loadMockUser(ctx, tx, actor.AccountID, id)
		if e != nil {
			return e
		}
		next := spec // InTx may run this again, so the caller's spec stays as it came
		if next.Scope == "" {
			next.Scope = stored.Scope
		}
		if next.ActorKind == "" {
			next.ActorKind = stored.ActorKind
		}
		next = normalizeMockUser(next)
		if e := validateMockUser(next); e != nil {
			return e
		}
		if e := checkLinkedPrincipal(ctx, tx, actor.AccountID, next.LinkedAuthUserID); e != nil {
			return e
		}
		if mockUserSpecOf(stored) == next {
			u = stored
			return nil
		}
		if e := check.Check("mock user", int64(current)); e != nil {
			return e
		}
		owner := scopeOwner(actor, next.Scope)
		u, e = scanMockUser(tx.QueryRow(ctx, `UPDATE mock_users SET scope=$3,owner_user_id=$4,name=$5,description=NULLIF($6,''),user_id=$7,actor_kind=$8,linked_auth_user_id=NULLIF($9,'')::uuid,version=version+1,updated_at=now(),updated_by=$10 WHERE account_id=$1 AND id=$2 RETURNING `+mockUserCols, actor.AccountID, id, next.Scope, owner, next.Name, next.Description, next.UserID, next.ActorKind, next.LinkedAuthUserID, actor.UserID))
		if e != nil {
			return fixtureWriteError(e, "mock user")
		}
		return record(ctx, tx, actor, "mock_user.update", "mock_user", u.ID, map[string]any{"name": u.Name, "scope": u.Scope, "version": u.Version, "previousScope": stored.Scope, "previousOwnerUserId": stored.OwnerUserID})
	})
	return
}

func (s *Service) DeleteMockUser(ctx context.Context, actor core.Actor, id string, opts ...Option) error {
	return s.delete(ctx, actor, "mock_users", id, "mock_user", core.PermTestsManage, opts...)
}

func (s *Service) DuplicatePersona(ctx context.Context, actor core.Actor, id string) (Persona, error) {
	p, e := s.GetPersona(ctx, actor, id)
	if e != nil {
		return Persona{}, e
	}
	for attempt := 1; attempt <= 100; attempt++ {
		copiedSpec := specOf(p)
		copiedSpec.Name = copyName(p.Name, attempt)
		created, err := s.CreatePersona(ctx, actor, copiedSpec)
		if !errors.Is(err, core.ErrConflict) {
			return created, err
		}
	}
	return Persona{}, core.Errorf(core.ErrConflict, "could not find a free name for the duplicate persona")
}

func (s *Service) DuplicateMockUser(ctx context.Context, actor core.Actor, id string) (MockUser, error) {
	u, e := s.GetMockUser(ctx, actor, id)
	if e != nil {
		return MockUser{}, e
	}
	for attempt := 1; attempt <= 100; attempt++ {
		copiedSpec := MockUserSpec{Name: copyName(u.Name, attempt), Description: u.Description, UserID: copyName(u.UserID, attempt), ActorKind: u.ActorKind, Scope: u.Scope}
		created, err := s.CreateMockUser(ctx, actor, copiedSpec)
		if !errors.Is(err, core.ErrConflict) {
			return created, err
		}
	}
	return MockUser{}, core.Errorf(core.ErrConflict, "could not find a free name for the duplicate mock user")
}

func (s *Service) delete(ctx context.Context, actor core.Actor, table, id, resource string, perm core.Permission, opts ...Option) error {
	check := versionCheck(opts)
	return core.InTx(ctx, s.pool, actor, perm, func(ctx context.Context, tx pgx.Tx) error {
		current, e := lockVersion(ctx, tx, table, actor.AccountID, id)
		if e != nil {
			return e
		}
		if e := check.Check(resource, int64(current)); e != nil {
			return e
		}
		detail := map[string]any{"version": current}
		if resource == "persona" {
			stored, loadErr := loadPersona(ctx, tx, actor.AccountID, id)
			if loadErr != nil {
				return loadErr
			}
			detail["scope"], detail["ownerUserId"] = stored.Scope, stored.OwnerUserID
		} else {
			stored, loadErr := loadMockUser(ctx, tx, actor.AccountID, id)
			if loadErr != nil {
				return loadErr
			}
			detail["scope"], detail["ownerUserId"] = stored.Scope, stored.OwnerUserID
		}
		if _, e = tx.Exec(ctx, `DELETE FROM `+table+` WHERE account_id=$1 AND id=$2`, actor.AccountID, id); e != nil {
			return fmt.Errorf("delete %s: %w", resource, e)
		}
		if e := core.Audit(ctx, tx, actor, resource+".delete", resource, id, withPrivateAuditOwners(actor, detail)); e != nil {
			return e
		}
		return core.AppendOutbox(ctx, tx, actor.AccountID, resource+".deleted", map[string]any{"id": id})
	})
}

func lockVersion(ctx context.Context, tx pgx.Tx, table, account, id string) (int32, error) {
	if !core.IsUUID(id) {
		return 0, core.Errorf(core.ErrNotFound, "resource not found")
	}
	var v int32
	e := tx.QueryRow(ctx, `SELECT version FROM `+table+` WHERE account_id=$1 AND id=$2 FOR UPDATE`, account, id).Scan(&v)
	if errors.Is(e, pgx.ErrNoRows) {
		return 0, core.Errorf(core.ErrNotFound, "resource not found")
	}
	if e != nil {
		return 0, fmt.Errorf("lock fixture: %w", e)
	}
	return v, nil
}

func scopeOwner(actor core.Actor, scope string) any {
	if scope == "personal" {
		return actor.UserID
	}
	return nil
}

func record(ctx context.Context, tx pgx.Tx, actor core.Actor, action, resource, id string, detail any) error {
	if e := core.Audit(ctx, tx, actor, action, resource, id, withPrivateAuditOwners(actor, detail)); e != nil {
		return e
	}
	return core.AppendOutbox(ctx, tx, actor.AccountID, action+"d", map[string]any{"id": id, "detail": detail})
}

// withPrivateAuditOwners keeps fixture audit entries private when the resource was personal either before or after a
// scope change. The marker survives deletion, when RLS can no longer consult the resource row.
func withPrivateAuditOwners(actor core.Actor, detail any) any {
	fields, ok := detail.(map[string]any)
	if !ok {
		return detail
	}
	owners := make([]string, 0, 2)
	if fields["scope"] == "personal" {
		owner, _ := fields["ownerUserId"].(string)
		if owner == "" {
			owner = actor.UserID
		}
		owners = append(owners, owner)
	}
	if fields["previousScope"] == "personal" {
		if owner, _ := fields["previousOwnerUserId"].(string); owner != "" {
			owners = append(owners, owner)
		} else {
			owners = append(owners, actor.UserID)
		}
	}
	if len(owners) > 0 {
		fields["privateOwnerUserIds"] = owners
	}
	return fields
}

func fixtureWriteError(err error, what string) error {
	switch core.PgCode(err) {
	case "23505":
		return core.Errorf(core.ErrConflict, "a %s with that name or identity already exists", what)
	case "23514", "22P02":
		return core.Errorf(core.ErrInvalid, "the %s does not satisfy the resource rules", what)
	}
	return fmt.Errorf("save %s: %w", what, err)
}

func checkLinkedPrincipal(ctx context.Context, tx pgx.Tx, account, user string) error {
	if user == "" {
		return nil
	}
	if !core.IsUUID(user) {
		return core.Errorf(core.ErrInvalid, "linked_auth_user_id must be a UUID")
	}
	var exists bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM accounts_memberships WHERE account_id=$1 AND user_id=$2)`, account, user).Scan(&exists)
	if e != nil {
		return fmt.Errorf("validate linked principal: %w", e)
	}
	if !exists {
		return core.Errorf(core.ErrInvalid, "linked_auth_user_id must identify a member of this account")
	}
	return nil
}

func validatePersona(p PersonaSpec) error {
	if strings.TrimSpace(p.Name) == "" || utf8.RuneCountInString(p.Name) > 120 {
		return core.Errorf(core.ErrInvalid, "persona name must contain 1 to 120 characters")
	}
	if err := core.CheckNameIsNoID(p.Name); err != nil {
		return err
	}
	if utf8.RuneCountInString(p.Description) > 2000 || utf8.RuneCountInString(p.TTSVoice) > 200 || utf8.RuneCountInString(p.SpokenLanguage) > 64 {
		return core.Errorf(core.ErrInvalid, "persona description or voice metadata is too long")
	}
	if p.Scope != "team" && p.Scope != "personal" {
		return core.Errorf(core.ErrInvalid, "persona scope must be team or personal")
	}
	if !oneOf(p.Language, "English", "German") {
		return core.Errorf(core.ErrInvalid, "persona language must be English or German")
	}
	if !oneOf(p.Tone, "", "Aggressive", "Professional", "Polite", "Direct") {
		return core.Errorf(core.ErrInvalid, "persona tone is invalid")
	}
	if !oneOf(p.KnowledgeLevel, "", "Beginner", "Intermediate", "Expert") {
		return core.Errorf(core.ErrInvalid, "persona knowledge level is invalid")
	}
	if !oneOf(p.EmotionalState, "", "Frustrated", "Neutral", "Confused", "Impatient") {
		return core.Errorf(core.ErrInvalid, "persona emotional state is invalid")
	}
	if utf8.RuneCountInString(p.Speech.Style) > 64 {
		return core.Errorf(core.ErrInvalid, "persona speech style is too long")
	}
	if p.Speech.PauseMS < 0 || p.Speech.PauseMS > 10000 {
		return core.Errorf(core.ErrInvalid, "persona speech pause_ms must be 0 to 10000")
	}
	if !(p.Speech.Rate >= 0 && p.Speech.Rate <= 1) { // negated, so that NaN is refused
		return core.Errorf(core.ErrInvalid, "persona speech rate must be 0 to 1")
	}
	for _, list := range []struct {
		name  string
		items []string
	}{
		{"behavior modifiers", p.BehaviorModifiers},
		{"traits", p.Traits},
		{"speech fillers", p.Speech.Fillers},
		{"speech self-corrections", p.Speech.SelfCorrections},
	} {
		if len(list.items) > 64 {
			return core.Errorf(core.ErrInvalid, "persona has too many %s", list.name)
		}
		for _, item := range list.items {
			if utf8.RuneCountInString(item) > 200 {
				return core.Errorf(core.ErrInvalid, "an item of the persona %s is too long", list.name)
			}
		}
	}
	return nil
}

// specOf returns the content of a stored persona.
func specOf(p Persona) PersonaSpec {
	return PersonaSpec{Name: p.Name, Description: p.Description, Scope: p.Scope, Language: p.Language, Tone: p.Tone, KnowledgeLevel: p.KnowledgeLevel, EmotionalState: p.EmotionalState, BehaviorModifiers: p.BehaviorModifiers, TTSVoice: p.TTSVoice, SpokenLanguage: p.SpokenLanguage, Traits: p.Traits, Speech: p.Speech}
}

// samePersona compares two specs after normalizing what the database does not tell apart: no list and an empty list.
func samePersona(a, b PersonaSpec) bool {
	norm := func(s PersonaSpec) PersonaSpec {
		for _, list := range []*[]string{&s.BehaviorModifiers, &s.Traits, &s.Speech.Fillers, &s.Speech.SelfCorrections} {
			if len(*list) == 0 {
				*list = nil
			}
		}
		return s
	}
	return reflect.DeepEqual(norm(a), norm(b))
}

func normalizePersona(p PersonaSpec) PersonaSpec {
	if p.Scope == "" {
		p.Scope = "team"
	}
	if p.Language == "" {
		p.Language = "English"
	}
	if p.BehaviorModifiers == nil {
		p.BehaviorModifiers = []string{}
	}
	if p.Traits == nil {
		p.Traits = []string{}
	}
	return p
}

func validateMockUser(u MockUserSpec) error {
	if strings.TrimSpace(u.Name) == "" || utf8.RuneCountInString(u.Name) > 120 {
		return core.Errorf(core.ErrInvalid, "mock user name must contain 1 to 120 characters")
	}
	if strings.TrimSpace(u.UserID) == "" || utf8.RuneCountInString(u.UserID) > 256 {
		return core.Errorf(core.ErrInvalid, "mock user ID must contain 1 to 256 characters")
	}
	if utf8.RuneCountInString(u.Description) > 2000 {
		return core.Errorf(core.ErrInvalid, "mock user description is too long")
	}
	if u.Scope != "team" && u.Scope != "personal" {
		return core.Errorf(core.ErrInvalid, "mock user scope must be team or personal")
	}
	if u.ActorKind != "account_member" && u.ActorKind != "customer" {
		return core.Errorf(core.ErrInvalid, "mock user actor_kind must be account_member or customer")
	}
	return nil
}

func oneOf(value string, allowed ...string) bool {
	return slices.Contains(allowed, value)
}

func normalizeMockUser(u MockUserSpec) MockUserSpec {
	if u.Scope == "" {
		u.Scope = "team"
	}
	if u.ActorKind == "" {
		u.ActorKind = "account_member"
	}
	u.LinkedAuthUserID = strings.ToLower(u.LinkedAuthUserID) // the database returns uuid::text, which is lower case
	return u
}

// mockUserSpecOf returns the content of a stored mock user.
func mockUserSpecOf(u MockUser) MockUserSpec {
	return MockUserSpec{Name: u.Name, Description: u.Description, UserID: u.UserID, ActorKind: u.ActorKind, Scope: u.Scope, LinkedAuthUserID: u.LinkedAuthUserID}
}

func copyName(s string, attempt int) string {
	suffix := "-copy"
	if attempt > 1 {
		suffix = fmt.Sprintf("-copy-%d", attempt)
	}
	limit := 120 - utf8.RuneCountInString(suffix)
	runes := []rune(s)
	if len(runes) > limit {
		s = string(runes[:limit])
	}
	return s + suffix
}
