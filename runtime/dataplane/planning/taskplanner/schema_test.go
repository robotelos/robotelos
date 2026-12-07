// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
)

// resolve turns the generated schema into a validator. The library is the oracle: the
// schema is checked by something other than the code that wrote it.
func resolve(t *testing.T, raw json.RawMessage) *jsonschema.Resolved {
	t.Helper()
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("the schema is not a schema: %v\n%s", err, raw)
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		t.Fatalf("the schema does not resolve: %v\n%s", err, raw)
	}
	return rs
}

func instance(t *testing.T, raw string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestTheAnswerSchemaAcceptsEveryKindOfAnswerAndOnlyThose(t *testing.T) {
	cat := answerRegistry(t)
	schema, err := AnswerSchema(cat.List())
	if err != nil {
		t.Fatal(err)
	}
	rs := resolve(t, schema)
	for name, raw := range map[string]string{
		"a plan":                    `{"answer":` + planAnswerLabelled + `}`,
		"a question":                `{"answer":{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"reminder.create","field":"at"}],"questions":["At what time?"]}}`,
		"an invalid value question": `{"answer":{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"restaurant.book","field":"party_size","reason":"INVALID"}],"questions":["Would 12 people work instead?"]}}`,
		"unsupported":               `{"answer":{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability can send email."}}`,
		"two steps":                 `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"restaurant.book","input":{"party_size":2},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}}},{"key":"b","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"provenance":{"text":{"source":"user","confidence":1,"quote":""},"at":{"source":"user","confidence":1,"quote":"","day":{}}}}]}}`,
	} {
		if err := rs.Validate(instance(t, raw)); err != nil {
			t.Errorf("%s must be accepted: %v", name, err)
		}
	}
	for name, raw := range map[string]string{
		"a capability outside the catalog": `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"mail.send","input":{}}]}}`,
		"the input of another capability":  `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"reminder.create","input":{"party_size":2},"provenance":{"text":{"source":"user","confidence":1,"quote":""},"at":{"source":"user","confidence":1,"quote":""}}}]}}`,
		"a wrong value in an input":        `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"restaurant.book","input":{"party_size":99},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}}}]}}`,
		"no steps":                         `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[]}}`,
		"four steps":                       `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[` + strings.Repeat(`{"key":"a","capability":"restaurant.book","input":{"party_size":2},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}}},`, 3) + `{"key":"b","capability":"restaurant.book","input":{"party_size":2},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}}}]}}`,
		"a field of the model's own":       `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"restaurant.book","input":{"party_size":2},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}},"retries":3}]}}`,
		"criteria written by the model":    `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x","successCriteria":[]},"steps":[{"key":"a","capability":"restaurant.book","input":{"party_size":2},"provenance":{"party_size":{"source":"user","confidence":1,"quote":""}}}]}}`,
		"a status that does not exist":     `{"answer":{"planFormat":"semantic-v2","status":"MAYBE"}}`,
		"a question for another field":     `{"answer":{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"reminder.create","field":"party_size"}],"questions":["?"]}}`,
		"no wrapper":                       planAnswerLabelled,
		"a root with other fields":         `{"answer":` + planAnswerLabelled + `,"extra":1}`,
	} {
		if err := rs.Validate(instance(t, raw)); err == nil {
			t.Errorf("%s must be refused by the schema", name)
		}
	}
}

// Whatever the schema lets through must also pass the decoder, so that a repair is never
// asked for what the decoder refuses although the decoder-enforced schema allowed it.
func TestAnAnswerBuiltFromTheSchemaSurvivesTheDecoderAndTheDerivation(t *testing.T) {
	cat := answerRegistry(t)
	for _, def := range cat.List() {
		input := inputschema.Example(def.InputSchema)
		raw := `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"s","capability":"` + def.ID + `","input":` + string(input) + `}]}`
		a, err := DecodeAnswer([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", def.ID, err)
		}
		if _, err := DerivePlan(*a.Plan, cat); err != nil {
			t.Errorf("%s: an input built from its schema must pass the derivation: %v", def.ID, err)
		}
	}
}

func TestEveryCapabilityIdIsInTheSchemaAndNothingElseIs(t *testing.T) {
	cat := answerRegistry(t)
	schema, _ := AnswerSchema(cat.List())
	for _, id := range []string{"reminder.create", "restaurant.book"} {
		if !bytes.Contains(schema, []byte(`"`+id+`"`)) {
			t.Errorf("%s is missing from the schema", id)
		}
	}
	if bytes.Contains(schema, []byte("mail.send")) {
		t.Error("a capability that is not in the catalog must not appear")
	}
}

func TestTheSchemaIsTheSameWhateverTheOrderOfTheCatalogAndChangesWithTheInputSchemas(t *testing.T) {
	a, _ := NewRegistry(restaurantDef(), reminderDef())
	b, _ := NewRegistry(reminderDef(), restaurantDef())
	sa, _ := AnswerSchema(a.List())
	sb, _ := AnswerSchema(b.List())
	if !bytes.Equal(sa, sb) {
		t.Error("the schema must not depend on the order of registration")
	}
	d := reminderDef()
	d.InputSchema["properties"].(map[string]any)["text"].(map[string]any)["maxLength"] = 100.0
	c, _ := NewRegistry(restaurantDef(), d)
	sc, _ := AnswerSchema(c.List())
	if bytes.Equal(sa, sc) {
		t.Error("a change of an input schema must change the answer schema")
	}
}

// The grammar of a local model follows the order of the properties as sent. The status
// comes first, so the model decides what kind of answer it gives before it writes any of it.
func TestTheStatusIsWrittenBeforeTheRestOfTheAnswer(t *testing.T) {
	cat := answerRegistry(t)
	schema, _ := AnswerSchema(cat.List())
	s := string(schema)
	for _, order := range [][]string{
		{`"planFormat"`, `"status"`, `"goal"`, `"steps"`},
		{`"capability"`, `"input"`}, // within a step: which capability before its input
	} {
		last := -1
		for _, key := range order {
			i := strings.Index(s, `"`+strings.Trim(key, `"`)+`":{`)
			if i < 0 {
				i = strings.Index(s, key)
			}
			if i < 0 || i < last {
				t.Errorf("the property %s is out of order in the schema:\n%s", key, s)
			}
			last = max(last, i)
		}
	}
}

func TestAClarificationBranchExistsOnlyWhereSomethingCanBeMissing(t *testing.T) {
	d := restaurantDef()
	d.InputSchema = map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"note": map[string]any{"type": "string", "maxLength": 20.0}}}
	cat, err := NewRegistry(d)
	if err != nil {
		t.Fatal(err)
	}
	schema, _ := AnswerSchema(cat.List())
	if strings.Contains(string(schema), "CLARIFY") {
		t.Error("with no required field anywhere, a clarification can never be needed: the branch must not exist")
	}
	rs := resolve(t, schema)
	if err := rs.Validate(instance(t, `{"answer":{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"x"}}`)); err != nil {
		t.Errorf("the other branches stay: %v", err)
	}
}

