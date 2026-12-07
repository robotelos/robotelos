// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/fleetstatus"
)

type accountFleetsServer struct {
	controlplanev1.UnimplementedAccountFleetsServer
	svc *fleetstatus.Service
	log *slog.Logger
}

// statusToProto is the one mapping of a fleet's connection and report, for the platform's view and the account's.
func statusToProto(s fleetstatus.Status) *controlplanev1.FleetStatus {
	out := &controlplanev1.FleetStatus{
		Connected: s.Connected, FirstSeenTime: tpb(s.FirstSeen), LastSeenTime: tpb(s.LastSeen), AgentVersion: s.AgentVersion,
		Pools: int32(s.Pools), PoolsReady: int32(s.PoolsReady), ReadyReplicas: int32(s.ReadyReplicas), //nolint:gosec // counts of a fleet's objects, far below int32
		ReleasesByPhase: map[string]int32{},
	}
	for phase, n := range s.ReleasesByPhase {
		out.ReleasesByPhase[phase] = int32(n) //nolint:gosec // a count of a fleet's releases
	}
	return out
}

func (s *accountFleetsServer) ListAccountFleets(ctx context.Context, r *controlplanev1.ListAccountFleetsRequest) (*controlplanev1.ListAccountFleetsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	list, err := s.svc.ListForAccount(ctx, actor)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListAccountFleets", err)
	}
	resp := &controlplanev1.ListAccountFleetsResponse{}
	for _, f := range list {
		resp.Fleets = append(resp.Fleets, &controlplanev1.Fleet{Id: f.ID, Name: f.Name, FleetClass: f.Class, Status: f.State, Observation: statusToProto(f.Observed)})
	}
	return resp, nil
}
