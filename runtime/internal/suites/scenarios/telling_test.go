//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// How a result is told comes from its capability, not from the narrator's prompt (robotelos/robotelos#990, ADR 0067): what a capability
// says of its outputs, whatever it is, reaches the model with them.
func TestWhatACapabilitySaysOfItsResultReachesTheNarrator(t *testing.T) {
	const own = "These are places nobody has written a rule for: say so."
	w := newWorld(t, searchPlan("00:00"))
	src := &venueSource{venues: dinnerVenues()}
	w.providers = dinnerProviders(w, src)
	// A catalog in which the search is one that the prompt never heard of.
	var defs []taskplanner.CapabilityDef
	for _, d := range dinnerCatalog(t).List() {
		if d.ID == capabilities.RestaurantSearch {
			d.Telling = own
		}
		defs = append(defs, d)
	}
	catalog, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	w.catalog = catalog
	w.interp.On(dinnerSays, InterpretWork).On(dinnerTime, InterpretValues("time", "19:30"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	w.askFirst(conv, src)

	var notes []any
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind != narrator.KindGoalAchieved {
				continue
			}
			telling, _ := f.Data["telling"].(map[string]any)
			notes = append(notes, telling["note"])
		}
	}
	if len(notes) == 0 || notes[len(notes)-1] != own {
		t.Errorf("the model was given %v, want the words of the capability", notes)
	}
}
