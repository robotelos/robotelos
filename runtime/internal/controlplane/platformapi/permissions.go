// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

type permissionsServer struct {
	controlplanev1.UnimplementedPermissionsServer
	svc *deploy.Service
	log *slog.Logger
}

func (s *permissionsServer) ListPermissions(ctx context.Context, r *controlplanev1.ListPermissionsRequest) (*controlplanev1.ListPermissionsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	held, err := s.svc.Permissions(ctx, actor)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListPermissions", err)
	}
	return &controlplanev1.ListPermissionsResponse{Role: held.Role, Permissions: held.Permissions}, nil
}
