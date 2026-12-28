// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A person corrects a value that was kept: "at 8 pm", then "no, 9 pm" (design-vague-and-not-that-part.md, V1, issue 44). The new value
// replaces the kept one at once, after the same check a first value gets (whyNotTaken). One that fails it replaces nothing; the kept value
// stays and the faults say why. The new value carries the instant and the message of the correction. The message of the value it replaced
// is recorded as superseded: delivered again, it must not undo the correction.

// admitsReplace says why corrections cannot be taken: each names a field the question keeps, and none is given as a new value too.
func (o Obligation) admitsReplace(replace, values map[string]json.RawMessage) error {
	for field := range replace {
		if _, ok := o.kept[field]; !ok {
			return fmt.Errorf("%w: %s is not kept", ErrAnswerIncomplete, field)
		}
		if _, both := values[field]; both {
			return fmt.Errorf("%w: %s is given and corrected", ErrAnswerIncomplete, field)
		}
	}
	return nil
}

// replaceKept returns the question with the corrections applied, the fields that were replaced, sorted, and the faults of the corrections
// that were refused. A correction that gives the value kept already replaces nothing. Whether its time was shown is judged on the words
// of the correction (timeInDoubt). The question it is called on is not changed.
func (o Obligation) replaceKept(replace, values map[string]json.RawMessage, at time.Time, trigger, words string) (Obligation, []string, []FieldFault) {
	if len(replace) == 0 {
		return o, nil, nil
	}
	out := o
	out.kept, out.superseded = maps.Clone(o.kept), slices.Clone(o.superseded)
	// The numbers of everything the message gives, corrections and new values.
	all := maps.Clone(replace)
	maps.Copy(all, values)
	var replaced []string
	var refused []FieldFault
	for _, ask := range o.asked {
		raw, given := replace[ask.Field]
		old, kept := o.kept[ask.Field]
		if !given || !kept {
			continue
		}
		value, dayOnly := o.withKeptHalf(ask, raw, old)
		if faults := o.whyNotTaken(ask, value, at); len(faults) > 0 {
			refused = append(refused, faults...)
			continue
		}
		if o.sameValue(ask, old, value, at) {
			continue
		}
		unshown := o.timeInDoubt(ask, o.formatOf(ask.Field), raw, all, words, at)
		if dayOnly {
			unshown = old.Unshown // the time is the kept one, judged when it was kept
		}
		out.kept[ask.Field] = keptValue{Value: value, At: at, Trigger: trigger, Unshown: unshown}
		if old.Trigger != "" && old.Trigger != trigger && !slices.Contains(out.superseded, old.Trigger) {
			out.superseded = append(out.superseded, old.Trigger)
		}
		replaced = append(replaced, ask.Field)
	}
	slices.Sort(replaced)
	return out, replaced, refused
}

// withKeptHalf completes one half of a kept date and time with the other half of the kept value: "no, at 9" keeps the kept day, and
// "Saturday" the kept time. The day the planning knew does not win over the kept one. dayOnly says that the correction gave the day alone.
// Any other value is returned as it is.
func (o Obligation) withKeptHalf(ask taskplanner.Ask, raw json.RawMessage, old keptValue) (json.RawMessage, bool) {
	if o.formatOf(ask.Field) != "local-date-time" {
		return raw, false
	}
	var spoken spokenWhen
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.DisallowUnknownFields()
	if dec.Decode(&spoken) != nil || (spoken.Day == nil) == (spoken.Time == "") {
		return raw, false
	}
	whole, ok := o.contractValue(ask, old.Value, old.At)
	if !ok {
		return raw, false
	}
	var s string
	if json.Unmarshal(whole, &s) != nil {
		return raw, false
	}
	t, err := time.Parse("2006-01-02T15:04:05", s)
	if err != nil {
		if t, err = time.Parse("2006-01-02T15:04", s); err != nil {
			return raw, false
		}
	}
	dayOnly := spoken.Day != nil
	if dayOnly {
		spoken.Time = t.Format("15:04")
	} else {
		spoken.Day = &taskplanner.DaySpec{Year: t.Year(), Month: int(t.Month()), Day: t.Day()}
	}
	completed, err := json.Marshal(spoken)
	if err != nil {
		return raw, false
	}
	return completed, dayOnly
}

