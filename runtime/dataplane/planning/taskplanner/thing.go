// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"
)

// Thing says that the result of an ACTION stands for one thing in the world: a reservation, a ride, a reminder (ADR 0059 decision 2,
// robotelos/robotelos#980). The owner of the capability declares it; the model never sees or writes it. The engine keeps the thing with
// its identity when it records the result (things.go in package engine).
type Thing struct {
	// Type is the kind of the thing: a fixed identifier, compared for equality and never shown as a word. Capabilities that make the same
	// kind of thing give the same type.
	Type string `json:"type"`
	// ID is the output with the provider's identifier of the thing, a string or a number.
	ID string `json:"id"`
	// Starts and Ends say when the thing takes place. Each names the inputs in the form of Lasting.Until, or one input of the format date,
	// or one output, for a time that the provider assigns: an RFC 3339 time, a local date and time, or a date. A name that is an input and
	// an output is taken from the result when that has a time. What names no zone is in the local time of the account.
	//
	// A date is a whole day. As in a Span, an end that is a date is the midnight that day begins with, so a stay from the 15th to the 17th
	// takes the 15th and the 16th, and an end on the day of the start takes that day. Without Ends, a start that is a date takes its day and
	// any other start is a point in time. Without both the thing has no time.
	Starts []string `json:"starts,omitempty"`
	Ends   []string `json:"ends,omitempty"`
	// Keeps names the few inputs and outputs that a person needs to recognise the thing, such as the name of the restaurant. Nothing else
	// of the result is copied (decision 13). A name that is an input and an output is taken from the result.
	Keeps []string `json:"keeps,omitempty"`
	// Tells says that the person is told when the thing starts, once and without being asked: a reminder (robotelos/robotelos#943). The
	// engine decides it by the clock (tellings.go in package engine); no model takes part. A thing that tells has a start.
	Tells bool `json:"tells,omitempty"`
	// CancelTerms names the outputs that say what a cancel of the thing costs (ADR 0061 decision 3). What the provider does not say is
	// told to the person as unknown, never as free.
	CancelTerms *CancelTerms `json:"cancelTerms,omitempty"`
}

// CancelTerms are the outputs with the fee of a cancel and the time until which it is free.
type CancelTerms struct {
	Fee       string `json:"fee"`
	FreeUntil string `json:"freeUntil,omitempty"`
}

// The names under which a thing keeps the terms of its cancel.
const (
	KeptFee       = "cancel_fee"
	KeptFreeUntil = "cancel_free_until"
)

// maxKeeps bounds what a thing copies.
const maxKeeps = 8

var thingType = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

func checkMakes(d CapabilityDef) error {
	m := d.Makes
	switch {
	case d.Kind != KindAction:
		return errors.New("only an ACTION makes a thing")
	case !thingType.MatchString(m.Type):
		return fmt.Errorf("the type %q of the thing must be a lowercase word", m.Type)
	case !slices.Contains(d.Outputs, m.ID):
		return fmt.Errorf("the thing is identified by %q, which is not an output", m.ID)
	case slices.Contains(d.OptionalOutputs, m.ID):
		return fmt.Errorf("the thing is identified by %q, which a result may leave out", m.ID)
	case len(m.Starts) > 0 && !thingTimes(d, m.Starts), len(m.Ends) > 0 && !thingTimes(d, m.Ends):
		return errors.New("the thing needs each of its times from one output, from one local-date-time or date input, or from a date input and a local-time input, in that order")
	case len(m.Ends) > 0 && len(m.Starts) == 0:
		return errors.New("a thing with an end needs a start")
	case m.Tells && len(m.Starts) == 0:
		return errors.New("a thing that the person is told about when it starts needs a start")
	case len(m.Keeps) > maxKeeps:
		return fmt.Errorf("a thing keeps at most %d values", maxKeeps)
	}
	if c := m.CancelTerms; c != nil && (!slices.Contains(d.Outputs, c.Fee) || c.FreeUntil != "" && !slices.Contains(d.Outputs, c.FreeUntil)) {
		return errors.New("the terms of a cancel are outputs of the capability")
	}
	for i, name := range m.Keeps {
		switch {
		case !slices.Contains(d.Outputs, name) && !inputProperty(d.InputSchema, name):
			return fmt.Errorf("the thing keeps %q, which is neither an input nor an output", name)
		case slices.Contains(d.Internal, name), slices.Contains(d.InternalInputs, name):
			return fmt.Errorf("the thing keeps %q, which is internal, but a person recognises the thing by it", name)
		case slices.Contains(m.Keeps[:i], name):
			return fmt.Errorf("the thing keeps %q twice", name)
		}
	}
	return nil
}

