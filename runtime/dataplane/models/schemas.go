// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// interpretationSchema is the JSON schema of interaction-v1: the enums are the ones the
// decoder accepts, so an answer that the schema allows is never refused for its words alone. A value has the members day and time
// only while a date is asked (interaction.Request.AsksDate), the member day by that condition, the member time by its own
// (interaction.Request.AsksTime, never true without a date).
func interpretationSchema(dates, times bool) map[string]any {
	value := map[string]any{"field": map[string]any{"type": "string"}, "value": map[string]any{"type": "string"}}
	if dates {
		// For a field that holds a date: the day as the person said it (taskplanner.DaySpec).
		value["day"] = map[string]any{"type": "object", "properties": map[string]any{
			"weekday":  map[string]any{"type": "string", "enum": taskplanner.Weekdays},
			"in_days":  map[string]any{"type": "integer"},
			"on_month": map[string]any{"type": "integer"},
			"on_day":   map[string]any{"type": "integer"},
			"on_year":  map[string]any{"type": "integer"},
		}}
	}
	if times {
		value["time"] = map[string]any{"type": "string"}
	}
	return map[string]any{
		"type": "object", "required": []string{"format", "disposition", "acts"},
		"properties": map[string]any{
			"format":      map[string]any{"type": "string", "enum": []string{interaction.Format}},
			"disposition": map[string]any{"type": "string", "enum": []string{interaction.Respond, interaction.Wait, interaction.Silent}},
			"acts": map[string]any{"type": "array", "items": map[string]any{
				"type": "object", "required": []string{"key", "kind"},
				"properties": map[string]any{
					"key": map[string]any{"type": "string"},
					"kind": map[string]any{"type": "string", "enum": []string{
						interaction.ActSocial, interaction.ActAcknowledgement, interaction.ActQuestion, interaction.ActRequestWork, interaction.ActAnswerInput, interaction.ActCancelWork, interaction.ActApprove, interaction.ActReject, interaction.ActAmendWork, interaction.ActSuspendWork, interaction.ActResumeWork, interaction.ActRepeatQuestion, interaction.ActAskStatus,
					}},
					"question":  map[string]any{"type": "string"},
					"objective": map[string]any{"type": "string"},
					// ANSWER_INPUT: the values the person gave for the open fields, as they said them.
					"values": map[string]any{"type": "array", "items": map[string]any{
						"type": "object", "required": []string{"field", "value"}, "properties": value,
					}},
				},
			}},
		},
	}
}

// messageSchema is the JSON schema of what the narrator writes: a text and the assertions
// it relies on. kinds are the assertion kinds the facts of the call allow (narrator.AllowedAsserts),
// in their fixed order, so that equal requests have equal schemas and digests.
func messageSchema(kinds []string) map[string]any {
	return map[string]any{
		"type": "object", "required": []string{"text", "asserts"},
		"properties": map[string]any{
			"text": map[string]any{"type": "string"},
			"asserts": map[string]any{"type": "array", "items": map[string]any{
				"type": "object", "required": []string{"kind", "fact"},
				"properties": map[string]any{
					"kind": map[string]any{"type": "string", "enum": kinds},
					"fact": map[string]any{"type": "string"},
				},
			}},
			// One per guessed value the text states (an ask entry with a ref): the ref and the passage of the text that states it.
			"confirms": map[string]any{"type": "array", "items": map[string]any{
				"type": "object", "required": []string{"ref", "quote"},
				"properties": map[string]any{
					"ref":   map[string]any{"type": "string"},
					"quote": map[string]any{"type": "string"},
				},
			}},
		},
	}
}

// contactSchema limits an answer to one yes or no for each kind of contact detail.
func contactSchema() map[string]any {
	kinds, props := narrator.ContactKinds(), map[string]any{}
	for _, k := range kinds {
		props[k] = map[string]any{"type": "boolean"}
	}
	return map[string]any{"type": "object", "required": kinds, "properties": props, "additionalProperties": false}
}

// chooserSchema holds the chooser to the refs of the request and none: a piece of work that is not open cannot be named.
func chooserSchema(candidates []interaction.Candidate) map[string]any {
	return map[string]any{
		"type": "object", "required": []string{"ref"},
		"properties": map[string]any{
			"ref": map[string]any{"type": "string", "enum": interaction.ChooseRefs(candidates)},
		},
	}
}
