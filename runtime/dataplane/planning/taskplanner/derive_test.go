// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// A capability that reads and one that writes what the read gives: the write needs the version of the thing it changes, and the read produces it.
// The model does not have to know that; the contracts say it (docs DESIGN-HTP-METHODS.md, 3.1 and 3.2).
func readAndWrite() []CapabilityDef {
	read := CapabilityDef{
		ID: "x.get", Version: "1", Description: "Reads a thing.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"id"},
			"properties": map[string]any{"id": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}},
		},
		Outputs:     []string{"id", "version"},
		OutputTypes: map[string]PortType{"version": {Type: "thing.version", Of: []string{"id"}}},
		Outcome:     &Outcome{Field: "id", Op: "exists"},
	}
	write := CapabilityDef{
		ID: "x.update", Version: "1", Description: "Changes a thing.", Kind: KindAction, RequiresApproval: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"id", "name", "expectedVersion"},
			"properties": map[string]any{
				"id":              map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0},
				"name":            map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0},
				"expectedVersion": map[string]any{"type": "integer", "minimum": 1.0},
			},
		},
		InputTypes: map[string]PortType{"expectedVersion": {Type: "thing.version", Of: []string{"id"}}},
		Outputs:    []string{"version"}, Outcome: &Outcome{Field: "version", Op: "exists"},
	}
	return []CapabilityDef{read, write}
}

