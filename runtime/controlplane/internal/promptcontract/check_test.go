// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package promptcontract

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The cases follow the prompt tests of the earlier version (output-contract-check.test.ts): what a prompt's
// output contract must satisfy before it is saved. Schemas are written as JSON.

func js(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("bad test JSON %q: %v", text, err)
	}
	return v
}

type opts struct {
	mode     string
	strict   *bool
	values   []string
	previous *Previous
}

func (o opts) input(schema any) Input {
	mode := o.mode
	if mode == "" {
		mode = "object"
	}
	strict := true
	if o.strict != nil {
		strict = *o.strict
	}
	return Input{Mode: mode, Schema: schema, EnumValues: o.values, Strict: &strict, Previous: o.previous}
}

func check(t *testing.T, schema string, o ...opts) Result {
	t.Helper()
	var opt opts
	if len(o) > 0 {
		opt = o[0]
	}
	var s any
	if schema != "" {
		s = js(t, schema)
	}
	return Check(opt.input(s))
}

func pointers(ps []Problem) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Pointer)
	}
	slices.Sort(out)
	return out
}

func wantPointers(t *testing.T, name string, ps []Problem, want ...string) {
	t.Helper()
	got := pointers(ps)
	if want == nil {
		want = []string{}
	}
	slices.Sort(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: pointers = %v, want %v (%v)", name, got, want, ps)
	}
}

func wantOne(t *testing.T, name string, ps []Problem, pointer, message string) {
	t.Helper()
	if len(ps) != 1 || ps[0].Pointer != pointer || ps[0].Message != message {
		t.Errorf("%s: got %v, want one problem %q: %q", name, ps, pointer, message)
	}
}

func no(t *testing.T, name string, r Result) {
	t.Helper()
	if len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Errorf("%s: want nothing, got errors %v warnings %v", name, r.Errors, r.Warnings)
	}
}

const valid = `{"type":"object","required":["score"],"additionalProperties":false,"properties":{"score":{"type":"integer","minimum":1,"maximum":5}}}`

func TestAWellFormedSatisfiableContractPasses(t *testing.T) {
	no(t, "valid", check(t, valid))
}

func TestTextAndEnumContractsDoNotLookAtASchema(t *testing.T) {
	if r := check(t, `{"type":5}`, opts{mode: "text"}); len(r.Errors) != 0 {
		t.Errorf("text mode read the schema: %v", r.Errors)
	}
	if r := check(t, "", opts{mode: "enum", values: []string{"a"}}); len(r.Errors) != 0 {
		t.Errorf("enum mode with values: %v", r.Errors)
	}
	if r := check(t, "", opts{mode: "enum", values: []string{}}); len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Message, "enum value") {
		t.Errorf("enum without values = %v, want one error about enum values", r.Errors)
	}
	for _, mode := range []string{"object", "array"} {
		if r := check(t, "", opts{mode: mode}); len(r.Errors) != 1 {
			t.Errorf("%s without a schema = %v, want one error", mode, r.Errors)
		}
	}
}

func TestContradictionsAreRefusedWhereAnAnswerMustGoAndTheNeighbourPasses(t *testing.T) {
	cases := map[string][2]string{
		"minimum above maximum":                       {`{"type":"number","minimum":5,"maximum":3}`, `{"type":"number","minimum":3,"maximum":3}`},
		"exclusiveMinimum not below exclusiveMaximum": {`{"type":"number","exclusiveMinimum":3,"exclusiveMaximum":3}`, `{"type":"number","exclusiveMinimum":2,"exclusiveMaximum":3}`},
		"exclusiveMinimum not below maximum":          {`{"type":"number","exclusiveMinimum":3,"maximum":3}`, `{"type":"number","exclusiveMinimum":2,"maximum":3}`},
		"minLength above maxLength":                   {`{"type":"string","minLength":4,"maxLength":2}`, `{"type":"string","minLength":2,"maxLength":2}`},
		"minItems above maxItems":                     {`{"type":"array","items":{"type":"string"},"minItems":3,"maxItems":1}`, `{"type":"array","items":{"type":"string"},"minItems":1,"maxItems":1}`},
		"minProperties above maxProperties":           {`{"type":"object","minProperties":2,"maxProperties":1}`, `{"type":"object","minProperties":1,"maxProperties":1}`},
		"an empty enum":                               {`{"enum":[]}`, `{"enum":["a"]}`},
	}
	wrap := func(node string) string {
		return `{"type":"object","required":["field"],"properties":{"field":` + node + `}}`
	}
	for name, c := range cases {
		wantPointers(t, name, check(t, wrap(c[0])).Errors, "/properties/field")
		if r := check(t, wrap(c[1])); len(r.Errors) != 0 {
			t.Errorf("%s: the neighbour was refused: %v", name, r.Errors)
		}
	}
}

