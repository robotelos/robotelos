// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"google.golang.org/grpc"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakePlanAdmin keeps one plan and records what the commands sent.
type fakePlanAdmin struct {
	plan    *controlplanev1.Plan
	created *controlplanev1.CreatePlanRequest
	updated *controlplanev1.UpdatePlanRequest
	version *controlplanev1.PlanVersionRequest
	next    string
	getErr  error
}

func (f *fakePlanAdmin) ListPlans(context.Context, *controlplanev1.ListPlansRequest, ...grpc.CallOption) (*controlplanev1.ListPlansResponse, error) {
	return &controlplanev1.ListPlansResponse{Plans: []*controlplanev1.Plan{f.plan}}, nil
}

func (f *fakePlanAdmin) GetPlan(context.Context, *controlplanev1.GetPlanRequest, ...grpc.CallOption) (*controlplanev1.Plan, error) {
	return f.plan, f.getErr
}

func (f *fakePlanAdmin) CreatePlan(_ context.Context, r *controlplanev1.CreatePlanRequest, _ ...grpc.CallOption) (*controlplanev1.Plan, error) {
	f.created = r
	return r.GetPlan(), nil
}

func (f *fakePlanAdmin) UpdatePlan(_ context.Context, r *controlplanev1.UpdatePlanRequest, _ ...grpc.CallOption) (*controlplanev1.Plan, error) {
	f.updated = r
	return r.GetPlan(), nil
}

func (f *fakePlanAdmin) PublishPlan(_ context.Context, r *controlplanev1.PlanVersionRequest, _ ...grpc.CallOption) (*controlplanev1.Plan, error) {
	f.version = r
	return &controlplanev1.Plan{Key: r.GetKey(), Version: r.GetVersion(), Status: "active"}, nil
}

func (f *fakePlanAdmin) ArchivePlan(_ context.Context, r *controlplanev1.PlanVersionRequest, _ ...grpc.CallOption) (*controlplanev1.Plan, error) {
	f.version = r
	return &controlplanev1.Plan{Key: r.GetKey(), Version: r.GetVersion(), Status: "archived"}, nil
}

func (f *fakePlanAdmin) CreatePlanVersion(_ context.Context, r *controlplanev1.CreatePlanVersionRequest, _ ...grpc.CallOption) (*controlplanev1.Plan, error) {
	f.next = r.GetKey()
	return &controlplanev1.Plan{Key: r.GetKey(), Version: 2, Status: "draft"}, nil
}

func proPlan() *controlplanev1.Plan {
	return &controlplanev1.Plan{Key: "pro", Name: "Pro", Currency: "EUR", Version: 3, Status: "draft", BaseFee: "49", IncludedCredits: 1000, CreditPrice: "0.0002"}
}

