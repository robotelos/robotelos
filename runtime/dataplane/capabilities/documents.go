// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// DocumentsDates is the id of the capability that reads dates, deadlines and things to bring from the documents the owner shared
// (robotelos/robotelos#785, ADR 0056). It names no provider: package research runs it over whatever source of documents the operator
// wired, and an engine without one does not offer it.
const DocumentsDates = "documents.dates"

// MaxDocumentDays is the longest span of days one read of documents covers.
const MaxDocumentDays = 62

func documentsDates() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: DocumentsDates, Version: "1",
		Description: "Reads dated items from documents the person shared (letters, schedules): events, deadlines, days off, things to bring, " +
			"from one date to another, each with its document and the words it was read from. A day or time those words do not show is left out. It changes and sends nothing.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"from", "to"},
			"properties": map[string]any{
				"from": map[string]any{"type": "string", "format": "date", "description": "The first day, YYYY-MM-DD."},
				"to":   map[string]any{"type": "string", "format": "date", "description": "The last day, YYYY-MM-DD, at most 62 days after the first."},
				"words": map[string]any{
					"type": "array", "maxItems": 4.0, "items": map[string]any{"type": "string", "minLength": 2.0, "maxLength": 40.0},
					"description": "Only when the person narrowed it: what the documents are about, in one or two general words each, such as school or football. Never a name, an address or a contact of a person.",
				},
			},
		},
		Outputs:  []string{"items", "count", "timed", "left_out", "left_out_count", "basis", "retrieved_at", "source"},
		Internal: []string{"source"}, RetrySafe: true, NoWatch: true, Kind: taskplanner.KindQuery,
		Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
		// The events with a time of day take up the person's time; code compares them with the other times a goal read (ADR 0056
		// decision 4). Days off and deadlines take up no time and are not compared. There is no holder: an item names whom it concerns
		// (a child, a team), not whose time it takes up, so it is compared with every time of the person's own.
		Spans: map[string]taskplanner.Span{"timed": {Start: "starts_at", End: "ends_at", Label: "title"}},
		// The items one below the other: what, on which day and at what time, for whom and from which document.
		Presents: &taskplanner.Presentation{
			Widget: taskplanner.WidgetList, From: "items", Title: "title", Details: []string{"day", "start", "end", "concerns", "document"},
			Status: "kind", Icons: map[string]string{"event": "event", "deadline": "warning", "holiday": "info", "bring": "check"},
		},
	}
}
