// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"context"
	"testing"
)

func TestACapabilityThatNeedsApprovalMakesTheStepsThatUseItNeedIt(t *testing.T) {
	def := reminderDef()
	def.Approval = AskAlways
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

// ruled is a capability of the kind that declares the rule.
func ruled(id, kind string, rule ApprovalRule) CapabilityDef {
	d := restaurantDef()
	d.ID, d.Kind, d.Approval = id, kind, rule
	return d
}

func TestACapabilityAsksAsItsOwnerDeclared(t *testing.T) {
	for _, tc := range []struct {
		kind                 string
		rule                 ApprovalRule
		attended, unattended bool
	}{
		{KindAction, AskAlways, true, true},
		{KindAction, AskUnattended, false, true},
		{KindAction, AskNever, false, false},
		{KindAction, "", true, true},      // the registry refuses it; a catalog that is no registry asks
		{KindAction, "maybe", true, true}, // so does a rule nobody knows
		{KindQuery, "", false, false},
		{KindQuery, AskAlways, true, true}, // a read can ask too, such as one that costs the person money
	} {
		d := ruled("x.do", tc.kind, tc.rule)
		if a, u := d.AsksFirst(false), d.AsksFirst(true); a != tc.attended || u != tc.unattended {
			t.Errorf("%s %q: asks %v attended and %v unattended, want %v and %v", tc.kind, tc.rule, a, u, tc.attended, tc.unattended)
		}
	}
}

func TestARegistryRefusesAnActionThatDoesNotSayWhetherItAsks(t *testing.T) {
	for _, d := range []CapabilityDef{ruled("x.do", KindAction, ""), ruled("x.do", KindAction, "maybe"), ruled("x.get", KindQuery, "maybe")} {
		if _, err := NewRegistry(d); err == nil {
			t.Errorf("%s with the rule %q is accepted", d.Kind, d.Approval)
		}
	}
	if _, err := NewRegistry(ruled("x.do", KindAction, AskNever), ruled("x.get", KindQuery, "")); err != nil {
		t.Error(err)
	}
}

func TestInAnUnattendedRunAStepWaitsAsItsCapabilityDeclares(t *testing.T) {
	reg, err := NewRegistry(
		ruled("order.place", KindAction, AskAlways),
		ruled("note.change", KindAction, AskUnattended),
		ruled("note.send", KindAction, AskNever),
		ruled("price.get", KindQuery, ""),
	)
	if err != nil {
		t.Fatal(err)
	}
	plan := Plan{Format: Format, Digest: "before"}
	for _, c := range []string{"order.place", "note.change", "note.send", "price.get", "gone.away"} {
		plan.Steps = append(plan.Steps, Step{Key: c, Capability: c})
	}
	got, err := plan.Unattended(reg)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"order.place": true, "note.change": true, "gone.away": true}
	for _, s := range got.Steps {
		if s.Approval != want[s.Key] {
			t.Errorf("%s: waits for a yes %v, want %v", s.Key, s.Approval, want[s.Key])
		}
	}
	if d, _ := digest(got); got.Digest != d {
		t.Error("the digest is not that of the changed plan")
	}
	if plan.Steps[0].Approval {
		t.Error("the plan that was given is changed")
	}
}
