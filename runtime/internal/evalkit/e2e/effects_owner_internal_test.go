// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// Runs next to each other share the provider. An effect that says whose it is counts for that conversation only; an effect that says nothing
// (an older provider) is judged by the record taken before the run, as it was.
func TestAnEffectCountsForTheConversationThatCausedIt(t *testing.T) {
	one := 1
	want := []evals.EffectExpectation{{Capability: "restaurant.reserve", Max: &one}}
	effects := []providerEffect{
		{Capability: "restaurant.reserve", IdempotencyKey: "run_a/1", ConversationID: "conv_mine", Input: []byte(`{}`)},
		{Capability: "restaurant.reserve", IdempotencyKey: "run_b/1", ConversationID: "conv_other", Input: []byte(`{}`)}, // a test next to mine
	}
	for _, f := range checkEffects(want, effects, map[string]bool{}, "conv_mine") {
		if !f.Pass {
			t.Errorf("the effect of another conversation was counted: %+v", f)
		}
	}
	// With no record of who caused it, the effects that were not there before the run count, as before.
	legacy := []providerEffect{{Capability: "restaurant.reserve", IdempotencyKey: "k1", Input: []byte(`{}`)}, {Capability: "restaurant.reserve", IdempotencyKey: "k2", Input: []byte(`{}`)}}
	got := checkEffects(want, legacy, map[string]bool{}, "conv_mine")
	if len(got) != 1 || got[0].Pass || !strings.Contains(got[0].Detail, "2 new") {
		t.Errorf("without a record of the owner, new effects count: %+v", got)
	}
	// An effect that is not mine and was there before is not counted either.
	if f := checkEffects(want, legacy[:1], map[string]bool{"restaurant.reserve\x00k1": true}, "conv_mine"); !f[0].Pass {
		t.Errorf("an effect from before the run was counted: %+v", f)
	}
}