// thingTimes says whether the names give one time of a thing.
func thingTimes(d CapabilityDef, names []string) bool {
	if len(names) == 1 && (slices.Contains(d.Outputs, names[0]) || inputFormat(d.InputSchema, names[0]) == "date") {
		return true
	}
	return timeInputs(d.InputSchema, names)
}

// Identifier is the provider's identifier of the thing, from the result of the step; false when the result has none.
func (t Thing) Identifier(result json.RawMessage) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(result, &fields) != nil {
		return "", false
	}
	return plainValue(fields[t.ID])
}

// When is the time of the thing, from the input and the result of the step in the zone of the account. A time that neither gives is nil, and
// so is an end before the start.
func (t Thing) When(input, result json.RawMessage, zone string) (starts, ends *time.Time) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, nil
	}
	from, wholeDay, ok := thingTime(input, result, t.Starts, zone, loc)
	if !ok {
		return nil, nil
	}
	if len(t.Ends) == 0 {
		if wholeDay {
			to := from.AddDate(0, 0, 1)
			return &from, &to
		}
		return &from, nil
	}
	to, wholeDay, ok := thingTime(input, result, t.Ends, zone, loc)
	if ok && wholeDay && !to.After(from) {
		to = to.AddDate(0, 0, 1) // it ends on the day it starts
	}
	if !ok || to.Before(from) {
		return &from, nil
	}
	return &from, &to
}

// thingTime is the time that the names (thingTimes) give, and whether it is a date: a whole day, by the midnight that it begins with.
func thingTime(input, result json.RawMessage, names []string, zone string, loc *time.Location) (at time.Time, wholeDay, ok bool) {
	if len(names) != 1 {
		at, ok = inputTime(input, names, zone)
		return at, false, ok
	}
	for _, from := range []json.RawMessage{result, input} {
		var fields map[string]json.RawMessage
		var text string
		if json.Unmarshal(from, &fields) != nil || json.Unmarshal(fields[names[0]], &text) != nil {
			continue
		}
		if at, err := time.Parse(time.RFC3339, text); err == nil {
			return at, false, true
		}
		for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04"} {
			if at, err := time.ParseInLocation(layout, text, loc); err == nil {
				return at, false, true
			}
		}
		if at, err := time.ParseInLocation(time.DateOnly, text, loc); err == nil {
			return at, true, true
		}
	}
	return time.Time{}, false, false
}

// Kept is what the thing keeps of the step, by name. A value that neither the result nor the input has is left out.
func (t Thing) Kept(input, result json.RawMessage) map[string]json.RawMessage {
	var in, out map[string]json.RawMessage
	_ = json.Unmarshal(input, &in)
	_ = json.Unmarshal(result, &out)
	kept := map[string]json.RawMessage{}
	for _, name := range t.Keeps {
		v, ok := out[name]
		if !ok {
			v, ok = in[name]
		}
		if ok && string(v) != "null" {
			kept[name] = v
		}
	}
	if c := t.CancelTerms; c != nil {
		for name, output := range map[string]string{KeptFee: c.Fee, KeptFreeUntil: c.FreeUntil} {
			if v, ok := out[output]; ok && string(v) != "null" {
				kept[name] = v
			}
		}
	}
	return kept
}