func TestAProblemNamesTheNodeAndTheReason(t *testing.T) {
	r := check(t, `{"type":"object","required":["score"],"properties":{"score":{"type":"integer","minimum":5,"maximum":3}}}`)
	wantOne(t, "message", r.Errors, "/properties/score", "minimum 5 is greater than maximum 3")
}

func TestARequiredNameAClosedObjectCanNeverHaveIsRefused(t *testing.T) {
	r := check(t, `{"type":"object","required":["a","b"],"additionalProperties":false,"properties":{"a":{"type":"string"}}}`)
	wantOne(t, "closed", r.Errors, "", `"b" is required, but additionalProperties is false and "b" is not in properties`)
	no(t, "open", check(t, `{"type":"object","required":["a","b"],"properties":{"a":{"type":"string"}}}`))
	r = check(t, `{"type":"object","required":["constructor"],"additionalProperties":false,"properties":{"a":{"type":"string"}}}`)
	wantOne(t, "constructor", r.Errors, "", `"constructor" is required, but additionalProperties is false and "constructor" is not in properties`)
}

func TestARefThatPointsAtNothingIsRefusedWhereItIs(t *testing.T) {
	r := check(t, `{"type":"object","properties":{"summary":{"$ref":"#/$defs/missing"}}}`)
	if len(r.Errors) != 1 || r.Errors[0].Pointer != "/properties/summary" || !strings.Contains(r.Errors[0].Message, "#/$defs/missing") {
		t.Errorf("missing ref = %v", r.Errors)
	}
	for _, ref := range []string{"#/__proto__", "#/constructor", "#/$defs/toString"} {
		r := check(t, `{"type":"object","required":["n"],"properties":{"n":{"$ref":"`+ref+`"}},"$defs":{}}`)
		wantOne(t, ref, r.Errors, "/properties/n", `$ref "`+ref+`" points at nothing in this schema`)
	}
	// A broken percent escape is reported, never a panic.
	r = check(t, `{"type":"object","properties":{"a":{"$ref":"#/$defs/a%2"}},"$defs":{"a":{"type":"string"}}}`)
	wantPointers(t, "broken escape", r.Errors, "/properties/a")
}

func TestARefThatResolvesPassesRecursionIncluded(t *testing.T) {
	r := check(t, `{"type":"object","properties":{"node":{"$ref":"#/$defs/node"}},"$defs":{"node":{"type":"object","properties":{"children":{"type":"array","items":{"$ref":"#/$defs/node"}}}}}}`)
	if len(r.Errors) != 0 {
		t.Errorf("recursive schema: %v", r.Errors)
	}
}

func TestMalformedKeywordsAreRefused(t *testing.T) {
	for name, node := range map[string]string{
		"an unknown type name":                       `{"type":"text"}`,
		"a type that is not a name":                  `{"type":5}`,
		"minItems that is not a count":               `{"type":"array","minItems":"two"}`,
		"a negative maxLength":                       `{"type":"string","maxLength":-1}`,
		"minimum that is not a number":               `{"type":"number","minimum":"1"}`,
		"required that is not a list of names":       `{"type":"object","required":"a"}`,
		"properties that is not an object":           `{"type":"object","properties":[]}`,
		"enum that is not a list":                    `{"enum":"a"}`,
		"a pattern that is not a regular expression": `{"type":"string","pattern":"("}`,
		"a non-positive multipleOf":                  `{"type":"number","multipleOf":0}`,
		"an empty allOf":                             `{"allOf":[]}`,
		"a $ref that is not a string":                `{"$ref":3}`,
	} {
		r := check(t, `{"type":"object","properties":{"field":`+node+`}}`)
		wantPointers(t, name, r.Errors, "/properties/field")
	}
}

