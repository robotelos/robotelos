// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A stored plan may still name an output a capability has renamed (currentVersionId, releaseId, versions). The result no longer
// has it, and the plan ends in the refusal the engine already gives for a missing field: nothing is sent and nothing panics.
func TestAStoredPlanThatNamesARenamedOutputIsRefused(t *testing.T) {
	result := json.RawMessage(`{"id":"agent-1","currentReleaseId":"r1","releases":[]}`)
	for _, old := range []string{"currentVersionId", "releaseId", "versions"} {
		p := &taskplanner.Plan{
			Digest: "sha256:aaaaaaaaaaaaaaaa",
			Pins:   []taskplanner.CapabilityPin{{Capability: "platform.agents.get", Version: "1"}},
			Steps: []taskplanner.Step{
				{Key: "read", Capability: "platform.agents.get", Input: json.RawMessage(`{"agentId":"agent-1"}`), Produces: map[string]string{"read.old": old}},
				{Key: "next", Capability: "platform.agents.get", Input: json.RawMessage(`{}`), Bindings: map[string]taskplanner.Binding{"agentId": {Step: "read", Output: old}}},
			},
		}
		read := op{Key: opKeyFor(p, "cap:read"), Capability: "platform.agents.get", State: "SUCCEEDED", Result: result}
		if _, err := factsFor(p, read, result); err == nil || !strings.Contains(err.Error(), `has no field "`+old+`"`) {
			t.Errorf("produces %s: err = %v, want a refusal that it has no such field", old, err)
		}
		st := &runState{Plan: p, Ops: map[string]op{read.Key: read}}
		if in, err := (&Engine{}).resolveBindings(st, "next", p.Steps[1].Input); err == nil || !strings.Contains(err.Error(), `has no "`+old+`"`) {
			t.Errorf("binds %s: input %s, err = %v, want a refusal", old, in, err)
		}
	}
}
