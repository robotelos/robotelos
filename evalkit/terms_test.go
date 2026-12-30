// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

func termsGraph(t *testing.T) *terms.Graph {
	t.Helper()
	g, err := terms.Load(os.DirFS(filepath.Join("testdata", "terms")))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func termsData(t *testing.T) evalkit.TermsData {
	t.Helper()
	d, err := evalkit.DecodeTerms(readData(t, "terms.json"), termsGraph(t))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// reader answers each question with what answer returns, and keeps what it was told.
type reader struct {
	answer func(system, user string) (string, error)
	users  []string
}

func (r *reader) Generate(_ context.Context, system, user string, _ json.RawMessage) (json.RawMessage, error) {
	r.users = append(r.users, user)
	a, err := r.answer(system, user)
	return json.RawMessage(a), err
}

func (r *reader) InputTokens() int { return len(r.users[len(r.users)-1]) }

func option(option string) string { return `{"because":"x","option":"` + option + `"}` }

func TestTheQuestionsAboutTermsAreBalanced(t *testing.T) {
	d := termsData(t)
	if len(d.Cases) < 80 {
		t.Errorf("there are %d questions, at least 80 are needed", len(d.Cases))
	}
	for _, set := range []string{evalkit.SetDev, evalkit.SetHeld} {
		cases := d.Select(set).Cases
		n := map[string]int{}
		for _, c := range cases {
			n["lang "+c.Lang]++
			n["kind "+c.Kind]++
			n["want "+c.Want]++
			if len(c.Path) == 2 {
				n["two"]++
				n["two "+c.Kind]++
			}
		}
		if len(cases) < 40 || 2*n["two"] < len(cases) {
			t.Errorf("%s has %d questions, %d of them need two relations", set, len(cases), n["two"])
		}
		for _, k := range []string{"lang de", "lang en", "lang fr", "kind invented", "kind known", "kind own"} {
			if n[k] < len(cases)/4 {
				t.Errorf("%s has only %d of %s", set, n[k], k)
			}
		}
		if n["two invented"] != n["two known"] || n["two known"] != n["two own"] {
			t.Errorf("%s asks for two relations unevenly: %v", set, n)
		}
		for _, w := range []string{"1", "2", "3", "4", evalkit.TermsUnclear} {
			if n["want "+w] < 5 || 10*n["want "+w] > 3*len(cases) {
				t.Errorf("%s has the answer %s %d times", set, w, n["want "+w])
			}
		}
	}
}

// A held-out question must not be answered by what was seen while the prompt was tuned.
func TestHeldOutQuestionsAreNewToThePromptAndToTheDevSet(t *testing.T) {
	d := termsData(t)
	seen := map[string]string{}
	for _, c := range d.Select(evalkit.SetDev).Cases {
		if len(c.Path) == 2 {
			seen[pair(c)] = c.ID
		}
	}
	for _, c := range d.Select(evalkit.SetHeld).Cases {
		if id := seen[pair(c)]; len(c.Path) == 2 && id != "" {
			t.Errorf("%s goes the same way as %s", c.ID, id)
		}
	}
	m := &reader{answer: func(system, _ string) (string, error) {
		for _, n := range d.Graph.Names() {
			if regexp.MustCompile(`(?i)\b` + n + `\b`).MatchString(strings.Split(system, "Example 1")[1]) {
				t.Errorf("the examples of the prompt use the term %s of the dataset", n)
			}
		}
		return option("1"), nil
	}}
	d.Cases = d.Cases[:1]
	if _, err := evalkit.RunTerms(t.Context(), m, d, []evalkit.TermsVariant{evalkit.TermsNames}, evalkit.Options{}); err != nil {
		t.Fatal(err)
	}
}

func pair(c evalkit.TermsCase) string { return strings.Join(slices.Sorted(slices.Values(c.Path)), " ") }

// Otherwise an option could stand out by being the only one with a term.
func TestAQuestionIsAboutEveryTermThatItNames(t *testing.T) {
	d := termsData(t)
	for _, c := range d.Cases {
		text := strings.Join(append([]string{c.Say}, c.Options...), "\n")
		for _, n := range d.Graph.Names() {
			e, err := d.Graph.Excerpt([]string{n}, terms.Options{Unreviewed: true})
			if err != nil {
				t.Fatal(err)
			}
			// The words of all languages are looked for, and the form of a word may have an ending.
			for _, w := range e[0].Words {
				if regexp.MustCompile(`(?i)(^|[^\p{L}])`+regexp.QuoteMeta(w)+`(en|s|n|e)?($|[^\p{L}])`).MatchString(text) && !slices.Contains(c.About, n) {
					t.Errorf("%s names %q and is not about %s", c.ID, w, n)
				}
			}
		}
	}
}

func TestADatasetAboutTermsIsReadStrictly(t *testing.T) {
	g := termsGraph(t)
	const good = `{"id":"a","set":"dev","lang":"en","kind":"invented","say":"q","options":["w","x","y","z"],"want":"2","about":["krell"],"path":["krell.stands_in.drenna"]}`
	data := func(cases string) []byte { return []byte(`{"version":1,"cases":[` + cases + `]}`) }
	if _, err := evalkit.DecodeTerms(data(good), g); err != nil {
		t.Fatal(err)
	}
	change := func(old, text string) []byte {
		if !strings.Contains(good, old) {
			t.Fatalf("no %s", old)
		}
		return data(strings.Replace(good, old, text, 1))
	}
	for want, raw := range map[string][]byte{
		`no term "nix"`:                 change(`["krell"]`, `["nix"]`),
		`no relation "krell.eats.vosk"`: change(`krell.stands_in.drenna`, `krell.eats.vosk`),
		`no relation "krell"`:           change(`krell.stands_in.drenna`, `krell`),
		`"5" is not on the list`:        change(`"want":"2"`, `"want":"5"`),
		"lead to an answer":             change(`"want":"2"`, `"want":"unclear"`),
		"unique id":                     data(good + "," + good),
		"needs 4 options":               change(`"w","x"`, `"x"`),
		`"x" is there twice`:            change(`"w"`, `"x"`),
		"needs the terms":               change(`["krell"]`, `[]`),
		`the set "test"`:                change(`"dev"`, `"test"`),
		`the kind "odd"`:                change(`"invented"`, `"odd"`),
		"a text and a language":         change(`"q"`, `" "`),
		"unknown field":                 change(`"say"`, `"hint":"1","say"`),
		"has cases":                     data(""),
		"data after":                    append(data(good), '1'),
	} {
		if _, err := evalkit.DecodeTerms(raw, g); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error with %q, got %v", want, err)
		}
	}
}

func TestTheVariantsDifferOnlyInWhatTheySayAboutTheSameTerms(t *testing.T) {
	d := termsData(t)
	told := regexp.MustCompile(`(?s)^<terms>(.*)</terms>\n(.*)$`)
	m := &reader{answer: func(string, string) (string, error) { return option("1"), nil }}
	r, err := evalkit.RunTerms(t.Context(), m, d, evalkit.QuestionVariants(), evalkit.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.users) != 4*len(d.Cases) || len(r.Arms) != 4 {
		t.Fatalf("%d questions in %d arms", len(m.users), len(r.Arms))
	}
	type entry struct {
		Name, Meaning    string
		Words, Relations []string
	}
	read := func(v evalkit.TermsVariant, i int) (map[string]entry, string) {
		at := slices.Index(evalkit.QuestionVariants(), v)*len(d.Cases) + i
		p := told.FindStringSubmatch(m.users[at])
		if p == nil {
			t.Fatalf("no terms in %s", m.users[at])
		}
		var list []entry
		if err := json.Unmarshal([]byte(p[1]), &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]entry{}
		for _, e := range list {
			out[e.Name] = e
		}
		return out, p[2]
	}
	for i, c := range d.Cases {
		names, q1 := read(evalkit.TermsNames, i)
		excerpt, q2 := read(evalkit.TermsExcerpt, i)
		related, q3 := read(evalkit.TermsRelated, i)
		all, q4 := read(evalkit.TermsAll, i)
		if q1 != q2 || q2 != q3 || q3 != q4 || !strings.Contains(q1, c.Say) {
			t.Fatalf("%s is asked in different words", c.ID)
		}
		keys := slices.Sorted(maps.Keys(names))
		if !slices.Equal(keys, slices.Sorted(maps.Keys(excerpt))) || !slices.Equal(keys, slices.Sorted(maps.Keys(related))) || len(all) != len(d.Graph.Names()) {
			t.Errorf("%s: the variants tell of different terms", c.ID)
		}
		for n := range names {
			if names[n].Meaning != "" || names[n].Words != nil || names[n].Relations != nil {
				t.Errorf("%s: the names say more: %+v", c.ID, names[n])
			}
			if excerpt[n].Meaning == "" || excerpt[n].Relations != nil || related[n].Meaning != excerpt[n].Meaning {
				t.Errorf("%s: the excerpt says %+v", c.ID, excerpt[n])
			}
		}
		for _, p := range c.Path { // what leads to the answer is told
			e := strings.Split(p, ".")
			if !slices.ContainsFunc(related[e[0]].Relations, func(s string) bool { return strings.Contains(s, e[2]) }) {
				t.Errorf("%s: %s is not told", c.ID, p)
			}
		}
	}
}

func TestARunCountsEachKindOfMistake(t *testing.T) {
	d := termsData(t)
	d.Cases = slices.DeleteFunc(d.Select(evalkit.SetHeld).Cases, func(c evalkit.TermsCase) bool { return c.Want != "1" })[:4]
	answers := []string{option("1"), option("3"), option(evalkit.TermsUnclear), option("9")}
	i := -1
	m := &reader{answer: func(string, string) (string, error) { i++; return answers[i], nil }}
	r, err := evalkit.RunTerms(t.Context(), m, d, []evalkit.TermsVariant{evalkit.TermsRelated}, evalkit.Options{K: 1})
	if err != nil {
		t.Fatal(err)
	}
	x := r.Arms[0].Metrics
	if x.Cases != 4 || x.Runs != 4 || x.Exact != 1 || x.PassK != 1 || x.Wrong != 1 || x.Asked != 1 || x.Unusable != 1 || x.Failed != 0 || x.TokensP50 == 0 {
		t.Errorf("the run is counted as %+v", x)
	}
	m.answer = func(string, string) (string, error) { return "", errors.New("the model is down") }
	if r, err = evalkit.RunTerms(t.Context(), m, d, []evalkit.TermsVariant{evalkit.TermsRelated}, evalkit.Options{}); err != nil || r.Arms[0].Metrics.Failed != 4 {
		t.Errorf("a call that failed is counted as %+v, %v", r.Arms[0].Metrics, err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := evalkit.RunTerms(ctx, m, d, evalkit.QuestionVariants(), evalkit.Options{}); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped run ends with %v", err)
	}
}

func TestTheBarsDecideOnlyAboutAFullRun(t *testing.T) {
	report := func(names, excerpt, two, twoRelated, failed int) evalkit.TermsReport {
		arm := func(v evalkit.TermsVariant, all, two int) evalkit.TermsArm {
			return evalkit.TermsArm{Variant: v, Metrics: evalkit.TermsMetrics{Runs: 100, Exact: all}, TwoRelations: evalkit.TermsMetrics{Runs: 100, Exact: two, Failed: failed}}
		}
		return evalkit.TermsReport{Set: evalkit.SetHeld, K: 3, Arms: []evalkit.TermsArm{arm(evalkit.TermsNames, names, 0), arm(evalkit.TermsExcerpt, excerpt, two), arm(evalkit.TermsRelated, 0, twoRelated)}}
	}
	for name, c := range map[string]struct {
		r                   evalkit.TermsReport
		meanings, relations string
	}{
		"both help":         {report(40, 60, 50, 90, 0), evalkit.TermsHelp, evalkit.TermsHelp},
		"only the meanings": {report(40, 60, 50, 52, 0), evalkit.TermsHelp, evalkit.TermsNoHelp},
		"worse":             {report(60, 40, 50, 20, 0), evalkit.TermsNoHelp, evalkit.TermsNoHelp},
		"near the bar":      {report(40, 51, 50, 58, 0), evalkit.TermsTooNear, evalkit.TermsTooNear},
		"a failed call":     {report(40, 60, 50, 90, 1), evalkit.TermsHelp, evalkit.TermsNotJudged},
	} {
		j := c.r.Judge()
		if len(j) != 2 || j[0].Verdict != c.meanings || j[1].Verdict != c.relations {
			t.Errorf("%s is judged as %+v", name, j)
		}
	}
	dev, once, lacks := report(40, 60, 50, 90, 0), report(40, 60, 50, 90, 0), report(40, 60, 50, 90, 0)
	dev.Set, once.K, lacks.Arms = evalkit.SetDev, 1, lacks.Arms[1:2]
	for _, r := range []evalkit.TermsReport{dev, once, lacks} {
		for _, j := range r.Judge() {
			if j.Verdict != evalkit.TermsNotJudged {
				t.Errorf("set %s, k=%d, %d arms: %+v", r.Set, r.K, len(r.Arms), j)
			}
		}
	}
}
