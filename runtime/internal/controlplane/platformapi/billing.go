// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/billing"
)

type billingServer struct {
	controlplanev1.UnimplementedBillingServer
	svc *billing.Subscriptions
	log *slog.Logger
}

func subscriptionPB(s billing.Subscription) *controlplanev1.Subscription {
	out := &controlplanev1.Subscription{Id: s.ID, PlanKey: s.PlanKey, PlanVersion: int32(s.PlanVersion), Status: s.Status}
	if !s.ActiveFrom.IsZero() {
		out.ActiveFrom = timestamppb.New(s.ActiveFrom)
	}
	if !s.ActiveTo.IsZero() {
		out.ActiveTo = timestamppb.New(s.ActiveTo)
	}
	return out
}

func timingFrom(t controlplanev1.ChangeTiming) string {
	switch t {
	case controlplanev1.ChangeTiming_CHANGE_TIMING_NOW:
		return billing.TimingNow
	case controlplanev1.ChangeTiming_CHANGE_TIMING_PERIOD_END:
		return billing.TimingPeriodEnd
	}
	return ""
}

func (s *billingServer) GetPlanPage(ctx context.Context, r *controlplanev1.GetPlanPageRequest) (*controlplanev1.PlanPage, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	page, err := s.svc.Page(ctx, actor)
	if err != nil {
		return nil, toStatus(ctx, s.log, "GetPlanPage", err)
	}
	out := &controlplanev1.PlanPage{AccountId: page.AccountID, CanManage: page.CanManage}
	if page.Current != nil {
		out.Subscription = subscriptionPB(*page.Current)
	}
	if page.CurrentPlan != nil {
		out.CurrentPlan = planPB(*page.CurrentPlan)
	}
	if page.Pending != nil {
		out.Pending = subscriptionPB(*page.Pending)
	}
	for _, o := range page.Options {
		out.Options = append(out.Options, &controlplanev1.PlanOption{
			Plan: planPB(o.Plan), Current: o.Current, Selectable: o.Selectable, Reason: o.Reason, FeeDelta: o.FeeDelta, CreditsDelta: o.CreditsDelta,
		})
	}
	return out, nil
}

func (s *billingServer) Subscribe(ctx context.Context, r *controlplanev1.SubscribeRequest) (*controlplanev1.Subscription, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sub, err := s.svc.Subscribe(ctx, actor, r.GetPlanKey(), int(r.GetPlanVersion()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "Subscribe", err)
	}
	return subscriptionPB(sub), nil
}

func (s *billingServer) ChangePlan(ctx context.Context, r *controlplanev1.ChangePlanRequest) (*controlplanev1.Subscription, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	sub, err := s.svc.Change(ctx, actor, billing.ChangeRequest{
		PlanKey: r.GetPlanKey(), PlanVersion: int(r.GetPlanVersion()), Timing: timingFrom(r.GetTiming()), BasedOn: r.GetBasedOnSubscriptionId(),
	})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ChangePlan", err)
	}
	return subscriptionPB(sub), nil
}

func (s *billingServer) CancelSubscription(ctx context.Context, r *controlplanev1.CancelSubscriptionRequest) (*emptypb.Empty, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	if err := s.svc.Cancel(ctx, actor, timingFrom(r.GetTiming()), r.GetBasedOnSubscriptionId()); err != nil {
		return nil, toStatus(ctx, s.log, "CancelSubscription", err)
	}
	return &emptypb.Empty{}, nil
}

func tsPB(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func (s *billingServer) ListInvoices(ctx context.Context, r *controlplanev1.ListInvoicesRequest) (*controlplanev1.ListInvoicesResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	invoices, err := s.svc.Invoices(ctx, actor)
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListInvoices", err)
	}
	out := &controlplanev1.ListInvoicesResponse{}
	for _, i := range invoices {
		pb := &controlplanev1.Invoice{
			Id: i.ID, Number: i.Number, Status: i.Status, Currency: i.Currency, PeriodFrom: tsPB(i.PeriodFrom), PeriodTo: tsPB(i.PeriodTo), Total: i.Total, Preview: i.Preview,
		}
		for _, l := range i.Lines {
			pb.Lines = append(pb.Lines, &controlplanev1.InvoiceLine{Name: l.Name, Quantity: l.Quantity, Total: l.Total, PeriodFrom: tsPB(l.PeriodFrom), PeriodTo: tsPB(l.PeriodTo)})
		}
		out.Invoices = append(out.Invoices, pb)
	}
	return out, nil
}

func (s *billingServer) ExportFocus(ctx context.Context, r *controlplanev1.ExportFocusRequest) (*controlplanev1.ExportFocusResponse, error) {
	actor, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	out, err := s.svc.FocusExport(ctx, actor, r.GetPeriod())
	if err != nil {
		return nil, toStatus(ctx, s.log, "ExportFocus", err)
	}
	return &controlplanev1.ExportFocusResponse{Filename: out.Filename, Content: out.Content, Rows: int32(out.Rows)}, nil
}