// contractValue is a value of one field as the contract takes it: the date composed from the instant it was said, and typed.
func (o Obligation) contractValue(ask taskplanner.Ask, raw json.RawMessage, at time.Time) (json.RawMessage, bool) {
	if o.Schema == nil {
		return nil, false
	}
	one := o
	one.Asks, one.parts = []taskplanner.Ask{ask}, nil
	def := taskplanner.CapabilityDef{ID: ask.Capability, InputSchema: o.Schema}
	composed, _, err := composeDates(one, ObligationAnswer{Values: map[string]json.RawMessage{ask.Field: raw}}, def, at)
	if err != nil {
		return nil, false
	}
	return typed(o.Schema, ask.Field, composed.Values[ask.Field]), true
}

// sameValue says that a correction gives the value kept already: compared as the contract takes them, so "Friday" said again in the same
// week is the same day.
func (o Obligation) sameValue(ask taskplanner.Ask, old keptValue, raw json.RawMessage, at time.Time) bool {
	was, ok := o.contractValue(ask, old.Value, old.At)
	if !ok {
		return false
	}
	now, ok := o.contractValue(ask, raw, at)
	return ok && bytes.Equal(bytes.TrimSpace(was), bytes.TrimSpace(now))
}

// whyNotTaken are the faults for which the value of one asked field would not be taken when the question is answered: the date is
// composed and the field is checked against the contract the question keeps. None means it would be taken. A question that keeps no
// contract takes no value.
func (o Obligation) whyNotTaken(ask taskplanner.Ask, raw json.RawMessage, at time.Time) []FieldFault {
	path := "/" + ask.Field
	first := o.Asks
	if len(first) == 0 {
		first = o.asked
	}
	if o.Schema == nil || len(first) == 0 || ask.Capability != first[0].Capability {
		return []FieldFault{{Path: path, Code: "UNCHECKED"}}
	}
	constraint := constraintOf(o.Schema, ask.Field)
	def := taskplanner.CapabilityDef{ID: ask.Capability, InputSchema: o.Schema}
	one := o
	// A value is judged alone: a half that a kept half would complete is no whole value (completedPart).
	one.Asks, one.parts = []taskplanner.Ask{ask}, nil
	composed, _, err := composeDates(one, ObligationAnswer{Values: map[string]json.RawMessage{ask.Field: raw}}, def, at)
	if err != nil {
		if fault := (*InputError)(nil); errors.As(err, &fault) && len(fault.Faults) > 0 {
			return fault.Faults
		}
		return []FieldFault{{Path: path, Code: inputschema.Format, Constraint: constraint}}
	}
	input, err := json.Marshal(map[string]json.RawMessage{ask.Field: typed(o.Schema, ask.Field, composed.Values[ask.Field])})
	if err != nil {
		return []FieldFault{{Path: path, Code: inputschema.Format, Constraint: constraint}}
	}
	// Only the faults of this field count: the others of the input are not given here.
	var faults []FieldFault
	for _, is := range inputschema.Validate(o.Schema, input) {
		if field, _, _ := strings.Cut(strings.TrimPrefix(is.Path, "/"), "/"); field == ask.Field {
			faults = append(faults, FieldFault{Path: is.Path, Code: is.Code, Constraint: constraint})
		}
	}
	return faults
}

// withSuperseded is the payload with the messages whose kept values were corrected. Nothing superseded leaves the payload as it is.
func withSuperseded(payload string, triggers []string) (string, error) {
	if len(triggers) == 0 {
		return payload, nil
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payload), &doc); err != nil {
		return "", fmt.Errorf("engine: the question cannot be read: %w", err)
	}
	var err error
	if doc["superseded"], err = json.Marshal(triggers); err != nil {
		return "", fmt.Errorf("engine: encode the superseded messages: %w", err)
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("engine: encode the question: %w", err)
	}
	return string(body), nil
}
