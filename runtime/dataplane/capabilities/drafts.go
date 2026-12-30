// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// DraftsWrite is the id of the capability that writes a message the person sends themselves (ADR 0057 decision 5): an inquiry to a
// service, a reply, a complaint. It names no writer: package research runs it over whatever writer the operator wired, and an engine
// without one does not offer it.
const DraftsWrite = "drafts.write"

// The bounds of what a draft is written from.
const (
	MaxDraftKnown = 12
	MaxDraftSaid  = 6
)

func draftsWrite() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: DraftsWrite, Version: "1",
		Description: "Writes a message that the person sends themselves, such as an inquiry to a service, from facts that earlier steps found " +
			"and the person's own words. It names no contact or address the person did not give. It sends nothing.",
		Kind: taskplanner.KindQuery,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"purpose", "to", "language"},
				"properties": map[string]any{
					"purpose": map[string]any{"type": "string", "minLength": 5.0, "maxLength": 200.0, "description": "What the message asks of or tells the recipient, in general words."},
					"to":      map[string]any{"type": "string", "minLength": 2.0, "maxLength": 60.0, "description": "Who receives it, in general words, such as a repair service or a landlord. Never a name of a person the request does not give."},
					"language": map[string]any{
						"type": "string", "minLength": 2.0, "maxLength": 2.0,
						"description": "The language the message is written in, as a two-letter code: the person's own unless they asked for another.",
					},
					"known": map[string]any{
						"type": "array", "maxItems": float64(MaxDraftKnown), "items": map[string]any{"type": "string", "minLength": 3.0, "maxLength": float64(MaxFactLine)},
						"description": "Facts an earlier step found that the message names, each as \"name: value\".",
					},
					"said": map[string]any{
						"type": "array", "maxItems": float64(MaxDraftSaid), "items": map[string]any{"type": "string", "minLength": 2.0, "maxLength": 200.0},
						"description": "What the person said that the message must carry, in their words, such as when they are at home or how to reach them.",
					},
				},
			},
			// The facts a draft names come from a step of the plan that found them, bound by code, or from the person's own words: a guess the
			// planner copied from a photo is dropped, never written into a message (ADR 0057 decision 2).
			InputTypes: map[string]taskplanner.PortType{"known": {Type: FactLinesType, InPlan: true}},
			// What the person said is kept only as far as the request writes it, so a guess or a contact the planner took from somewhere else
			// never stands in their words, and CheckDraft can rest on them.
			Quoted: []string{"said"},
		},
		Result: taskplanner.Result{
			Outputs: []string{"draft", "language", "source"}, Internal: []string{"source"},
			Outcome: &taskplanner.Outcome{Field: "draft", Op: "exists"},
		},
		Rules:      taskplanner.Rules{RetrySafe: true},
		Repetition: taskplanner.Repetition{NoWatch: true},
	}
}
