// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// fakeUsageClient answers the budget calls and records what the commands sent.
type fakeUsageClient struct {
	controlplanev1.UsageClient
	budgets []*controlplanev1.MemberBudget
	listed  *controlplanev1.ListMemberBudgetsRequest
	set     *controlplanev1.SetMemberBudgetRequest
	cleared *controlplanev1.ClearMemberBudgetRequest
	report  *controlplanev1.UsageReport
}

func (f *fakeUsageClient) GetUsage(context.Context, *controlplanev1.GetUsageRequest, ...grpc.CallOption) (*controlplanev1.UsageReport, error) {
	return f.report, nil
}

func (f *fakeUsageClient) ListMemberBudgets(_ context.Context, r *controlplanev1.ListMemberBudgetsRequest, _ ...grpc.CallOption) (*controlplanev1.ListMemberBudgetsResponse, error) {
	f.listed = r
	return &controlplanev1.ListMemberBudgetsResponse{Budgets: f.budgets}, nil
}

func (f *fakeUsageClient) SetMemberBudget(_ context.Context, r *controlplanev1.SetMemberBudgetRequest, _ ...grpc.CallOption) (*controlplanev1.MemberBudget, error) {
	f.set = r
	return &controlplanev1.MemberBudget{AccountId: r.GetAccountId(), Member: r.GetMember(), Credits: r.GetCredits(), Version: r.GetBasedOnVersion() + 1}, nil
}

func (f *fakeUsageClient) ClearMemberBudget(_ context.Context, r *controlplanev1.ClearMemberBudgetRequest, _ ...grpc.CallOption) (*emptypb.Empty, error) {
	f.cleared = r
	return &emptypb.Empty{}, nil
}

func TestUsageBudgetListShowsEveryMemberAndSaysWhenThereAreNone(t *testing.T) {
	f := &fakeUsageClient{budgets: []*controlplanev1.MemberBudget{
		{Member: "u-1", Credits: 100, Version: 2, UsedCredits: 40},
		{Member: "u-2", Credits: 0, Version: 1, UsedCredits: 0, Exhausted: true},
	}}
	out, err := runInvocation(t, platformClients{Usage: f}, "usage", "budget", "list", "acct-1")
	if err != nil {
		t.Fatal(err)
	}
	if f.listed.GetAccountId() != "acct-1" || !strings.Contains(out, "u-1") || !strings.Contains(out, "within budget") || !strings.Contains(out, "exhausted") {
		t.Errorf("sent %v, output = %q", f.listed, out)
	}
	empty := &fakeUsageClient{}
	if out, err = runInvocation(t, platformClients{Usage: empty}, "usage", "budget", "list", "acct-1"); err != nil || !strings.Contains(out, "no member budgets") {
		t.Errorf("empty list: %q, %v", out, err)
	}
	if _, err = runInvocation(t, platformClients{Usage: f}, "usage", "budget", "list", "acct-1", "-o", "json"); err != nil {
		t.Errorf("json: %v", err)
	}
}

func TestUsageBudgetSetAndClearSendWhatWasTyped(t *testing.T) {
	f := &fakeUsageClient{}
	out, err := runInvocation(t, platformClients{Usage: f}, "usage", "budget", "set", "acct-1", "u-1", "--credits", "0", "--based-on-version", "3")
	if err != nil {
		t.Fatal(err)
	}
	if r := f.set; r.GetAccountId() != "acct-1" || r.GetMember() != "u-1" || r.GetCredits() != 0 || r.GetBasedOnVersion() != 3 || !strings.Contains(out, "u-1") {
		t.Errorf("sent %v, output = %q (zero credits is a budget of zero and must be sent)", f.set, out)
	}
	if out, err = runInvocation(t, platformClients{Usage: f}, "usage", "budget", "clear", "acct-1", "u-1"); err != nil {
		t.Fatal(err)
	}
	if f.cleared.GetMember() != "u-1" || !strings.Contains(out, "cleared") {
		t.Errorf("sent %v, output = %q", f.cleared, out)
	}
}

func TestUsageBudgetUsageErrorsFailBeforeAnyCall(t *testing.T) {
	for name, args := range map[string][]string{
		"set no credits":  {"usage", "budget", "set", "acct-1", "u-1"},
		"set negative":    {"usage", "budget", "set", "acct-1", "u-1", "--credits", "-5"},
		"set no member":   {"usage", "budget", "set", "acct-1", "--credits", "5"},
		"set bad format":  {"usage", "budget", "set", "acct-1", "u-1", "--credits", "5", "-o", "yaml"},
		"clear no member": {"usage", "budget", "clear", "acct-1"},
		"clear extra":     {"usage", "budget", "clear", "acct-1", "u-1", "u-2"},
		"list no account": {"usage", "budget", "list"},
		"list bad format": {"usage", "budget", "list", "acct-1", "-o", "yaml"},
	} {
		f := &fakeUsageClient{}
		if _, err := runInvocation(t, platformClients{Usage: f}, args...); err == nil {
			t.Errorf("%s was accepted", name)
		}
		if f.listed != nil || f.set != nil || f.cleared != nil {
			t.Errorf("%s reached the server", name)
		}
	}
}

func TestUsageShowNamesTheVoiceMinutesOnlyWhenThereAreSome(t *testing.T) {
	for _, tc := range []struct {
		minutes float64
		want    string
	}{{12.5, "voice      12.5 minutes"}, {0, ""}} {
		f := &fakeUsageClient{report: &controlplanev1.UsageReport{AccountId: "acct-1", UsedCredits: 5, VoiceMinutes: tc.minutes}}
		out, err := runInvocation(t, platformClients{Usage: f}, "get", "usage", "--account", "acct-1")
		if err != nil {
			t.Fatal(err)
		}
		if tc.want != "" && !strings.Contains(out, tc.want) {
			t.Errorf("output lacks %q:\n%s", tc.want, out)
		}
		if tc.want == "" && strings.Contains(out, "voice") {
			t.Errorf("an account without voice calls shows a voice line:\n%s", out)
		}
	}
}

func TestUsageShowListsCreditsByEnvironmentAndFleet(t *testing.T) {
	f := &fakeUsageClient{report: &controlplanev1.UsageReport{
		AccountId: "acct-1", UsedCredits: 57,
		ByEnvironment: []*controlplanev1.UsageSplitRow{{Name: "prod", Credits: 50}, {Name: "unknown", Credits: 7}},
		ByFleet:       []*controlplanev1.UsageSplitRow{{Name: "prod-eu", Credits: 57}},
	}}
	out, err := runInvocation(t, platformClients{Usage: f}, "get", "usage", "--account", "acct-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"by environment", "prod", "unknown", "by fleet", "prod-eu"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
