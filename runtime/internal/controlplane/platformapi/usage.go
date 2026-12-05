// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/apiidentity"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/usage"
)

type usageServer struct {
	controlplanev1.UnimplementedUsageServer
	svc *usage.Service
	log *slog.Logger
}

func (s *usageServer) GetUsage(ctx context.Context, r *controlplanev1.GetUsageRequest) (*controlplanev1.UsageReport, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	rep, err := s.svc.GetUsage(ctx, actor)
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetUsage", err)
	}
	out := &controlplanev1.UsageReport{
		AccountId: rep.AccountID, Unlimited: rep.Unlimited, AllowanceCredits: rep.Allowance, UsedCredits: rep.Used, BalanceCredits: rep.Balance,
		OverageCredits: rep.Overage, Suspended: rep.Suspended, SuspendedReason: rep.SuspendedReason, Provisioning: rep.Provisioning,
	}
	if !rep.PeriodEnd.IsZero() {
		out.PeriodEnd = rep.PeriodEnd.UTC().Format(time.RFC3339)
	}
	for _, b := range rep.Breakdown {
		out.Breakdown = append(out.Breakdown, &controlplanev1.UsageBreakdownRow{TrafficClass: b.TrafficClass, Member: b.Member, Credits: b.Credits})
	}
	return out, nil
}

type usageAdminServer struct {
	controlplanev1.UnimplementedUsageAdminServer
	svc *usage.Service
	log *slog.Logger
}

func allowancePB(a usage.Allowance) *controlplanev1.UsageAllowance {
	return &controlplanev1.UsageAllowance{
		AccountId: a.AccountID, Credits: a.Credits, Version: a.Version, Suspended: a.Suspended,
		SuspendedReason: a.SuspendedReason, UpdateTime: tpb(a.UpdatedAt),
	}
}

func callerID(ctx context.Context) (string, error) {
	p, ok := apiidentity.FromContext(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "authentication required")
	}
	return p.UserID, nil
}

func (s *usageAdminServer) GetUsageAllowance(ctx context.Context, r *controlplanev1.GetUsageAllowanceRequest) (*controlplanev1.UsageAllowance, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.svc.GetAllowance(ctx, id, r.GetAccountId())
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetUsageAllowance", err)
	}
	return allowancePB(a), nil
}

func (s *usageAdminServer) SetUsageAllowance(ctx context.Context, r *controlplanev1.SetUsageAllowanceRequest) (*controlplanev1.UsageAllowance, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.svc.SetAllowance(ctx, id, r.GetAccountId(), r.GetCredits(), r.GetBasedOnVersion())
	if err != nil {
		return nil, toStatus(ctx, s.log, "SetUsageAllowance", err)
	}
	return allowancePB(a), nil
}

func (s *usageAdminServer) SuspendUsageAllowance(ctx context.Context, r *controlplanev1.SuspendUsageAllowanceRequest) (*controlplanev1.UsageAllowance, error) {
	id, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.svc.Suspend(ctx, id, r.GetAccountId(), r.GetSuspended(), r.GetReason())
	if err != nil {
		return nil, toStatus(ctx, s.log, "SuspendUsageAllowance", err)
	}
	return allowancePB(a), nil
}