func TestPointersEscapeNames(t *testing.T) {
	r := check(t, `{"type":"object","required":["a/b~c"],"properties":{"a/b~c":{"type":"number","minimum":2,"maximum":1}}}`)
	if len(r.Errors) == 0 || r.Errors[0].Pointer != "/properties/a~1b~0c" {
		t.Errorf("pointer = %v", r.Errors)
	}
}

func TestContradictionsAreFoundDeepWhereAnAnswerMustGo(t *testing.T) {
	r := check(t, `{
		"type":"object","required":["list","ref"],
		"properties":{
			"list":{"type":"array","minItems":1,"items":{"type":"string","minLength":3,"maxLength":1}},
			"ref":{"$ref":"#/$defs/x"}
		},
		"allOf":[{"required":["n"],"properties":{"n":{"type":"number","minimum":2,"maximum":1}}}],
		"$defs":{"x":{"type":"array","minItems":2,"maxItems":0}}
	}`)
	wantPointers(t, "deep", r.Errors, "/$defs/x", "/allOf/0/properties/n", "/properties/list/items")
}

func TestADeadAlternativeIsWarnedAboutNotRefused(t *testing.T) {
	r := check(t, `{"anyOf":[{"type":"object","properties":{"a":{"type":"string"}}},{"type":"number","minimum":5,"maximum":3}]}`)
	if len(r.Errors) != 0 {
		t.Fatalf("errors = %v", r.Errors)
	}
	wantPointers(t, "alternative", r.Warnings, "/anyOf/1")
}

func TestAnArrayContractNeedsAnArrayRoot(t *testing.T) {
	r := check(t, `{"type":"object","properties":{"a":{"type":"string"}}}`, opts{mode: "array"})
	if len(r.Errors) != 1 || r.Errors[0].Pointer != "" || !strings.Contains(r.Errors[0].Message, "array") {
		t.Errorf("object root = %v", r.Errors)
	}
	for name, schema := range map[string]string{
		"array root":  `{"type":"array","items":{"type":"string"}}`,
		"a $ref root": `{"$ref":"#/$defs/list","$defs":{"list":{"type":"array","items":{"type":"string"}}}}`,
		"allOf root":  `{"allOf":[{"type":"array"},{"items":{"type":"string"}}]}`,
		"anyOf root":  `{"anyOf":[{"type":"array"},{"type":"null"}]}`,
		"no type":     `{"items":{"type":"string"}}`,
	} {
		if r := check(t, schema, opts{mode: "array"}); len(r.Errors) != 0 {
			t.Errorf("%s: %v", name, r.Errors)
		}
	}
}

func TestAStrictContractTheRuntimeCannotBuildIsRefusedAnAdvisoryOneWarned(t *testing.T) {
	remote := `{"type":"object","properties":{"s":{"$ref":"https://example.com/s.json"}}}`
	if r := check(t, remote); len(r.Errors) != 1 {
		t.Errorf("strict remote ref = %v", r.Errors)
	}
	r := check(t, remote, opts{strict: new(false)})
	if len(r.Errors) != 0 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Message, "any value") {
		t.Errorf("advisory remote ref: errors %v warnings %v", r.Errors, r.Warnings)
	}
	if r := check(t, `{"type":"number","minimum":5,"maximum":3}`, opts{strict: new(false)}); len(r.Errors) != 1 {
		t.Errorf("an advisory contract no answer can satisfy = %v, want refused", r.Errors)
	}
}

func TestOnlyWhereEveryAnswerMustGoAndOnlyWhenItRulesOutEveryType(t *testing.T) {
	warn := func(name, schema string, want ...string) {
		t.Helper()
		r := check(t, schema)
		if len(r.Errors) != 0 {
			t.Errorf("%s: errors = %v", name, r.Errors)
		}
		wantPointers(t, name, r.Warnings, want...)
	}
	warn("optional property", `{"type":"object","properties":{"score":{"type":"integer","minimum":5,"maximum":3}}}`, "/properties/score")
	warn("items of a list that may be empty", `{"type":"object","required":["list"],"properties":{"list":{"type":"array","items":{"type":"string","minLength":3,"maxLength":1}}}}`, "/properties/list/items")
	warn("unused definition and additionalProperties", `{"type":"object","additionalProperties":{"type":"number","minimum":2,"maximum":1},"$defs":{"unused":{"type":"string","minLength":2,"maxLength":1}}}`, "/$defs/unused", "/additionalProperties")
	warn("nullable number", `{"type":"object","required":["n"],"properties":{"n":{"type":["number","null"],"minimum":5,"maximum":3}}}`, "/properties/n")
	warn("a node of any type", `{"type":"object","required":["n"],"properties":{"n":{"minimum":5,"maximum":3}}}`, "/properties/n")
	no(t, "a length bound on a number", check(t, `{"type":"object","required":["n"],"properties":{"n":{"type":"number","minLength":4,"maxLength":2}}}`))

	r := check(t, `{"type":"object","required":["n"],"properties":{"n":{"$ref":"#/$defs/score"}},"$defs":{"score":{"type":"integer","minimum":5,"maximum":3}}}`)
	wantOne(t, "required ref", r.Errors, "/$defs/score", "minimum 5 is greater than maximum 3")
}

