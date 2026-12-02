// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"encoding/json"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/fleets"
)

type fleetsServer struct {
	controlplanev1.UnimplementedFleetsServer
	svc *fleets.Service
	log *slog.Logger
}

func adminFrom(ctx context.Context) (fleets.Admin, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return fleets.Admin{}, status.Error(codes.Unauthenticated, "authentication required")
	}
	return fleets.Admin{UserID: p.UserID}, nil
}

func fleetToProto(f fleets.Fleet) *controlplanev1.Fleet {
	return &controlplanev1.Fleet{Id: f.ID, Name: f.Name, FleetClass: f.Class, Status: f.Status, Observation: statusToProto(f.Observed)}
}

func poolToProto(p fleets.Pool) *controlplanev1.RuntimePool {
	out := &controlplanev1.RuntimePool{
		Id: p.ID, FleetId: p.FleetID, Name: p.Name, Generation: p.Generation, Digest: p.Digest, State: p.State,
		ReplicasMin: int32(p.ReplicasMin), ReplicasMax: int32(p.ReplicasMax), ObservedGeneration: p.ObservedGeneration, ReadyReplicas: int32(p.ReadyReplicas), InSync: p.InSync,
	}
	var profile, placement map[string]any
	_ = json.Unmarshal(p.Profile, &profile)
	_ = json.Unmarshal(p.Placement, &placement)
	out.Profile, out.Placement = structOf(profile), structOf(placement)
	return out
}

func jsonOfStruct(s *structpb.Struct) json.RawMessage {
	if s == nil {
		return nil
	}
	b, err := s.MarshalJSON()
	if err != nil {
		return nil
	}
	return b
}

func (s *fleetsServer) CreateFleet(ctx context.Context, r *controlplanev1.CreateFleetRequest) (*controlplanev1.CreateFleetResponse, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	f, err := s.svc.CreateFleet(ctx, admin, r.GetName(), r.GetFleetClass())
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreateFleet", err)
	}
	return &controlplanev1.CreateFleetResponse{Fleet: fleetToProto(f), Credential: f.Token}, nil
}

func (s *fleetsServer) ListFleets(ctx context.Context, _ *controlplanev1.ListFleetsRequest) (*controlplanev1.ListFleetsResponse, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.svc.ListFleets(ctx, admin)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListFleets", err)
	}
	resp := &controlplanev1.ListFleetsResponse{}
	for _, f := range list {
		resp.Fleets = append(resp.Fleets, fleetToProto(f))
	}
	return resp, nil
}

func (s *fleetsServer) RotateFleetCredential(ctx context.Context, r *controlplanev1.RotateFleetCredentialRequest) (*controlplanev1.RotateFleetCredentialResponse, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	token, err := s.svc.RotateCredential(ctx, admin, r.GetFleetId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "RotateFleetCredential", err)
	}
	return &controlplanev1.RotateFleetCredentialResponse{Credential: token}, nil
}

func (s *fleetsServer) GrantFleetAccount(ctx context.Context, r *controlplanev1.FleetAccountRequest) (*controlplanev1.FleetAccountResponse, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.svc.GrantAccount(ctx, admin, r.GetFleetId(), r.GetAccountId()); err != nil {
		return nil, toStatus(ctx, s.log, "GrantFleetAccount", err)
	}
	return &controlplanev1.FleetAccountResponse{}, nil
}

func (s *fleetsServer) RevokeFleetAccount(ctx context.Context, r *controlplanev1.FleetAccountRequest) (*controlplanev1.FleetAccountResponse, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.svc.RevokeAccount(ctx, admin, r.GetFleetId(), r.GetAccountId()); err != nil {
		return nil, toStatus(ctx, s.log, "RevokeFleetAccount", err)
	}
	return &controlplanev1.FleetAccountResponse{}, nil
}

func (s *fleetsServer) PutRuntimePool(ctx context.Context, r *controlplanev1.PutRuntimePoolRequest) (*controlplanev1.RuntimePool, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.PutRuntimePool(ctx, admin, r.GetFleetId(), fleets.PoolSpec{
		Name: r.GetName(), Profile: jsonOfStruct(r.GetProfile()),
		ReplicasMin: int(r.GetReplicasMin()), ReplicasMax: int(r.GetReplicasMax()), Placement: jsonOfStruct(r.GetPlacement()),
	})
	if err != nil {
		return nil, toStatus(ctx, s.log, "PutRuntimePool", err)
	}
	return poolToProto(p), nil
}

func (s *fleetsServer) GetRuntimePool(ctx context.Context, r *controlplanev1.RuntimePoolRequest) (*controlplanev1.RuntimePool, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.GetRuntimePool(ctx, admin, r.GetFleetId(), r.GetName())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetRuntimePool", err)
	}
	return poolToProto(p), nil
}

func (s *fleetsServer) ListRuntimePools(ctx context.Context, r *controlplanev1.ListRuntimePoolsRequest) (*controlplanev1.ListRuntimePoolsResponse, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.svc.ListRuntimePools(ctx, admin, r.GetFleetId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListRuntimePools", err)
	}
	resp := &controlplanev1.ListRuntimePoolsResponse{}
	for _, p := range list {
		resp.Pools = append(resp.Pools, poolToProto(p))
	}
	return resp, nil
}

func (s *fleetsServer) DeleteRuntimePool(ctx context.Context, r *controlplanev1.RuntimePoolRequest) (*controlplanev1.RuntimePoolDeleted, error) {
	admin, err := adminFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.svc.DeleteRuntimePool(ctx, admin, r.GetFleetId(), r.GetName()); err != nil {
		return nil, toStatus(ctx, s.log, "DeleteRuntimePool", err)
	}
	return &controlplanev1.RuntimePoolDeleted{}, nil
}
