// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"fmt"
	"strings"
	"testing"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The rules a request must meet are declared on the messages in platform.proto (buf.validate) and checked by
// protovalidate on every transport. These tests pin the declaration for the requests that change a stored resource
// in place: they name the version they were built on, or force.

func validate(t *testing.T, message proto.Message) error {
	t.Helper()
	v, err := protovalidate.New()
	if err != nil {
		t.Fatalf("create validator: %v", err)
	}
	if err := v.Validate(message); err != nil {
		return fmt.Errorf("validate: %w", err)
	}
	return nil
}

func TestAChangeThatNamesItsVersionOrForcesPasses(t *testing.T) {
	policy := &controlplanev1.PromotionPolicy{RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 2}
	for name, message := range map[string]proto.Message{
		"policy with a version":     &controlplanev1.SetPromotionPolicyRequest{AccountId: "a", Environment: "prod", Policy: policy, ExpectedVersion: new(int32(3))},
		"policy forced":             &controlplanev1.SetPromotionPolicyRequest{AccountId: "a", Environment: "prod", Policy: policy, Force: true},
		"switch with a version":     &controlplanev1.SetEnvironmentEnabledRequest{AccountId: "a", Environment: "stg", Enabled: true, ExpectedVersion: new(int32(1))},
		"switch forced":             &controlplanev1.SetEnvironmentEnabledRequest{AccountId: "a", Environment: "stg", Force: true},
		"draft with a revision":     &controlplanev1.UpdateAgentDraftRequest{AccountId: "a", AgentId: "x", ExpectedRevision: 4, Spec: &controlplanev1.AgentSpec{ModelVersionId: "m"}},
		"draft forced, no revision": &controlplanev1.UpdateAgentDraftRequest{AccountId: "a", AgentId: "x", Force: true, Spec: &controlplanev1.AgentSpec{ModelVersionId: "m"}},
	} {
		if err := validate(t, message); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAChangeThatNamesNoVersionAndDoesNotForceIsRefusedNamingTheRule(t *testing.T) {
	policy := &controlplanev1.PromotionPolicy{RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 2}
	for name, message := range map[string]proto.Message{
		"policy with neither": &controlplanev1.SetPromotionPolicyRequest{AccountId: "a", Environment: "prod", Policy: policy},
		"switch with neither": &controlplanev1.SetEnvironmentEnabledRequest{AccountId: "a", Environment: "stg", Enabled: true},
	} {
		err := validate(t, message)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), "expected") {
			t.Errorf("%s: the error does not name the rule: %v", name, err)
		}
	}
}

func TestTheIdentifiersAndLimitsOfAnInPlaceChangeAreChecked(t *testing.T) {
	policy := &controlplanev1.PromotionPolicy{RequireApproval: true, ApproverRoles: []string{"owner"}, MinApprovals: 2}
	for name, message := range map[string]proto.Message{
		"no account":             &controlplanev1.SetPromotionPolicyRequest{Environment: "prod", Policy: policy, Force: true},
		"an unknown environment": &controlplanev1.SetPromotionPolicyRequest{AccountId: "a", Environment: "beta", Policy: policy, Force: true},
		"no policy":              &controlplanev1.SetPromotionPolicyRequest{AccountId: "a", Environment: "prod", Force: true},
		"nine approvals":         &controlplanev1.SetPromotionPolicyRequest{AccountId: "a", Environment: "prod", Force: true, Policy: &controlplanev1.PromotionPolicy{ApproverRoles: []string{"owner"}, MinApprovals: 9}},
		"a deadline over a day":  &controlplanev1.SetPromotionPolicyRequest{AccountId: "a", Environment: "prod", Force: true, Policy: &controlplanev1.PromotionPolicy{ApproverRoles: []string{"owner"}, MinApprovals: 1, ProgressDeadlineSeconds: 90000}},
		"a negative version":     &controlplanev1.SetEnvironmentEnabledRequest{AccountId: "a", Environment: "stg", ExpectedVersion: new(int32(-1))},
		"switch of an unknown":   &controlplanev1.SetEnvironmentEnabledRequest{AccountId: "a", Environment: "x", Force: true},
		"draft without an agent": &controlplanev1.UpdateAgentDraftRequest{AccountId: "a", Force: true, Spec: &controlplanev1.AgentSpec{ModelVersionId: "m"}},
		"draft without a spec":   &controlplanev1.UpdateAgentDraftRequest{AccountId: "a", AgentId: "x", Force: true},
		"a negative revision":    &controlplanev1.UpdateAgentDraftRequest{AccountId: "a", AgentId: "x", ExpectedRevision: -1, Force: true, Spec: &controlplanev1.AgentSpec{ModelVersionId: "m"}},
	} {
		if err := validate(t, message); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