func deriveAnswer(t *testing.T, steps string) PlanAnswer {
	t.Helper()
	a, err := DecodeAnswer(json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Rename the thing"},"steps":[` + steps + `]}`))
	if err != nil || a.Plan == nil {
		t.Fatalf("answer: %+v, %v", a, err)
	}
	return *a.Plan
}

func registry(t *testing.T, defs ...CapabilityDef) *Registry {
	t.Helper()
	r, err := NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAWriteThatNeedsAVersionGetsTheReadThatProducesItAndABinding(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	p := deriveAnswer(t, `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"}}`)
	got, err := ExpandAnswer(p, cat)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 2 {
		t.Fatalf("%d steps, want the read and the write: %+v", len(got.Steps), got.Steps)
	}
	read, write := got.Steps[0], got.Steps[1]
	if read.Capability != "x.get" || read.Key != "rename_get" || string(read.Input) != `{"id":"a1"}` {
		t.Errorf("the read = %+v: it is for the same thing, under a derived key", read)
	}
	if write.Key != "rename" || !slices.Contains(write.DependsOn, "rename_get") {
		t.Errorf("the write must come after the read: %+v", write)
	}
	b, ok := write.Bindings["expectedVersion"]
	if !ok || b.Step != "rename_get" || b.Output != "version" {
		t.Errorf("binding = %+v, want expectedVersion from rename_get.version", write.Bindings)
	}
}

// What the model wrote stays what the model wrote: a version it gave is not replaced, and a read it planned itself is reused.
func TestAValueTheModelGaveAndAReadItPlannedAreNotReplaced(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	given := deriveAnswer(t, `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new","expectedVersion":4},"provenance":{"expectedVersion":{"source":"user","confidence":1,"quote":"version 4"}}}`)
	got, err := ExpandAnswer(given, cat)
	if err != nil || len(got.Steps) != 1 || len(got.Steps[0].Bindings) != 0 {
		t.Fatalf("a version the person gave was replaced: %+v, %v", got.Steps, err)
	}
	planned := deriveAnswer(t, `{"key":"look","capability":"x.get","input":{"id":"a1"}},`+
		`{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"}}`)
	got, err = ExpandAnswer(planned, cat)
	if err != nil || len(got.Steps) != 2 {
		t.Fatalf("a read the model planned was added a second time: %+v, %v", got.Steps, err)
	}
	if b := got.Steps[1].Bindings["expectedVersion"]; b.Step != "look" || !slices.Contains(got.Steps[1].DependsOn, "look") {
		t.Errorf("the write must use the read the model planned: %+v", got.Steps[1])
	}
}

// The read has to be about the same thing: a read of another id does not give the version of this one.
func TestAReadOfAnotherThingIsNotTheProducer(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	p := deriveAnswer(t, `{"key":"look","capability":"x.get","input":{"id":"b2"}},`+
		`{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"}}`)
	got, err := ExpandAnswer(p, cat)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 3 || got.Steps[2].Bindings["expectedVersion"].Step != "rename_get" {
		t.Fatalf("the write bound to a read of another thing: %+v", got.Steps)
	}
}

func TestAPreconditionNothingProducesIsAFaultOfTheCapabilityGap(t *testing.T) {
	defs := readAndWrite()
	cat := registry(t, defs[1]) // the write alone: nothing produces thing.version
	p := deriveAnswer(t, `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"}}`)
	_, err := ExpandAnswer(p, cat)
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Issues) != 1 || ve.Issues[0].Code != CodePrecondition || ve.Issues[0].Path != "steps[0].input/expectedVersion" {
		t.Fatalf("err = %v", err)
	}
}

func TestTwoProducersAreAnAmbiguityTheModelMustResolve(t *testing.T) {
	defs := readAndWrite()
	other := defs[0]
	other.ID = "x.peek"
	cat := registry(t, defs[0], defs[1], other)
	p := deriveAnswer(t, `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"}}`)
	_, err := ExpandAnswer(p, cat)
	var ve *ValidationError
	if !errors.As(err, &ve) || len(ve.Issues) != 1 || ve.Issues[0].Code != CodeAmbiguousProducer {
		t.Fatalf("err = %v", err)
	}
	// The model resolves it by planning the read it means.
	p = deriveAnswer(t, `{"key":"look","capability":"x.peek","input":{"id":"a1"}},`+
		`{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"}}`)
	if got, err := ExpandAnswer(p, cat); err != nil || got.Steps[1].Bindings["expectedVersion"].Step != "look" {
		t.Fatalf("a planned producer resolves it: %+v, %v", got.Steps, err)
	}
}

// Derived steps and bindings are the code's: an answer that arrives with bindings written by the model is refused.
func TestTheModelCannotWriteBindings(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	p := deriveAnswer(t, `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"},"bindings":{"expectedVersion":{"step":"x","output":"version"}}}`)
	_, err := ExpandAnswer(p, cat)
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Issues[0].Code != CodeBindingByModel {
		t.Fatalf("err = %v", err)
	}
}

// The same answer gives the same steps, in the same order, with the same keys: the digest of a plan does not depend on a map.
func TestTheExpansionIsDeterministic(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	p := deriveAnswer(t, `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"}}`)
	first, err := ExpandAnswer(p, cat)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first)
	for range 20 {
		again, _ := ExpandAnswer(p, cat)
		if b, _ := json.Marshal(again); !bytes.Equal(a, b) {
			t.Fatalf("the expansion changed:\n%s\n%s", a, b)
		}
	}
}

