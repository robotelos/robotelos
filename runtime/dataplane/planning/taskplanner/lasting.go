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

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
)

// Lasting says that the effect of an ACTION holds until a time, and that the world can undo it before then: a table the restaurant
// cancels, a taxi the company drops (ADR 0052 decisions 4 and 5, robotelos/robotelos#835). The owner of the capability declares it;
// the model never sees or writes it. When a goal that the effect reached is achieved, the engine derives from it the key under which a
// source reports a change of the effect and the time the effect matters until. An observation of that key before then whose value
// shows the effect undone starts a successor of the goal; after then, or for an effect without a time, nothing starts.
type Lasting struct {
	// Key is the observation key of the effect: a template whose {name} parts are output fields of the result, such as
	// "booking/{reservation_id}". The provider reports a change of the effect under the same key. A capability that makes a thing may
	// leave it out: the key is then the type and the identifier of the thing, "reservation/{reservation_id}". One that names another key,
	// because its provider reports under a name of its own, still names the identifier of the thing and nothing else.
	Key string `json:"key"`
	// Until names the inputs that give the time the effect matters until, in the local time of the account: one input of the format
	// local-date-time, or an input of the format date and one of the format local-time. A capability that makes a thing may leave it out
	// when the start of the thing is given in this form: the effect then matters until the thing starts.
	Until []string `json:"until"`
	// Undone is the condition on the value of an observation that says the effect was undone, in the form of an Outcome: its Field is
	// a field of the observed value.
	Undone Outcome `json:"undone"`
}

var keyPart = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)

// withMade is the declaration with the key and the time that the thing gives, where the effect leaves them out (Lasting.Key, Lasting.Until).
// What the caller declared is not changed.
func withMade(d CapabilityDef) CapabilityDef {
	if d.Lasting == nil || d.Makes == nil {
		return d
	}
	l := *d.Lasting
	if l.Key == "" {
		l.Key = d.Makes.Type + "/{" + d.Makes.ID + "}"
	}
	if len(l.Until) == 0 && timeInputs(d.InputSchema, d.Makes.Starts) {
		l.Until = slices.Clone(d.Makes.Starts)
	}
	d.Lasting = &l
	return d
}

// agreesWithMade refuses an effect that is about another thing, or another time, than the capability says it makes.
func agreesWithMade(l Lasting, m Thing, schema map[string]any) error {
	for _, part := range keyPart.FindAllStringSubmatch(l.Key, -1) {
		if part[1] != m.ID {
			return fmt.Errorf("the key of the lasting effect names %q, but the thing is identified by %q", part[1], m.ID)
		}
	}
	if timeInputs(schema, m.Starts) && !slices.Equal(l.Until, m.Starts) {
		return fmt.Errorf("the lasting effect matters until %q, but the thing starts at %q", l.Until, m.Starts)
	}
	return nil
}

func checkLasting(d CapabilityDef) error {
	l := d.Lasting
	if d.Kind != KindAction {
		return errors.New("only an ACTION has a lasting effect")
	}
	if l.Key == "" || len(l.Key) > 200 || len(keyPart.FindAllString(l.Key, -1)) == 0 {
		return errors.New("a lasting effect needs a key that names at least one output, such as \"booking/{reservation_id}\"")
	}
	for _, m := range keyPart.FindAllStringSubmatch(l.Key, -1) {
		if !slices.Contains(d.Outputs, m[1]) {
			return fmt.Errorf("the key of the lasting effect names %q, which is not an output", m[1])
		}
	}
	if !timeInputs(d.InputSchema, l.Until) {
		return errors.New("the lasting effect needs its time from one local-date-time input, or from a date input and a local-time input, in that order")
	}
	switch l.Undone.Op {
	case goals.OpEquals:
		if len(l.Undone.Value) == 0 || !json.Valid(l.Undone.Value) {
			return errors.New("the undone condition needs a JSON value to compare with")
		}
	case goals.OpExists:
		if len(l.Undone.Value) != 0 {
			return errors.New("an exists undone condition takes no value")
		}
	default:
		return fmt.Errorf("the undone condition has the unknown operator %q", l.Undone.Op)
	}
	if l.Undone.Field == "" {
		return errors.New("the undone condition needs a field of the observed value")
	}
	if d.Makes != nil {
		return agreesWithMade(*l, *d.Makes, d.InputSchema)
	}
	return nil
}

// timeInputs says whether the named inputs give one time: one local-date-time input, or a date input and a local-time input, in that order.
func timeInputs(schema map[string]any, names []string) bool {
	switch len(names) {
	case 1:
		return inputFormat(schema, names[0]) == "local-date-time"
	case 2:
		return inputFormat(schema, names[0]) == "date" && inputFormat(schema, names[1]) == "local-time"
	}
	return false
}

func inputFormat(schema map[string]any, name string) string {
	props, _ := schema["properties"].(map[string]any)
	p, _ := props[name].(map[string]any)
	f, _ := p["format"].(string)
	return f
}

// EffectKey is the observation key of the effect, from the result of the step; false when the result lacks a field the key names or
// that field is not a plain string or number.
func (l Lasting) EffectKey(result json.RawMessage) (string, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(result, &fields) != nil {
		return "", false
	}
	ok := true
	key := keyPart.ReplaceAllStringFunc(l.Key, func(part string) string {
		v, plain := plainValue(fields[part[1:len(part)-1]])
		ok = ok && plain
		return v
	})
	return key, ok && len(key) <= 200
}

// plainValue is a JSON string or number as text; false for anything else and for an empty string.
func plainValue(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s, true
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil && n != "" {
		return n.String(), true
	}
	return "", false
}

// EffectUntil is the time the effect matters until, from the input of the step in the zone of the account; false when the input does
// not give it.
func (l Lasting) EffectUntil(input json.RawMessage, zone string) (time.Time, bool) {
	return inputTime(input, l.Until, zone)
}

// inputTime is the time that the named inputs (timeInputs) give in the zone; false when the input does not give it.
func inputTime(input json.RawMessage, names []string, zone string) (time.Time, bool) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, false
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(input, &raw) != nil {
		return time.Time{}, false
	}
	fields := map[string]string{}
	for _, name := range names {
		var v string
		if json.Unmarshal(raw[name], &v) == nil {
			fields[name] = v
		}
	}
	var text, layout string
	switch len(names) {
	case 1:
		text, layout = fields[names[0]], "2006-01-02T15:04"
	case 2:
		text, layout = fields[names[0]]+"T"+fields[names[1]], "2006-01-02T15:04"
	default:
		return time.Time{}, false
	}
	if len(text) > len(layout) { // seconds, as local-date-time may carry
		layout += ":05"
	}
	at, err := time.ParseInLocation(layout, text, loc)
	if err != nil {
		return time.Time{}, false
	}
	return at, true
}

// UndoneBy says that the value of an observation shows the effect undone.
func (l Lasting) UndoneBy(value json.RawMessage) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(value, &fields) != nil {
		return false
	}
	v, ok := fields[l.Undone.Field]
	if !ok {
		return false
	}
	c := goals.Criterion{Key: "undone", Fact: "value", Op: l.Undone.Op, Value: l.Undone.Value}
	return goals.Evaluate([]goals.Criterion{c}, map[string]json.RawMessage{"value": v}).Satisfied()
}
