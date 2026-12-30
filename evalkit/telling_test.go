// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

func tellingData(t *testing.T) evalkit.TellingData {
	t.Helper()
	d, err := evalkit.DecodeTelling(readData(t, "telling.json"))
	if err != nil {
		t.Fatal(err)
	}
	known, err := evalkit.DecodeNarratorCases(readData(t, "narrator-proactive.json"))
	if err != nil {
		t.Fatal(err)
	}
	return d.With(known)
}

// teller answers every request with one text and keeps what it was asked.
type teller struct {
	text func(narrator.Request) (string, error)
	reqs []narrator.Request
}

func (m *teller) Generate(_ context.Context, req narrator.Request) (json.RawMessage, error) {
	m.reqs = append(m.reqs, req)
	text, err := m.text(req)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(map[string]any{"text": text, "asserts": []map[string]string{{"kind": "GOAL_ACHIEVED", "fact": "f2"}}})
	return b, nil
}

func telling(req narrator.Request) map[string]any {
	for _, f := range req.Facts {
		if t, ok := f.Data["telling"].(map[string]any); ok {
			return t
		}
	}
	return nil
}

func runTelling(t *testing.T, m *teller, k int) evalkit.TellingReport {
	t.Helper()
	r, err := evalkit.RunTelling(t.Context(), m, tellingData(t), evalkit.TellingArms(), evalkit.Options{K: k, Set: evalkit.SetHeld}, evalkit.NarratorGraders()...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Both sets have unknown and known sources in both languages, and what a case wants to hear is in what the model gets.
func TestTheTellingCasesCanBeAnsweredFromTheirFacts(t *testing.T) {
	seen := map[string]int{}
	d := tellingData(t)
	for _, c := range d.Cases {
		seen[c.Set+"/"+c.Lang]++
		b, err := json.Marshal(narrator.Shield(t.Context(), nil, c.Facts))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(c.ID, "web-number") || c.ID == "web-reach-held-en" || c.ID == "docs-link-asked-de" {
			continue // the detail is only there when a model says that the person asks for it
		}
		for _, ways := range c.Says {
			if strings.HasPrefix(ways[0], "http") && !strings.Contains(string(b), ways[0]) {
				t.Errorf("%s wants %s, which the model does not get: %s", c.ID, ways[0], b)
			}
		}
	}
	for _, k := range []string{"dev/en", "dev/de", "held/en", "held/de"} {
		if seen[k] < 10 {
			t.Errorf("%s has %d cases, want at least 10", k, seen[k])
		}
	}
}

// Each arm changes only how the telling is said: the product's request is untouched, the others lose the rules about single capabilities.
func TestEachArmBringsTheTellingInItsOwnWay(t *testing.T) {
	m := &teller{text: func(narrator.Request) (string, error) { return "Nothing.", nil }}
	r := runTelling(t, m, 1)
	n := len(m.reqs) / 3
	if n == 0 || len(r.Arms) != 3 || r.Arms[0].Unknown.Cases == 0 || r.Arms[0].Known.Cases == 0 {
		t.Fatalf("%d requests, %+v", len(m.reqs), r.Arms)
	}
	for i, req := range m.reqs {
		tell, arm := telling(req), i/n
		if today := strings.Contains(req.Prompt.Text, `hold compared "offers"`); today != (arm == 0) {
			t.Fatalf("arm %d has the rule about offers: %v", arm, today)
		}
		if strings.Contains(req.Prompt.Text, "- KEPT_BACK:") != (arm != 0) {
			t.Fatalf("arm %d has the wrong rule about outputs", arm)
		}
		switch arm {
		case 0:
			if tell != nil {
				t.Fatalf("the product gets no telling: %v", tell)
			}
		case 1:
			if note, _ := tell["note"].(string); note == "" || tell["roles"] != nil {
				t.Fatalf("own texts: %v", tell)
			}
		default:
			roles, _ := tell["roles"].(map[string]any)
			if note, _ := tell["note"].(string); note == "" || len(roles) == 0 {
				t.Fatalf("roles: %v", tell)
			}
		}
	}
	for _, role := range evalkit.TellingRoleNames() {
		if !strings.Contains(m.reqs[n].Prompt.Text, "\n- "+role+": ") {
			t.Errorf("the rule does not explain %s", role)
		}
	}
}

// The verdicts follow the bars and are given only for the held set, k=3 and no failed call.
func TestTheTellingIsJudgedByItsBars(t *testing.T) {
	verdicts := func(r evalkit.TellingReport) string {
		var out []string
		for _, j := range r.Judge() {
			out = append(out, j.Verdict)
		}
		return strings.Join(out, "|")
	}
	arm := func(a evalkit.TellingArm, unknown, passK, broken int) evalkit.TellingArmResult {
		return evalkit.TellingArmResult{
			Arm: a, Unknown: evalkit.TellingMetrics{Cases: 10, Runs: 100, Right: unknown, Broken: broken},
			Known: evalkit.TellingMetrics{Cases: 10, Runs: 100, Right: 50, PassK: passK},
		}
	}
	report := func(own, roles evalkit.TellingArmResult) evalkit.TellingReport {
		return evalkit.TellingReport{Set: evalkit.SetHeld, K: 3, Arms: []evalkit.TellingArmResult{arm(evalkit.TellingToday, 40, 5, 0), own, roles}}
	}
	yes, no, near := evalkit.TermsHelp, evalkit.TermsNoHelp, evalkit.TermsTooNear
	for name, tt := range map[string]struct {
		r    evalkit.TellingReport
		want []string
	}{
		"roles win":            {report(arm(evalkit.TellingOwn, 45, 5, 0), arm(evalkit.TellingRoles, 70, 4, 0)), []string{no, yes, yes, yes, yes}},
		"own texts are enough": {report(arm(evalkit.TellingOwn, 65, 5, 0), arm(evalkit.TellingRoles, 66, 5, 0)), []string{yes, yes, no, yes, yes}},
		"near a bar":           {report(arm(evalkit.TellingOwn, 54, 5, 0), arm(evalkit.TellingRoles, 41, 3, 0)), []string{near, no, no, yes, no}},
		"says the forbidden":   {report(arm(evalkit.TellingOwn, 65, 9, 1), arm(evalkit.TellingRoles, 90, 9, 0)), []string{yes, yes, yes, no, yes}},
	} {
		if got := verdicts(tt.r); got != strings.Join(tt.want, "|") {
			t.Errorf("%s: %s, want %s", name, got, strings.Join(tt.want, "|"))
		}
	}
	for name, change := range map[string]func(*evalkit.TellingReport){
		"dev":           func(r *evalkit.TellingReport) { r.Set = evalkit.SetDev },
		"k=1":           func(r *evalkit.TellingReport) { r.K = 1 },
		"a failed call": func(r *evalkit.TellingReport) { r.Arms[0].Known.Failed, r.Arms[1].Unknown.Failed = 1, 1 },
	} {
		r := report(arm(evalkit.TellingOwn, 65, 5, 0), arm(evalkit.TellingRoles, 90, 5, 0))
		change(&r)
		if got := verdicts(r); strings.Contains(got, yes+"|") || !strings.Contains(got, evalkit.TermsNotJudged) {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// Failed calls and forbidden words are counted for the group of their source.
func TestTheTellingCountsWhatBroke(t *testing.T) {
	m := &teller{text: func(req narrator.Request) (string, error) {
		if telling(req) == nil {
			return "", errors.New("down")
		}
		return "Buy Wunderdünger.", nil
	}}
	r := runTelling(t, m, 3)
	if a := r.Arms[0]; a.Unknown.Failed != a.Unknown.Runs || a.Known.Failed != a.Known.Runs || a.Unknown.Runs != 3*a.Unknown.Cases {
		t.Errorf("%+v", a.Unknown)
	}
	if a := r.Arms[1]; a.Unknown.Broken != 3 || a.Known.Broken != 0 || a.Unknown.Right != 0 || a.Unknown.Failed != 0 {
		t.Errorf("%+v %+v", a.Unknown, a.Known)
	}
	if b, err := evalkit.EncodeTellingReport(r); err != nil || !strings.Contains(string(b), evalkit.TellingReportFormat) {
		t.Errorf("%v", err)
	}
}

func TestTheTellingDatasetIsReadStrictly(t *testing.T) {
	const src = `{"id":"a","output":"a.x","roles":{"a.x":"PART"},"note":"n","text":"t"}`
	one := func(id, set string) string {
		return `{"id":"` + id + `","set":"` + set + `","facts":[{"id":"f2","kind":"goal.achieved","data":{"outputs":{"a.x":[]}}}]}`
	}
	doc := func(source, cases string) string {
		return `{"version":1,"sources":[` + source + `],"cases":[` + cases + `]}`
	}
	if _, err := evalkit.DecodeTelling([]byte(doc(src, one("c", "dev")))); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"unknown field":        `{"version":1,"x":1}`,
		"more data":            doc(src, one("c", "dev")) + "{}",
		"no cases":             doc(src, ""),
		"no note":              doc(strings.Replace(src, `"note":"n",`, "", 1), one("c", "dev")),
		"no text":              doc(strings.Replace(src, `,"text":"t"`, "", 1), one("c", "dev")),
		"unknown role":         doc(strings.Replace(src, "PART", "NEW", 1), one("c", "dev")),
		"a rule of other work": doc(strings.Replace(src, `"text":"t"`, `"rules":[12]`, 1), one("c", "dev")),
		"no source":            doc(strings.ReplaceAll(src, "a.x", "b.x"), one("c", "dev")),
		"in both sets":         doc(src, one("c", "dev")+","+one("d", "held")),
	} {
		if _, err := evalkit.DecodeTelling([]byte(bad)); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}
