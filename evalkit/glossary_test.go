// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

func glossaryData(t *testing.T) evalkit.GlossaryData {
	t.Helper()
	d, err := evalkit.DecodeGlossary(readData(t, "glossary.json"), os.DirFS(filepath.Join("testdata", "glossaries")))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// agent answers with what say returns, and its judge with what judge returns.
type agent struct {
	say     func(system, user string) (string, error)
	judge   func(user string) (string, error)
	systems []string
	judged  []string
}

func (a *agent) Answer(_ context.Context, system, user string) (string, error) {
	a.systems = append(a.systems, system)
	return a.say(system, user)
}

func (a *agent) Generate(_ context.Context, system, user string, _ json.RawMessage) (json.RawMessage, error) {
	a.judged = append(a.judged, system+user)
	v, err := a.judge(user)
	return json.RawMessage(v), err
}

func verdict(o string) string { return `{"because":"It says so.","option":"` + o + `"}` }

func fixed(answer, option string) *agent {
	return &agent{
		say:   func(string, string) (string, error) { return answer, nil },
		judge: func(string) (string, error) { return verdict(option), nil },
	}
}

func TestTheQuestionsOfEmployeesAreBalanced(t *testing.T) {
	d := glossaryData(t)
	ways := map[string]string{}
	for _, set := range []string{evalkit.SetDev, evalkit.SetHeld} {
		n := map[string]int{}
		cases := d.Select(set).Cases
		for _, c := range cases {
			n[c.Kind]++
			n[c.Glossary]++
			n[c.Lang]++
			n["want "+c.Want]++
			if len(c.Path) != 2 {
				continue
			}
			n["two"]++
			way := c.Glossary + strings.Join(slices.Sorted(slices.Values(c.Path)), " ")
			if set == evalkit.SetDev {
				ways[way] = c.ID
			} else if id := ways[way]; id != "" {
				t.Errorf("%s goes the same way as %s, which the prompt was tuned with", c.ID, id)
			}
		}
		if n["company"] != 30 || n["plain"] != 6 || n["shop"] != n["studio"] || n["two"] != 16 {
			t.Errorf("%s is uneven: %v", set, n)
		}
		for _, l := range []string{"de", "en", "fr"} {
			if n[l] < len(cases)/4 {
				t.Errorf("%s has only %d in %s", set, n[l], l)
			}
		}
		for _, w := range []string{"1", "2", "3", "4"} {
			if n["want "+w] != 8 {
				t.Errorf("%s has the answer %s %d times", set, w, n["want "+w])
			}
		}
	}
}

// Otherwise the two languages would not tell the same.
func TestTheGermanGlossaryTellsAsMuchAsTheEnglishOne(t *testing.T) {
	for _, name := range []string{"shop", "studio"} {
		var words, sentences [2]int
		for i, lang := range []string{"-en", "-de"} {
			g, err := terms.Load(os.DirFS(filepath.Join("testdata", "glossaries", name+lang)))
			if err != nil {
				t.Fatal(err)
			}
			entries, err := g.Excerpt(g.Names(), terms.Options{Relations: true, Unreviewed: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				words[i] += len(e.Words)
				sentences[i] += len(e.Relations)
			}
			if len(entries) != 9 {
				t.Errorf("%s%s has %d terms", name, lang, len(entries))
			}
		}
		if words[0] != words[1] || sentences[0] != sentences[1] {
			t.Errorf("%s: words %v, relations %v", name, words, sentences)
		}
	}
}

func TestTheArmsDifferOnlyInTheGlossary(t *testing.T) {
	d := glossaryData(t)
	d.Cases = d.Cases[:1]
	m := fixed("I do not know & <b>.", "unclear")
	r, err := evalkit.RunGlossary(t.Context(), m, "", d, evalkit.GlossaryArms(), evalkit.Options{})
	if err != nil {
		t.Fatal(err)
	}
	none, text, block, german := m.systems[0], m.systems[1], m.systems[2], m.systems[3]
	if strings.Contains(none, "guardian") || strings.Contains(none, "{{") || !strings.Contains(none, "trading house") {
		t.Errorf("without a glossary the prompt is\n%s", none)
	}
	cut := func(s, from, to string) string {
		a, b := strings.Index(s, from), strings.Index(s, to)
		if a < 0 || b < a {
			t.Fatalf("no %q before %q in\n%s", from, to, s)
		}
		return s[:a] + s[b:]
	}
	if got := cut(text, "\n\nWhat words mean at our company:", "\n</instructions>"); got != none {
		t.Errorf("the text changes more than the instructions:\n%s", got)
	}
	for name, s := range map[string]string{"block": block, "german": german} {
		if got := cut(cut(s, "\n<terms>\n", "\n<rules>"), "\n8. ", "\n</rules>"); got != none {
			t.Errorf("%s changes more than the block and its rule:\n%s", name, got)
		}
	}
	g, err := terms.Load(os.DirFS(filepath.Join("testdata", "glossaries", "shop-en")))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := g.Excerpt(g.Names(), terms.Options{Relations: true, Unreviewed: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		for _, part := range slices.Concat(e.Words, e.Relations, []string{e.Meaning}) {
			if !strings.Contains(text, part) || !strings.Contains(block, part) {
				t.Errorf("an arm does not say %q", part)
			}
		}
	}
	if !strings.Contains(german, "betreut") || strings.Contains(german, "looks after") {
		t.Error("the German glossary is not told in German")
	}
	if got := r.Arms[0].Cases[0].Runs[0]; got.Answer != "I do not know & <b>." || got.Because != "It says so." {
		t.Errorf("the report has the run %+v", got)
	}
	for _, j := range m.judged {
		if !strings.Contains(j, "I do not know &amp; &lt;b&gt;.") || strings.Contains(j, "looks after") || strings.Contains(j, "house_credit") || strings.Contains(j, `"want"`) {
			t.Errorf("the judge reads\n%s", j)
		}
	}
}

func TestTheJudgeDecidesHowAnAnswerCounts(t *testing.T) {
	d := glossaryData(t)
	d.Cases = d.Cases[:1]
	d.Cases[0].Want = "1"
	count := func(m *agent) evalkit.GlossaryMetrics {
		t.Helper()
		r, err := evalkit.RunGlossary(t.Context(), m, "", d, []evalkit.GlossaryArm{evalkit.GlossaryNone}, evalkit.Options{K: 2})
		if err != nil {
			t.Fatal(err)
		}
		return r.Arms[0].Company
	}
	base := evalkit.GlossaryMetrics{Cases: 1, Runs: 2}
	exact, wrong, asked, failed := base, base, base, base
	exact.Exact, exact.PassK, wrong.Wrong, asked.Asked, failed.Failed = 2, 1, 2, 2, 2
	broken := errors.New("no server")
	for name, c := range map[string]struct {
		m    *agent
		want evalkit.GlossaryMetrics
	}{
		"right":                  {fixed("x", "1"), exact},
		"another option":         {fixed("x", "2"), wrong},
		"none of the options":    {fixed("x", evalkit.GlossaryOther), wrong},
		"left open":              {fixed("x", evalkit.TermsUnclear), asked},
		"no option of the judge": {fixed("x", "7"), failed},
		"no agent":               {&agent{say: func(string, string) (string, error) { return "", broken }}, failed},
		"no judge":               {&agent{say: fixed("x", "").say, judge: func(string) (string, error) { return "", broken }}, failed},
	} {
		if got := count(c.m); got != c.want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTheBarsOfAGlossary(t *testing.T) {
	arm := func(a evalkit.GlossaryArm, exact, plain int) evalkit.GlossaryArmResult {
		return evalkit.GlossaryArmResult{
			Arm:     a,
			Company: evalkit.GlossaryMetrics{Cases: 30, Runs: 90, Exact: exact},
			Plain:   evalkit.GlossaryMetrics{Cases: 6, Runs: 18, Exact: 3 * plain, PassK: plain},
		}
	}
	report := func(text, block, plain int) evalkit.GlossaryReport {
		return evalkit.GlossaryReport{Set: evalkit.SetHeld, K: 3, Arms: []evalkit.GlossaryArmResult{
			arm(evalkit.GlossaryNone, 20, 6), arm(evalkit.GlossaryText, text, 6), arm(evalkit.GlossaryBlock, block, plain),
		}}
	}
	check := func(name string, r evalkit.GlossaryReport, want ...string) {
		t.Helper()
		var got []string
		for _, j := range r.Judge() {
			got = append(got, j.Verdict)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	yes, no, near, open := evalkit.TermsHelp, evalkit.TermsNoHelp, evalkit.TermsTooNear, evalkit.TermsNotJudged
	check("both help alike", report(70, 72, 5), yes, yes, no, yes, yes)
	check("only the block helps, at the cost of plain questions", report(21, 80, 4), no, yes, yes, yes, no)
	check("near to the bar", report(29, 70, 6), near, yes, yes, yes, yes)
	dev := report(70, 72, 6)
	dev.Set = evalkit.SetDev
	check("the dev set", dev, open, open, open, open, open)
	failed := report(70, 72, 6)
	failed.Arms[2].Plain.Failed = 1
	check("a failed call", failed, yes, open, open, yes, open)
}

func TestADatasetOfEmployeesIsReadStrictly(t *testing.T) {
	dir := os.DirFS(filepath.Join("testdata", "glossaries"))
	const good = `{"id":"a","set":"dev","glossary":"shop","kind":"company","lang":"en","say":"q","options":["w","x","y","z"],"want":"2","path":["guardian.looks_after.a_customer"]}`
	data := func(cases string) []byte { return []byte(`{"version":1,"cases":[` + cases + `]}`) }
	if _, err := evalkit.DecodeGlossary(data(good), dir); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string][]byte{
		"no cases":         data(""),
		"the same id":      data(good + "," + good),
		"unknown field":    data(strings.Replace(good, `"say"`, `"x":1,"say"`, 1)),
		"unknown glossary": data(strings.Replace(good, "shop", "bank", 1)),
		"unknown kind":     data(strings.Replace(good, "company", "own", 1)),
		"unknown set":      data(strings.Replace(good, "dev", "test", 1)),
		"unknown relation": data(strings.Replace(good, "looks_after", "pays", 1)),
		"unknown answer":   data(strings.Replace(good, `"want":"2"`, `"want":"5"`, 1)),
		"option twice":     data(strings.Replace(good, `"x"`, `"w"`, 1)),
		"plain with path":  data(strings.Replace(good, "company", "plain", 1)),
		"more data":        append(data(good), '1'),
	} {
		if _, err := evalkit.DecodeGlossary(raw, dir); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := evalkit.DecodeGlossary(data(good), os.DirFS(t.TempDir())); err == nil {
		t.Error("a missing glossary was accepted")
	}
}
