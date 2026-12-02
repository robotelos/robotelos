// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"testing"
)

// The name a step carries is part of the stored plan, so the digest covers it, but it is no part of what the step does.
func TestACarriedOperationNameIsInTheDigestAndNotInTheIdentity(t *testing.T) {
	p, err := Compile(Proposal{Steps: []ProposedStep{{Key: "walk", Capability: "route.walk", Input: json.RawMessage(`{}`)}}}, map[string]string{"route.walk": "1"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.WithStepOpKey("walk", "c/00000000/walk")
	if err != nil {
		t.Fatal(err)
	}
	if got.Steps[0].OpKey != "c/00000000/walk" || p.Steps[0].OpKey != "" {
		t.Errorf("the new plan has %q, the old one %q", got.Steps[0].OpKey, p.Steps[0].OpKey)
	}
	if err := got.Verify(); err != nil {
		t.Error(err)
	}
	if got.Digest == p.Digest {
		t.Error("the digest does not cover the name")
	}
	if StepIdentity(got, got.Steps[0]) != StepIdentity(p, p.Steps[0]) {
		t.Error("the name changed what the step is")
	}
	if _, err := p.WithStepOpKey("nothing", "c/00000000/nothing"); !errors.Is(err, ErrNoSuchStep) {
		t.Errorf("a step the plan does not have: %v", err)
	}
}
