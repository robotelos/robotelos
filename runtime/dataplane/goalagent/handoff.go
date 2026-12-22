// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"slices"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// The question of a handoff (engine.Obligation.Handoff) is open for days, while the person talks about other things. An ordinary question
// is put again with every turn that does not answer it and holds back changes of the work; for a handoff that would be a reminder with
// each message and work that cannot be changed for weeks.

// holding are the ordinary questions among those that are open: the work they are about cannot be changed now.
func holding(obligations []engine.Obligation) []engine.Obligation {
	return slices.DeleteFunc(slices.Clone(obligations), func(o engine.Obligation) bool { return o.Handoff })
}

// handedOver is the fact that puts the question of a handoff whole, with what was prepared for the person, as when it was handed over.
func handedOver(facts []narrator.Fact, o engine.Obligation) []narrator.Fact {
	for _, f := range facts {
		o.HandOver(f.Data)
	}
	return facts
}

// aboutOf are the questions for which the person gave a value or corrected one.
func aboutOf(obligations []engine.Obligation, values map[string]interaction.Value, corrections map[string]map[string]interaction.Value) map[string]bool {
	key := fieldKey(obligations)
	out := map[string]bool{}
	for _, o := range obligations {
		if len(corrections[o.ID]) > 0 {
			out[o.ID] = true
		}
		for _, ask := range o.Asks {
			if _, given := values[key(o, ask)]; given {
				out[o.ID] = true
			}
		}
	}
	return out
}
