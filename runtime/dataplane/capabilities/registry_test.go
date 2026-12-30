// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestTheCatalogHoldsTheDomainCapabilitiesAndTheyAreWellFormed(t *testing.T) {
	reg := capabilities.Registry()
	def, ok := reg.Lookup(capabilities.ReminderCreate)
	if !ok {
		t.Fatalf("%s must be in the catalog", capabilities.ReminderCreate)
	}
	if def.Kind != "ACTION" || !def.RetrySafe || def.Outcome == nil {
		t.Errorf("a reminder is an effect that is safe to repeat under its key, with an outcome: %+v", def)
	}
	// What the planner is told to produce can be produced: an input built from the schema is valid.
	if issues := inputschema.Validate(def.InputSchema, inputschema.Example(def.InputSchema)); len(issues) != 0 {
		t.Errorf("the example of the input schema must pass it: %v", issues)
	}
	if !slices.Contains(def.Internal, "reminder_id") {
		t.Errorf("the identifier of a reminder is for the system, not for the person: %v", def.Internal)
	}
	if got := capabilities.IDs(); !slices.Equal(got, []string{capabilities.AppointmentRecord, capabilities.CalendarBusy, capabilities.DocumentsCorrect, capabilities.DocumentsDates, capabilities.DraftsWrite, capabilities.OffersCompare, capabilities.PhotosRead, capabilities.QuotesRecord, capabilities.ReminderCreate, capabilities.RestaurantReserve, capabilities.RestaurantSearch, capabilities.ScheduleEnd, capabilities.ScheduleList, capabilities.SchedulePause, capabilities.ScheduleResume, capabilities.TaxiBook, capabilities.WebSearch}) {
		t.Errorf("ids %v", got)
	}
	// The input says when in the local time of the account, never as an instant.
	var props map[string]any
	raw, _ := json.Marshal(def.InputSchema["properties"])
	_ = json.Unmarshal(raw, &props)
	if at, _ := props["at"].(map[string]any); at["format"] != "local-date-time" {
		t.Errorf("the time of a reminder is a local date and time: %v", at)
	}
}

// The authoring capability is not part of the product catalog every agent plans with: an engine offers it only when the
// operator gave it a Control API and a key (ADR-MA-004: capabilities are offered, not assumed).
func TestTheAuthoringCapabilityIsWellFormedAndNotInTheDefaultCatalog(t *testing.T) {
	if _, ok := capabilities.Registry().Lookup(capabilities.AgentCreateDraft); ok {
		t.Fatal("agent.create_draft is in the default catalog")
	}
	def := capabilities.AgentCreateDraftDef()
	if def.ID != capabilities.AgentCreateDraft || def.Kind != "ACTION" || !def.RetrySafe || def.Outcome == nil {
		t.Fatalf("def = %+v: an effect that is safe to repeat under its key, with an outcome", def)
	}
	if issues := inputschema.Validate(def.InputSchema, inputschema.Example(def.InputSchema)); len(issues) != 0 {
		t.Errorf("the example of the input schema must pass it: %v", issues)
	}
	if !slices.Contains(def.Internal, "agent_id") {
		t.Errorf("the identifier of an agent is for the system: %v", def.Internal)
	}
	// The model is a choice the person makes: the planner must have it required, so a missing one is asked for.
	required, _ := def.InputSchema["required"].([]any)
	if !slices.Contains(required, any("model_version_id")) || !slices.Contains(required, any("name")) {
		t.Errorf("required = %v, want name and model_version_id", required)
	}
	reg, err := capabilities.RegistryWithAuthoring()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Lookup(capabilities.AgentCreateDraft); !ok {
		t.Error("RegistryWithAuthoring lacks agent.create_draft")
	}
	if _, ok := reg.Lookup(capabilities.ReminderCreate); !ok {
		t.Error("RegistryWithAuthoring must keep the product capabilities")
	}
}

