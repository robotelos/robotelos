// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inputschema_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

func schema(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

const reminder = `{
  "type":"object",
  "required":["text","at"],
  "additionalProperties":false,
  "properties":{
    "text":{"type":"string","minLength":1,"maxLength":200,"description":"what to be reminded of"},
    "at":{"type":"string","format":"local-date-time"},
    "priority":{"type":"string","enum":["low","normal","high"]},
    "repeat":{"type":"integer","minimum":0,"maximum":10},
    "volume":{"type":"number","minimum":0,"maximum":1},
    "silent":{"type":"boolean"},
    "tags":{"type":"array","items":{"type":"string","maxLength":20},"maxItems":3}
  }}`

func TestCheckAcceptsTheProfileAndNamesWhatLiesOutsideIt(t *testing.T) {
	if err := inputschema.Check(schema(t, reminder)); err != nil {
		t.Fatalf("the profile must accept its own example: %v", err)
	}
	outside := map[string]string{
		"a reference":                            `{"type":"object","properties":{"a":{"$ref":"#/$defs/x"}}}`,
		"anyOf":                                  `{"type":"object","properties":{"a":{"anyOf":[{"type":"string"},{"type":"integer"}]}}}`,
		"oneOf at the root":                      `{"type":"object","oneOf":[{"properties":{}}]}`,
		"allOf":                                  `{"type":"object","allOf":[{}]}`,
		"not":                                    `{"type":"object","properties":{"a":{"not":{"type":"string"}}}}`,
		"if":                                     `{"type":"object","if":{}}`,
		"patternProperties":                      `{"type":"object","patternProperties":{"^x":{"type":"string"}}}`,
		"a nested object":                        `{"type":"object","properties":{"a":{"type":"object","properties":{}}}}`,
		"an unknown type":                        `{"type":"object","properties":{"a":{"type":"null"}}}`,
		"a root that is no object":               `{"type":"string"}`,
		"open additional fields":                 `{"type":"object","additionalProperties":true,"properties":{}}`,
		"an unknown keyword":                     `{"type":"object","properties":{"a":{"type":"string","pattern":"^a"}}}`,
		"a required field that is not described": `{"type":"object","required":["b"],"properties":{"a":{"type":"string"}}}`,
		"an enum of the wrong type":              `{"type":"object","properties":{"a":{"type":"integer","enum":["x"]}}}`,
		"a minimum on a string":                  `{"type":"object","properties":{"a":{"type":"string","minimum":1}}}`,
		"an unknown format":                      `{"type":"object","properties":{"a":{"type":"string","format":"email"}}}`,
		"an array of arrays":                     `{"type":"object","properties":{"a":{"type":"array","items":{"type":"array","items":{"type":"string"}}}}}`,
		"an array without items":                 `{"type":"object","properties":{"a":{"type":"array"}}}`,
		"an unbounded array":                     `{"type":"object","properties":{"a":{"type":"array","items":{"type":"string"}}}}`,
		"no properties key":                      `{"type":"object"}`,
	}
	for name, s := range outside {
		err := inputschema.Check(schema(t, s))
		if err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
	// The message names the keyword so that the author of a capability can fix it.
	if err := inputschema.Check(schema(t, outside["a reference"])); err == nil || !strings.Contains(err.Error(), "$ref") {
		t.Errorf("the error must name the keyword: %v", err)
	}
}

func TestValidateReportsEveryIssueWithItsPathAndNeverStopsAtTheFirst(t *testing.T) {
	s := schema(t, reminder)
	good := `{"text":"Call Anna","at":"2026-11-17T09:00:00","priority":"high","repeat":2,"volume":0.5,"silent":false,"tags":["a","b"]}`
	if issues := inputschema.Validate(s, json.RawMessage(good)); len(issues) != 0 {
		t.Fatalf("a good value must pass: %v", issues)
	}
	bad := `{"at":"tomorrow","priority":"urgent","repeat":2.5,"volume":2,"silent":"yes","tags":["a","b","c","d"],"extra":1}`
	issues := inputschema.Validate(s, json.RawMessage(bad))
	want := map[string]string{
		"/text":     inputschema.Required,
		"/at":       inputschema.Format,
		"/priority": inputschema.Enum,
		"/repeat":   inputschema.Type, // 2.5 is no integer
		"/volume":   inputschema.Range,
		"/silent":   inputschema.Type,
		"/tags":     inputschema.Length, // more than maxItems
		"/extra":    inputschema.UnknownField,
	}
	got := map[string]string{}
	for _, is := range issues {
		got[is.Path] = is.Code
	}
	for path, code := range want {
		if got[path] != code {
			t.Errorf("%s: got %q, want %q (all: %v)", path, got[path], code, issues)
		}
	}
	for i := 1; i < len(issues); i++ {
		if issues[i-1].Path > issues[i].Path {
			t.Errorf("the issues must be sorted by path: %v", issues)
		}
	}
}

func TestValidateChecksTheLimitsOfEachKind(t *testing.T) {
	s := schema(t, reminder)
	cases := map[string]struct{ value, path, code string }{
		"too short":                 {`{"text":"","at":"2026-11-17T09:00:00"}`, "/text", inputschema.Length},
		"too long":                  {`{"text":"` + strings.Repeat("x", 201) + `","at":"2026-11-17T09:00:00"}`, "/text", inputschema.Length},
		"a date with a zone":        {`{"text":"x","at":"2026-11-17T09:00:00+01:00"}`, "/at", inputschema.Format},
		"an impossible date":        {`{"text":"x","at":"2026-02-30T09:00:00"}`, "/at", inputschema.Format},
		"below the minimum":         {`{"text":"x","at":"2026-11-17T09:00:00","repeat":-1}`, "/repeat", inputschema.Range},
		"an item that is too long":  {`{"text":"x","at":"2026-11-17T09:00:00","tags":["` + strings.Repeat("y", 21) + `"]}`, "/tags/0", inputschema.Length},
		"an item of the wrong type": {`{"text":"x","at":"2026-11-17T09:00:00","tags":[1]}`, "/tags/0", inputschema.Type},
		"a null":                    {`{"text":null,"at":"2026-11-17T09:00:00"}`, "/text", inputschema.Type},
	}
	for name, c := range cases {
		issues := inputschema.Validate(s, json.RawMessage(c.value))
		found := false
		for _, is := range issues {
			found = found || (is.Path == c.path && is.Code == c.code)
		}
		if !found {
			t.Errorf("%s: want %s at %s, got %v", name, c.code, c.path, issues)
		}
	}
}

func TestValidateRefusesWhatIsNotAnObject(t *testing.T) {
	s := schema(t, reminder)
	for _, v := range []string{`[]`, `"x"`, `1`, `null`, `{`, ``} {
		issues := inputschema.Validate(s, json.RawMessage(v))
		if len(issues) != 1 || issues[0].Path != "" || issues[0].Code != inputschema.Type {
			t.Errorf("%q: want one TYPE issue at the root, got %v", v, issues)
		}
	}
}

func TestADateIsAcceptedOnlyInItsFormat(t *testing.T) {
	s := schema(t, `{"type":"object","required":["d","t"],"properties":{"d":{"type":"string","format":"date"},"t":{"type":"string","format":"date-time"}}}`)
	if issues := inputschema.Validate(s, json.RawMessage(`{"d":"2026-11-17","t":"2026-11-17T09:00:00+01:00"}`)); len(issues) != 0 {
		t.Errorf("good dates: %v", issues)
	}
	for _, v := range []string{`{"d":"17.11.2026","t":"2026-11-17T09:00:00Z"}`, `{"d":"2026-11-17","t":"2026-11-17T09:00:00"}`, `{"d":"2026-13-01","t":"2026-11-17T09:00:00Z"}`} {
		if issues := inputschema.Validate(s, json.RawMessage(v)); len(issues) == 0 {
			t.Errorf("%s: must be refused", v)
		}
	}
}

// The validator is checked against the standard rules for the parts of the profile that
// have a standard meaning: a value built from the schema always passes it.
func TestAValueBuiltFromTheSchemaPassesIt(t *testing.T) {
	s := schema(t, reminder)
	built := inputschema.Example(s)
	if issues := inputschema.Validate(s, built); len(issues) != 0 {
		t.Errorf("the example %s must pass its own schema: %v", built, issues)
	}
	var m map[string]any
	if err := json.Unmarshal(built, &m); err != nil || m["text"] == nil || m["at"] == nil {
		t.Errorf("the example must hold the required fields: %s", built)
	}
}
