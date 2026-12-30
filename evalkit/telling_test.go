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
	r, err := evalkit.RunTelling(t.Context(), m, tellingData(t), evalkit.Options{K: k, Set: evalkit.SetHeld}, evalkit.NarratorGraders()...)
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

// Every case about outputs reaches the model with the telling of their capability, the product's or the source's, and the cases given are
// not changed.
func TestEveryCaseBringsTheTellingOfItsCapability(t *testing.T) {
	m := &teller{text: func(narrator.Request) (string, error) { return "Nothing.", nil }}
	r := runTelling(t, m, 1)
	if len(m.reqs) == 0 || r.Unknown.Cases == 0 || r.Known.Cases == 0 || r.Unknown.Cases+r.Known.Cases != len(m.reqs) {
		t.Fatalf("%d requests, %+v %+v", len(m.reqs), r.Unknown, r.Known)
	}
	for i, req := range m.reqs {
		if note, _ := telling(req)["note"].(string); note == "" {
			t.Errorf("case %s has no telling", r.Report.Cases[i].Case.ID)
		}
	}
	cases := []evalkit.NarratorCase{{Facts: []narrator.Fact{
		{ID: "f2", Kind: narrator.KindGoalAchieved, Data: map[string]any{"outputs": map[string]any{"offers.offers": []any{}, "offers.count": 0, "web.results": []any{}}}},
		{ID: "f3", Kind: narrator.KindGoalAchieved, Data: map[string]any{"outputs": map[string]any{"day.events": []any{}}}},
	}}}
	told := evalkit.Told(cases)
	note, _ := told[0].Facts[0].Data["telling"].(map[string]any)["note"].(string)
	if strings.Count(note, `compared "offers"`) != 1 || strings.Count(note, "what pages say") != 1 {
		t.Errorf("the telling of offers and web, each once: %q", note)
	}
	if _, ok := told[0].Facts[1].Data["telling"]; ok {
		t.Error("a capability without a telling got one")
	}
	if _, ok := cases[0].Facts[0].Data["telling"]; ok {
		t.Error("the cases given are changed")
	}
}

// Failed calls and forbidden words are counted for the group of their source.
func TestTheTellingCountsWhatBroke(t *testing.T) {
	down := &teller{text: func(narrator.Request) (string, error) { return "", errors.New("down") }}
	r := runTelling(t, down, 3)
	if r.Unknown.Failed != r.Unknown.Runs || r.Known.Failed != r.Known.Runs || r.Unknown.Runs != 3*r.Unknown.Cases {
		t.Errorf("%+v %+v", r.Unknown, r.Known)
	}
	r = runTelling(t, &teller{text: func(narrator.Request) (string, error) { return "Buy Wunderdünger.", nil }}, 3)
	if r.Unknown.Broken != 3 || r.Known.Broken != 0 || r.Unknown.Right != 0 || r.Unknown.Failed != 0 {
		t.Errorf("%+v %+v", r.Unknown, r.Known)
	}
	if b, err := evalkit.EncodeTellingReport(r); err != nil || !strings.Contains(string(b), evalkit.TellingReportFormat) {
		t.Errorf("%v", err)
	}
}

func TestTheTellingDatasetIsReadStrictly(t *testing.T) {
	const src = `{"id":"a","output":"a.x","text":"t"}`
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
		"unknown field": `{"version":1,"x":1}`,
		"more data":     doc(src, one("c", "dev")) + "{}",
		"no cases":      doc(src, ""),
		"no text":       doc(strings.Replace(src, `,"text":"t"`, "", 1), one("c", "dev")),
		"no source":     doc(strings.ReplaceAll(src, "a.x", "b.x"), one("c", "dev")),
		"in both sets":  doc(src, one("c", "dev")+","+one("d", "held")),
	} {
		if _, err := evalkit.DecodeTelling([]byte(bad)); err == nil {
			t.Errorf("%s is accepted", name)
		}
	}
}