// One definition of each capability, for the agent, the scenarios, the evaluations and the live tests alike: the day, the number of people and
// the time are what a table is for, the name of the restaurant may be given; a taxi is for a day and a time and may name a place. A booking
// needs its day: left optional, a real model left it out of every booking, and the booking fell on today.
func TestTheTableAndTheTaxiHaveOneDefinitionWithTheValuesTheScenariosAreAbout(t *testing.T) {
	reg := capabilities.Registry()
	for _, tc := range []struct {
		id       string
		required []string
		optional []string
	}{
		{capabilities.RestaurantReserve, []string{"date", "party_size", "time"}, []string{"restaurant_name"}},
		{capabilities.TaxiBook, []string{"date", "time"}, []string{"destination"}},
	} {
		def, ok := reg.Lookup(tc.id)
		if !ok {
			t.Fatalf("%s is not in the catalog", tc.id)
		}
		if def.Kind != "ACTION" || !def.RetrySafe || def.Outcome == nil || def.Description == "" {
			t.Errorf("%s: %+v", tc.id, def)
		}
		raw, _ := json.Marshal(def.InputSchema["required"])
		var required []string
		_ = json.Unmarshal(raw, &required)
		slices.Sort(required)
		if !slices.Equal(required, tc.required) {
			t.Errorf("%s requires %v, want %v", tc.id, required, tc.required)
		}
		props, _ := def.InputSchema["properties"].(map[string]any)
		for _, name := range append(slices.Clone(tc.required), tc.optional...) {
			if props[name] == nil {
				t.Errorf("%s has no field %s", tc.id, name)
			}
		}
		if len(props) != len(tc.required)+len(tc.optional) {
			t.Errorf("%s has fields %v beyond %v and %v", tc.id, len(props), tc.required, tc.optional)
		}
		if issues := inputschema.Validate(def.InputSchema, inputschema.Example(def.InputSchema)); len(issues) != 0 {
			t.Errorf("%s: the example of the input schema must pass it: %v", tc.id, issues)
		}
	}
	table, _ := reg.Lookup(capabilities.RestaurantReserve)
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{`{"date":"2026-11-24","party_size":4,"time":"19:00"}`, true},
		{`{"date":"2026-11-24","party_size":4,"time":"19:00","restaurant_name":"Luigi's"}`, true},
		{`{"party_size":4,"time":"19:00"}`, false}, // no day
		{`{"date":"2026-11-24","party_size":0,"time":"19:00"}`, false},
		{`{"date":"2026-11-24","party_size":13,"time":"19:00"}`, false},
		{`{"date":"2026-11-24","party_size":4}`, false},
		{`{"date":"2026-11-24","party_size":4,"time":"soon"}`, false},
		{`{"date":"tomorrow","party_size":4,"time":"19:00"}`, false},
		{`{"date":"2026-11-24","party_size":4,"time":"19:00","at":"2026-11-24T19:00:00"}`, false},
	} {
		if got := len(inputschema.Validate(table.InputSchema, json.RawMessage(tc.in))) == 0; got != tc.ok {
			t.Errorf("%s valid = %v, want %v", tc.in, got, tc.ok)
		}
	}
	taxi, _ := reg.Lookup(capabilities.TaxiBook)
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{`{"date":"2026-11-24","time":"18:15"}`, true},
		{`{"date":"2026-11-24","time":"18:15","destination":"the station"}`, true},
		{`{"time":"18:15"}`, false},
		{`{"date":"2026-11-24","time":"quarter past"}`, false},
		{`{}`, false},
	} {
		if got := len(inputschema.Validate(taxi.InputSchema, json.RawMessage(tc.in))) == 0; got != tc.ok {
			t.Errorf("%s valid = %v, want %v", tc.in, got, tc.ok)
		}
	}
}

// A cancel of a table exists for tests only: the product catalog the planner plans with does not offer it, because a cancel needs its own design
// with the person's approval. It declares that it ends a reservation, and names no other capability.
func TestTheCancelCapabilityExistsForTestsOnlyAndEndsAReservation(t *testing.T) {
	if _, ok := capabilities.Registry().Lookup(capabilities.RestaurantCancel); ok {
		t.Fatal("restaurant.cancel is in the product catalog")
	}
	if slices.Contains(capabilities.IDs(), capabilities.RestaurantCancel) {
		t.Error("the ids the planner is oriented by name restaurant.cancel")
	}
	def, ok := capabilities.RegistryWithTest().Lookup(capabilities.RestaurantCancel)
	if !ok {
		t.Fatal("restaurant.cancel must be in the catalog for tests")
	}
	if def.Ends == nil || *def.Ends != (taskplanner.Ending{Type: capabilities.ThingReservation, Input: "reservation_id"}) || def.Approval != taskplanner.AskAlways {
		t.Errorf("it ends %+v, approval %v", def.Ends, def.Approval)
	}
	if def.Kind != "ACTION" || !def.RetrySafe || def.Outcome == nil {
		t.Errorf("a cancel is an effect that is safe to repeat under its key, with an outcome: %+v", def)
	}
	if issues := inputschema.Validate(def.InputSchema, inputschema.Example(def.InputSchema)); len(issues) != 0 {
		t.Errorf("the example of the input schema must pass it: %v", issues)
	}
	if !slices.Contains(capabilities.IDsWithTest(), capabilities.RestaurantCancel) {
		t.Error("the inspection counts operations of the cancel too")
	}
}

