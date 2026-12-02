// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/deploy"
)

type promotionsServer struct {
	controlplanev1.UnimplementedPromotionsServer
	svc *deploy.Service
	log *slog.Logger
}

func promotionToProto(p deploy.Promotion) *controlplanev1.Promotion {
	return &controlplanev1.Promotion{
		Id: p.ID, AgentId: p.AgentID, Version: int32(p.VersionNumber), ReleaseId: p.ReleaseID, Digest: p.Digest,
		FromEnvironment: p.From, ToEnvironment: p.To, ExpectedTargetGeneration: p.ExpectedTargetGeneration, State: p.State,
		RequiresApproval: p.RequiresApproval, RequestedBy: p.RequestedBy, FailureReason: p.FailureReason, DeploymentId: p.DeploymentID, CreateTime: tpb(p.CreatedAt),
		Approvals: int32(p.Approvals), ApprovalsNeeded: int32(p.ApprovalsNeeded), Strategy: strategyToProto(p.Strategy), Paused: p.Paused,
	}
}

func (s *promotionsServer) RequestPromotion(ctx context.Context, r *controlplanev1.RequestPromotionRequest) (*controlplanev1.Promotion, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	p, err := s.svc.RequestPromotion(ctx, actor, deploy.PromotionInput{
		AgentID: r.GetAgentId(), VersionNumber: int(r.GetVersion()),
		From: r.GetFromEnvironment(), To: r.GetToEnvironment(), ExpectedTargetGeneration: r.GetExpectedTargetGeneration(),
	})
	if err != nil {
		return nil, toStatus(ctx, s.log, "RequestPromotion", err)
	}
	return promotionToProto(p), nil
}

func (s *promotionsServer) GetPromotion(ctx context.Context, r *controlplanev1.GetPromotionRequest) (*controlplanev1.Promotion, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	p, err := s.svc.GetPromotion(ctx, actor, r.GetPromotionId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetPromotion", err)
	}
	return promotionToProto(p), nil
}

func (s *promotionsServer) ListPromotions(ctx context.Context, r *controlplanev1.ListPromotionsRequest) (*controlplanev1.ListPromotionsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	list, err := s.svc.ListPromotions(ctx, actor, r.GetAgentId(), int(r.GetPageSize()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListPromotions", err)
	}
	resp := &controlplanev1.ListPromotionsResponse{}
	for _, p := range list {
		resp.Promotions = append(resp.Promotions, promotionToProto(p))
	}
	return resp, nil
}

func (s *promotionsServer) ApprovePromotion(ctx context.Context, r *controlplanev1.DecidePromotionRequest) (*controlplanev1.Promotion, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	p, err := s.svc.ApprovePromotion(ctx, actor, r.GetPromotionId(), r.GetComment())
	if err != nil {
		return nil, toStatus(ctx, s.log, "ApprovePromotion", err)
	}
	return promotionToProto(p), nil
}

func (s *promotionsServer) RejectPromotion(ctx context.Context, r *controlplanev1.DecidePromotionRequest) (*controlplanev1.Promotion, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	p, err := s.svc.RejectPromotion(ctx, actor, r.GetPromotionId(), r.GetComment())
	if err != nil {
		return nil, toStatus(ctx, s.log, "RejectPromotion", err)
	}
	return promotionToProto(p), nil
}

func (s *promotionsServer) CancelPromotion(ctx context.Context, r *controlplanev1.CancelPromotionRequest) (*controlplanev1.Promotion, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	p, err := s.svc.CancelPromotion(ctx, actor, r.GetPromotionId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "CancelPromotion", err)
	}
	return promotionToProto(p), nil
}
