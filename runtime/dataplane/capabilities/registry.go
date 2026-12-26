// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package capabilities holds the domain capabilities the planner can use: what each is called,
// what the model is told about it, what input it takes and what shows that it worked, and the
// provider that does it. The gateway needs only the ids (to orient the interpreter), the
// engine needs the catalog and the providers.
package capabilities

import (
	"encoding/json"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// ReminderCreate is the id of the first capability: a reminder for the user at a time.
const ReminderCreate = "reminder.create"

// RestaurantReserve is the id of the remote reservation capability.
const RestaurantReserve = "restaurant.reserve"

// RestaurantCancel is the id of the capability that cancels a reservation. It exists for tests only (RegistryWithTest): the product catalog does
// not offer it until a design with the person's approval exists.
const RestaurantCancel = "restaurant.cancel"

// RestaurantSearch is the id of the capability that finds restaurants with a free table (robotelos/robotelos#781).
const RestaurantSearch = "restaurant.search"

// TaxiBook is the id of the capability that books a taxi for a time.
const TaxiBook = "taxi.book"

// The types of the things that the capabilities make (taskplanner.Thing, ADR 0059). They are stored with each thing: a type is never renamed.
const (
	ThingReservation = "reservation"
	ThingRide        = "ride"
	ThingReminder    = "reminder"
)

// Registry returns the catalog of the domain capabilities. The entries are fixed in this
// package, so a malformed one is a build-time defect, covered by a test.
func Registry() *taskplanner.Registry {
	reg, err := taskplanner.NewRegistry(reminderCreate(), restaurantReserve(), taxiBook(), scheduleList(), schedulePause(), scheduleResume(), scheduleEnd(), webSearch(), offersCompare(), restaurantSearch(), documentsDates(), documentsCorrect(), photosRead(), draftsWrite(), quotesRecord(), calendarBusy(), appointmentRecord())
	if err != nil {
		panic(err)
	}
	return reg
}

func restaurantReserve() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: RestaurantReserve, Version: "1",
		Description: "Reserves a table at a restaurant for a party of people on a day at a time of the day. The person says how many people come, on which day and at what time; the name of the restaurant may be given.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"date", "party_size", "time"},
			"properties": map[string]any{
				"party_size":      map[string]any{"type": "integer", "minimum": 1.0, "maximum": 12.0, "description": "How many people come."},
				"time":            map[string]any{"type": "string", "format": "local-time", "description": "The time of the day, HH:MM on the 24-hour clock."},
				"date":            map[string]any{"type": "string", "format": "date", "description": "The day, YYYY-MM-DD. Always give it: the day the person named, or today's date when they mean today."},
				"restaurant_name": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 100, "description": "The restaurant, as the person named it."},
			},
		},
		Outputs: []string{"status", "reservation_id"}, Internal: []string{"reservation_id"}, RetrySafe: true, Kind: taskplanner.KindAction,
		Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
		// The restaurant can cancel the table until the time of the booking, and reports it under the booking's key.
		Lasting: cancelledBefore("booking/{reservation_id}"),
		Makes:   &taskplanner.Thing{Type: ThingReservation, ID: "reservation_id", Starts: []string{"date", "time"}, Keeps: []string{"restaurant_name", "party_size"}},
	}
}

// cancelledBefore is the lasting effect of a booking at a day and a time that its provider can cancel before then, reporting
// {"status":"cancelled"} under the key (ADR 0052 decisions 4 and 5).
func cancelledBefore(key string) *taskplanner.Lasting {
	return &taskplanner.Lasting{
		Key: key, Until: []string{"date", "time"},
		Undone: taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)},
	}
}

func restaurantCancel() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: RestaurantCancel, Version: "1",
		Description: "For tests only: cancels a table that was reserved earlier. Name the booking only by what the person said about it: the restaurant, the day, the time, how many people. Leave out what they did not say; the system finds the booking.",
		// The booking is named by reference (design-cancel-with-approval.md, 3.3): the engine binds the reservation id from the ledger and
		// sends {"reservation_id": ...}; the model never writes it. Nothing is required, so a cancel with no reference is not asked back.
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"party_size":      map[string]any{"type": "integer", "minimum": 1.0, "maximum": 12.0, "description": "How many people the booking is for, if the person said it."},
				"time":            map[string]any{"type": "string", "format": "local-time", "description": "The time of the booking, HH:MM on the 24-hour clock, if the person said it."},
				"date":            map[string]any{"type": "string", "format": "date", "description": "The day of the booking, YYYY-MM-DD, if the person named it."},
				"restaurant_name": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 100, "description": "The restaurant, as the person named it, if they did."},
			},
		},
		Outputs: []string{"status", "reservation_id"}, RetrySafe: true, Kind: taskplanner.KindAction,
		Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)},
		Supersedes: []taskplanner.Supersede{{
			Capability: RestaurantReserve, Field: "reservation_id",
			Reference: []string{"date", "party_size", "restaurant_name", "time"},
		}},
	}
}

