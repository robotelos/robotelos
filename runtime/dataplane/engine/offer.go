// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// PublishOffer records the ids of the capabilities the engine offers, for the interpreter of the gateway, which is another process
// (robotelos/robotelos#886). The engine that started last speaks for the installation. It runs as the engine's database role.
func PublishOffer(ctx context.Context, db *sql.DB, cat taskplanner.Catalog) error {
	ids := []string{}
	for _, d := range cat.List() {
		ids = append(ids, d.ID)
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("engine: encode the offer: %w", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO robotelos_engine_offer (capabilities) VALUES ($1)
		ON CONFLICT (singleton) DO UPDATE SET capabilities = EXCLUDED.capabilities, offered_at = now()`, string(raw)); err != nil {
		return fmt.Errorf("engine: publish the offer: %w", err)
	}
	return nil
}

// Offered are the ids of the capabilities the engine offers, or nil when no engine has said so yet. They orient the interpreter and grant
// nothing: what a run may use is decided by the engine's own catalog and policy.
func Offered(ctx context.Context, db *sql.DB) ([]string, error) {
	var raw []byte
	err := db.QueryRowContext(ctx, `SELECT capabilities FROM robotelos_engine_offer`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("engine: read the offer: %w", err)
	}
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil, fmt.Errorf("engine: read the offer: %w", err)
	}
	return ids, nil
}
