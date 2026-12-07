// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

// corrected answers with first, and with second once it is told what was wrong.
type corrected struct {
	first, second string
	calls         int
}

func (m *corrected) Infer(_ context.Context, r interaction.Request) (json.RawMessage, error) {
	m.calls++
	if r.Correction != "" {
		return json.RawMessage(m.second), nil
	}
	return json.RawMessage(m.first), nil
}

// A change with no open work breaks a context rule.
const amendJSON = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"AMEND_WORK","objective":"x"}]}`

func TestARetryIsMadeOnlyWhenAskedFor(t *testing.T) {
	cs := []evalkit.Case{{ID: "r1", Say: "book it", Want: evalkit.Work}}
	for _, tc := range []struct {
		attempts, calls, report int
		second, got             string
	}{
		{0, 1, 1, workJSON, evalkit.Amend},
		{1, 1, 1, workJSON, evalkit.Amend},
		{2, 2, 2, workJSON, evalkit.Work},
		// The retry is unusable: the first answer stands. (A retry that is usable but breaks a rule too is taken as it is.)
		{2, 2, 2, garbageJS, evalkit.Amend},
		{2, 2, 2, `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"RESUME_WORK"}]}`, evalkit.Resume},
	} {
		m := &corrected{first: amendJSON, second: tc.second}
		r := evalkit.RunInterpreter(context.Background(), m, cs, evalkit.Options{Attempts: tc.attempts})
		if got := r.Cases[0].Runs[0].Got; got != tc.got || m.calls != tc.calls || r.Attempts != tc.report {
			t.Errorf("attempts %d: got %q in %d calls, report says %d; want %q, %d, %d", tc.attempts, got, m.calls, r.Attempts, tc.got, tc.calls, tc.report)
		}
	}
}

func TestReportsOfDifferentAttemptsAreNotCompared(t *testing.T) {
	one := evalkit.RunInterpreter(context.Background(), model(), cases(), evalkit.Options{})
	old, two := one, one
	old.Attempts, two.Attempts = 0, 2
	if regs := evalkit.Compare(old, one, evalkit.Tolerance{}); len(regs) != 0 {
		t.Errorf("a report that does not say made one attempt: %v", regs)
	}
	if regs := evalkit.Compare(old, two, evalkit.Tolerance{}); len(regs) != 1 || !strings.Contains(regs[0], "attempts") {
		t.Errorf("1 against 2 attempts must be refused: %v", regs)
	}
}

// A refusal gives no value: a case can say so, and any value, also for a known field, is then wrong.
func TestACaseCanSayThatThePersonGaveNoValue(t *testing.T) {
	answer := func(values string) string {
		return `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT"` + values + `}]}`
	}
	open := []interaction.OpenField{{Field: "party_size", Description: "How many people"}}
	known := []interaction.KnownField{{Field: "book_table.time", Description: "the time", Now: "19:00"}}
	for _, tc := range []struct {
		name, values string
		noValues     bool
		got          string
	}{
		{"open field", `,"values":[{"field":"party_size","value":"4"}]`, true, evalkit.Answer + "-wrong-value"},
		{"known field", `,"values":[{"field":"book_table.time","value":"20:00"}]`, true, evalkit.Answer + "-wrong-value"},
		{"none", ``, true, evalkit.Answer},
		{"not asked for", `,"values":[{"field":"party_size","value":"4"}]`, false, evalkit.Answer},
	} {
		m := &seeing{answers: map[string]string{"no": answer(tc.values)}}
		cs := []evalkit.Case{{ID: "c", Say: "no", Want: evalkit.Answer, OpenFields: open, KnownFields: known, NoValues: tc.noValues}}
		r := evalkit.RunInterpreter(context.Background(), m, cs, evalkit.Options{K: 1})
		if got := r.Cases[0].Runs[0].Got; got != tc.got {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.got)
		}
	}
}

func TestACaseCannotWantValuesAndNoValues(t *testing.T) {
	raw := `{"version":1,"cases":[{"id":"a","say":"no","want":"answer","noValues":true,"wantValues":{"time":"18:30"}}]}`
	if _, err := evalkit.DecodeCases([]byte(raw)); err == nil || !strings.Contains(err.Error(), "noValues") {
		t.Errorf("both must be refused: %v", err)
	}
}

func TestTheCommittedBaselinesAndDatasetsStillLoad(t *testing.T) {
	planner, err := os.ReadFile("testdata/planner-fallback.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evalkit.DecodePlannerCases(planner); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"interpreter-qwen3-8b-dev.json", "interpreter-qwen3-8b-held.json"} {
		raw, err := os.ReadFile("testdata/baselines/" + f)
		if err != nil {
			t.Fatal(err)
		}
		base, err := evalkit.DecodeReport(raw)
		if err != nil {
			t.Fatal(err)
		}
		cur := base
		cur.Attempts = 1
		if regs := evalkit.Compare(base, cur, evalkit.Tolerance{}); len(regs) != 0 {
			t.Errorf("%s: %v", f, regs)
		}
	}
	raw, err := os.ReadFile("testdata/open-question.json")
	if err != nil {
		t.Fatal(err)
	}
	cs, err := evalkit.DecodeCases(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		for _, o := range c.OpenFields {
			if o.Field == "pickup" {
				t.Errorf("%s asks for pickup, which no capability has", c.ID)
			}
			for _, k := range c.KnownFields {
				if strings.HasSuffix(k.Field, "."+o.Field) {
					t.Errorf("%s: the open field %s is already known", c.ID, o.Field)
				}
			}
		}
	}
}
