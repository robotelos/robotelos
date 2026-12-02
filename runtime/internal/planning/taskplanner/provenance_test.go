// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func bookCatalog(t *testing.T) *Registry {
	t.Helper()
	r, err := NewRegistry(bookingDef())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func planWith(input, provenance string) json.RawMessage {
	p := ""
	if provenance != "" {
		p = `,"provenance":` + provenance
	}
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book"},"steps":[{"key":"b","capability":"x.book","input":` + input + p + `}]}`)
}

const (
	allUser     = `{"party_size":{"source":"user","confidence":1},"time":{"source":"user","confidence":1}}`
	partyIsADft = `{"party_size":{"source":"default","confidence":0.2},"time":{"source":"user","confidence":1}}`
	timeIsAGuss = `{"party_size":{"source":"user","confidence":1},"time":{"source":"inferred","confidence":0.4}}`
	timeIsSure  = `{"party_size":{"source":"user","confidence":1},"time":{"source":"inferred","confidence":0.9}}`
)

func TestAStepMayCarryWhereEachValueCameFromAndNothingElse(t *testing.T) {
	a, err := DecodeAnswer(planWith(`{"party_size":2,"time":"19:00"}`, allUser))
	if err != nil || a.Plan == nil || a.Plan.Steps[0].Provenance["time"].Source != SourceUser {
		t.Fatalf("%v %+v", err, a)
	}
	if _, err := DecodeAnswer(planWith(`{"party_size":2,"time":"19:00"}`, "")); err != nil {
		t.Errorf("an answer without labels is still an answer: %v", err)
	}
	if _, err := DecodeAnswer(planWith(`{"party_size":2,"time":"19:00"}`, `{"time":{"source":"user","why":"because"}}`)); err == nil {
		t.Error("a label has a source and a confidence, nothing else")
	}
}

// The model is made to label every required field, so that it cannot leave the question open.
func TestTheAnswerSchemaMakesTheModelNameTheSourceOfEveryRequiredValue(t *testing.T) {
	raw, err := AnswerSchema(bookCatalog(t).List())
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	get := func(v any, path ...any) any {
		for _, p := range path {
			switch k := p.(type) {
			case string:
				v = v.(map[string]any)[k]
			case int:
				v = v.([]any)[k]
			}
		}
		return v
	}
	step := get(root, "properties", "answer", "anyOf", 0, "properties", "steps", "items", "anyOf", 0)
	required := get(step, "required").([]any)
	if !slices.Contains(required, any("provenance")) {
		t.Errorf("the step must require provenance: %v", required)
	}
	prov := get(step, "properties", "provenance")
	if got := get(prov, "required").([]any); len(got) != 2 || got[0] != "party_size" || got[1] != "time" {
		t.Errorf("one label for each required field, sorted: %v", got)
	}
	if open, ok := get(prov, "additionalProperties").(bool); !ok || open {
		t.Error("no label for a field the capability does not require")
	}
	src := get(prov, "properties", "time", "properties", "source", "enum").([]any)
	if len(src) != 4 || src[0] != SourceUser || src[3] != SourceDefault {
		t.Errorf("the sources: %v", src)
	}
	conf := get(prov, "properties", "time", "properties", "confidence").(map[string]any)
	if conf["minimum"] != 0.0 || conf["maximum"] != 1.0 {
		t.Errorf("a confidence is from 0 to 1: %v", conf)
	}
}