func TestAnIntegerRangeThatHoldsNoIntegerIsRefused(t *testing.T) {
	for bounds, message := range map[string]string{
		`"minimum":0.5,"maximum":0.5`:               "no integer lies between minimum 0.5 and maximum 0.5",
		`"minimum":1.2,"maximum":1.8`:               "no integer lies between minimum 1.2 and maximum 1.8",
		`"exclusiveMinimum":1,"exclusiveMaximum":2`: "no integer lies between exclusiveMinimum 1 and exclusiveMaximum 2",
	} {
		r := check(t, `{"type":"object","required":["n"],"properties":{"n":{"type":"integer",`+bounds+`}}}`)
		wantOne(t, bounds, r.Errors, "/properties/n", message)
	}
	for name, node := range map[string]string{
		"an integer in range": `{"type":"integer","minimum":0.5,"maximum":1.5}`,
		"a number":            `{"type":"number","minimum":0.5,"maximum":0.5}`,
		"integer or number":   `{"type":["integer","number"],"minimum":0.5,"maximum":0.5}`,
	} {
		if r := check(t, `{"type":"object","required":["n"],"properties":{"n":`+node+`}}`); len(r.Errors) != 0 {
			t.Errorf("%s: %v", name, r.Errors)
		}
	}
}

func TestAClosedObjectWithPatternProperties(t *testing.T) {
	closed := func(extra string) string {
		return `{"type":"object","required":["a"],"additionalProperties":false` + extra + `}`
	}
	r := check(t, closed(`,"patternProperties":{"^z":{"type":"string"}}`))
	wantOne(t, "no pattern matches", r.Errors, "", `"a" is required, but additionalProperties is false and "a" is not in properties`)
	for name, extra := range map[string]string{
		"a pattern matching it": `,"patternProperties":{"^a$":{"type":"string"}}`,
		"an anyOf branch":       `,"anyOf":[{"properties":{"b":{}}}]`,
		"an allOf branch":       `,"allOf":[{"properties":{"a":{"type":"string"}}}]`,
		"a sibling $ref":        `,"$ref":"#/$defs/base","$defs":{"base":{"properties":{"a":{"type":"string"}}}}`,
	} {
		if r := check(t, closed(extra)); len(r.Errors) != 0 {
			t.Errorf("%s: %v", name, r.Errors)
		}
	}
}

func TestATuplePositionMinItemsMakesEveryAnswerHave(t *testing.T) {
	bad := `{"type":"string","minLength":3,"maxLength":1}`
	for pointer, tuple := range map[string]string{"/prefixItems/0": `"prefixItems":[` + bad + `]`, "/items/0": `"items":[` + bad + `]`} {
		r := check(t, `{"type":"array","minItems":1,`+tuple+`}`, opts{mode: "array"})
		wantOne(t, pointer, r.Errors, pointer, "minLength 3 is greater than maxLength 1")
	}
	for name, schema := range map[string]string{
		"without minItems":         `{"type":"array","prefixItems":[` + bad + `]}`,
		"at the minItems position": `{"type":"array","minItems":1,"prefixItems":[{"type":"string"},` + bad + `]}`,
	} {
		r := check(t, schema, opts{mode: "array"})
		if len(r.Errors) != 0 || len(r.Warnings) != 1 {
			t.Errorf("%s: errors %v warnings %v", name, r.Errors, r.Warnings)
		}
	}
}

