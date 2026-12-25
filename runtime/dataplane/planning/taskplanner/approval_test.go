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

func TestInAnUnattendedRunEveryEffectWaitsForAYesAndNothingElseDoes(t *testing.T) {
	act := func(id string, change func(*CapabilityDef)) CapabilityDef {
		d := restaurantDef()
		d.ID, d.Kind, d.RequiresApproval, d.NotifyOnly = id, KindAction, false, false
		change(&d)
		return d
	}
	reg, err := NewRegistry(
		act("table.book", func(*CapabilityDef) {}),
		act("order.place", func(d *CapabilityDef) { d.RequiresApproval = true }),
		act("note.send", func(d *CapabilityDef) { d.NotifyOnly = true }),
		act("alarm.set", func(d *CapabilityDef) { d.NotifyOnly, d.RequiresApproval = true, true }),
		act("price.get", func(d *CapabilityDef) { d.Kind = KindQuery }),
	)
	if err != nil {
		t.Fatal(err)
	}
	plan := Plan{Format: Format, Digest: "before"}
	for _, c := range []string{"table.book", "order.place", "note.send", "alarm.set", "price.get", "gone.away"} {
		def, _ := reg.Lookup(c)
		plan.Steps = append(plan.Steps, Step{Key: c, Capability: c, Approval: def.RequiresApproval})
	}
	got, err := plan.Unattended(reg)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"table.book": true, "order.place": true, "alarm.set": true, "gone.away": true}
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

func TestOnlyAnActionCanBeNotifyOnly(t *testing.T) {
	d := restaurantDef()
	d.Kind, d.NotifyOnly = KindQuery, true
	if _, err := NewRegistry(d); err == nil {
		t.Error("a QUERY that says it only notifies is accepted")
	}
}
