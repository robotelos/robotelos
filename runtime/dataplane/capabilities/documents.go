// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"encoding/json"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// DocumentsDates is the id of the capability that reads dates, deadlines and things to bring from the documents the owner shared
// (robotelos/robotelos#785, ADR 0056). It names no provider: package research runs it over whatever source of documents the operator
// wired, and an engine without one does not offer it.
const DocumentsDates = "documents.dates"

// MaxDocumentDays is the longest span of days one read of documents covers.
const MaxDocumentDays = 62

// How many entries documents.dates tells: the numbers beside them count all.
const (
	maxDatedItems   = 40
	maxItemsLeftOut = 5 // the reasons are counted for all
)

func documentsDates() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: DocumentsDates, Version: "1",
		Description: "Reads dated items from documents the person shared (letters, schedules): events, deadlines, days off, things to bring, " +
			"from one date to another, each with its document and the words it was read from. A day or time those words do not show is left out. It changes and sends nothing.",
		Kind: taskplanner.KindQuery,
		Input: taskplanner.Input{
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
		},
		Result: taskplanner.Result{
			Telling: documentsTelling,
			// private_count is there only where the owner's private items were counted instead of told: others read along, or a round tells
			// whoever is there when it ends (ADR 0056 decision 7).
			Outputs:         []string{"items", "count", "timed", "left_out", "left_out_count", "private_count", "basis", "retrieved_at", "source"},
			OptionalOutputs: []string{"private_count"},
			Private: &taskplanner.Private{
				Member: "private", Hidden: "private_count",
				Lists: []taskplanner.PrivateList{
					{Output: "items", Count: "count", AtMost: maxDatedItems},
					{Output: "timed", Repeats: true, AtMost: maxDatedItems},
					// What was left out of a private document is not told either, nor counted by its reason: only as private.
					{Output: "left_out", Count: "left_out_count", By: "reason", AtMost: maxItemsLeftOut},
				},
			},
			Internal: []string{"source"},
			Outcome:  &taskplanner.Outcome{Field: "count", Op: "exists"},
			// The events with a time of day take up the person's time; code compares them with the other times a goal read (ADR 0056
			// decision 4). Days off and deadlines take up no time and are not compared. There is no holder: an item names whom it concerns
			// (a child, a team), not whose time it takes up, so it is compared with every time of the person's own.
			Spans: map[string]taskplanner.Span{"timed": {Start: "starts_at", End: "ends_at", Label: "title"}},
		},
		Rules: taskplanner.Rules{RetrySafe: true},
		Repetition: taskplanner.Repetition{
			NoWatch: true,
			// A standing goal, such as the weekly view, tells an item once; one whose day, time or what to bring changed is told again (ADR 0056
			// decision 5).
			News: &taskplanner.News{Outputs: []string{"items", "timed"}, Key: []string{"kind", "title", "day", "start", "end", "concerns", "bring"}},
		},
		// The items one below the other: what, on which day and at what time, for whom and from which document.
		Presents: &taskplanner.Presentation{
			Widget: taskplanner.WidgetList, From: "items", Title: "title", Details: []string{"day", "start", "end", "concerns", "document"},
			Status: "kind", Icons: map[string]string{"event": "event", "deadline": "warning", "holiday": "info", "bring": "check"},
		},
	}
}

// DocumentsCorrect is the id of the capability that keeps the owner's correction of an item read from their documents (ADR 0056
// decision 6): the source keeps it next to the documents, and later reads of documents.dates use it where the owner's words show it.
const DocumentsCorrect = "documents.correct"

func documentsCorrect() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: DocumentsCorrect, Version: "1",
		Description: "Keeps the person's correction of an item read from their documents, such as another day or time, so that every later read uses it. " +
			"Only for what the person said is wrong. It changes no document and tells nobody.",
		Kind: taskplanner.KindAction,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"title", "field", "value", "words"},
				"properties": map[string]any{
					"document": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 120.0, "description": "The document the item came from, as it was told; leave it out when not known."},
					"title":    map[string]any{"type": "string", "minLength": 1.0, "maxLength": 120.0, "description": "The item, as it was told."},
					"day":      map[string]any{"type": "string", "format": "date", "description": "The day the item was told for, YYYY-MM-DD. Always needed when the day is corrected."},
					"field":    map[string]any{"type": "string", "enum": []any{"day", "start", "end"}, "description": "What is corrected: the day, the time it starts or the time it ends."},
					"value":    map[string]any{"type": "string", "minLength": 5.0, "maxLength": 10.0, "description": "The right value: a day as YYYY-MM-DD, a time as HH:MM on the 24-hour clock."},
					"words":    map[string]any{"type": "string", "minLength": 3.0, "maxLength": 300.0, "description": "The person's own words that say it, copied exactly."},
				},
			},
		},
		Result: taskplanner.Result{
			Telling: correctionTelling,
			Outputs: []string{"status", "correction_id"}, Internal: []string{"correction_id"},
			Outcome: &taskplanner.Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"kept"`)},
		},
		Rules: taskplanner.Rules{
			RetrySafe: true,
			Approval:  taskplanner.AskUnattended, // the person's own correction, kept in their words
		},
	}
}
