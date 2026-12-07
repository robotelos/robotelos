// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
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

// A step of a capability is one Operation of the whole conversation: when the person asks for the same thing again, it is a new run, but
// the provider is sent the same idempotency key, so it books once. Another conversation, another step, and an Operation that is no
// capability step (a model call, the report) keep the key of their run.
func TestTheSameStepInTwoRunsOfAConversationHasOneIdempotencyKey(t *testing.T) {
	first := &runState{ID: "run_1", Conversation: "conv_a"}
	second := &runState{ID: "run_2", Conversation: "conv_a"}
	other := &runState{ID: "run_3", Conversation: "conv_b"}
	step, in := "c/2133d56f/reserve", "sha256:0123456789abcdef0123456789abcdef"
	if idemKeyFor(first, step, in) != idemKeyFor(second, step, in) {
		t.Errorf("the same step with the same input in one conversation: %q vs %q", idemKeyFor(first, step, in), idemKeyFor(second, step, in))
	}
	if idemKeyFor(first, step, in) == idemKeyFor(other, step, in) {
		t.Error("another conversation is another booking")
	}
	if idemKeyFor(first, step, in) == idemKeyFor(first, "c/9999aaaa/reserve", in) {
		t.Error("another step is another operation")
	}
	if idemKeyFor(first, step, in) == idemKeyFor(second, step, "sha256:fedcba9876543210fedcba9876543210") {
		t.Error("the same step with another input is another booking: a value bound from an earlier step may differ in a later run")
	}
	for _, key := range []string{"r/g1/achieved", "m/1", "t/call_1"} {
		if idemKeyFor(first, key, in) == idemKeyFor(second, key, in) || idemKeyFor(first, key, in) != "run_1/"+key {
			t.Errorf("%s keeps the key of its run: %q", key, idemKeyFor(first, key, in))
		}
	}
	if got := idemKeyFor(&runState{ID: "run_4"}, step, in); got != "run_4/"+step {
		t.Errorf("a run with no conversation keeps the key of its run: %q", got)
	}
}
