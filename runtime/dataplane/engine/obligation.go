// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// An input obligation is the question that a task waits on (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, section 2;
// the book, 9.4 and A.7). It has an identity and a version, so that an answer to an older question cannot advance the work.
// The checks here are pure: the database decides which obligation is the current one and closes it once.

// The kinds of obligation. Only information is built; a choice and an approval follow, the latter on the approval wait that
// exists already (robotelos_engine_waits kind APPROVAL, with its fingerprint).
const (
	ObligationInformation = "information" // a value the request did not give
	ObligationChoice      = "choice"      // one of several ways to go on
	ObligationApproval    = "approval"    // permission for one exact action
)

// Why an answer cannot advance the work. Each is the caller's to report, none is a database error.
var (
	ErrObligationStale   = errors.New("engine: the answer is for another question or an older version of it")
	ErrObligationExpired = errors.New("engine: the question has lapsed")
	ErrObligationClosed  = errors.New("engine: the question is no longer open")
	ErrWrongResponder    = errors.New("engine: this person may not answer the question")
	ErrAnswerIncomplete  = errors.New("engine: the answer does not give exactly the values that were asked")
	ErrChangeRefused     = errors.New("engine: a change names a step or a field that cannot be changed")
	ErrAnswerInvalid     = errors.New("engine: a value is outside the capability's input contract")
)

// FieldFault is one value that was refused: where in the input (a JSON pointer), which code, and what the field accepts, so
// that the person can be told why they are asked again.
type FieldFault struct {
	Path, Code, Constraint string
}

// InputError says which values of an answer the capability's contract refuses. It is an ErrAnswerInvalid.
type InputError struct{ Faults []FieldFault }

func (e *InputError) Error() string {
	parts := make([]string, len(e.Faults))
	for i, f := range e.Faults {
		parts[i] = f.Path + " " + f.Code
	}
	return ErrAnswerInvalid.Error() + ": " + strings.Join(parts, ", ")
}

// Unwrap makes an InputError an ErrAnswerInvalid.
func (e *InputError) Unwrap() error { return ErrAnswerInvalid }

// constraintOf is what a field of a schema accepts, in the words of inputschema.Describe; empty when the schema has no such field.
func constraintOf(schema map[string]any, field string) string {
	for _, line := range inputschema.Describe(schema) {
		if name, constraint, found := strings.Cut(line, ": "); found && name == field {
			return constraint
		}
	}
	return ""
}

// Obligation is one open question of one task.
type Obligation struct {
	ID      string
	Version int // raised when what is asked changes
	Kind    string
	Task    string // the node of the plan that waits
	// RunID and Ref say which run asked: Ref is the short label of the run in its conversation (g1, g2), the same as in OpenWorkItems. They
	// are set by OpenObligations.
	RunID, Ref string
	Asks       []taskplanner.Ask // what is still open: what was kept before is left out
	// Responders are the people who may answer: the principal that started the run. Empty (a run without a starter) means nobody
	// may answer (ADR 0050, decisions 3 and 7).
	Responders []string
	ExpiresAt  time.Time
	Resolved   bool
	// Zone, Days and Schema are what was known when the question was opened, so that a date can be composed from the answer: the time zone
	// of the planning, the day the person had named for a field, and the input schema of the capability that is asked about.
	Zone   string
	Days   map[string]string
	Schema map[string]any
	// OtherDays are the days the person had named for any field of the plan, by "step.field", against which a date that is changed
	// beside the answer is judged.
	OtherDays map[string]string
	handedOver
	// UntoldSince is when the report that asks this question gave up (design-lost-question.md, L1b); zero when the question was told.
	// UntoldTrigger is the message whose reply told it last. Both are set by OpenObligations, from the columns of the wait, never from
	// the payload.
	UntoldSince   time.Time
	UntoldTrigger string
	// asked is every field the question was opened with, and kept are the values the person gave before the question was complete, by
	// field (partial.go).
	asked []taskplanner.Ask
	kept  map[string]keptValue
	// parts are the halves of a date-and-time field kept before the field was complete, by field (dayparts.go). Their field stays asked.
	parts map[string]partValue
	// superseded are the messages whose kept values a correction replaced (replace.go): such a message, delivered again, changes nothing.
	superseded []string
}

// ObligationAnswer is what a person says to one obligation. The values are typed fields: turning words into values is the
// interpreter's proposal and is checked here, never trusted.
type ObligationAnswer struct {
	CommandID    string
	ObligationID string
	Version      int
	Responder    string
	Values       map[string]json.RawMessage
	// Words are the words of the message that gave the values, against which a time of day is judged (timeInDoubt). Empty judges no time:
	// a command recorded before the words were kept, or a value that is not from a message.
	Words string
}

