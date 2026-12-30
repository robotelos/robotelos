// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

// A watch that takes a reading is not told as working, in a goal and in the round of a standing goal; any other change is told.
func TestAReadingOfAWatchIsNoChange(t *testing.T) {
	watching := protocol.GoalContent{State: "WATCHING", Left: 1, Until: "2030-01-01T00:00:00Z"}
	round := protocol.GoalContent{State: "REPEATS", Round: &protocol.GoalRound{State: "WATCHING"}}
	for name, c := range map[string]struct {
		was, now protocol.GoalContent
		same     bool
	}{
		"a reading":              {watching, protocol.GoalContent{State: "WORKING", Left: 1}, true},
		"a step was done":        {watching, protocol.GoalContent{State: "WORKING", Done: 1}, false},
		"a yes is asked":         {watching, protocol.GoalContent{State: "NEEDS_APPROVAL", Left: 1}, false},
		"a reading of a round":   {round, protocol.GoalContent{State: "REPEATS", Round: &protocol.GoalRound{State: "WORKING"}}, true},
		"the round was achieved": {round, protocol.GoalContent{State: "REPEATS", Round: &protocol.GoalRound{State: "ACHIEVED"}}, false},
	} {
		if got := reading(c.was, c.now); got != c.same {
			t.Errorf("%s: %v", name, got)
		}
		if r := c.now.Round; r != nil && r.State == "WATCHING" {
			t.Errorf("%s: the content to tell was changed", name)
		}
	}
}
