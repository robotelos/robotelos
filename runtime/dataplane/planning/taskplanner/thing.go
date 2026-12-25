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
	// Starts and Ends name the inputs that say when the thing takes place, in the local time of the account, in the form of Lasting.Until.
	// Without Ends the thing is at a point in time; without both it has no time.
	Starts []string `json:"starts,omitempty"`
	Ends   []string `json:"ends,omitempty"`
	// Keeps names the few inputs and outputs that a person needs to recognise the thing, such as the name of the restaurant. Nothing else
	// of the result is copied (decision 13). A name that is an input and an output is taken from the result.
	Keeps []string `json:"keeps,omitempty"`
}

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
	case len(m.Starts) > 0 && !timeInputs(d.InputSchema, m.Starts), len(m.Ends) > 0 && !timeInputs(d.InputSchema, m.Ends):
		return errors.New("the thing needs each of its times from one local-date-time input, or from a date input and a local-time input, in that order")
	case len(m.Ends) > 0 && len(m.Starts) == 0:
		return errors.New("a thing with an end needs a start")
	case len(m.Keeps) > maxKeeps:
		return fmt.Errorf("a thing keeps at most %d values", maxKeeps)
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

// Identifier is the provider's identifier of the thing, from the result of the step; false when the result has none.
func (t Thing) Identifier(result json.RawMessage) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(result, &fields) != nil {
		return "", false
	}
	return plainValue(fields[t.ID])
}

// When is the time of the thing, from the input of the step in the zone of the account. A time that the input does not give is nil, and so
// is an end before the start.
func (t Thing) When(input json.RawMessage, zone string) (starts, ends *time.Time) {
	if at, ok := inputTime(input, t.Starts, zone); ok {
		starts = &at
	}
	if at, ok := inputTime(input, t.Ends, zone); ok && starts != nil && !at.Before(*starts) {
		ends = &at
	}
	return starts, ends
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
	return kept
}