// Accept says whether the answer may advance the work: it is for this obligation in its current version, the obligation is
// open and has not lapsed, the responder may answer, and the values are exactly the fields still open. When values were kept before,
// exactly all fields of the question are taken too: so answers a caller that does not know of kept values.
func (o Obligation) Accept(a ObligationAnswer, now time.Time) error {
	if err := o.admits(a, now); err != nil {
		return err
	}
	if o.givesEverythingAgain(a) {
		return nil
	}
	return givesExactly(a.Values, o.Asks)
}

// givesEverythingAgain says that values were kept and the answer gives every field of the question nevertheless.
func (o Obligation) givesEverythingAgain(a ObligationAnswer) bool {
	return len(o.kept) > 0 && givesExactly(a.Values, o.asked) == nil
}

// givesExactly says why the values are not exactly the fields of the asks.
func givesExactly(values map[string]json.RawMessage, asks []taskplanner.Ask) error {
	asked := map[string]bool{}
	for _, ask := range asks {
		asked[ask.Field] = true
		if _, ok := values[ask.Field]; !ok {
			return fmt.Errorf("%w: no value for %s", ErrAnswerIncomplete, ask.Field)
		}
	}
	for field := range values {
		if !asked[field] {
			return fmt.Errorf("%w: %s was not asked", ErrAnswerIncomplete, field)
		}
	}
	return nil
}

// admits checks everything of Accept but the values.
func (o Obligation) admits(a ObligationAnswer, now time.Time) error {
	switch {
	case a.ObligationID != o.ID:
		return fmt.Errorf("%w: %s is not %s", ErrObligationStale, a.ObligationID, o.ID)
	case o.Resolved:
		return ErrObligationClosed
	case a.Version != o.Version:
		return fmt.Errorf("%w: version %d, the question is at %d", ErrObligationStale, a.Version, o.Version)
	case !now.Before(o.ExpiresAt):
		return ErrObligationExpired
	case a.Responder == "" || !slices.Contains(o.Responders, a.Responder):
		return ErrWrongResponder
	}
	return nil
}

// typed turns a value that the person gave as a string into the type the capability's contract names for the field: an integer, a
// number or a boolean. A string that is not one of them is left as it is, and the contract then refuses it. The interpreter only
// reports what was said; it does not decide what type a value has.
func typed(schema map[string]any, field string, raw json.RawMessage) json.RawMessage {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return raw // not a string: the contract judges it as it is
	}
	props, _ := schema["properties"].(map[string]any)
	spec, _ := props[field].(map[string]any)
	s = strings.TrimSpace(s)
	switch spec["type"] {
	case "integer":
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return json.RawMessage(strconv.FormatInt(n, 10))
		}
	case "number":
		if f, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return json.RawMessage(strconv.FormatFloat(f, 'f', -1, 64))
		}
	case "boolean":
		switch strings.ToLower(s) {
		case "true":
			return json.RawMessage("true")
		case "false":
			return json.RawMessage("false")
		}
	}
	return raw
}

// Fill puts the answered values into the input of the task and checks the whole input against the capability's contract. A
// value that the contract refuses does not fill the slot. An ask that belongs to another capability cannot be applied here.
func (o Obligation) Fill(a ObligationAnswer, def taskplanner.CapabilityDef, input json.RawMessage) (json.RawMessage, error) {
	if len(o.Asks) == 0 {
		return nil, fmt.Errorf("%w: nothing was asked", ErrAnswerIncomplete)
	}
	values := map[string]json.RawMessage{}
	if len(input) > 0 && string(input) != "null" {
		if err := json.Unmarshal(input, &values); err != nil {
			return nil, fmt.Errorf("engine: the task input is not an object: %w", err)
		}
	}
	for _, ask := range o.Asks {
		if ask.Capability != def.ID {
			return nil, fmt.Errorf("%w: %s asks for %s, this is %s", ErrAnswerIncomplete, ask.Field, ask.Capability, def.ID)
		}
		v, ok := a.Values[ask.Field]
		if !ok {
			return nil, fmt.Errorf("%w: no value for %s", ErrAnswerIncomplete, ask.Field)
		}
		values[ask.Field] = typed(def.InputSchema, ask.Field, v)
	}
	merged, err := json.Marshal(values)
	if err != nil {
		return nil, fmt.Errorf("engine: encode the filled input: %w", err)
	}
	if issues := inputschema.Validate(def.InputSchema, merged); len(issues) > 0 {
		fault := &InputError{}
		for _, is := range issues {
			field, _, _ := strings.Cut(strings.TrimPrefix(is.Path, "/"), "/")
			fault.Faults = append(fault.Faults, FieldFault{Path: is.Path, Code: is.Code, Constraint: constraintOf(def.InputSchema, field)})
		}
		return nil, fault
	}
	return merged, nil
}
