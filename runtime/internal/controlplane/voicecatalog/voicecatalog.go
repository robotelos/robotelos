// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package voicecatalog serves platform voice reference data and administers its curation.
package voicecatalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// Service accesses platform-global voice reference data.
type Service struct {
	appPool     *pgxpool.Pool
	controlPool *pgxpool.Pool
	isAdmin     func(string) bool
	provider    Provider
}

// Admin is checked against the configured platform administrator set on each operation.
type Admin struct{ UserID string }

// Voice is a provider voice and its human curation state.
type Voice struct {
	ID, Provider, ProviderVoiceID, DisplayName string
	Languages                                  []string
	Labels                                     map[string]string
	PreviewURL                                 string
	Curated, Available                         bool
	SyncedAt                                   *time.Time
}

// SyncResult describes a completed provider listing.
type SyncResult struct {
	Provider, Coverage        string
	Seen, Upserted, Withdrawn int
}

// New constructs the catalog over the control database. baseURL is the base URL of the ElevenLabs API ("" is the public one).
func New(appPool, controlPool *pgxpool.Pool, isAdmin func(string) bool, baseURL string) (*Service, error) {
	if appPool == nil || (controlPool != nil && isAdmin == nil) {
		return nil, errors.New("an application database pool and an administrator check for any control pool are required")
	}
	provider, err := NewElevenLabs(baseURL, nil)
	if err != nil {
		return nil, err
	}
	return &Service{appPool: appPool, controlPool: controlPool, isAdmin: isAdmin, provider: provider}, nil
}

// Endpoint is the URL a sync calls, for display. It never holds a credential.
func (s *Service) Endpoint() string { return s.provider.Endpoint() }

// SyncElevenLabs syncs the provider the service was built with.
func (s *Service) SyncElevenLabs(ctx context.Context, a Admin) (SyncResult, error) {
	return s.SyncProvider(ctx, a, s.provider)
}

