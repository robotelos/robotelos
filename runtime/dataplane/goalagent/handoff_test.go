// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestAHandoffHoldsBackNoChangeAndAnOrdinaryQuestionDoes(t *testing.T) {
	claim, table := engine.Obligation{ID: "w1", RunID: "claim", Handoff: true}, engine.Obligation{ID: "w2", RunID: "table"}
	for why, c := range map[string]struct {
		open []engine.Obligation
		want bool
	}{
		"nothing is asked": {nil, false}, "a handoff": {[]engine.Obligation{claim}, false},
		"an ordinary question": {[]engine.Obligation{table}, true}, "both": {[]engine.Obligation{claim, table}, true},
	} {
		if got := len(holding(c.open)) > 0; got != c.want {
			t.Errorf("%s: %v", why, got)
		}
	}
}

func TestTheQuestionsThatAnAnswerIsAboutAreThoseItGivesAValueFor(t *testing.T) {
	claim := engine.Obligation{ID: "w1", Ref: "g1", Task: "close", Handoff: true, Asks: []taskplanner.Ask{{Field: "evidence"}}}
	permit := engine.Obligation{ID: "w2", Ref: "g2", Task: "permit", Handoff: true, Asks: []taskplanner.Ask{{Field: "notice"}}}
	open := []engine.Obligation{claim, permit}
	key := fieldKey(open)
	got := aboutOf(open, map[string]interaction.Value{key(permit, permit.Asks[0]): {Value: "doc"}}, nil)
	if len(got) != 1 || !got["w2"] {
		t.Errorf("a value for the permit is about %v", got)
	}
	got = aboutOf(open, nil, map[string]map[string]interaction.Value{"w1": {"remedy": {Value: "refund"}}})
	if len(got) != 1 || !got["w1"] {
		t.Errorf("a correction of the claim is about %v", got)
	}
	if got = aboutOf(open, nil, nil); len(got) != 0 {
		t.Errorf("no value is about %v", got)
	}
}
