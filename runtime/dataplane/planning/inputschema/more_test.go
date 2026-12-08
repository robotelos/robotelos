// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inputschema_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

func TestEnumsOfNumbersAndBooleansCompareByValue(t *testing.T) {
	s := schema(t, `{"type":"object","properties":{
	  "n":{"type":"integer","enum":[1,2,3]},
	  "f":{"type":"number","enum":[0.5,1.5]},
	  "b":{"type":"boolean","enum":[true]}}}`)
	if err := inputschema.Check(s); err != nil {
		t.Fatal(err)
	}
	if issues := inputschema.Validate(s, json.RawMessage(`{"n":2,"f":1.5,"b":true}`)); len(issues) != 0 {
		t.Errorf("members of the enums must pass: %v", issues)
	}
	for _, v := range []string{`{"n":4}`, `{"f":2.5}`, `{"b":false}`} {
		if issues := inputschema.Validate(s, json.RawMessage(v)); len(issues) != 1 || issues[0].Code != inputschema.Enum {
			t.Errorf("%s: want one ENUM issue, got %v", v, issues)
		}
	}
}

func TestAnArrayHasItsBoundsOnBothSides(t *testing.T) {
	s := schema(t, `{"type":"object","properties":{"a":{"type":"array","items":{"type":"integer"},"minItems":2,"maxItems":3}}}`)
	if err := inputschema.Check(s); err != nil {
		t.Fatal(err)
	}
	for v, want := range map[string]int{`{"a":[1]}`: 1, `{"a":[1,2]}`: 0, `{"a":[1,2,3,4]}`: 1, `{"a":"x"}`: 1} {
		if got := len(inputschema.Validate(s, json.RawMessage(v))); got != want {
			t.Errorf("%s: %d issues, want %d", v, got, want)
		}
	}
}

func TestCheckRefusesMalformedSchemas(t *testing.T) {
	for name, s := range map[string]string{
		"a property that is no schema": `{"type":"object","properties":{"a":"string"}}`,
		"required that is no list":     `{"type":"object","properties":{},"required":"a"}`,
		"an empty enum":                `{"type":"object","properties":{"a":{"type":"string","enum":[]}}}`,
		"an enum that is no list":      `{"type":"object","properties":{"a":{"type":"string","enum":"x"}}}`,
		"a boolean enum of strings":    `{"type":"object","properties":{"a":{"type":"boolean","enum":["x"]}}}`,
		"properties that is no object": `{"type":"object","properties":[]}`,
		"a length on a number":         `{"type":"object","properties":{"a":{"type":"number","maxLength":2}}}`,
		"items that are no schema":     `{"type":"object","properties":{"a":{"type":"array","items":"x","maxItems":1}}}`,
		"a format on a number":         `{"type":"object","properties":{"a":{"type":"number","format":"date"}}}`,
	} {
		if err := inputschema.Check(schema(t, s)); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

func TestTheExampleOfEveryKindIsValid(t *testing.T) {
	s := schema(t, `{"type":"object","additionalProperties":false,
	  "required":["s","l","d","dt","e","n","i","b","a","m"],
	  "properties":{
	    "s":{"type":"string"},"l":{"type":"string","format":"local-date-time"},"d":{"type":"string","format":"date"},
	    "dt":{"type":"string","format":"date-time"},"e":{"type":"string","enum":["k","j"]},
	    "n":{"type":"number","minimum":0.5},"i":{"type":"integer"},"b":{"type":"boolean"},
	    "a":{"type":"array","items":{"type":"string"},"maxItems":2},"m":{"type":"string","minLength":3}}}`)
	if err := inputschema.Check(s); err != nil {
		t.Fatal(err)
	}
	ex := inputschema.Example(s)
	if issues := inputschema.Validate(s, ex); len(issues) != 0 {
		t.Errorf("the example %s: %v", ex, issues)
	}
}

func TestDescribeStatesEachFieldInOneShortLine(t *testing.T) {
	s := schema(t, reminder)
	got := inputschema.Describe(s)
	want := []string{
		"at: local date and time (YYYY-MM-DDTHH:MM:SS, no time zone), required",
		"priority: one of low, normal, high",
		"repeat: integer from 0 to 10",
		"silent: true or false",
		"tags: list of at most 3 texts of at most 20 characters",
		"text: text of 1 to 200 characters, required",
		"volume: number from 0 to 1",
	}
	if len(got) != len(want) {
		t.Fatalf("%d lines, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d:\n got %q\nwant %q", i, got[i], want[i])
		}
	}
	if none := inputschema.Describe(schema(t, `{"type":"object","properties":{}}`)); len(none) != 0 {
		t.Errorf("no fields, no lines: %v", none)
	}
}

func TestDescribeCoversTheDateFormats(t *testing.T) {
	s := schema(t, `{"type":"object","properties":{"d":{"type":"string","format":"date"},"t":{"type":"string","format":"date-time"},"n":{"type":"integer","minimum":1},"m":{"type":"number","maximum":5}}}`)
	got := strings.Join(inputschema.Describe(s), "\n")
	for _, want := range []string{"d: date (YYYY-MM-DD)", "t: date and time with a time zone (RFC 3339)", "n: integer, at least 1", "m: number, at most 5"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

// A time of day, as a person says when they want something, is a field of its own: HH:MM on the 24-hour clock, with no date and no zone.
// A string with a length of five is not a time (a model could write "soon!"), so it is a format the contract checks.
func TestATimeOfDayIsAFormatOfItsOwn(t *testing.T) {
	s := schema(t, `{"type":"object","required":["time"],"properties":{"time":{"type":"string","format":"local-time"}}}`)
	if err := inputschema.Check(s); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"00:00", "09:05", "19:30", "23:59"} {
		if issues := inputschema.Validate(s, json.RawMessage(`{"time":"`+v+`"}`)); len(issues) != 0 {
			t.Errorf("%q must be a time: %v", v, issues)
		}
	}
	for _, v := range []string{"soon!", "24:00", "7:30", "19:60", "19:30:00", "7pm", "19.30", ""} {
		if issues := inputschema.Validate(s, json.RawMessage(`{"time":"`+v+`"}`)); len(issues) == 0 {
			t.Errorf("%q must not be a time", v)
		}
	}
	if issues := inputschema.Validate(s, inputschema.Example(s)); len(issues) != 0 {
		t.Errorf("the example of a time must be a time: %s %v", inputschema.Example(s), issues)
	}
}
