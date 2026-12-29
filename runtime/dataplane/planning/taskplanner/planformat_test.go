// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

var updatePlanFormat = flag.Bool("update-plan-format", false, "write testdata/plan_format.json")

// fieldsOfType lists the JSON fields under a type, one line each.
func fieldsOfType(t reflect.Type, at string, seen []reflect.Type) []string {
	if t == reflect.TypeFor[json.RawMessage]() { // its name differs between Go versions
		return []string{at + " JSON"}
	}
	switch t.Kind() {
	case reflect.Pointer:
		return fieldsOfType(t.Elem(), at, seen)
	case reflect.Slice, reflect.Map:
		return fieldsOfType(t.Elem(), at+"[]", seen)
	case reflect.Struct:
		if slices.Contains(seen, t) {
			break
		}
		var out []string
		for f := range t.Fields() {
			tag := f.Tag.Get("json")
			if !f.IsExported() || tag == "-" {
				continue
			}
			out = append(out, fieldsOfType(f.Type, at+"."+tag, append(slices.Clone(seen), t))...)
		}
		return out
	}
	return []string{at + " " + t.String()}
}

// A change of what a stored plan consists of is a decision about PlanFormat, which this test asks for. After it was made, the file is
// written with -update-plan-format.
func TestAChangeOfThePlanIsADecisionAboutItsFormat(t *testing.T) {
	const file = "testdata/plan_format.json"
	list, err := json.MarshalIndent(fieldsOfType(reflect.TypeFor[Plan](), "plan", nil), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got := string(list) + "\n"
	if *updatePlanFormat {
		if err := os.WriteFile(file, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the fields of a stored plan changed. An engine of an earlier release drops a field it does not know: decide in planformat.go whether a plan with it needs a new PlanFormat, then run this test with -update-plan-format.\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestAPlanSaysWhatItNeeds(t *testing.T) {
	before := planFormats
	t.Cleanup(func() { planFormats = before })
	step := func(open ...string) Plan { return Plan{Format: Format, Steps: []Step{{Key: "a", Open: open}}} }
	old, err := sealed(step())
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(old); strings.Contains(string(raw), "needs") {
		t.Errorf("a plan of the first format names a number, which changes the digest of every stored plan: %s", raw)
	}

	planFormats = []planFormat{{number: 2, usedBy: func(p Plan) bool { return len(p.Steps[0].Open) > 0 }}}
	if p, err := sealed(step()); err != nil || p.Needs != 0 || p.Digest != old.Digest {
		t.Errorf("a plan that does not use the new format: needs %d (%v)", p.Needs, err)
	}
	marked, err := old.WithOpen("a", []string{"time"}) // a mark that is set later counts too
	if err != nil || marked.Needs != 2 || marked.Verify() != nil {
		t.Errorf("a plan that uses it: needs %d (%v)", marked.Needs, err)
	}
	planFormats = nil // an engine that passes on a plan of a later release
	if p, err := marked.WithStepOpKey("a", "c/a"); err != nil || p.Needs != 2 {
		t.Errorf("the number is lost: %d (%v)", p.Needs, err)
	}
	marked.Goal.Statement = "something else"
	if err := marked.Verify(); !errors.Is(err, ErrPlanDigest) {
		t.Errorf("a changed plan: %v", err)
	}
}
