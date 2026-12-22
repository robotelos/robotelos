// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// The place a value of a step's input came from, as the model says it. The model labels; code
// decides what a label means (see ClassifySlots). The idea is from the slot classifier of
// the predecessor: the model extracts, the system decides what is blocked.
const (
	SourceUser     = "user"     // the person wrote it
	SourceDerived  = "derived"  // computed from what the person wrote, for example a date from "Friday"
	SourceInferred = "inferred" // the model concluded it from context, with a confidence
	SourceDefault  = "default"  // the model chose it because the request said nothing
)

// DefaultConfidenceThreshold is the confidence from which an inferred value is taken without
// asking the person to confirm it.
const DefaultConfidenceThreshold = 0.6

// FieldSource says where one value came from.
type FieldSource struct {
	Source     string   `json:"source"`
	Confidence *float64 `json:"confidence,omitempty"` // 0 to 1; for an inferred value
	// Quote is the words of the request that give the value, copied as they are, or empty when no words do. The code checks that they
	// are in the request (ClassifySlotsFor); it never reads them.
	Quote string `json:"quote,omitempty"`
	// Day is what the model says a day means (a weekday number, a number of days, a month and a day); code works out the date (ApplyDays).
	Day *DaySpec `json:"day,omitempty"`
}

// SlotStatus is what code makes of a required field of a step.
type SlotStatus string

// The statuses of a required field.
const (
	SlotFilled        SlotStatus = "FILLED"         // the person gave it, or it was computed from what they gave
	SlotMissing       SlotStatus = "MISSING"        // there is no value, or it is a default or of an unknown source
	SlotLowConfidence SlotStatus = "LOW_CONFIDENCE" // a guess: ask the person to confirm it
	SlotInvalid       SlotStatus = "INVALID"        // a value violates the capability's input contract
)

// Slot is one required field of a step and its status.
type Slot struct {
	Field  string
	Status SlotStatus
}

// ClassifySlots gives every required field of the capability a status from the value the model
// wrote and the source it named. Optional fields are never asked, but for an askable one
// (CapabilityDef.Askable) that the model labelled or filled: this request needs it. A required
// field without a label is taken as given, so that an answer of the earlier form still works; the
// answer schema makes the model label every required field. It does not make it label an askable
// one, so an askable value without a label is asked, never sent as given. Pure and total.
func ClassifySlots(def CapabilityDef, input json.RawMessage, prov map[string]FieldSource) []Slot {
	var values map[string]any
	_ = json.Unmarshal(input, &values) // an input that is not an object has no values: every slot is missing
	fields := requiredFields(def.InputSchema)
	unlabelled := map[string]bool{}
	for _, f := range def.Askable {
		_, labelled := prov[f]
		if (labelled || values[f] != nil) && !slices.Contains(fields, f) {
			fields = append(fields, f)
			unlabelled[f] = !labelled
		}
	}
	sort.Strings(fields)
	invalid := map[string]bool{}
	for _, issue := range inputschema.Validate(def.InputSchema, input) {
		if issue.Code == inputschema.Required || !strings.HasPrefix(issue.Path, "/") {
			continue
		}
		field, _, _ := strings.Cut(strings.TrimPrefix(issue.Path, "/"), "/")
		field = strings.ReplaceAll(strings.ReplaceAll(field, "~1", "/"), "~0", "~")
		if values[field] == nil {
			continue
		}
		if value, ok := values[field].(string); ok && strings.TrimSpace(value) == "" {
			continue
		}
		invalid[field] = true
	}
	out := make([]Slot, 0, len(fields))
	for _, f := range fields {
		status := classifyOne(values[f], prov, f)
		if unlabelled[f] {
			// The schema does not make the model label an askable input; a value it wrote without saying where it came from is asked.
			status = SlotMissing
		}
		if invalid[f] {
			status = SlotInvalid
		}
		out = append(out, Slot{Field: f, Status: status})
	}
	return out
}

func classifyOne(value any, prov map[string]FieldSource, field string) SlotStatus {
	if value == nil {
		return SlotMissing
	}
	if s, ok := value.(string); ok && strings.TrimSpace(s) == "" {
		return SlotMissing
	}
	src, labelled := prov[field]
	if !labelled {
		return SlotFilled
	}
	switch src.Source {
	case SourceUser, SourceDerived:
		return SlotFilled
	case SourceInferred:
		if src.Confidence != nil && *src.Confidence >= DefaultConfidenceThreshold {
			return SlotFilled
		}
		return SlotLowConfidence
	}
	return SlotMissing // a default, or a source nobody knows
}

// Why a value is asked for.
const (
	AskMissing = "MISSING" // nothing usable was given
	AskConfirm = "CONFIRM" // a guess is on offer; ask whether it is right
	AskInvalid = "INVALID" // a value is outside the capability's contract; ask for a valid one
)

// Ask is one thing the person is to be asked, as data. The words are written later, in the
// person's language, from this and the description of the field.
type Ask struct {
	// Step is the key of the plan step that waits for the value. It is empty for a question the model wrote itself, which
	// belongs to no step of a plan, and for a value that planning asks before a plan is taken.
	Step       string `json:"step,omitempty"`
	Capability string `json:"capability"`
	// Description is what the field means, in the words of the capability's owner. The engine writes it into an input
	// obligation, so that whoever shows the question needs no catalog. Planning does not set it.
	Description string          `json:"description,omitempty"`
	Field       string          `json:"field"`
	Reason      string          `json:"reason"`
	Assumed     json.RawMessage `json:"assumed,omitempty"` // the guess, for AskConfirm only
	// Past says that the value is the day of something that has happened (Handoff.Past). The engine sets it.
	Past bool `json:"past,omitempty"`
}

// Asks lists what has to be asked for the slots of one step, sorted by field. The value of a
// default is not carried: it was made up, and showing it would suggest it was a choice.
func Asks(capability string, slots []Slot, input json.RawMessage) []Ask {
	var values map[string]json.RawMessage
	_ = json.Unmarshal(input, &values)
	var out []Ask
	for _, s := range slots {
		switch s.Status {
		case SlotMissing:
			out = append(out, Ask{Capability: capability, Field: s.Field, Reason: AskMissing})
		case SlotLowConfidence:
			out = append(out, Ask{Capability: capability, Field: s.Field, Reason: AskConfirm, Assumed: values[s.Field]})
		case SlotInvalid:
			out = append(out, Ask{Capability: capability, Field: s.Field, Reason: AskInvalid})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Field < out[j].Field })
	return out
}
