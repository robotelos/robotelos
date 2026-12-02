// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"testing"
)

func TestACapabilityThatNeedsApprovalMakesTheStepsThatUseItNeedIt(t *testing.T) {
	def := reminderDef()
	def.RequiresApproval = true
	reg, err := NewRegistry(def, restaurantDef())
	if err != nil {
		t.Fatal(err)
	}
	a, err := DecodeAnswer([]byte(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := DerivePlan(*a.Plan, reg)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Admit(context.Background(), "acct", p, reg, allowAllPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range plan.Steps {
		if want := s.Key == "remind"; s.Approval != want {
			t.Errorf("step %s: needs approval %v, want %v", s.Key, s.Approval, want)
		}
	}
	// The flag is part of the plan: a plan without approvals keeps the digest it had.
	plain, _ := NewRegistry(reminderDef(), restaurantDef())
	p2, _ := DerivePlan(*a.Plan, plain)
	plan2, _ := Admit(context.Background(), "acct", p2, plain, allowAllPolicy{})
	if plan.Digest == plan2.Digest {
		t.Error("a plan that asks the person is another plan than one that does not")
	}
}

func TestAnApprovalIsForExactlyThisStepOfThisPlanWithThisInput(t *testing.T) {
	reg, _ := NewRegistry(reminderDef(), restaurantDef())
	build := func(party string) Plan {
		a, _ := DecodeAnswer([]byte(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
		  {"key":"table","capability":"restaurant.book","input":{"party_size":` + party + `}}]}`))
		p, err := DerivePlan(*a.Plan, reg)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := Admit(context.Background(), "acct", p, reg, allowAllPolicy{})
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	two, three := build("2"), build("3")
	fp := ApprovalFingerprint(two, two.Steps[0])
	if fp == "" || fp != ApprovalFingerprint(two, two.Steps[0]) {
		t.Fatalf("the fingerprint is the same every time: %q", fp)
	}
	if fp == ApprovalFingerprint(three, three.Steps[0]) {
		t.Error("another input is another fingerprint: an approval for two must not allow three")
	}
	other := two.Steps[0]
	other.Key = "another"
	if fp == ApprovalFingerprint(two, other) {
		t.Error("another step is another fingerprint")
	}
	other = two.Steps[0]
	other.Capability = "taxi.book"
	if fp == ApprovalFingerprint(two, other) {
		t.Error("another capability is another fingerprint")
	}
}

// The states of an approval and what may happen to it: only an open one can be decided, a
// decision is final, and a late or repeated one is refused so that the first stays.
func TestAnApprovalMovesFromOpenToOneEndAndStaysThere(t *testing.T) {
	for _, tc := range []struct {
		from  string
		event string
		to    string
		ok    bool
	}{
		{ApprovalOpen, ApprovalApprove, ApprovalApproved, true},
		{ApprovalOpen, ApprovalReject, ApprovalRejected, true},
		{ApprovalOpen, ApprovalExpire, ApprovalExpired, true},
		{ApprovalOpen, ApprovalCancel, ApprovalCancelled, true},
		{ApprovalOpen, ApprovalSupersede, ApprovalSuperseded, true},
		{ApprovalApproved, ApprovalCancel, ApprovalCancelled, true}, // approved, not yet sent
		{ApprovalApproved, ApprovalReject, "", false},
		{ApprovalRejected, ApprovalApprove, "", false},
		{ApprovalExpired, ApprovalApprove, "", false},
		{ApprovalSuperseded, ApprovalApprove, "", false},
		{ApprovalCancelled, ApprovalApprove, "", false},
		{ApprovalOpen, "SHRUG", "", false},
	} {
		got, ok := NextApprovalState(tc.from, tc.event)
		if ok != tc.ok || got != tc.to {
			t.Errorf("%s + %s: got %q %v, want %q %v", tc.from, tc.event, got, ok, tc.to, tc.ok)
		}
	}
	if got, ok := NextApprovalState(ApprovalApproved, ApprovalApprove); !ok || got != ApprovalApproved {
		t.Error("deciding the same thing twice is the same decision, not an error")
	}
}
