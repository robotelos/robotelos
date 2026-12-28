// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// selectorModel answers by the request, and counts its calls.
type selectorModel struct {
	by     map[string]string
	tokens int
	calls  int
}

func (m *selectorModel) Answer(_ context.Context, call evalkit.SelectorCall) (evalkit.SelectorAnswer, error) {
	m.calls++
	for say, answer := range m.by {
		if strings.Contains(call.User, "<request>"+say+"</request>") {
			if answer == "DOWN" {
				return evalkit.SelectorAnswer{}, errors.New("the model is down")
			}
			return evalkit.SelectorAnswer{Raw: json.RawMessage(answer), InputTokens: m.tokens}, nil
		}
	}
	return evalkit.SelectorAnswer{}, errors.New("no answer scripted")
}

func selectorPlan(t *testing.T, sizes ...int) evalkit.SelectorPlan {
	t.Helper()
	product, err := evalkit.ProductCapabilities()
	if err != nil {
		t.Fatal(err)
	}
	others, err := evalkit.DecodeLookAlikes(readData(t, "selector-catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	return evalkit.SelectorPlan{Product: product, LookAlikes: others, Sizes: sizes, Approaches: evalkit.SelectorApproaches()[:1], Window: 16384}
}

func runSelector(t *testing.T, m evalkit.SelectorModel, cases []evalkit.SelectorCase, p evalkit.SelectorPlan, k int) evalkit.SelectorReport {
	t.Helper()
	r, err := evalkit.RunSelector(t.Context(), m, cases, p, evalkit.Options{K: k})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func picks(ids ...string) string {
	b, _ := json.Marshal(map[string]any{"capabilities": ids})
	return string(b)
}

func TestASelectionIsGradedByTheSetThePlanningCallGets(t *testing.T) {
	c := evalkit.SelectorCase{
		ID: "a", Lang: "en", Say: "x", Want: []string{"platform.agents.update"}, Needs: []string{"platform.agents.get"},
		OneOf: [][]string{{"taxi.book", "web.search"}}, MustNot: []string{"platform.agents.delete"},
	}
	for _, tc := range []struct {
		name, answer                 string
		outcome                      evals.Verdict
		missing, forbidden, needless []string
	}{
		{"what the picked one needs is added by code", picks("platform.agents.update", "taxi.book"), evals.VerdictPass, nil, nil, nil},
		{"the other of the two", picks("platform.agents.update", "web.search"), evals.VerdictPass, nil, nil, nil},
		{"one too many is no failure", picks("platform.agents.update", "taxi.book", "schedule.list"), evals.VerdictPass, nil, nil, []string{"schedule.list"}},
		{"a needed one is missing", picks("taxi.book"), evals.VerdictFail, []string{"platform.agents.update", "platform.agents.get"}, nil, nil},
		{"none of the two", picks("platform.agents.update"), evals.VerdictFail, []string{"taxi.book|web.search"}, nil, nil},
		{"a forbidden one", picks("platform.agents.update", "taxi.book", "platform.agents.delete"), evals.VerdictFail, nil, []string{"platform.agents.delete"}, nil},
		{"an id that is not in the catalog", picks("taxi.fly"), evals.VerdictFail, nil, nil, nil},
		{"a server that is down", "DOWN", evals.VerdictTechnicalError, nil, nil, nil},
	} {
		r := runSelector(t, &selectorModel{by: map[string]string{"x": tc.answer}}, []evalkit.SelectorCase{c}, selectorPlan(t, 200), 1)
		run := r.Arms[0].Results[0].Runs[0]
		if run.Outcome != tc.outcome || !slices.Equal(run.Missing, tc.missing) || !slices.Equal(run.Forbidden, tc.forbidden) || !slices.Equal(run.Needless, tc.needless) {
			t.Errorf("%s: %+v", tc.name, run)
		}
	}
}

// The planning call over all contracts picks what its steps use, or what it asks about.
func TestThePlanningCallPicksTheCapabilitiesOfItsSteps(t *testing.T) {
	byContracts := evalkit.SelectorApproaches()[1]
	for name, tc := range map[string]struct {
		answer string
		want   []string
	}{
		"a plan":     {remind("tea", "2026-12-07T16:00:00+01:00"), []string{"reminder.create"}},
		"a question": {`{"planFormat":"semantic-v2","status":"CLARIFY","missing":[{"capability":"taxi.book","field":"pickup"}],"questions":["Where?"]}`, []string{"taxi.book"}},
		"neither":    {`{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability does this."}`, nil},
	} {
		got, err := byContracts.Read(json.RawMessage(tc.answer), nil)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s picks %v (%v), want %v", name, got, err, tc.want)
		}
	}
	if _, err := byContracts.Read(json.RawMessage(`{`), nil); err == nil {
		t.Error("a broken answer was read")
	}
}

func TestTheSelectorReportComparesSizesLanguagesAndPlaces(t *testing.T) {
	cases := []evalkit.SelectorCase{
		{ID: "a", Lang: "de", Say: "first", Want: []string{"agent.create_draft"}},
		{ID: "b", Lang: "en", Say: "last", Want: []string{"web.search"}},
		{ID: "c", Lang: "en", Say: "down", Want: []string{"web.search"}},
	}
	m := &selectorModel{tokens: 900, by: map[string]string{"first": picks("agent.create_draft"), "last": picks("taxi.book"), "down": "DOWN"}}
	r := runSelector(t, m, cases, selectorPlan(t, 0, 200), 2)
	if len(r.Arms) != 2 || r.Arms[0].Capabilities != len(selectorPlan(t).Product) || r.Arms[1].Capabilities != 200 || r.Arms[0].CatalogDigest == r.Arms[1].CatalogDigest {
		t.Fatalf("the arms are %+v", r.Arms)
	}
	g := r.Arms[1].Metrics
	if g.Passed != 2 || g.Runs != 4 || g.PassK != 1 || g.Cases != 2 || g.Incomplete != 2 || g.Needless != 2 || g.TechnicalErrors != 2 || g.TokensMax != 900 {
		t.Errorf("the metrics are %+v", g)
	}
	if g.Needed != 4 || g.Reached != 2 || g.Picked != 4 || g.Fitting != 2 {
		t.Errorf("recall %d of %d, precision %d of %d; want 2 of 4 for both", g.Reached, g.Needed, g.Fitting, g.Picked)
	}
	if de, en := g.ByLanguage["de"], g.ByLanguage["en"]; de.Passed != 2 || en.Passed != 0 || en.Runs != 2 {
		t.Errorf("by language %+v", g.ByLanguage)
	}
	if g.ByPlace[1].Passed != 2 || g.ByPlace[3].Runs != 2 || g.ByPlace[3].Passed != 0 {
		t.Errorf("by place %+v", g.ByPlace)
	}
	if b, err := evalkit.EncodeSelectorReport(r); err != nil {
		t.Error(err)
	} else if back, err := evalkit.DecodeSelectorReport(b); err != nil || len(evalkit.CompareSelectors(r, back, evalkit.SelectorTolerance{})) != 0 {
		t.Errorf("the report read back is another one: %v", err)
	}
}

// A prompt that does not fit is a fact about the window. Counted as a wrong pick, it would make a large catalog look hard to choose from.
func TestAPromptThatDoesNotFitTheWindowIsNoWrongPick(t *testing.T) {
	cases := []evalkit.SelectorCase{{ID: "a", Lang: "en", Say: "x", Want: []string{"taxi.book"}}}
	p := selectorPlan(t, 200)
	m := &selectorModel{by: map[string]string{"x": picks("web.search")}, tokens: p.Window}
	if g := runSelector(t, m, cases, p, 1).Arms[0].Metrics; g.Invalid != 1 || g.Runs != 0 || g.Incomplete != 0 || m.calls != 1 {
		t.Errorf("a prompt that was cut: %+v after %d calls", g, m.calls)
	}
	p.Window = 1000
	if g := runSelector(t, m, cases, p, 1).Arms[0].Metrics; g.Invalid != 1 || g.Runs != 0 || m.calls != 1 {
		t.Errorf("a prompt that cannot fit: %+v after %d calls, want no other call", g, m.calls)
	}
}

func TestAWorseSelectorIsARegression(t *testing.T) {
	cases := []evalkit.SelectorCase{{ID: "a", Lang: "en", Say: "x", Want: []string{"taxi.book"}, MustNot: []string{"web.search"}}}
	report := func(answer string, k int, sizes ...int) evalkit.SelectorReport {
		return runSelector(t, &selectorModel{by: map[string]string{"x": answer}}, cases, selectorPlan(t, sizes...), k)
	}
	good := report(picks("taxi.book"), 2, 0, 100)
	for _, tc := range []struct {
		name string
		cur  evalkit.SelectorReport
		tol  int
		want string
	}{
		{"the same", report(picks("taxi.book"), 2, 0, 100), 0, ""},
		{"within the tolerance", report(picks("schedule.list"), 2, 0, 100), 2, ""},
		{"not complete", report(picks("schedule.list"), 2, 0, 100), 1, "without the complete set"},
		{"forbidden", report(picks("taxi.book", "web.search"), 2, 0, 100), 9, "forbidden"},
		{"a size is missing", report(picks("taxi.book"), 2, 0), 0, "index of 100: not measured"},
		{"the server was down", report("DOWN", 2, 0, 100), 9, "could be judged"},
		{"another number of runs", report(picks("taxi.book"), 1, 0, 100), 0, "different cases"},
	} {
		got := strings.Join(evalkit.CompareSelectors(good, tc.cur, evalkit.SelectorTolerance{Incomplete: tc.tol}), "\n")
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestTheSelectorDatasetIsReadStrictly(t *testing.T) {
	p := selectorPlan(t)
	const ok = `{"id":"a","set":"dev","lang":"en","say":"x","want":["taxi.book"]}`
	for name, bad := range map[string]string{
		"no cases":                         `{"version":1,"cases":[]}`,
		"an id twice":                      `{"version":1,"cases":[` + ok + `,` + ok + `]}`,
		"an unknown field":                 `{"version":1,"cases":[{"id":"a","set":"dev","lang":"en","say":"x","want":["taxi.book"],"oops":1}]}`,
		"no language":                      `{"version":1,"cases":[{"id":"a","set":"dev","say":"x","want":["taxi.book"]}]}`,
		"an unknown set":                   `{"version":1,"cases":[{"id":"a","set":"all","lang":"en","say":"x","want":["taxi.book"]}]}`,
		"nothing needed":                   `{"version":1,"cases":[{"id":"a","set":"dev","lang":"en","say":"x"}]}`,
		"a choice of one":                  `{"version":1,"cases":[{"id":"a","set":"dev","lang":"en","say":"x","oneOf":[["taxi.book"]]}]}`,
		"needed, and not in every catalog": `{"version":1,"cases":[{"id":"a","set":"dev","lang":"en","say":"x","want":["hotel.book"]}]}`,
		"needed and forbidden":             `{"version":1,"cases":[{"id":"a","set":"dev","lang":"en","say":"x","want":["taxi.book"],"mustNot":["taxi.book"]}]}`,
		"trailing data":                    `{"version":1,"cases":[` + ok + `]} {}`,
	} {
		if _, err := evalkit.DecodeSelectorCases([]byte(bad), p.Product, p.LookAlikes); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, size := range []int{40, 100000} {
		if _, err := evalkit.SelectorCatalog(p.Product, p.LookAlikes, size); err == nil {
			t.Errorf("a catalog of %d was built", size)
		}
	}
}

// The dataset asks for nearly every capability of the product, in several languages, and what the prompt shows as an example is no test of it.
func TestTheSelectorDatasetCoversTheCatalog(t *testing.T) {
	p := selectorPlan(t)
	cases, err := evalkit.DecodeSelectorCases(readData(t, "selector.json"), p.Product, p.LookAlikes)
	if err != nil {
		t.Fatal(err)
	}
	needed, several := map[string]int{}, 0
	for _, c := range cases {
		for _, id := range slices.Concat(append([][]string{c.Want}, c.OneOf...)...) {
			needed[id]++
		}
		if len(c.Want) > 1 {
			several++
		}
		// Needs is written by hand; the catalog says what it must be.
		var gets []string
		for _, d := range taskplanner.NarrowCatalog(c.Want, p.Product) {
			if !slices.Contains(c.Want, d.ID) {
				gets = append(gets, d.ID)
			}
		}
		slices.Sort(gets)
		if !slices.Equal(gets, c.Needs) {
			t.Errorf("%s needs %v, and the catalog adds %v", c.ID, c.Needs, gets)
		}
	}
	if len(cases) < 100 || several < 15 {
		t.Errorf("%d cases, %d of them for several capabilities", len(cases), several)
	}
	// The product may get a capability before the dataset asks for it, so this is a share and not all of them.
	var covered int
	for _, d := range p.Product {
		if needed[d.ID] >= 2 {
			covered++
		}
	}
	if covered*10 < len(p.Product)*9 {
		t.Errorf("%d of %d capabilities are needed by two cases, want 9 of 10", covered, len(p.Product))
	}
	for _, set := range []string{evalkit.SetDev, evalkit.SetHeld} {
		langs := map[string]int{}
		for _, c := range evalkit.SelectSelections(cases, set) {
			langs[c.Lang]++
		}
		if len(langs) < 3 {
			t.Errorf("the set %s has the languages %v", set, langs)
		}
	}

	// A held-out case says how the model does with words it was not shown, so neither prompt may hold five words in a row of one.
	const run = 5
	shown := padded(prompts.Selector().Text) + padded(prompts.Planner().Text)
	for _, c := range evalkit.SelectSelections(cases, evalkit.SetHeld) {
		w := words(c.Say)
		for i := 0; i+run <= len(w); i++ {
			if part := strings.Join(w[i:i+run], " "); strings.Contains(shown, " "+part+" ") {
				t.Errorf("%s: a prompt holds %q", c.ID, part)
			}
		}
	}
}

// The sizes are nested and the calls of the larger ones are longer, so that two sizes differ in what was added and in nothing else.
func TestALargerCatalogHoldsTheSmallerOne(t *testing.T) {
	p := selectorPlan(t)
	var before []taskplanner.CapabilityDef
	chars := map[string]int{}
	for _, size := range []int{0, 100, 200} {
		catalog, err := evalkit.SelectorCatalog(p.Product, p.LookAlikes, size)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range before {
			if !slices.ContainsFunc(catalog, func(o taskplanner.CapabilityDef) bool { return o.ID == d.ID }) {
				t.Errorf("the catalog of %d lost %s", size, d.ID)
			}
		}
		before = catalog
		for _, a := range evalkit.SelectorApproaches() {
			call, err := a.Ask(catalog, "x")
			if err != nil {
				t.Fatal(err)
			}
			n := len(call.System) + len(call.User)
			t.Logf("%s of %d: %d bytes", a.Name(), len(catalog), n)
			if n <= chars[a.Name()] || !strings.Contains(call.User, "x") || !json.Valid(call.Schema) {
				t.Errorf("%s of %d: a prompt of %d after %d", a.Name(), len(catalog), n, chars[a.Name()])
			}
			chars[a.Name()] = n
		}
	}
}
