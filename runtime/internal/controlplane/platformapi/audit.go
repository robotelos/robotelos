// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"
	"strconv"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/audit"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

type auditServer struct {
	controlplanev1.UnimplementedAuditServer
	svc *audit.Service
	log *slog.Logger
}

func (s *auditServer) ListAuditEvents(ctx context.Context, r *controlplanev1.ListAuditEventsRequest) (*controlplanev1.ListAuditEventsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	var before int64
	if t := r.GetPageToken(); t != "" {
		if before, err = strconv.ParseInt(t, 10, 64); err != nil || before < 1 {
			return nil, toStatus(ctx, s.log, "ListAuditEvents", core.Errorf(core.ErrInvalid, "the page token is not one this API gave"))
		}
	}
	events, next, err := s.svc.List(ctx, actor, audit.Filter{
		AgentID: r.GetAgentId(), ResourceType: r.GetResourceType(), ResourceID: r.GetResourceId(), Action: r.GetAction(),
		ActorUserID: r.GetActorUserId(), Limit: int(r.GetPageSize()), Before: before,
	})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListAuditEvents", err)
	}
	resp := &controlplanev1.ListAuditEventsResponse{}
	for _, e := range events {
		item := &controlplanev1.AuditEvent{
			Id: e.ID, ActorUserId: e.ActorUserID, Action: e.Action, ResourceType: e.ResourceType, ResourceId: e.ResourceID, TraceId: e.TraceID, CreateTime: tpb(e.CreatedAt),
		}
		if detail := new(structpb.Struct); detail.UnmarshalJSON(e.Detail) == nil {
			item.Detail = detail
		}
		resp.Events = append(resp.Events, item)
	}
	if next > 0 {
		resp.NextPageToken = strconv.FormatInt(next, 10)
	}
	return resp, nil
}
