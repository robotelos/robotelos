// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakePlans records which RPC a tool reached and with what.
type fakePlans struct {
	controlplanev1.UnimplementedPlanAdminServer
	mu    sync.Mutex
	calls []string
}

func (f *fakePlans) record(c string) { f.mu.Lock(); defer f.mu.Unlock(); f.calls = append(f.calls, c) }

func (f *fakePlans) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}
func (f *fakePlans) reset() { f.mu.Lock(); defer f.mu.Unlock(); f.calls = nil }

func (f *fakePlans) ListPlans(context.Context, *controlplanev1.ListPlansRequest) (*controlplanev1.ListPlansResponse, error) {
	f.record("ListPlans")
	return &controlplanev1.ListPlansResponse{Plans: []*controlplanev1.Plan{{Key: "pro", Version: 1}}}, nil
}

func (f *fakePlans) GetPlan(_ context.Context, r *controlplanev1.GetPlanRequest) (*controlplanev1.Plan, error) {
	f.record(fmt.Sprintf("GetPlan:%s/%d", r.GetKey(), r.GetVersion()))
	return &controlplanev1.Plan{Key: r.GetKey(), Version: 1}, nil
}

func (f *fakePlans) CreatePlan(_ context.Context, r *controlplanev1.CreatePlanRequest) (*controlplanev1.Plan, error) {
	p := r.GetPlan()
	f.record(fmt.Sprintf("CreatePlan:%s/%s/%s/%s/%d/%s", p.GetKey(), p.GetName(), p.GetCurrency(), p.GetBaseFee(), p.GetIncludedCredits(), p.GetCreditPrice()))
	return p, nil
}

func (f *fakePlans) UpdatePlan(_ context.Context, r *controlplanev1.UpdatePlanRequest) (*controlplanev1.Plan, error) {
	f.record(fmt.Sprintf("UpdatePlan:%s/%d/%d", r.GetKey(), r.GetBasedOnVersion(), r.GetPlan().GetIncludedCredits()))
	return r.GetPlan(), nil
}

func (f *fakePlans) PublishPlan(_ context.Context, r *controlplanev1.PlanVersionRequest) (*controlplanev1.Plan, error) {
	f.record(fmt.Sprintf("PublishPlan:%s/%d", r.GetKey(), r.GetVersion()))
	return &controlplanev1.Plan{Key: r.GetKey(), Status: "active"}, nil
}

func (f *fakePlans) ArchivePlan(_ context.Context, r *controlplanev1.PlanVersionRequest) (*controlplanev1.Plan, error) {
	f.record(fmt.Sprintf("ArchivePlan:%s/%d", r.GetKey(), r.GetVersion()))
	return &controlplanev1.Plan{Key: r.GetKey(), Status: "archived"}, nil
}

func (f *fakePlans) CreatePlanVersion(_ context.Context, r *controlplanev1.CreatePlanVersionRequest) (*controlplanev1.Plan, error) {
	f.record("CreatePlanVersion:" + r.GetKey())
	return &controlplanev1.Plan{Key: r.GetKey(), Version: 2, Status: "draft"}, nil
}

func TestEveryPlanToolCallsItsOwnRPCAndDeclaresWhatItChanges(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	tests := map[string]struct {
		arguments map[string]any
		want      string
		readOnly  bool
	}{
		"PlanAdmin/ListPlans":         {map[string]any{}, "ListPlans", true},
		"PlanAdmin/GetPlan":           {map[string]any{"key": "pro", "version": 2}, "GetPlan:pro/2", true},
		"PlanAdmin/CreatePlan":        {map[string]any{"key": "pro", "name": "Pro", "currency": "EUR", "base_fee": "49", "included_credits": 1000, "credit_price": "0.0002"}, "CreatePlan:pro/Pro/EUR/49/1000/0.0002", false},
		"PlanAdmin/UpdatePlan":        {map[string]any{"key": "pro", "based_on_version": 3, "name": "Pro", "currency": "EUR", "included_credits": 5}, "UpdatePlan:pro/3/5", false},
		"PlanAdmin/PublishPlan":       {map[string]any{"key": "pro", "version": 3}, "PublishPlan:pro/3", false},
		"PlanAdmin/ArchivePlan":       {map[string]any{"key": "pro", "version": 3}, "ArchivePlan:pro/3", false},
		"PlanAdmin/CreatePlanVersion": {map[string]any{"key": "pro"}, "CreatePlanVersion:pro", false},
	}
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	annotations := map[string]*mcp.ToolAnnotations{}
	for _, tool := range listed.Tools {
		annotations[tool.Name] = tool.Annotations
	}
	for rpc, test := range tests {
		tool := AuthoringToolForMethod[rpc]
		if tool == "" {
			t.Fatalf("%s has no tool", rpc)
		}
		if got := annotations[tool] != nil && annotations[tool].ReadOnlyHint; got != test.readOnly {
			t.Errorf("tool %s read-only = %v, want %v", tool, got, test.readOnly)
		}
		h.plans.reset()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: test.arguments})
		if err != nil || result.IsError {
			t.Fatalf("%s: %+v, %v", tool, result, err)
		}
		if got := h.plans.seen(); len(got) != 1 || got[0] != test.want {
			t.Errorf("tool %s reached %v, want [%s]", tool, got, test.want)
		}
	}
}
