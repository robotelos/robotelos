// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"encoding/json"
	"reflect"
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
// with the person's approval. It declares that it supersedes the booking, on the reservation id.
func TestTheCancelCapabilityExistsForTestsOnlyAndSupersedesTheBooking(t *testing.T) {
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
	if !reflect.DeepEqual(def.Supersedes, []taskplanner.Supersede{{Capability: capabilities.RestaurantReserve, Field: "reservation_id", Reference: []string{"date", "party_size", "restaurant_name", "time"}}}) {
		t.Errorf("supersedes = %v", def.Supersedes)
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

// The cancel names the booking by what the person said (design-cancel-with-approval.md, 3.3): four optional reference fields, no id the
// model could write, nothing required, so that a cancel with no reference is not asked back for an id.
func TestTheCancelNamesTheBookingByReferenceAndHasNoIDInput(t *testing.T) {
	def, _ := capabilities.RegistryWithTest().Lookup(capabilities.RestaurantCancel)
	props, _ := def.InputSchema["properties"].(map[string]any)
	var names []string
	for k := range props {
		names = append(names, k)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"date", "party_size", "restaurant_name", "time"}) {
		t.Errorf("inputs = %v, want the four reference fields", names)
	}
	if req, has := def.InputSchema["required"]; has {
		t.Errorf("required = %v, want none", req)
	}
	if issues := inputschema.Validate(def.InputSchema, json.RawMessage(`{}`)); len(issues) != 0 {
		t.Errorf("a cancel without a reference must pass the schema: %v", issues)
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
