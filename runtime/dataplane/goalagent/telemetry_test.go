// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

// A yes that was not typed is counted by what came of it (robotelos/robotelos#522), not as a decision; a typed yes is a decision.
func TestASpokenYesIsCountedByWhatCameOfIt(t *testing.T) {
	yes := interaction.Outcome{Disposition: interaction.Respond, Approve: true}
	for spoken, want := range map[string]string{
		"":            "decision",
		spokenHeard:   "spoken_yes_heard",
		spokenUnheard: "spoken_yes_unheard",
		spokenGaveUp:  "spoken_yes_gave_up",
	} {
		if got := turnOutcome(yes, spoken); got != want {
			t.Errorf("turnOutcome(yes, %q) = %q, want %q", spoken, got, want)
		}
	}
}
