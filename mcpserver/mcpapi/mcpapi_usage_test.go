// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeUsage records which RPC a tool reached and with what.
type fakeUsage struct {
	controlplanev1.UnimplementedUsageServer
	controlplanev1.UnimplementedUsageAdminServer
	mu    sync.Mutex
	calls []string
}

func (f *fakeUsage) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeUsage) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeUsage) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
}

func (f *fakeUsage) GetUsage(_ context.Context, r *controlplanev1.GetUsageRequest) (*controlplanev1.UsageReport, error) {
	f.record("GetUsage:" + r.GetAccountId())
	return &controlplanev1.UsageReport{AccountId: r.GetAccountId(), UsedCredits: 5}, nil
}

func (f *fakeUsage) GetUsageAllowance(_ context.Context, r *controlplanev1.GetUsageAllowanceRequest) (*controlplanev1.UsageAllowance, error) {
	f.record("GetUsageAllowance:" + r.GetAccountId())
	return &controlplanev1.UsageAllowance{AccountId: r.GetAccountId(), Credits: 10, Version: 2}, nil
}

func (f *fakeUsage) SetUsageAllowance(_ context.Context, r *controlplanev1.SetUsageAllowanceRequest) (*controlplanev1.UsageAllowance, error) {
	f.record(fmt.Sprintf("SetUsageAllowance:%s/%d/%d", r.GetAccountId(), r.GetCredits(), r.GetBasedOnVersion()))
	return &controlplanev1.UsageAllowance{AccountId: r.GetAccountId(), Credits: r.GetCredits(), Version: r.GetBasedOnVersion() + 1}, nil
}

func (f *fakeUsage) SuspendUsageAllowance(_ context.Context, r *controlplanev1.SuspendUsageAllowanceRequest) (*controlplanev1.UsageAllowance, error) {
	f.record(fmt.Sprintf("SuspendUsageAllowance:%s/%v/%s", r.GetAccountId(), r.GetSuspended(), r.GetReason()))
	return &controlplanev1.UsageAllowance{AccountId: r.GetAccountId(), Suspended: r.GetSuspended(), SuspendedReason: r.GetReason()}, nil
}

func (f *fakeUsage) ListMemberBudgets(_ context.Context, r *controlplanev1.ListMemberBudgetsRequest) (*controlplanev1.ListMemberBudgetsResponse, error) {
	f.record("ListMemberBudgets:" + r.GetAccountId())
	return &controlplanev1.ListMemberBudgetsResponse{}, nil
}

func (f *fakeUsage) SetMemberBudget(_ context.Context, r *controlplanev1.SetMemberBudgetRequest) (*controlplanev1.MemberBudget, error) {
	f.record(fmt.Sprintf("SetMemberBudget:%s/%s/%d/%d", r.GetAccountId(), r.GetMember(), r.GetCredits(), r.GetBasedOnVersion()))
	return &controlplanev1.MemberBudget{AccountId: r.GetAccountId(), Member: r.GetMember(), Credits: r.GetCredits()}, nil
}

func (f *fakeUsage) ClearMemberBudget(_ context.Context, r *controlplanev1.ClearMemberBudgetRequest) (*emptypb.Empty, error) {
	f.record(fmt.Sprintf("ClearMemberBudget:%s/%s", r.GetAccountId(), r.GetMember()))
	return &emptypb.Empty{}, nil
}

func TestEveryUsageToolCallsItsOwnRPCAndDeclaresWhatItChanges(t *testing.T) {
	h := newHarness(t)
	session := h.connect(t, h.token(nil))
	tests := map[string]struct {
		arguments map[string]any
		want      string
		readOnly  bool
	}{
		"Usage/GetUsage":                   {map[string]any{"account_id": "a1"}, "GetUsage:a1", true},
		"Usage/ListMemberBudgets":          {map[string]any{"account_id": "a1"}, "ListMemberBudgets:a1", true},
		"Usage/SetMemberBudget":            {map[string]any{"account_id": "a1", "member": "u1", "credits": 0, "based_on_version": 3}, "SetMemberBudget:a1/u1/0/3", false},
		"Usage/ClearMemberBudget":          {map[string]any{"account_id": "a1", "member": "u1"}, "ClearMemberBudget:a1/u1", false},
		"UsageAdmin/GetUsageAllowance":     {map[string]any{"account_id": "a1"}, "GetUsageAllowance:a1", true},
		"UsageAdmin/SetUsageAllowance":     {map[string]any{"account_id": "a1", "credits": 400, "based_on_version": 2}, "SetUsageAllowance:a1/400/2", false},
		"UsageAdmin/SuspendUsageAllowance": {map[string]any{"account_id": "a1", "suspended": true, "reason": "abuse"}, "SuspendUsageAllowance:a1/true/abuse", false},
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
		h.usage.reset()
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: test.arguments})
		if err != nil || result.IsError {
			t.Fatalf("%s: %+v, %v", tool, result, err)
		}
		if got := h.usage.seen(); len(got) != 1 || got[0] != test.want {
			t.Errorf("tool %s reached %v, want [%s]", tool, got, test.want)
		}
	}
}
