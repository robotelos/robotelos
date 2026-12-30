// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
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
		OverageCredits: rep.Overage, Suspended: rep.Suspended, SuspendedReason: rep.SuspendedReason, Provisioning: rep.Provisioning, CanManageBudgets: rep.CanManageBudgets,
	}
	if !rep.PeriodEnd.IsZero() {
		out.PeriodEnd = rep.PeriodEnd.UTC().Format(time.RFC3339)
	}
	for _, b := range rep.Breakdown {
		out.Breakdown = append(out.Breakdown, &controlplanev1.UsageBreakdownRow{TrafficClass: b.TrafficClass, Member: b.Member, Credits: b.Credits})
	}
	for _, b := range rep.ByEnvironment {
		out.ByEnvironment = append(out.ByEnvironment, &controlplanev1.UsageSplitRow{Name: b.Name, Credits: b.Credits})
	}
	out.VoiceMinutes = rep.VoiceMinutes
	for _, b := range rep.ByFleet {
		out.ByFleet = append(out.ByFleet, &controlplanev1.UsageSplitRow{Name: b.Name, Credits: b.Credits})
	}
	for _, b := range rep.MemberBudgets {
		out.MemberBudgets = append(out.MemberBudgets, budgetPB(b))
	}
	return out, nil
}

func budgetPB(b usage.MemberBudget) *controlplanev1.MemberBudget {
	return &controlplanev1.MemberBudget{
		AccountId: b.AccountID, Member: b.Member, Credits: b.Credits, Version: b.Version, UsedCredits: b.Used, Exhausted: b.Exhausted, UpdateTime: tpb(b.UpdatedAt),
	}
}

func (s *usageServer) ListMemberBudgets(ctx context.Context, r *controlplanev1.ListMemberBudgetsRequest) (*controlplanev1.ListMemberBudgetsResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	list, err := s.svc.ListMemberBudgets(ctx, actor)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListMemberBudgets", err)
	}
	out := &controlplanev1.ListMemberBudgetsResponse{}
	for _, b := range list {
		out.Budgets = append(out.Budgets, budgetPB(b))
	}
	return out, nil
}

func (s *usageServer) SetMemberBudget(ctx context.Context, r *controlplanev1.SetMemberBudgetRequest) (*controlplanev1.MemberBudget, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	b, err := s.svc.SetMemberBudget(ctx, actor, r.GetMember(), r.GetCredits(), r.GetBasedOnVersion())
	if err != nil {
		return nil, toStatus(ctx, s.log, "SetMemberBudget", err)
	}
	return budgetPB(b), nil
}

func (s *usageServer) ClearMemberBudget(ctx context.Context, r *controlplanev1.ClearMemberBudgetRequest) (*emptypb.Empty, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := s.svc.ClearMemberBudget(ctx, actor, r.GetMember()); err != nil {
		return nil, toStatus(ctx, s.log, "ClearMemberBudget", err)
	}
	return &emptypb.Empty{}, nil
}

type usageAdminServer struct {
	controlplanev1.UnimplementedUsageAdminServer
	svc *usage.Service
	log *slog.Logger
}

func allowancePB(a usage.Allowance) *controlplanev1.UsageAllowance {
	return &controlplanev1.UsageAllowance{
		AccountId: a.AccountID, Credits: a.Credits, Version: a.Version, Suspended: a.Suspended,
		SuspendedReason: a.SuspendedReason, UpdateTime: tpb(a.UpdatedAt), MeterState: meterStatePB(a.MeterState),
	}
}

// meterStatePB maps the state of an allowance; an unknown one is unspecified, never applied.
func meterStatePB(s usage.AllowanceState) controlplanev1.UsageAllowanceMeterState {
	switch s {
	case usage.AllowanceApplied:
		return controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_APPLIED
	case usage.AllowanceWaiting:
		return controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_WAITING_FOR_METER
	case usage.AllowanceRefusedByPlan:
		return controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_REFUSED_BY_PLAN
	default:
		return controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_UNSPECIFIED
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
