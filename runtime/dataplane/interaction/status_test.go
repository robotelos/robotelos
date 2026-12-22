// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// answers gives one scripted answer per call and keeps the requests.
type answers struct {
	texts []string
	seen  []Request
}

func (a *answers) Infer(_ context.Context, req Request) (json.RawMessage, error) {
	a.seen = append(a.seen, req)
	return json.RawMessage(a.texts[min(len(a.seen), len(a.texts))-1]), nil
}

func turnOf(acts string) string {
	return `{"format":"interaction-v1","disposition":"RESPOND","acts":[` + acts + `]}`
}

const askStatus = `{"key":"a","kind":"ASK_STATUS"}`

// A question about the work goes with any other act; it creates nothing.
func TestAskStatusIsDecided(t *testing.T) {
	for name, tc := range map[string]struct {
		acts   string
		status bool
		check  func(Outcome) bool
	}{
		"once a goal":    {askStatus + `,{"key":"b","kind":"ASK_STATUS"},{"key":"c","kind":"ASK_STATUS"}`, true, func(o Outcome) bool { return len(o.Acts) == 1 }},
		"alone":          {askStatus, true, func(o Outcome) bool { return !o.Work && !o.Amend }},
		"with a yes":     {askStatus + `,{"key":"b","kind":"APPROVE"}`, true, func(o Outcome) bool { return o.Approve }},
		"with a request": {askStatus + `,{"key":"b","kind":"REQUEST_WORK","objective":"x"}`, true, func(o Outcome) bool { return o.Work }},
		"with a stop":    {askStatus + `,{"key":"b","kind":"CANCEL_WORK"}`, true, func(o Outcome) bool { return o.Cancel }},
	} {
		in, err := Decode([]byte(turnOf(tc.acts)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if out := Decide(in); out.Status != tc.status || !tc.check(out) {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

func TestAskStatusIsRefusedWhereItMakesNoSense(t *testing.T) {
	for name, raw := range map[string]string{
		"silent": `{"format":"interaction-v1","disposition":"SILENT","acts":[` + askStatus + `]}`,
	} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}
}

// Without a goal there is nothing to ask about: the model is told so and asked again. With goals it is told them, escaped.
func TestAskStatusNeedsAGoal(t *testing.T) {
	m := &answers{texts: []string{turnOf(askStatus), turnOf(`{"key":"a","kind":"QUESTION","question":"how?"}`)}}
	in, err := Interpreter{Model: m}.InterpretWith(context.Background(), "How is it going?", nil, nil, Open{})
	if err != nil || len(m.seen) != 2 || !strings.Contains(m.seen[1].Correction, "<goal>") || in.Acts[0].Kind != ActQuestion {
		t.Fatalf("%+v after %d calls, %v", in, len(m.seen), err)
	}

	m = &answers{texts: []string{turnOf(askStatus)}}
	goals := []KnownGoal{{Objective: "Paint <the> fence", State: "WATCHING"}, {Objective: "File the taxes", State: "ACHIEVED"}}
	if _, err := (Interpreter{Model: m}).InterpretWith(context.Background(), "How is it going?", nil, nil, Open{Goals: goals}); err != nil {
		t.Fatal(err)
	}
	text := Render(m.seen[0])
	for _, want := range []string{`<goal state="watching">Paint &lt;the&gt; fence</goal>`, `<goal state="achieved">File the taxes</goal>`} {
		if !strings.Contains(text, want) {
			t.Errorf("the request lacks %s:\n%s", want, text)
		}
	}
}
