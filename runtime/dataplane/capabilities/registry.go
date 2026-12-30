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

// RestaurantStatus is the id of the capability that reads how one booking stands, for a restaurant that answers a request later (ADR 0061,
// robotelos/robotelos#1033). The product catalog does not offer it until the wait for that answer is built (robotelos/robotelos#1034).
const RestaurantStatus = "restaurant.status"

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
		Kind:        taskplanner.KindAction,
		Input: taskplanner.Input{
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
		},
		Result: taskplanner.Result{
			Outputs: []string{"status", "reservation_id"}, Internal: []string{"reservation_id"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
		},
		Rules: taskplanner.Rules{
			RetrySafe: true,
			Approval:  taskplanner.AskAlways, // a booking commits the person
		},
		Effect: taskplanner.Effect{
			// The restaurant can cancel the table until the time of the booking, and reports it under the name "booking".
			Lasting: cancellable("booking/{reservation_id}"),
			Makes:   &taskplanner.Thing{Type: ThingReservation, ID: "reservation_id", Starts: []string{"date", "time"}, Keeps: []string{"restaurant_name", "party_size"}},
		},
	}
}

// cancellable is the lasting effect of a thing that its provider can cancel until the thing takes place, reporting {"status":"cancelled"}
// under the key (ADR 0052 decisions 4 and 5). An empty key is the type and the identifier of the thing.
func cancellable(key string) *taskplanner.Lasting {
	return &taskplanner.Lasting{
		Key: key, Undone: taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)},
	}
}

func restaurantCancel() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: RestaurantCancel, Version: "2",
		Description: "For tests only: cancels a table that was reserved earlier. It takes no input: the system finds the table the user means.",
		Kind:        taskplanner.KindAction,
		Input:       taskplanner.Input{InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}}},
		Result: taskplanner.Result{
			Outputs: []string{"status", "reservation_id"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)},
		},
		Rules:  taskplanner.Rules{RetrySafe: true, Approval: taskplanner.AskAlways},
		Effect: taskplanner.Effect{Ends: &taskplanner.Ending{Type: ThingReservation, Input: "reservation_id"}},
	}
}

func taxiBook() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: TaxiBook, Version: "1",
		Description: "Books a taxi to pick the user up at a time and bring them to a place.",
		Kind:        taskplanner.KindAction,
		Serves:      []string{"transport"},
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false,
				"required": []any{"date", "time"},
				"properties": map[string]any{
					"time":        map[string]any{"type": "string", "format": "local-time", "description": "The time of the day, HH:MM on the 24-hour clock."},
					"date":        map[string]any{"type": "string", "format": "date", "description": "The day, YYYY-MM-DD. Always give it: the day the person named, or today's date when they mean today."},
					"destination": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 200, "description": "Where the person wants to go."},
				},
			},
		},
		Result: taskplanner.Result{
			Outputs: []string{"status", "reservation_id"}, Internal: []string{"reservation_id"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
		},
		Rules: taskplanner.Rules{
			RetrySafe: true,
			Approval:  taskplanner.AskAlways, // a booking commits the person
		},
		Effect: taskplanner.Effect{
			// The taxi company can drop the ride until its time, and reports it under the name "taxi".
			Lasting: cancellable("taxi/{reservation_id}"),
			Makes:   &taskplanner.Thing{Type: ThingRide, ID: "reservation_id", Starts: []string{"date", "time"}, Keeps: []string{"destination"}},
			// A taxi for a table goes to the restaurant on the day of the table. When it has to come only the person knows: the time of the
			// table is on offer (robotelos/robotelos#1055, decided by the owner on 2026-12-29).
			Refers: &taskplanner.Reference{
				Relation: taskplanner.RelationFor, Types: []string{ThingReservation},
				Takes: []taskplanner.Take{
					{Type: ThingReservation, Input: "date", Starts: true},
					{Type: ThingReservation, Input: "destination", Value: "restaurant_name"},
					{Type: ThingReservation, Input: "time", Starts: true, Suggest: true},
				},
			},
		},
	}
}

// TaxiCancel is the id of the capability that cancels a ride. It is not in Registry, and no model plans it: the engine asks whether to cancel
// a ride that went with something that is gone (robotelos/robotelos#1123).
const TaxiCancel = "taxi.cancel"

// TaxiCancelDef is its catalog entry, for an engine that keeps things and has a taxi service. A model that picks what to cancel from the
// person's words missed its bar (plan 3.60), so a request in words does not reach it.
func TaxiCancelDef() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: TaxiCancel, Version: "1",
		Description: "Cancels a taxi that was booked earlier.",
		Kind:        taskplanner.KindAction,
		Input:       taskplanner.Input{InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}}},
		Result: taskplanner.Result{
			Outputs: []string{"status", "reservation_id"}, Internal: []string{"reservation_id"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)},
		},
		Rules:  taskplanner.Rules{RetrySafe: true, Approval: taskplanner.AskAlways, EngineOnly: true},
		Effect: taskplanner.Effect{Ends: &taskplanner.Ending{Type: ThingRide, Input: "reservation_id"}},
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
		Kind:        taskplanner.KindAction,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"text", "at"},
				"properties": map[string]any{
					"text": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 200.0},
					"at":   map[string]any{"type": "string", "format": "local-date-time"},
				},
			},
		},
		Result: taskplanner.Result{
			Outputs: []string{"status", "reminder_id"}, Internal: []string{"reminder_id"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"created"`)},
		},
		Rules: taskplanner.Rules{
			RetrySafe: true,
			Approval:  taskplanner.AskNever, // a reminder says something to the person and changes nothing else
			// A reminder at a wrong time is put right by saying so. No other capability says this.
			WrongDateIsCheap: true,
		},
		Effect: taskplanner.Effect{
			Makes:  &taskplanner.Thing{Type: ThingReminder, ID: "reminder_id", Starts: []string{"at"}, Keeps: []string{"text"}, Tells: true},
			Refers: &taskplanner.Reference{Relation: taskplanner.RelationFor, Types: []string{ThingReservation, ThingRide}},
		},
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
		Kind: taskplanner.KindAction,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false,
				"required": []any{"name", "model_version_id"},
				"properties": map[string]any{
					"name":             map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64},
					"description":      map[string]any{"type": "string", "maxLength": 500},
					"model_version_id": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 128},
				},
			},
		},
		Result: taskplanner.Result{
			Outputs: []string{"status", "agent_id", "model_version_id"}, Internal: []string{"agent_id"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"created"`)},
		},
		Rules: taskplanner.Rules{
			RetrySafe: true,
			Approval:  taskplanner.AskUnattended, // a draft serves nobody until a person releases it
		},
	}
}

// RegistryWithAuthoring is the product catalog and agent.create_draft.
func RegistryWithAuthoring() (*taskplanner.Registry, error) {
	return taskplanner.NewRegistry(append(Registry().List(), AgentCreateDraftDef())...)
}
