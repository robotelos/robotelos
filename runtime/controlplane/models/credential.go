// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// CredentialKind is what the credential intake knows of the references of models: which references are theirs, which
// permission writes them, and whether a value fits the model it is for. It holds no state.
type CredentialKind struct{}

// Prefix is the start of every reference of a model.
func (CredentialKind) Prefix() string { return SecretRefPrefix }

// Permission is what writing or deleting a model's credential needs.
func (CredentialKind) Permission() core.Permission { return core.PermModelsManage }

// ReadPermission is what reading the state of the credential's versions needs.
func (CredentialKind) ReadPermission() core.Permission { return core.PermModelsRead }

// Check runs inside the intake's transaction, after the permission was checked. The reference must be that of a model
// of the account; a value (nil when the credential is being deleted) must suit the model's authentication strategy.
func (CredentialKind) Check(ctx context.Context, tx pgx.Tx, accountID, ref string, value []byte) error {
	id := strings.TrimPrefix(ref, SecretRefPrefix)
	if !core.IsUUID(id) || SecretRefOf(id) != ref {
		return core.Errorf(core.ErrNotFound, "no model has this credential reference")
	}
	var strategy string
	err := tx.QueryRow(ctx, `SELECT v.auth_strategy FROM ai_models m JOIN ai_model_versions v ON v.id = m.current_version_id AND v.account_id = m.account_id
		WHERE m.id = $1 AND m.account_id = $2`, id, accountID).Scan(&strategy)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Errorf(core.ErrNotFound, "no model has this credential reference")
	}
	if err != nil {
		return fmt.Errorf("look up the model of a credential: %w", err)
	}
	if value == nil {
		return nil
	}
	return CheckCredential(strategy, value)
}