// From the answer of the model to the compiled plan: the model writes the write, the plan has the read before it and the binding, and the
// digest is the same on every run.
func TestAnAnswerWithoutTheVersionBecomesAPlanWithTheReadAndTheBinding(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Rename the thing"},"steps":[` +
		`{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"},` +
		`"provenance":{"id":{"source":"user","confidence":1,"quote":"a1"},"name":{"source":"user","confidence":1,"quote":"new"}}}]}`)
	d := NextPlanningFor([]json.RawMessage{raw}, cat, When{Request: "Rename a1 to new"})
	if d.Kind != DecidePlan || len(d.Proposal.Steps) != 2 {
		t.Fatalf("decision = kind %v, feedback %+v, reason %q", d.Kind, d.Feedback, d.Reason)
	}
	plan, err := Compile(d.Proposal, map[string]string{"x.get": "1", "x.update": "1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 2 || plan.Steps[0].Key != "rename_get" || plan.Steps[1].Bindings["expectedVersion"].Step != "rename_get" {
		t.Fatalf("plan = %+v", plan.Steps)
	}
	if plan.Steps[1].Bindings["expectedVersion"].Output != "version" {
		t.Errorf("binding = %+v", plan.Steps[1].Bindings)
	}
	again, _ := Compile(d.Proposal, map[string]string{"x.get": "1", "x.update": "1"})
	if again.Digest != plan.Digest {
		t.Errorf("the digest changed: %s %s", plan.Digest, again.Digest)
	}
	// A plan without bindings has the digest it had before bindings existed: the field is omitted when empty.
	noBind := d.Proposal
	noBind.Steps = slices.Clone(d.Proposal.Steps)
	for i := range noBind.Steps {
		noBind.Steps[i].Bindings = nil
	}
	if p2, _ := Compile(noBind, map[string]string{"x.get": "1", "x.update": "1"}); p2.Digest == plan.Digest {
		t.Error("the digest does not depend on the bindings")
	}
}

// The model sees the derived input as optional, and a binding that does not fit its port is refused.
func TestTheModelSeesADerivedInputAsOptionalAndABadBindingIsRefused(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	update, _ := cat.Lookup("x.update")
	required, _ := ModelInputSchema(update)["required"].([]any)
	if slices.Contains(required, any("expectedVersion")) || !slices.Contains(required, any("name")) {
		t.Errorf("required for the model: %v", required)
	}
	get, _ := cat.Lookup("x.get")
	if bindingFault("expectedVersion", Binding{Step: "k", Output: "id"}, update, []AnswerStep{{Key: "k", Capability: "x.get"}}, cat) != "TYPE_MISMATCH" {
		t.Error("an output of another type was accepted")
	}
	if bindingFault("name", Binding{Step: "k", Output: "version"}, update, []AnswerStep{{Key: "k", Capability: "x.get"}}, cat) != "NOT_A_PORT" {
		t.Error("an input without a type was bound")
	}
	_ = get
}

// H3: what nothing can produce. A fact of the system (a version) that no capability gives is a gap of the catalog: the answer is UNSUPPORTED with
// the reason capability_gap, not a question nobody can answer and not a repair loop.
func TestAPreconditionNothingProducesIsACapabilityGapAndNotAQuestion(t *testing.T) {
	defs := readAndWrite()
	cat := registry(t, defs[1]) // the write alone
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Rename the thing"},"steps":[` +
		`{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"},` +
		`"provenance":{"id":{"source":"user","confidence":1,"quote":"a1"},"name":{"source":"user","confidence":1,"quote":"new"}}}]}`)
	d := NextPlanningFor([]json.RawMessage{raw}, cat, When{Request: "Rename a1 to new"})
	if d.Kind != DecideUnsupported || !strings.Contains(d.Reason, "capability_gap") || !strings.Contains(d.Reason, "thing.version") {
		t.Fatalf("decision = kind %v, reason %q", d.Kind, d.Reason)
	}
}

// A value only the person can give has no producer and is not a gap: the input stays open and the person is asked for it, in the form that
// exists for every missing value.
func TestAValueOnlyThePersonCanGiveIsAskedFor(t *testing.T) {
	defs := readAndWrite()
	write := defs[1]
	write.InputTypes = map[string]PortType{"expectedVersion": {Type: "thing.version", Of: []string{"id"}, FromPerson: true}}
	cat := registry(t, write)
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Rename the thing"},"steps":[` +
		`{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new","expectedVersion":1},` +
		`"provenance":{"id":{"source":"user","confidence":1,"quote":"a1"},"name":{"source":"user","confidence":1,"quote":"new"},"expectedVersion":{"source":"default","confidence":0,"quote":""}}}]}`)
	d := NextPlanningFor([]json.RawMessage{raw}, cat, When{Request: "Rename a1 to new"})
	if d.Kind != DecideClarify || !d.FromSlots || len(d.Asks) != 1 || d.Asks[0].Field != "expectedVersion" || d.Asks[0].Step != "rename" {
		t.Fatalf("decision = %+v", d)
	}
	// And when the model left the field out, the same input is not a gap: nothing is derived and the slot is missing.
	left := deriveAnswer(t, `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"}}`)
	got, err := ExpandAnswer(left, cat)
	if err != nil || len(got.Steps) != 1 || len(got.Steps[0].Bindings) != 0 {
		t.Fatalf("a value of the person was derived or refused: %+v, %v", got.Steps, err)
	}
}

