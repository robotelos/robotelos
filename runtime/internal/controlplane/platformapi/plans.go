// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
)

type planAdminServer struct {
	controlplanev1.UnimplementedPlanAdminServer
	svc *billing.Service
	log *slog.Logger
}

func planPB(p billing.Plan) *controlplanev1.Plan {
	return &controlplanev1.Plan{
		Key: p.Key, Name: p.Name, Description: p.Description, Currency: p.Currency, Version: int32(p.Version), Status: p.Status,
		BaseFee: p.BaseFee, IncludedCredits: p.IncludedCredits, CreditPrice: p.CreditPrice, UpdateTime: tpb(p.UpdatedAt),
	}
}

func planFrom(p *controlplanev1.Plan, key string) billing.Plan {
	if key == "" {
		key = p.GetKey()
	}
	return billing.Plan{
		Key: key, Name: p.GetName(), Description: p.GetDescription(), Currency: p.GetCurrency(), BaseFee: p.GetBaseFee(),
		IncludedCredits: p.GetIncludedCredits(), CreditPrice: p.GetCreditPrice(),
	}
}

func (s *planAdminServer) ListPlans(ctx context.Context, _ *controlplanev1.ListPlansRequest) (*controlplanev1.ListPlansResponse, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	plans, err := s.svc.ListPlans(ctx, id)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListPlans", err)
	}
	out := &controlplanev1.ListPlansResponse{}
	for _, p := range plans {
		out.Plans = append(out.Plans, planPB(p))
	}
	return out, nil
}

func (s *planAdminServer) GetPlan(ctx context.Context, r *controlplanev1.GetPlanRequest) (*controlplanev1.Plan, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.GetPlan(ctx, id, r.GetKey(), int(r.GetVersion()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetPlan", err)
	}
	return planPB(p), nil
}

func (s *planAdminServer) CreatePlan(ctx context.Context, r *controlplanev1.CreatePlanRequest) (*controlplanev1.Plan, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.CreatePlan(ctx, id, planFrom(r.GetPlan(), ""))
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreatePlan", err)
	}
	return planPB(p), nil
}

func (s *planAdminServer) UpdatePlan(ctx context.Context, r *controlplanev1.UpdatePlanRequest) (*controlplanev1.Plan, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.UpdatePlan(ctx, id, planFrom(r.GetPlan(), r.GetKey()), int(r.GetBasedOnVersion()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "UpdatePlan", err)
	}
	return planPB(p), nil
}

func (s *planAdminServer) PublishPlan(ctx context.Context, r *controlplanev1.PlanVersionRequest) (*controlplanev1.Plan, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.PublishPlan(ctx, id, r.GetKey(), int(r.GetVersion()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "PublishPlan", err)
	}
	return planPB(p), nil
}

func (s *planAdminServer) ArchivePlan(ctx context.Context, r *controlplanev1.PlanVersionRequest) (*controlplanev1.Plan, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.ArchivePlan(ctx, id, r.GetKey(), int(r.GetVersion()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ArchivePlan", err)
	}
	return planPB(p), nil
}

func (s *planAdminServer) CreatePlanVersion(ctx context.Context, r *controlplanev1.CreatePlanVersionRequest) (*controlplanev1.Plan, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.NewVersion(ctx, id, r.GetKey())
	if err != nil {
		return nil, toStatus(ctx, s.log, "CreatePlanVersion", err)
	}
	return planPB(p), nil
}