func taxiBook() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: TaxiBook, Version: "1",
		Description: "Books a taxi to pick the user up at a time and bring them to a place.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"date", "time"},
			"properties": map[string]any{
				"time":        map[string]any{"type": "string", "format": "local-time", "description": "The time of the day, HH:MM on the 24-hour clock."},
				"date":        map[string]any{"type": "string", "format": "date", "description": "The day, YYYY-MM-DD. Always give it: the day the person named, or today's date when they mean today."},
				"destination": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 200, "description": "Where the person wants to go."},
			},
		},
		Outputs: []string{"status", "reservation_id"}, Internal: []string{"reservation_id"}, RetrySafe: true, Kind: taskplanner.KindAction,
		Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
		Serves:  []string{"transport"},
		// The taxi company can drop the ride until its time, and reports it under the ride's key.
		Lasting: cancelledBefore("taxi/{reservation_id}"),
		Makes:   &taskplanner.Thing{Type: ThingRide, ID: "reservation_id", Starts: []string{"date", "time"}, Keeps: []string{"destination"}},
		Refers:  &taskplanner.Reference{Relation: taskplanner.RelationFor, Types: []string{ThingReservation}},
	}
}

// IDs lists the ids of the catalog, sorted.
func IDs() []string {
	var ids []string
	for _, d := range Registry().List() {
		ids = append(ids, d.ID)
	}
	return ids
}

// IDsWithTest lists the ids of the catalog and of the capabilities that exist for tests, sorted. It is
// for the inspection, which names what it always counts; it does not decide what a deployment offers.
func IDsWithTest() []string {
	var ids []string
	for _, d := range RegistryWithTest().List() {
		ids = append(ids, d.ID)
	}
	return ids
}

func reminderCreate() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: ReminderCreate, Version: "1",
		Description: "Creates a reminder for the user at a local date and time.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"text", "at"},
			"properties": map[string]any{
				"text": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 200.0},
				"at":   map[string]any{"type": "string", "format": "local-date-time"},
			},
		},
		Outputs: []string{"status", "reminder_id"}, Internal: []string{"reminder_id"}, RetrySafe: true, Kind: taskplanner.KindAction,
		NotifyOnly: true, // a reminder says something to the person and changes nothing else
		// A reminder at a wrong time is put right by saying so. No other capability says this.
		WrongDateIsCheap: true,
		Outcome:          &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"created"`)},
		Makes:            &taskplanner.Thing{Type: ThingReminder, ID: "reminder_id", Starts: []string{"at"}, Keeps: []string{"text"}},
		Refers:           &taskplanner.Reference{Relation: taskplanner.RelationFor, Types: []string{ThingReservation, ThingRide}},
	}
}

// AgentCreateDraft is the id of the capability that creates a draft of a new agent for the person, through the Control API.
const AgentCreateDraft = "agent.create_draft"

// AgentCreateDraftDef is its catalog entry. It is not in Registry: an engine offers it only when it is configured with a
// Control API and a delegation key (RegistryWithAuthoring).
func AgentCreateDraftDef() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: AgentCreateDraft, Version: "1",
		Description: "Creates a draft of a new agent in the person's account: a name, a short description and the model it uses. " +
			"The model is the person's choice: never pick one for them, ask which model, and use the model version id they name.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false,
			"required": []any{"name", "model_version_id"},
			"properties": map[string]any{
				"name":             map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64},
				"description":      map[string]any{"type": "string", "maxLength": 500},
				"model_version_id": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 128},
			},
		},
		Outputs: []string{"status", "agent_id", "model_version_id"}, Internal: []string{"agent_id"}, RetrySafe: true, Kind: taskplanner.KindAction,
		Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"created"`)},
	}
}

// RegistryWithAuthoring is the product catalog and agent.create_draft.
func RegistryWithAuthoring() (*taskplanner.Registry, error) {
	return taskplanner.NewRegistry(append(Registry().List(), AgentCreateDraftDef())...)
}