// The Goal reads the effect of the step that was asked for and also the read that was derived for it.
func TestTheCriteriaOfAPlanWithADerivedReadNameBothSteps(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Rename the thing"},"steps":[` +
		`{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new"},` +
		`"provenance":{"id":{"source":"user","confidence":1,"quote":"a1"},"name":{"source":"user","confidence":1,"quote":"new"}}}]}`)
	d := NextPlanningFor([]json.RawMessage{raw}, cat, When{Request: "Rename a1 to new"})
	if d.Kind != DecidePlan {
		t.Fatalf("decision = %+v", d)
	}
	facts := map[string]bool{}
	for _, c := range d.Proposal.Goal.SuccessCriteria {
		facts[c.Fact] = true
	}
	if !facts["rename.version"] || !facts["rename_get.id"] {
		t.Errorf("criteria = %+v: the write's effect and the read it needed are both read", d.Proposal.Goal.SuccessCriteria)
	}
}

// A version is a fact of the system that no one can make up. A model that writes one with no source (measured: qwen3:8b wrote "expectedVersion":1
// in 9 of 12 runs) has made it up: it is dropped and the read that gives it is derived. Only a version the person gave, with the words that gave it,
// is kept.
func TestAVersionTheModelMadeUpIsDroppedAndDerived(t *testing.T) {
	cat := registry(t, readAndWrite()...)
	for name, raw := range map[string]string{
		"no label":           `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new","expectedVersion":1}}`,
		"a default":          `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new","expectedVersion":1},"provenance":{"expectedVersion":{"source":"default","confidence":0,"quote":""}}}`,
		"inferred":           `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new","expectedVersion":1},"provenance":{"expectedVersion":{"source":"inferred","confidence":0.8,"quote":""}}}`,
		"user without words": `{"key":"rename","capability":"x.update","input":{"id":"a1","name":"new","expectedVersion":1},"provenance":{"expectedVersion":{"source":"user","confidence":1,"quote":""}}}`,
	} {
		got, err := ExpandAnswer(deriveAnswer(t, raw), cat)
		if err != nil || len(got.Steps) != 2 {
			t.Errorf("%s: %+v, %v", name, got.Steps, err)
			continue
		}
		write := got.Steps[1]
		if _, kept := inputObject(write.Input)["expectedVersion"]; kept || write.Bindings["expectedVersion"].Step != "rename_get" {
			t.Errorf("%s: the made-up version stayed: input %s, bindings %+v", name, write.Input, write.Bindings)
		}
		if _, labelled := write.Provenance["expectedVersion"]; labelled {
			t.Errorf("%s: the label of a value that was dropped stayed", name)
		}
	}
}

