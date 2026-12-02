// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"
	"strconv"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleetevents"
)

type fleetEventsServer struct {
	controlplanev1.UnimplementedFleetEventsServer
	svc *fleetevents.Service
	log *slog.Logger
}

// pageCursor reads the page token this API gave: the id of the last event of the previous page.
func pageCursor(token string) (int64, error) {
	if token == "" {
		return 0, nil
	}
	before, err := strconv.ParseInt(token, 10, 64)
	if err != nil || before < 1 {
		return 0, core.Errorf(core.ErrInvalid, "the page token is not one this API gave")
	}
	return before, nil
}

func (s *fleetEventsServer) ListFleetEvents(ctx context.Context, r *controlplanev1.ListFleetEventsRequest) (*controlplanev1.ListFleetEventsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	before, err := pageCursor(r.GetPageToken())
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListFleetEvents", err)
	}
	events, next, err := s.svc.List(ctx, actor, fleetevents.Filter{AgentID: r.GetAgentId(), Environment: r.GetEnvironment(), Limit: int(r.GetPageSize()), Before: before})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListFleetEvents", err)
	}
	resp := &controlplanev1.ListFleetEventsResponse{}
	for _, e := range events {
		resp.Events = append(resp.Events, &controlplanev1.FleetEvent{
			Id: e.ID, FleetId: e.FleetID, Kind: e.Kind, AgentId: e.AgentID, Environment: e.Environment, Generation: e.Generation, Phase: e.Phase,
			Digest: e.Digest, CandidateDigest: e.CandidateDigest, CandidatePercent: int32(e.CandidatePercent), Message: e.Message, CreateTime: tpb(e.CreatedAt),
		})
	}
	if next > 0 {
		resp.NextPageToken = strconv.FormatInt(next, 10)
	}
	return resp, nil
}

// ListFleetEventsOfFleet is the platform's view of one fleet, with the events about the fleet itself.
func (s *fleetsServer) ListFleetEventsOfFleet(ctx context.Context, r *controlplanev1.ListFleetEventsOfFleetRequest) (*controlplanev1.ListFleetEventsResponse, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	before, err := pageCursor(r.GetPageToken())
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListFleetEventsOfFleet", err)
	}
	events, next, err := s.svc.ListEvents(ctx, admin, r.GetFleetId(), int(r.GetPageSize()), before)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListFleetEventsOfFleet", err)
	}
	resp := &controlplanev1.ListFleetEventsResponse{}
	for _, e := range events {
		resp.Events = append(resp.Events, &controlplanev1.FleetEvent{
			Id: e.ID, FleetId: r.GetFleetId(), Kind: e.Kind, AgentId: e.AgentID, Environment: e.Environment, Generation: e.Generation, Phase: e.Phase,
			Digest: e.Digest, CandidateDigest: e.CandidateDigest, CandidatePercent: int32(e.CandidatePercent), Message: e.Message, CreateTime: tpb(e.CreatedAt),
		})
	}
	if next > 0 {
		resp.NextPageToken = strconv.FormatInt(next, 10)
	}
	return resp, nil
}
