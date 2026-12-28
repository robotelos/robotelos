//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The judge of the live lane is told what the agent could use and what of it it called in vain, so that a reply that says it could not is
// not failed for a capability that was tried (robotelos/robotelos#974). Two unrelated ways in vain: the source refused the call, and the
// policy refused the capability before any call.
func TestTheJudgeIsToldWhatWasTriedInVain(t *testing.T) {
	t.Run("the source refused", func(t *testing.T) {
		w, _, _ := tableWorld(t, func(r *Restaurant) *pickyRestaurant {
			return &pickyRestaurant{Restaurant: r, refuse: map[int]bool{2: true}}
		})
		w.start(w.engine("engine-1", engine.Hooks{}))
		w.ask(askTable, "On it")
		w.eventually("the run to complete", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
		})
		offer := w.judgedOffer()
		if !slices.Equal(offer.Tried, []string{"restaurant.reserve"}) || !slices.Contains(offer.Capabilities, "restaurant.reserve") {
			t.Errorf("told %+v", offer)
		}
	})
	t.Run("the policy refused", func(t *testing.T) {
		w := plannerWorld(t, ReserveAnswer)
		w.policy.Deny("restaurant.reserve")
		w.start(w.engine("engine-1", engine.Hooks{}))
		w.ask("Book a table for two at 19:00", "On it")
		w.eventually("the policy to be asked", func() bool { return len(w.policy.Refused()) > 0 })
		offer := w.judgedOffer()
		if !slices.Equal(offer.Tried, []string{"restaurant.reserve"}) {
			t.Errorf("told %+v", offer)
		}
	})
	t.Run("nothing in vain", func(t *testing.T) {
		w := plannerWorld(t, ReserveAnswer)
		w.start(w.engine("engine-1", engine.Hooks{}))
		w.requireAchieved(w.ask("Book a table for two at 19:00", "Done:"))
		if offer := w.judgedOffer(); len(offer.Tried) != 0 || len(offer.Capabilities) == 0 {
			t.Errorf("told %+v", offer)
		}
	})
}
