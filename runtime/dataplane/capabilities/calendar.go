// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"encoding/json"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The capabilities over the owner's calendar (ADR 0057 decisions 7 and 8). They name no calendar: package research runs them over
// whatever calendar the operator wired, and an engine without one offers neither.
const (
	CalendarBusy      = "calendar.busy"
	AppointmentRecord = "appointment.record"
)

// ThingAppointment is the type of the thing a kept appointment is (ADR 0059).
const ThingAppointment = "appointment"

// MaxBusy bounds the busy times one read gives.
const MaxBusy = 48

func calendarBusy() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: CalendarBusy, Version: "1",
		Description: "Reads when the person is busy on one day of their calendar: only the times, never what or with whom. It changes nothing.",
		Kind:        taskplanner.KindQuery,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"on"},
				"properties": map[string]any{
					"on": map[string]any{"type": "string", "format": "local-date-time", "description": "A time on the day to read, such as a time something is offered at."},
				},
			},
			// The day is that of a time an earlier step offers, or one the person names.
			InputTypes: map[string]taskplanner.PortType{"on": {Type: OfferedTimeType, FromPerson: true}},
		},
		Result: taskplanner.Result{
			Outputs: []string{"busy", "day"},
			Outcome: &taskplanner.Outcome{Field: "day", Op: "exists"},
			// The busy times are compared with the other times of the goal, so the person is told which offered time collides (decision 7).
			Spans: map[string]taskplanner.Span{"busy": {Start: "start", End: "end"}},
		},
		Rules:      taskplanner.Rules{RetrySafe: true},
		Repetition: taskplanner.Repetition{NoWatch: true},
	}
}

func appointmentRecord() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: AppointmentRecord, Version: "1",
		Description: "Enters an appointment into the person's calendar at the time a recorded offer names, after the person said yes. It books " +
			"nothing with the provider and sends nothing.",
		Kind: taskplanner.KindAction,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"quote_id", "with", "at"},
				"properties": map[string]any{
					"quote_id": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 80.0},
					"with":     map[string]any{"type": "string", "minLength": 2.0, "maxLength": 100.0, "description": "Who comes."},
					"at":       map[string]any{"type": "string", "format": "local-date-time", "description": "When."},
				},
			},
			// Only a recorded offer fills them: an appointment is never kept at a time the planner or anybody else wrote (decision 8).
			InputTypes: map[string]taskplanner.PortType{
				"quote_id": {Type: QuoteIDType, Bound: true}, "with": {Type: OfferProviderType, Bound: true}, "at": {Type: OfferedTimeType, Bound: true},
			},
		},
		Result: taskplanner.Result{
			Outputs: []string{"status", "appointment_id", "with", "at"}, Internal: []string{"appointment_id"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"kept"`)},
		},
		Rules: taskplanner.Rules{RetrySafe: true, Approval: taskplanner.AskAlways},
		Effect: taskplanner.Effect{
			// The person or the calendar can remove it until it takes place, and the calendar reports that under its key.
			Lasting: cancellable(""),
			Makes:   &taskplanner.Thing{Type: ThingAppointment, ID: "appointment_id", Starts: []string{"at"}, Keeps: []string{"with"}},
		},
	}
}