// The cancellation of a ride is for the engine alone: neither the catalog of the product nor the ids the interpreter is oriented by name it.
func TestTheTaxiCancelIsForTheEngineOnly(t *testing.T) {
	def := capabilities.TaxiCancelDef()
	if !def.EngineOnly || def.Approval != taskplanner.AskAlways || def.Ends == nil || def.Ends.Type != capabilities.ThingRide {
		t.Errorf("it is for the engine only %v, approval %v, ends %+v", def.EngineOnly, def.Approval, def.Ends)
	}
	for name, reg := range map[string]*taskplanner.Registry{"product": capabilities.Registry(), "tests": capabilities.RegistryWithTest()} {
		if _, ok := reg.Lookup(def.ID); ok {
			t.Errorf("the catalog for %s names %s", name, def.ID)
		}
	}
	if slices.Contains(capabilities.IDs(), def.ID) || slices.Contains(capabilities.IDsWithTest(), def.ID) {
		t.Error("the interpreter is told that a taxi can be cancelled")
	}
	if _, err := taskplanner.NewRegistry(append(capabilities.Registry().List(), def)...); err != nil {
		t.Error(err)
	}
}

// The model is shown no input that could name a table: which one is meant is a question of its own, and the engine puts the identifier in.
func TestTheCancelHasNoInputForTheModel(t *testing.T) {
	def, _ := capabilities.RegistryWithTest().Lookup(capabilities.RestaurantCancel)
	if props, _ := def.InputSchema["properties"].(map[string]any); len(props) != 0 || def.InputSchema["required"] != nil {
		t.Errorf("the input schema is %v", def.InputSchema)
	}
}

// The comparison of offers may be watched for its lowest total, but every reading is a paid request: not more often than every six
// hours, and two readings in a row must agree. The searches may not be watched at all.
func TestOnlyTheComparisonOfOffersIsWatchable(t *testing.T) {
	for _, d := range capabilities.Registry().List() {
		switch d.ID {
		case capabilities.OffersCompare:
			if w := d.Watchable; w == nil || w.MinEverySeconds != 6*3600 || w.Confirm != 2 || !slices.Equal(w.Fields, []string{"lowest_total", "best_saving"}) || d.NoWatch {
				t.Errorf("%s: %+v", d.ID, w)
			}
		case capabilities.WebSearch, capabilities.RestaurantSearch:
			if d.Watchable != nil || !d.NoWatch {
				t.Errorf("%s may be watched", d.ID)
			}
		default:
			if d.Watchable != nil {
				t.Errorf("%s offers the model a watch", d.ID)
			}
		}
	}
}

// Every capability with an effect says whether it needs the person's yes (robotelos/robotelos#874). The list is written out, so that a new
// one, or one that asks less than before, is a decision somebody makes and not an oversight.
func TestEveryCapabilityWithAnEffectSaysWhetherItAsks(t *testing.T) {
	want := map[string]taskplanner.ApprovalRule{
		capabilities.RestaurantReserve: taskplanner.AskAlways,
		capabilities.TaxiBook:          taskplanner.AskAlways,
		capabilities.AppointmentRecord: taskplanner.AskAlways,
		capabilities.AgentCreateDraft:  taskplanner.AskUnattended,
		capabilities.SchedulePause:     taskplanner.AskUnattended,
		capabilities.ScheduleResume:    taskplanner.AskUnattended,
		capabilities.ScheduleEnd:       taskplanner.AskAlways,
		capabilities.DocumentsCorrect:  taskplanner.AskUnattended,
		capabilities.QuotesRecord:      taskplanner.AskUnattended,
		capabilities.ReminderCreate:    taskplanner.AskNever,
	}
	reg, err := capabilities.RegistryWithAuthoring()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]taskplanner.ApprovalRule{}
	for _, d := range reg.List() {
		if d.Kind == taskplanner.KindAction {
			got[d.ID] = d.Approval
		} else if d.AsksFirst(true) {
			t.Errorf("%s only reads and asks", d.ID)
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("the rules are %v, want %v", got, want)
	}
}