func TestATypeList(t *testing.T) {
	for _, prev := range []*Previous{nil, {Mode: "object", Strict: new(true), Schema: js(t, `{"type":"object","required":["n"],"properties":{"n":{"type":[]}}}`)}} {
		r := check(t, `{"type":"object","required":["n"],"properties":{"n":{"type":[]}}}`, opts{previous: prev})
		wantOne(t, "empty type list", r.Errors, "/properties/n", `"type" lists no type, so nothing can match it`)
	}
	r := check(t, `{"type":"object","properties":{"n":{"type":["string","string"]}}}`)
	wantOne(t, "repeated", r.Errors, "/properties/n", `"type" lists "string" more than once`)
}

func TestDraft04ExclusiveBounds(t *testing.T) {
	for _, bounds := range []string{`"minimum":5,"maximum":5,"exclusiveMinimum":true`, `"minimum":5,"maximum":5,"exclusiveMaximum":true`} {
		r := check(t, `{"type":"object","required":["n"],"properties":{"n":{"type":"number",`+bounds+`}}}`)
		wantOne(t, bounds, r.Errors, "/properties/n", "minimum 5 is not below maximum 5, and one of them is exclusive")
	}
	no(t, "inclusive equal bounds", check(t, `{"type":"object","required":["n"],"properties":{"n":{"type":"number","minimum":5,"maximum":5}}}`))
	if r := check(t, `{"type":"object","required":["n"],"properties":{"n":{"type":"number","minimum":5,"maximum":5,"exclusiveMinimum":false,"exclusiveMaximum":false}}}`, opts{strict: new(false)}); len(r.Errors) != 0 {
		t.Errorf("false bounds, advisory: %v", r.Errors)
	}
	draft04 := `{"type":"object","required":["n"],"properties":{"n":{"type":"number","minimum":0,"exclusiveMinimum":true,"maximum":9,"exclusiveMaximum":true}}}`
	r := check(t, draft04)
	if len(r.Errors) != 1 || r.Errors[0].Pointer != "" || !strings.Contains(r.Errors[0].Message, "the runtime cannot build this contract") {
		t.Errorf("draft-04 strict = %v", r.Errors)
	}
	r = check(t, draft04, opts{strict: new(false)})
	if len(r.Errors) != 0 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Message, "accept any value") {
		t.Errorf("draft-04 advisory: errors %v warnings %v", r.Errors, r.Warnings)
	}
}

func TestAContractUnchangedFromTheStoredVersion(t *testing.T) {
	malformed := `{"type":"object","properties":{"list":{"type":"array","minItems":"two"}}}`
	same := func(strict bool) *Previous {
		return &Previous{Mode: "object", Schema: js(t, malformed), Strict: new(strict)}
	}
	r := check(t, malformed, opts{strict: new(false), previous: same(false)})
	if len(r.Errors) != 0 {
		t.Errorf("an advisory contract it already had: %v", r.Errors)
	}
	hasPointer := false
	for _, w := range r.Warnings {
		hasPointer = hasPointer || w.Pointer == "/properties/list"
	}
	if !hasPointer {
		t.Errorf("want a warning at /properties/list, got %v", r.Warnings)
	}
	if r := check(t, malformed, opts{previous: same(true)}); len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Message, "the runtime cannot build this contract") {
		t.Errorf("unchanged strict = %v, want the build refusal", r.Errors)
	}
	changed := &Previous{Mode: "object", Schema: js(t, `{"type":"object"}`), Strict: new(true)}
	if r := check(t, malformed, opts{previous: changed}); len(r.Errors) != 1 {
		t.Errorf("a changed contract = %v, want the keyword refused", r.Errors)
	}
	unsat := `{"type":"object","required":["n"],"properties":{"n":{"type":"number","minimum":5,"maximum":3}}}`
	if r := check(t, unsat, opts{previous: &Previous{Mode: "object", Schema: js(t, unsat), Strict: new(true)}}); len(r.Errors) != 1 {
		t.Errorf("a stored contract no answer can satisfy = %v, want refused", r.Errors)
	}
}

func TestDescribeListsTheProblemsOnePerLine(t *testing.T) {
	got := Describe([]Problem{{Pointer: "", Message: "a"}, {Pointer: "/x", Message: "b"}}, "")
	if got != "(root): a\n/x: b" {
		t.Fatalf("Describe = %q", got)
	}
	if got := Describe([]Problem{{Pointer: "/x", Message: "b"}, {Pointer: "/y", Message: "c"}}, "; "); got != "/x: b; /y: c" {
		t.Fatalf("Describe with a separator = %q", got)
	}
}
