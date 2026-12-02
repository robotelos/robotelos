// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/planning/taskplanner"
)

func planOf(digest, remindInput string) *taskplanner.Plan {
	return &taskplanner.Plan{
		Digest: digest,
		Pins:   []taskplanner.CapabilityPin{{Capability: "restaurant.reserve", Version: "1"}, {Capability: "reminder.create", Version: "1"}},
		Steps: []taskplanner.Step{
			{Key: "table", Capability: "restaurant.reserve", Input: json.RawMessage(`{"party_size":2}`)},
			{Key: "remind", Capability: "reminder.create", Input: json.RawMessage(remindInput)},
		},
	}
}

// What a step does names its Operation, not the plan it is in: after a revision the same step has the
// same key, finds its row in the ledger and is not sent again; a step that changed has a new key.
func TestAnOperationIsNamedAfterWhatTheStepDoesAndNotAfterThePlan(t *testing.T) {
	a := planOf("sha256:aaaaaaaaaaaaaaaa", `{"at":"09:00"}`)
	b := planOf("sha256:bbbbbbbbbbbbbbbb", `{"at":"10:00"}`)
	if opKeyFor(a, "cap:table") != opKeyFor(b, "cap:table") {
		t.Errorf("the same table in a revised plan is the same Operation: %s vs %s", opKeyFor(a, "cap:table"), opKeyFor(b, "cap:table"))
	}
	if opKeyFor(a, "cap:remind") == opKeyFor(b, "cap:remind") {
		t.Error("another time is another Operation")
	}
	if k := opKeyFor(a, "cap:table"); !strings.HasPrefix(k, "c/") || !strings.HasSuffix(k, "/table") {
		t.Errorf("the key keeps its shape, so that a capability step is told from the rest: %s", k)
	}
}