// SyncProvider fetches the listing of a provider before changing the catalog. A failed or empty listing leaves
// availability and curation untouched, and a failure is returned as a failed precondition whose message an administrator
// can act on. A complete non-empty listing may withdraw the rows it no longer names; a partial one never does.
func (s *Service) SyncProvider(ctx context.Context, a Admin, p Provider) (SyncResult, error) {
	if err := s.requireAdmin(a); err != nil {
		return SyncResult{}, err
	}
	name, coverage := p.Name(), p.Coverage()
	lockConn, err := s.controlPool.Acquire(ctx)
	if err != nil {
		return SyncResult{}, fmt.Errorf("acquire voice sync lock: %w", err)
	}
	if _, err := lockConn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended('robotelos.voice-catalog.' || $1, 0))`, name); err != nil {
		lockConn.Release()
		return SyncResult{}, fmt.Errorf("lock provider sync: %w", pglock.Classify(err))
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, _ = lockConn.Exec(unlockCtx, `SELECT pg_advisory_unlock(hashtextextended('robotelos.voice-catalog.' || $1, 0))`, name)
		lockConn.Release()
	}()
	voices, err := p.ListVoices(ctx)
	if err != nil {
		if failure, ok := errors.AsType[*ProviderError](err); ok {
			if auditErr := s.auditSyncFailure(ctx, a, name, string(failure.Kind)); auditErr != nil {
				return SyncResult{}, fmt.Errorf("record provider failure: %w", auditErr)
			}
			return SyncResult{}, core.Errorf(core.ErrFailedPrecondition, "%s", failure.Describe())
		}
		return SyncResult{}, fmt.Errorf("list %s voices: %w", name, err)
	}
	if len(voices) == 0 {
		// An empty listing is a failed sync, not the provider withdrawing everything: believing it would un-approve every
		// voice of the catalog on a transient error.
		if err := s.auditSyncEmpty(ctx, a, name); err != nil {
			return SyncResult{}, err
		}
		return SyncResult{Provider: name, Coverage: coverage}, nil
	}
	type row struct {
		id, name, preview string
		langs             []string
		labels            []byte
	}
	rows := make([]row, 0, len(voices))
	ids := make([]string, 0, len(voices))
	for _, voice := range voices {
		labels := voice.Labels
		if labels == nil {
			labels = map[string]any{}
		}
		encoded, err := json.Marshal(labels)
		if err != nil {
			return SyncResult{}, fmt.Errorf("encode provider voice labels: %w", err)
		}
		languages := voice.Languages
		if languages == nil {
			languages = []string{}
		}
		rows = append(rows, row{id: voice.ID, name: voice.Name, preview: voice.PreviewURL, langs: languages, labels: encoded})
		ids = append(ids, voice.ID)
	}
	result := SyncResult{Provider: name, Coverage: coverage, Seen: len(voices), Upserted: len(rows)}
	err = pgx.BeginFunc(ctx, s.controlPool, func(tx pgx.Tx) error {
		for _, voice := range rows {
			if _, err := tx.Exec(ctx, `INSERT INTO voice_catalog
				(provider, provider_voice_id, display_name, languages, labels, preview_url, synced_at, is_available)
				VALUES ($6, $1, $2, $3, $4, NULLIF($5, ''), now(), true)
				ON CONFLICT (provider, provider_voice_id) DO UPDATE SET display_name = EXCLUDED.display_name,
				languages = EXCLUDED.languages, labels = EXCLUDED.labels, preview_url = EXCLUDED.preview_url,
				synced_at = now(), is_available = true, updated_at = now()`, voice.id, voice.name, voice.langs, voice.labels, voice.preview, name); err != nil {
				return fmt.Errorf("upsert provider voice %q: %w", voice.id, err)
			}
		}
		if coverage == "complete" {
			command, err := tx.Exec(ctx, `UPDATE voice_catalog SET is_available = false, updated_at = now()
				WHERE provider = $2 AND is_available AND NOT (provider_voice_id = ANY($1::text[]))`, ids, name)
			if err != nil {
				return fmt.Errorf("withdraw missing provider voices: %w", err)
			}
			result.Withdrawn = int(command.RowsAffected())
		}
		body, _ := json.Marshal(map[string]any{"provider": result.Provider, "seen": result.Seen, "upserted": result.Upserted, "withdrawn": result.Withdrawn, "coverage": result.Coverage})
		if _, err := tx.Exec(ctx, `INSERT INTO audit_events (actor_user_id, action, resource_type, resource_id, detail)
			VALUES ($1, 'voice_catalog.sync', 'voice_catalog', $3, $2)`, a.UserID, body, name); err != nil {
			return fmt.Errorf("append provider sync audit: %w", err)
		}
		return nil
	})
	if err != nil {
		return SyncResult{}, fmt.Errorf("sync voice catalog: %w", err)
	}
	return result, nil
}

func (s *Service) auditSyncFailure(ctx context.Context, a Admin, provider, reason string) error {
	if _, err := s.controlPool.Exec(ctx, `INSERT INTO audit_events (actor_user_id, action, resource_type, resource_id, detail)
		VALUES ($1, 'voice_catalog.sync_failed', 'voice_catalog', $3, jsonb_build_object('reason', $2::text))`, a.UserID, reason, provider); err != nil {
		return fmt.Errorf("append failed provider sync audit: %w", err)
	}
	return nil
}

func (s *Service) auditSyncEmpty(ctx context.Context, a Admin, provider string) error {
	if _, err := s.controlPool.Exec(ctx, `INSERT INTO audit_events (actor_user_id, action, resource_type, resource_id, detail)
		VALUES ($1, 'voice_catalog.sync_empty', 'voice_catalog', $2, '{}'::jsonb)`, a.UserID, provider); err != nil {
		return fmt.Errorf("append empty provider sync audit: %w", err)
	}
	return nil
}

func (s *Service) requireAdmin(a Admin) error {
	if s.controlPool == nil || s.isAdmin == nil || !core.IsUUID(a.UserID) || !s.isAdmin(a.UserID) {
		return core.Errorf(core.ErrForbidden, "voice catalog curation is restricted to platform administrators")
	}
	return nil
}

type queryer interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (s *Service) list(ctx context.Context, db queryer, selectable bool, language string) ([]Voice, *time.Time, error) {
	query := `SELECT id::text, provider, provider_voice_id, display_name, languages, labels::text,
		COALESCE(preview_url, ''), is_curated, is_available, synced_at
		FROM voice_catalog WHERE ($1 = false OR (is_curated AND is_available))
		AND ($2 = '' OR cardinality(languages) = 0 OR EXISTS (
			SELECT 1 FROM unnest(languages) AS lang WHERE lower(lang) = lower($2)
			OR lower(split_part(lang, '-', 1)) = lower(split_part($2, '-', 1))))
		ORDER BY provider, display_name, id`
	rows, err := db.Query(ctx, query, selectable, strings.TrimSpace(language))
	if err != nil {
		return nil, nil, fmt.Errorf("list voice catalog: %w", err)
	}
	defer rows.Close()
	var voices []Voice
	var latest *time.Time
	for rows.Next() {
		var voice Voice
		var labelsJSON string
		if err := rows.Scan(&voice.ID, &voice.Provider, &voice.ProviderVoiceID, &voice.DisplayName, &voice.Languages,
			&labelsJSON, &voice.PreviewURL, &voice.Curated, &voice.Available, &voice.SyncedAt); err != nil {
			return nil, nil, fmt.Errorf("read voice catalog row: %w", err)
		}
		var labels map[string]any
		if err := json.Unmarshal([]byte(labelsJSON), &labels); err != nil {
			return nil, nil, fmt.Errorf("decode voice labels: %w", err)
		}
		voice.Labels = make(map[string]string)
		for key, value := range labels {
			if label, ok := value.(string); ok {
				voice.Labels[key] = label
			}
		}
		if voice.SyncedAt != nil && (latest == nil || voice.SyncedAt.After(*latest)) {
			syncedAt := *voice.SyncedAt
			latest = &syncedAt
		}
		voices = append(voices, voice)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate voice catalog: %w", err)
	}
	return voices, latest, nil
}

// ListSelectable returns only curated, available voices matching a BCP-47 language.
func (s *Service) ListSelectable(ctx context.Context, actor core.Actor, language string) ([]Voice, error) {
	var voices []Voice
	err := core.InTx(ctx, s.appPool, actor, core.PermAgentsRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		voices, _, err = s.list(ctx, tx, true, language)
		return err
	})
	return voices, err
}

// ListAll returns every catalog row and the newest provider sync timestamp.
func (s *Service) ListAll(ctx context.Context, a Admin) ([]Voice, *time.Time, error) {
	if err := s.requireAdmin(a); err != nil {
		return nil, nil, err
	}
	return s.list(ctx, s.controlPool, false, "")
}

// SetCurated approves or withdraws selection approval for a batch without deleting rows.
func (s *Service) SetCurated(ctx context.Context, a Admin, ids []string, curated bool) (int, error) {
	if err := s.requireAdmin(a); err != nil {
		return 0, err
	}
	if len(ids) == 0 || len(ids) > 500 {
		return 0, core.Errorf(core.ErrInvalid, "select between 1 and 500 voices")
	}
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if !core.IsUUID(id) {
			return 0, core.Errorf(core.ErrInvalid, "voice ids must be UUIDs")
		}
		if _, exists := seen[id]; exists {
			return 0, core.Errorf(core.ErrInvalid, "voice ids must be unique")
		}
		seen[id] = struct{}{}
	}
	var updated int
	err := pgx.BeginFunc(ctx, s.controlPool, func(tx pgx.Tx) error {
		command, err := tx.Exec(ctx, `UPDATE voice_catalog SET is_curated = $2, updated_at = now()
			WHERE id = ANY($1::uuid[]) AND is_curated IS DISTINCT FROM $2`, ids, curated)
		if err != nil {
			return fmt.Errorf("update voice curation: %w", err)
		}
		updated = int(command.RowsAffected())
		if updated == 0 {
			return nil
		}
		body, err := json.Marshal(map[string]any{"voiceIds": ids, "isCurated": curated, "updated": updated})
		if err != nil {
			return fmt.Errorf("encode curation audit: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO audit_events (actor_user_id, action, resource_type, resource_id, detail)
			VALUES ($1, 'voice_catalog.curate', 'voice_catalog', 'bulk', $2)`, a.UserID, body); err != nil {
			return fmt.Errorf("append voice curation audit: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("curate voices: %w", err)
	}
	return updated, nil
}
