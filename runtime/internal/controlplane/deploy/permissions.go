// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Held is what a caller may do in an account: their role and the permissions it holds.
type Held struct {
	Role        string
	Permissions []string
}

// Permissions tells the caller what they may do in the account, so a client can show or hide an
// action, and a person can ask before trying.
func (s *Service) Permissions(ctx context.Context, actor core.Actor) (Held, error) {
	role, perms, err := core.Held(ctx, s.pool, actor)
	return Held{Role: role, Permissions: perms}, err
}