// An input that is bound only within the plan takes the facts a step of the plan found, and else stays empty: no producer is added for it,
// and what the model wrote there without the person's words is dropped all the same, so that a guess cannot stand in for a fact.
func TestAnInputBoundOnlyInThePlanAddsNoProducer(t *testing.T) {
	read := CapabilityDef{
		ID: "y.read", Version: "1", Description: "Reads facts.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"what"},
			"properties": map[string]any{"what": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}},
		},
		Outputs: []string{"lines", "guesses"}, OutputTypes: map[string]PortType{"lines": {Type: "fact.lines"}}, Outcome: &Outcome{Field: "lines", Op: "exists"},
	}
	write := CapabilityDef{
		ID: "y.write", Version: "1", Description: "Writes a text.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"purpose"},
			"properties": map[string]any{
				"purpose": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0},
				"known":   map[string]any{"type": "array", "maxItems": 4.0, "items": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}},
			},
		},
		InputTypes: map[string]PortType{"known": {Type: "fact.lines", InPlan: true}},
		Outputs:    []string{"text"}, Outcome: &Outcome{Field: "text", Op: "exists"},
	}
	cat := registry(t, read, write)
	alone, err := ExpandAnswer(deriveAnswer(t, `{"key":"w","capability":"y.write","input":{"purpose":"ask","known":["model: X1"]},"provenance":{"known":{"source":"inferred","confidence":0.6,"quote":""}}}`), cat)
	if err != nil || len(alone.Steps) != 1 || len(alone.Steps[0].Bindings) != 0 || string(alone.Steps[0].Input) != `{"purpose":"ask"}` {
		t.Fatalf("without a read in the plan: %+v, %v", alone.Steps, err)
	}
	said, err := ExpandAnswer(deriveAnswer(t, `{"key":"w","capability":"y.write","input":{"purpose":"ask","known":["at home after 5"]},"provenance":{"known":{"source":"user","confidence":1,"quote":"at home after 5"}}}`), cat)
	if err != nil || len(said.Steps) != 1 || string(said.Steps[0].Input) != `{"purpose":"ask"}` {
		t.Fatalf("labelled as the person's: %+v, %v, want it dropped: their words belong in an input of their own", said.Steps, err)
	}
	both, err := ExpandAnswer(deriveAnswer(t, `{"key":"r","capability":"y.read","input":{"what":"model"}},{"key":"w","capability":"y.write","input":{"purpose":"ask","known":["at home after 5"]},"provenance":{"known":{"source":"user","confidence":1,"quote":"at home after 5"}}}`), cat)
	if err != nil || both.Steps[1].Bindings["known"] != (Binding{Step: "r", Output: "lines"}) || string(both.Steps[1].Input) != `{"purpose":"ask"}` {
		t.Fatalf("a read in the plan and a value labelled as the person's: %+v, %v, want the read's lines bound", both.Steps, err)
	}
	planned, err := ExpandAnswer(deriveAnswer(t, `{"key":"r","capability":"y.read","input":{"what":"model"}},{"key":"w","capability":"y.write","input":{"purpose":"ask","known":["model: X1"]}}`), cat)
	if err != nil || len(planned.Steps) != 2 {
		t.Fatalf("with a read in the plan: %+v, %v", planned.Steps, err)
	}
	if w := planned.Steps[1]; w.Bindings["known"] != (Binding{Step: "r", Output: "lines"}) || !slices.Contains(w.DependsOn, "r") || string(w.Input) != `{"purpose":"ask"}` {
		t.Errorf("the write = %+v: bound to the read's lines, with the guess dropped", w)
	}
}

