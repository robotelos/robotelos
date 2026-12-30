// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"strings"
	"testing"
)

// madeDef and endDef are a pair of capabilities that know nothing of each other: one makes a thing of the type, the other ends one.
func madeDef(id, thing, output string) CapabilityDef {
	return CapabilityDef{
		ID: id, Version: "1", Kind: KindAction, Approval: AskUnattended, RetrySafe: true, Description: "Makes one.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"date"},
			"properties": map[string]any{"date": map[string]any{"type": "string", "format": "date"}},
		},
		Outputs: []string{"status", output}, Outcome: &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"confirmed"`)},
		Makes: &Thing{Type: thing, ID: output, Starts: []string{"date"}},
	}
}

func endDef(id, thing, input string) CapabilityDef {
	return CapabilityDef{
		ID: id, Version: "1", Kind: KindAction, RetrySafe: true, Approval: AskAlways, Description: "Ends one.",
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
		Outputs:     []string{"status"}, Outcome: &Outcome{Field: "status", Op: "equals", Value: json.RawMessage(`"cancelled"`)},
		Ends: &Ending{Type: thing, Input: input},
	}
}

func endingCatalog(t *testing.T) *Registry {
	t.Helper()
	reg, err := NewRegistry(madeDef("table.book", "reservation", "reservation_id"), madeDef("bistro.seat", "reservation", "number"),
		endDef("table.cancel", "reservation", "booking"), madeDef("machine.rent", "rental", "contract"), endDef("machine.return", "rental", "contract"))
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// What can end a thing follows from its type alone: the capability that ends it names no capability that makes it.
func TestWhatEndsAThingFollowsFromItsType(t *testing.T) {
	cat := endingCatalog(t)
	ids := func(defs []CapabilityDef) string {
		var out []string
		for _, d := range defs {
			out = append(out, d.ID)
		}
		return strings.Join(out, ",")
	}
	if got := ids(Enders(cat, "reservation")); got != "table.cancel" {
		t.Errorf("a reservation is ended by %q", got)
	}
	if got := ids(Makers(cat, "reservation")); got != "bistro.seat,table.book" {
		t.Errorf("a reservation is made by %q", got)
	}
	if got := ids(Enders(cat, "rental")); got != "machine.return" {
		t.Errorf("a rental is ended by %q", got)
	}
	if got := ids(Enders(cat, "ride")); got != "" {
		t.Errorf("a ride is ended by %q", got)
	}
}

func TestADeclarationOfWhatIsEndedIsChecked(t *testing.T) {
	book := madeDef("table.book", "reservation", "reservation_id")
	for name, tune := range map[string]func(*CapabilityDef){
		"a query":                 func(d *CapabilityDef) { d.Kind = KindQuery },
		"no approval":             func(d *CapabilityDef) { d.Approval = AskUnattended },
		"no input":                func(d *CapabilityDef) { d.Ends.Input = "" },
		"no type":                 func(d *CapabilityDef) { d.Ends.Type = "" },
		"a type nothing makes":    func(d *CapabilityDef) { d.Ends.Type = "parcel" },
		"makes a thing too":       func(d *CapabilityDef) { d.Makes = &Thing{Type: "reservation", ID: "status"} },
		"an input the model sees": func(d *CapabilityDef) { d.InputSchema = book.InputSchema },
	} {
		d := endDef("table.cancel", "reservation", "booking")
		tune(&d)
		if _, err := NewRegistry(book, d); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// The model writes nothing into a step that ends a thing: what it wrote is dropped, an identifier above all, and other steps stay.
func TestAnIdentifierThatTheModelWroteIsDropped(t *testing.T) {
	cat := endingCatalog(t)
	const table = `{"date":"2026-12-10"}`
	p := Proposal{Steps: []ProposedStep{
		{Key: "cancel", Capability: "table.cancel", Input: json.RawMessage(`{"booking":"R1","date":"2026-12-11"}`)},
		{Key: "book", Capability: "table.book", Input: json.RawMessage(table)},
	}}
	got := proposalWithoutNamedThing(p, cat)
	if string(got.Steps[0].Input) != `{}` || string(got.Steps[1].Input) != table {
		t.Errorf("the inputs are %s and %s", got.Steps[0].Input, got.Steps[1].Input)
	}
	if string(p.Steps[0].Input) == `{}` {
		t.Error("the proposal given was changed in place")
	}
	for name, raw := range map[string]string{
		"semantic-v1": `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Cancel","successCriteria":[{"key":"c","fact":"cancel.status","op":"equals","value":"cancelled"}]},
		  "steps":[{"key":"cancel","capability":"table.cancel","input":{"booking":"R1"},"dependsOn":[],"produces":{"cancel.status":"status"}}]}`,
		"semantic-v2": `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Cancel"},"steps":[{"key":"cancel","capability":"table.cancel","input":{"booking":"R1"},
		  "provenance":{"booking":{"source":"user","confidence":1,"quote":"R1"}}}]}`,
	} {
		d := NextPlanningFor([]json.RawMessage{json.RawMessage(raw)}, cat, When{Request: "Cancel R1", Zone: "UTC"})
		if (d.Kind != DecideLegacy && d.Kind != DecidePlan) || len(d.Proposal.Steps) != 1 || string(d.Proposal.Steps[0].Input) != `{}` {
			t.Errorf("%s: the decision is %+v", name, d)
		}
	}
	if raw, err := AnswerSchema(cat.List()); err != nil || strings.Contains(string(raw), `"booking"`) {
		t.Errorf("the model is offered the input of the identifier: %v", err)
	}
}

func TestAPlanIsMarkedForWhatItEnds(t *testing.T) {
	cat := endingCatalog(t)
	plan := func(steps ...Step) Plan { return Plan{Format: "x", Steps: steps} }
	cancel, book, rent := Step{Key: "cancel", Capability: "table.cancel"}, Step{Key: "book", Capability: "bistro.seat"}, Step{Key: "rent", Capability: "machine.rent"}

	// A plan that ends and makes the same kind of thing waits for a yes to both. Another kind does not wait.
	got, err := plan(cancel, book, rent).WithEndings(cat, nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Steps[1].Confirm || !got.Steps[1].Instead || got.Steps[2].Confirm || got.Steps[2].Instead || got.Verify() != nil {
		t.Errorf("the plan is %+v", got.Steps)
	}
	// It stays marked when it took effect and the plan is changed after it.
	if next, err := got.WithEndings(cat, &got, []string{"book"}, ""); err != nil || !next.Steps[1].Instead {
		t.Errorf("the mark is lost: %+v, %v", next.Steps, err)
	}
	// What was made already is not asked about again.
	if got, _ = plan(cancel, book).WithEndings(cat, nil, []string{"book"}, "the later one"); got.Steps[1].Confirm {
		t.Error("a step that took effect waits for a yes")
	}
	// The words of a change make the step another one, and the next change adds to them. A step that took effect keeps its words.
	first := got
	if first.Steps[0].Said != "the later one" || StepIdentity(first, first.Steps[0]) == StepIdentity(plan(cancel), cancel) {
		t.Errorf("the step is %+v", first.Steps[0])
	}
	for _, c := range []struct {
		kept         []string
		change, want string
	}{{nil, "no, on Friday", "the later one\nno, on Friday"}, {nil, "", "the later one"}, {[]string{"cancel"}, "and a taxi", "the later one"}} {
		if next, err := plan(cancel).WithEndings(cat, &first, c.kept, c.change); err != nil || next.Steps[0].Said != c.want {
			t.Errorf("after %q the words are %q, %v, want %q", c.change, next.Steps[0].Said, err, c.want)
		}
	}
	// A plan that ends nothing is left as it is.
	if got, _ := plan(book).WithEndings(cat, nil, nil, "x"); got.Digest != "" || got.Steps[0].Confirm {
		t.Errorf("a plan without an end was changed: %+v", got)
	}
}

// The model is told of an ending where the catalog has one, and only there: it plans the step with no input.
func TestTheCatalogSaysWhatACapabilityEnds(t *testing.T) {
	plain := CapabilityDef{ID: "table.cancel", Description: "Cancels a table."}
	ends := plain
	ends.Ends = &Ending{Type: "reservation", Input: "reservation_id"}
	if got := renderCatalog([]CapabilityDef{ends}); !strings.Contains(got, "cancels one reservation that the user already has") ||
		!strings.Contains(got, "This cannot change or move anything") || strings.Contains(got, "reservation_id") {
		t.Errorf("the entry is %q", got)
	}
	if got := renderCatalog([]CapabilityDef{plain}); strings.Contains(got, "already has") {
		t.Errorf("an entry without an ending is %q", got)
	}
}