func TestACapabilityWithoutRequiredFieldsNeedsNoLabels(t *testing.T) {
	def := bookingDef()
	def.InputSchema = map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{"note": map[string]any{"type": "string", "maxLength": 20.0}},
	}
	raw, err := AnswerSchema([]CapabilityDef{def})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"provenance"`) && strings.Contains(string(raw), `"required":["key","capability","input","provenance"]`) {
		t.Errorf("nothing to label: %s", raw)
	}
}

// A plan whose required values are not all the person's is not a plan yet: it is a question, and
// the question is about the values that are not. The model does not decide that, the labels do.
func TestAPlanWithAValueThePersonDidNotGiveBecomesAQuestionAboutIt(t *testing.T) {
	cat := bookCatalog(t)
	in := `{"party_size":1,"time":"19:00"}`

	d := NextPlanning([]json.RawMessage{planWith(in, partyIsADft)}, cat)
	if d.Kind != DecideClarify || !d.FromSlots || len(d.Asks) != 1 || d.Asks[0].Field != "party_size" || d.Asks[0].Reason != AskMissing {
		t.Fatalf("a default is asked for: %+v", d)
	}
	if len(d.Questions) != 0 {
		t.Errorf("the words of the question are written later, in the person's language: %v", d.Questions)
	}

	d = NextPlanning([]json.RawMessage{planWith(`{"party_size":2,"time":"19:30"}`, timeIsAGuss)}, cat)
	if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Reason != AskConfirm || string(d.Asks[0].Assumed) != `"19:30"` {
		t.Errorf("a guess is offered for confirmation: %+v", d)
	}

	for name, tc := range map[string]json.RawMessage{
		"all from the user":      planWith(`{"party_size":2,"time":"19:00"}`, allUser),
		"a sure inference":       planWith(`{"party_size":2,"time":"19:00"}`, timeIsSure),
		"no labels (the former)": planWith(`{"party_size":2,"time":"19:00"}`, ""),
	} {
		if d := NextPlanning([]json.RawMessage{tc}, cat); d.Kind != DecidePlan {
			t.Errorf("%s: %+v", name, d)
		}
	}
}

func TestAValueOutsideTheCapabilityContractIsAskedAboutBeforeItCanBePlanned(t *testing.T) {
	d := NextPlanning([]json.RawMessage{planWith(`{"party_size":99,"time":"19:00"}`, allUser)}, bookCatalog(t))
	if d.Kind != DecideClarify || !d.FromSlots || len(d.Asks) != 1 || d.Asks[0].Field != "party_size" || d.Asks[0].Reason != AskInvalid || len(d.Asks[0].Assumed) != 0 {
		t.Fatalf("the invalid value is returned to the person without being offered as a valid assumption: %+v", d)
	}
	malformed := strings.Replace(string(planWith(`{"party_size":99,"time":"19:00"}`, allUser)), `"statement":"Book"`, `"statement":""`, 1)
	if d = NextPlanning([]json.RawMessage{json.RawMessage(malformed)}, bookCatalog(t)); d.Kind != DecideAsk {
		t.Errorf("a malformed plan must be repaired before the person is asked about a value: %+v", d)
	}
}

func TestAnInvalidModelGeneratedValueIsRepairedInsteadOfAskingThePerson(t *testing.T) {
	derived := `{"party_size":{"source":"derived","confidence":1},"time":{"source":"user","confidence":1}}`
	d := NextPlanning([]json.RawMessage{planWith(`{"party_size":99,"time":"19:00"}`, derived)}, bookCatalog(t))
	if d.Kind != DecideAsk || len(d.Feedback) == 0 {
		t.Fatalf("a model-generated value is repaired before it is shown to the person: %+v", d)
	}
}

// A question that the model wrote itself is listed in the same form, so the engine has one shape.
func TestAQuestionTheModelAsksItselfIsListedAsMissingValues(t *testing.T) {
	cat := bookCatalog(t)
	ask := json.RawMessage(`{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"x.book","field":"time"}],"questions":["When?"]}`)
	d := NextPlanning([]json.RawMessage{ask}, cat)
	if d.Kind != DecideClarify || d.FromSlots || len(d.Asks) != 1 || d.Asks[0].Capability != "x.book" || d.Asks[0].Field != "time" || d.Asks[0].Reason != AskMissing || len(d.Questions) != 1 {
		t.Errorf("%+v", d)
	}
}

// The other faults come first: a plan with an unknown input field is repaired, not asked about.
func TestAFaultOfFormIsRepairedBeforeAnythingIsAskedAbout(t *testing.T) {
	cat := bookCatalog(t)
	d := NextPlanning([]json.RawMessage{planWith(`{"party_size":2,"time":"19:00","extra":true}`, partyIsADft)}, cat)
	if d.Kind != DecideAsk {
		t.Errorf("%+v", d)
	}
}