func TestPlanCreateSendsEveryFlagAndHasNoDefaultCurrency(t *testing.T) {
	f := &fakePlanAdmin{}
	out, err := runInvocation(t, platformClients{Plans: f}, "plan", "create", "pro", "--name", "Pro", "--currency", "EUR", "--base-fee", "49", "--included-credits", "1000", "--credit-price", "0.0002", "--description", "d")
	if err != nil {
		t.Fatal(err)
	}
	p := f.created.GetPlan()
	if p.GetKey() != "pro" || p.GetName() != "Pro" || p.GetCurrency() != "EUR" || p.GetBaseFee() != "49" || p.GetIncludedCredits() != 1000 || p.GetCreditPrice() != "0.0002" || p.GetDescription() != "d" {
		t.Errorf("sent %v", p)
	}
	if !strings.Contains(out, "pro") || !strings.Contains(out, "EUR") {
		t.Errorf("output = %q", out)
	}
	for name, args := range map[string][]string{
		"no currency": {"plan", "create", "pro", "--name", "Pro", "--included-credits", "1"},
		"no name":     {"plan", "create", "pro", "--currency", "EUR", "--included-credits", "1"},
	} {
		if _, err := runInvocation(t, platformClients{Plans: &fakePlanAdmin{}}, args...); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestPlanUpdateChangesOnlyTheFlagsGivenAndNamesTheVersionRead(t *testing.T) {
	f := &fakePlanAdmin{plan: proPlan()}
	if _, err := runInvocation(t, platformClients{Plans: f}, "plan", "update", "pro", "--included-credits", "5000"); err != nil {
		t.Fatal(err)
	}
	u := f.updated
	if u.GetBasedOnVersion() != 3 || u.GetPlan().GetIncludedCredits() != 5000 || u.GetPlan().GetName() != "Pro" || u.GetPlan().GetBaseFee() != "49" || u.GetPlan().GetCurrency() != "EUR" {
		t.Errorf("update = %v", u)
	}
	// An empty value clears an optional price.
	f = &fakePlanAdmin{plan: proPlan()}
	if _, err := runInvocation(t, platformClients{Plans: f}, "plan", "update", "pro", "--credit-price", ""); err != nil {
		t.Fatal(err)
	}
	if f.updated.GetPlan().GetCreditPrice() != "" || f.updated.GetPlan().GetBaseFee() != "49" {
		t.Errorf("update = %v, want the credit price cleared and the fee kept", f.updated)
	}
	// Nothing to change is a usage error, not an empty call.
	if _, err := runInvocation(t, platformClients{Plans: &fakePlanAdmin{plan: proPlan()}}, "plan", "update", "pro"); err == nil {
		t.Error("an update with no flag was accepted")
	}
	// A plan that cannot be read stops the command before any change.
	g := &fakePlanAdmin{getErr: errors.New("not found")}
	if _, err := runInvocation(t, platformClients{Plans: g}, "plan", "update", "pro", "--name", "x"); err == nil || g.updated != nil {
		t.Errorf("err = %v, updated = %v; want an error and no update", err, g.updated)
	}
}

func TestPlanPublishArchiveAndNewVersionNameTheVersion(t *testing.T) {
	f := &fakePlanAdmin{plan: proPlan()}
	if out, err := runInvocation(t, platformClients{Plans: f}, "plan", "publish", "pro", "--version", "3"); err != nil || f.version.GetVersion() != 3 || !strings.Contains(out, "active") {
		t.Fatalf("publish: %q, %v, %v", out, err, f.version)
	}
	if _, err := runInvocation(t, platformClients{Plans: f}, "plan", "archive", "pro", "--version", "2"); err != nil || f.version.GetVersion() != 2 {
		t.Fatalf("archive: %v, %v", err, f.version)
	}
	if _, err := runInvocation(t, platformClients{Plans: f}, "plan", "new-version", "pro"); err != nil || f.next != "pro" {
		t.Fatalf("new-version: %v, %q", err, f.next)
	}
	if _, err := runInvocation(t, platformClients{Plans: f}, "plan", "publish", "pro"); err == nil {
		t.Error("publish without --version was accepted")
	}
}

func TestPlanListAndShowPrintTheFiguresAsTextAndAsJSON(t *testing.T) {
	f := &fakePlanAdmin{plan: proPlan()}
	out, err := runInvocation(t, platformClients{Plans: f}, "plan", "list")
	if err != nil || !strings.Contains(out, "pro") || !strings.Contains(out, "draft") || !strings.Contains(out, "1000") {
		t.Fatalf("list = %q, %v", out, err)
	}
	out, err = runInvocation(t, platformClients{Plans: f}, "plan", "show", "pro")
	if err != nil || !strings.Contains(out, "49 EUR") || !strings.Contains(out, "0.0002") {
		t.Fatalf("show = %q, %v", out, err)
	}
	out, err = runInvocation(t, platformClients{Plans: f}, "plan", "show", "pro", "-o", "json")
	if err != nil || !strings.Contains(out, `"includedCredits"`) {
		t.Fatalf("json = %q, %v", out, err)
	}
}
