// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func refersTo(thing string) string { return `{"english":"to the dinner","thing":"` + thing + `"}` }

const referHead = `{"version":1,"now":"2031-06-02T08:00:00Z","zone":"UTC","more":[],"lists":{"two":[{"type":"reservation"},{"type":"ride"}]},"cases":[`

func referCase(id, want, say string) string {
	return `{"id":"` + id + `","set":"dev","want":"` + want + `","list":"two","capability":"taxi.book","input":{},"say":"` + say + `"}`
}

// The wrong thing is the worst mistake and a question the cheapest, so they are counted apart.
func TestAReferenceIsMeasuredByWhichMistakeItMade(t *testing.T) {
	m := &planner{by: map[string][]string{
		"right": {refersTo("1")}, "wrong": {refersTo("2")}, "made up": {refersTo("2")}, "missed": {refersTo("none")}, "asked": {refersTo("unclear")},
		"off the list": {refersTo("3")}, "down": {"ERROR"}, "wavers": {refersTo("none"), refersTo("1")},
	}}
	d, err := evalkit.DecodeRefer([]byte(referHead + strings.Join([]string{
		referCase("a", "1", "right"), referCase("b", "1", "wrong"), referCase("c", "none", "made up"), referCase("d", "unclear", "missed"),
		referCase("e", "2", "asked"), referCase("f", "1", "off the list"), referCase("g", "1", "down"), referCase("h", "none", "wavers"),
	}, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	r := evalkit.RunRefer(t.Context(), m, d, evalkit.Options{K: 2})
	if want := (evalkit.ReferMetrics{Runs: 16, Exact: 3, Wrong: 5, Missed: 2, Asked: 2, Unusable: 4, PassK: 1}); r.Metrics != want {
		t.Errorf("%+v, want %+v", r.Metrics, want)
	}
	if off, down := r.Cases[5].Runs[0].Outcome, r.Cases[6].Runs[0].Outcome; off != evals.VerdictFail || down != evals.VerdictTechnicalError {
		t.Errorf("a number off the list is %s and a model that is down %s", off, down)
	}
	if b, err := evalkit.EncodeReferReport(r); err != nil || len(b) == 0 {
		t.Error(err)
	}
}

func TestTheBarForTrustingAReference(t *testing.T) {
	for _, c := range []struct {
		name string
		m    evalkit.ReferMetrics
		want bool
	}{
		{"all right", evalkit.ReferMetrics{Runs: 120, Exact: 120}, true},
		{"on the bar", evalkit.ReferMetrics{Runs: 100, Exact: 85, Wrong: 1, Missed: 5, Asked: 9}, true},
		{"two wrong", evalkit.ReferMetrics{Runs: 100, Exact: 98, Wrong: 2}, false},
		{"too many missed", evalkit.ReferMetrics{Runs: 100, Exact: 94, Missed: 6}, false},
		{"too many questions", evalkit.ReferMetrics{Runs: 100, Exact: 84, Asked: 16}, false},
		{"no runs", evalkit.ReferMetrics{}, false},
	} {
		if got := c.m.Meets(evalkit.TrustBar); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestADatasetOfReferencesIsReadStrictly(t *testing.T) {
	good := referCase("a", "1", "x")
	if _, err := evalkit.DecodeRefer([]byte(referHead + good + `]}`)); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"a want off the list":   referHead + referCase("a", "3", "x") + `]}`,
		"a want that is none":   referHead + referCase("a", "maybe", "x") + `]}`,
		"an offer off the list": referHead + strings.Replace(good, `"input":{}`, `"input":{},"offered":[3]`, 1) + `]}`,
		"no such list":          referHead + strings.Replace(good, `"two"`, `"three"`, 1) + `]}`,
		"no such set":           referHead + strings.Replace(good, `"dev"`, `"all"`, 1) + `]}`,
		"an id twice":           referHead + good + `,` + good + `]}`,
		"an unknown field":      referHead + strings.Replace(good, `"input":{}`, `"input":{},"oops":1`, 1) + `]}`,
		"no cases":              referHead + `]}`,
		"no zone":               strings.Replace(referHead, `"UTC"`, `""`, 1) + good + `]}`,
		"more of no list":       strings.Replace(referHead, `"more":[]`, `"more":["three"]`, 1) + good + `]}`,
		"trailing data":         referHead + good + `]} {}`,
	} {
		if _, err := evalkit.DecodeRefer([]byte(bad)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	d, err := evalkit.DecodeRefer(readData(t, "refer.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range []string{evalkit.SetDev, evalkit.SetHeld} {
		n, answers := map[string]int{}, 0
		for _, c := range d.Select(set).Cases {
			switch c.Want {
			case taskplanner.ReferNone, taskplanner.ReferUnclear:
				n[c.Want]++
			default:
				n["a thing"]++
			}
			if len(c.Offered) > 0 {
				answers++
			}
		}
		if n["a thing"] < 15 || n[taskplanner.ReferNone] < 8 || n[taskplanner.ReferUnclear] < 5 || answers < 3 {
			t.Errorf("the set %s has %v and %d answers, which is too few to say anything", set, n, answers)
		}
	}
}

// The question what to cancel has its own dataset, prompt and bar. A kind of answer or of thing with too few cases would say nothing.
func TestTheDatasetOfEndingsAsksWhatToCancel(t *testing.T) {
	d, err := evalkit.DecodeRefer(readData(t, "ending.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Ends || d.Bar() != evalkit.EndingBar || d.Prompt().ID != "ending" {
		t.Errorf("ends %v, bar %+v, prompt %s", d.Ends, d.Bar(), d.Prompt().ID)
	}
	held := map[string]bool{}
	for _, set := range []string{evalkit.SetDev, evalkit.SetHeld} {
		n, kinds := map[string]int{}, map[string]bool{}
		for _, c := range d.Select(set).Cases {
			if set == evalkit.SetHeld {
				held[strings.ToLower(c.Say)] = true
			}
			kinds[c.Capability] = true
			if c.Want == taskplanner.ReferNone || c.Want == taskplanner.ReferUnclear {
				n[c.Want]++
			} else {
				n["a thing"]++
			}
		}
		if n["a thing"] < 12 || n[taskplanner.ReferNone] < 4 || n[taskplanner.ReferUnclear] < 5 || len(kinds) < 3 {
			t.Errorf("the set %s has %v over %v, which is too few to say anything", set, n, kinds)
		}
	}
	for say := range held {
		if strings.Contains(strings.ToLower(d.Prompt().Text), say) {
			t.Errorf("the prompt holds the held-out case %q", say)
		}
	}
}