// An input filled only by a producer takes no value from the model, also one labelled as the person's: it is bound to the producer in the
// plan, and a plan without one it can add is refused.
func TestAnInputFilledOnlyByAProducerIsNeverTakenFromTheModel(t *testing.T) {
	offer := CapabilityDef{
		ID: "y.offer", Version: "1", Description: "Keeps an offer.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"who"},
			"properties": map[string]any{"who": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}},
		},
		Outputs: []string{"at"}, OutputTypes: map[string]PortType{"at": {Type: "offer.time"}}, Outcome: &Outcome{Field: "at", Op: "exists"},
	}
	keep := CapabilityDef{
		ID: "y.keep", Version: "1", Description: "Keeps a time.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"at"},
			"properties": map[string]any{"at": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}},
		},
		InputTypes: map[string]PortType{"at": {Type: "offer.time", Bound: true}},
		Outputs:    []string{"kept"}, Outcome: &Outcome{Field: "kept", Op: "exists"},
	}
	cat := registry(t, offer, keep)
	planned, err := ExpandAnswer(deriveAnswer(t, `{"key":"o","capability":"y.offer","input":{"who":"a"}},{"key":"k","capability":"y.keep","input":{"at":"10:00"},"provenance":{"at":{"source":"user","confidence":1,"quote":"10:00"}}}`), cat)
	if err != nil || len(planned.Steps) != 2 || planned.Steps[1].Bindings["at"] != (Binding{Step: "o", Output: "at"}) || string(planned.Steps[1].Input) != `{}` {
		t.Fatalf("with the producer in the plan: %+v, %v", planned.Steps, err)
	}
	alone, err := ExpandAnswer(deriveAnswer(t, `{"key":"k","capability":"y.keep","input":{"at":"10:00"},"provenance":{"at":{"source":"user","confidence":1,"quote":"10:00"}}}`), cat)
	if err == nil || !strings.Contains(err.Error(), string(CodePrecondition)) {
		t.Fatalf("without a producer it can add: %+v, %v, want the plan refused", alone.Steps, err)
	}
	bad := keep
	bad.InputTypes = map[string]PortType{"at": {Type: "offer.time", Bound: true, FromPerson: true}}
	if _, err := NewRegistry(offer, bad); err == nil {
		t.Error("an input filled only by a producer that the person gives: registered")
	}
}

// The inputs filled only by a producer take one producer's values together: two producers in the plan would pair what no step made.
func TestInputsFilledOnlyByAProducerComeFromOneStep(t *testing.T) {
	offer := func(id string) CapabilityDef {
		return CapabilityDef{
			ID: id, Version: "1", Description: "Keeps an offer.", Kind: KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			Outputs:     []string{"at", "who"}, OutputTypes: map[string]PortType{"at": {Type: "offer.time"}, "who": {Type: "offer.who"}},
			Outcome: &Outcome{Field: "at", Op: "exists"},
		}
	}
	other := offer("y.other")
	other.Outputs, other.OutputTypes = []string{"who"}, map[string]PortType{"who": {Type: "offer.who"}}
	other.Outcome = &Outcome{Field: "who", Op: "exists"}
	keep := CapabilityDef{
		ID: "y.keep", Version: "1", Description: "Keeps a time.", Kind: KindQuery, RetrySafe: true,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"at", "who"},
			"properties": map[string]any{"at": map[string]any{"type": "string", "minLength": 1.0}, "who": map[string]any{"type": "string", "minLength": 1.0}},
		},
		InputTypes: map[string]PortType{"at": {Type: "offer.time", Bound: true}, "who": {Type: "offer.who", Bound: true}},
		Outputs:    []string{"kept"}, Outcome: &Outcome{Field: "kept", Op: "exists"},
	}
	cat := registry(t, offer("y.offer"), other, keep)
	one, err := ExpandAnswer(deriveAnswer(t, `{"key":"o","capability":"y.offer","input":{}},{"key":"k","capability":"y.keep","input":{}}`), cat)
	if err != nil || one.Steps[1].Bindings["at"].Step != "o" || one.Steps[1].Bindings["who"].Step != "o" {
		t.Fatalf("one producer: %+v, %v", one.Steps, err)
	}
	if _, err := ExpandAnswer(deriveAnswer(t, `{"key":"x","capability":"y.other","input":{}},{"key":"o","capability":"y.offer","input":{}},{"key":"k","capability":"y.keep","input":{}}`), cat); err == nil || !strings.Contains(err.Error(), string(CodeAmbiguousProducer)) {
		t.Errorf("the who of one step and the time of another: %v, want the plan refused", err)
	}
}