func TestAnEmptyCatalogHasNoSchema(t *testing.T) {
	if _, err := AnswerSchema(nil); err == nil {
		t.Error("a schema without capabilities would allow a plan of nothing")
	}
}

// The plan of the examples, with the labels the schema requires.
const planAnswerLabelled = `{"planFormat":"semantic-v2","status":"PLAN",
 "goal":{"statement":"Remind the user to call Anna tomorrow at 09:00"},
 "steps":[{"key":"remind","capability":"reminder.create","input":{"text":"Call Anna","at":"2026-11-17T09:00:00"},
  "provenance":{"text":{"source":"user","confidence":1,"quote":""},"at":{"source":"derived","confidence":0.9,"quote":"","day":{}}}}]}`

// The labels are part of what the schema enforces.
func TestTheSchemaRefusesAPlanWithoutLabelsOrWithLabelsThatAreNotAsked(t *testing.T) {
	cat := answerRegistry(t)
	schema, _ := AnswerSchema(cat.List())
	rs := resolve(t, schema)
	step := func(provenance string) string {
		p := ""
		if provenance != "" {
			p = `,"provenance":` + provenance
		}
		return `{"answer":{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[{"key":"a","capability":"restaurant.book","input":{"party_size":2}` + p + `}]}}`
	}
	if err := rs.Validate(instance(t, step(`{"party_size":{"source":"user","confidence":1,"quote":""}}`))); err != nil {
		t.Errorf("a labelled plan: %v", err)
	}
	for name, raw := range map[string]string{
		"no labels":                  step(""),
		"a label missing":            step(`{}`),
		"a label for another field":  step(`{"party_size":{"source":"user","confidence":1,"quote":""},"time":{"source":"user","confidence":1,"quote":""}}`),
		"a source that is not known": step(`{"party_size":{"source":"guess","confidence":1,"quote":""}}`),
		"a confidence above one":     step(`{"party_size":{"source":"user","confidence":2,"quote":""}}`),
		"no confidence":              step(`{"party_size":{"source":"user"}}`),
	} {
		if err := rs.Validate(instance(t, raw)); err == nil {
			t.Errorf("%s must be refused by the schema", name)
		}
	}
}
