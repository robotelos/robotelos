// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

var oneAsk = []taskplanner.Ask{{Capability: "reminder.create", Field: "at", Reason: taskplanner.AskMissing}}

// The idea is from interactions.ts of the predecessor: asking is bounded, so a person who cannot
// or will not give a value is not asked for ever.
func TestAMissingValueIsAskedUntilTheLimitAndThenTheRunIsBlocked(t *testing.T) {
	for _, tt := range []struct {
		name  string
		asks  []taskplanner.Ask
		asked int
		max   int
		want  taskplanner.InteractionKind
		next  int // the count of questions after this one
	}{
		{"nothing is missing", nil, 0, 2, taskplanner.InteractionReady, 0},
		{"the first question", oneAsk, 0, 2, taskplanner.InteractionAsk, 1},
		{"the second question", oneAsk, 1, 2, taskplanner.InteractionAsk, 2},
		{"the limit is reached: no third question", oneAsk, 2, 2, taskplanner.InteractionBlocked, 2},
		{"past the limit stays blocked", oneAsk, 5, 2, taskplanner.InteractionBlocked, 5},
		{"the default limit applies when none is given", oneAsk, taskplanner.DefaultMaxAsks, 0, taskplanner.InteractionBlocked, taskplanner.DefaultMaxAsks},
		{"a limit of one asks once", oneAsk, 1, 1, taskplanner.InteractionBlocked, 1},
	} {
		got := taskplanner.NextInteraction(tt.asks, tt.asked, tt.max)
		if got.Kind != tt.want || got.Asked != tt.next {
			t.Errorf("%s: %+v, want %s and %d asked", tt.name, got, tt.want, tt.next)
		}
		if tt.want != taskplanner.InteractionReady && len(got.Asks) != len(tt.asks) {
			t.Errorf("%s: the asks travel with the interaction: %+v", tt.name, got)
		}
	}
}

func TestAConfirmationCountsAsAQuestionToo(t *testing.T) {
	confirm := []taskplanner.Ask{{Capability: "restaurant.reserve", Field: "time", Reason: taskplanner.AskConfirm}}
	if got := taskplanner.NextInteraction(confirm, 0, 2); got.Kind != taskplanner.InteractionAsk {
		t.Errorf("%+v", got)
	}
	if got := taskplanner.NextInteraction(confirm, 2, 2); got.Kind != taskplanner.InteractionBlocked {
		t.Errorf("a guess is not confirmed for ever either: %+v", got)
	}
}

func TestTheAnswersAreAddedToTheRequestInTheOrderTheyCame(t *testing.T) {
	for _, tt := range []struct {
		request string
		answers []string
		want    string
	}{
		{"Remind me to call mom", nil, "Remind me to call mom"},
		{"Remind me to call mom", []string{"tomorrow at 9"}, "Remind me to call mom\ntomorrow at 9"},
		{"Remind me to call mom", []string{"tomorrow", "at 9"}, "Remind me to call mom\ntomorrow\nat 9"},
		{"Remind me to call mom", []string{"  ", "at 9"}, "Remind me to call mom\nat 9"}, // an empty answer says nothing
	} {
		if got := taskplanner.RequestWithAnswers(tt.request, tt.answers); got != tt.want {
			t.Errorf("%q + %q = %q, want %q", tt.request, tt.answers, got, tt.want)
		}
	}
}
