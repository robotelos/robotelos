// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// docs/architecture/robotelos-agent/DESIGN-TYPED-DATE-ANSWERS.md: for a date field the model writes the day and the time as the person
// said them, and computes no date.

func answerWith(values string) []byte {
	return []byte(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":` + values + `}]}`)
}

func TestAValueMayCarryADayAndATime(t *testing.T) {
	in, err := Decode(answerWith(`[{"field":"at","value":"","day":{"in_days":1},"time":"09:00"}]`))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	v := in.Acts[0].Values[0]
	if v.Day == nil || v.Day.InDays == nil || *v.Day.InDays != 1 || v.Time != "09:00" || v.Value != "" {
		t.Fatalf("value = %+v", v)
	}
}

// A strict schema makes a model write members it has nothing for: an empty day and a null day are no day.
func TestAnEmptyDayIsNoDay(t *testing.T) {
	for _, day := range []string{`{}`, `null`, `{"weekday":"","on_month":0}`} {
		in, err := Decode(answerWith(`[{"field":"at","value":"x","day":` + day + `,"time":""}]`))
		if err != nil {
			t.Fatalf("%s: %v", day, err)
		}
		if got := in.Acts[0].Values[0].Day; got != nil {
			t.Errorf("%s: day = %+v", day, got)
		}
	}
}

func TestADayOrATimeThatCannotBeUsedIsRefused(t *testing.T) {
	for name, values := range map[string]string{
		"an unknown member of a day": `[{"field":"at","value":"","day":{"in_weeks":1}}]`,
		"a time too long":            `[{"field":"at","value":"","time":"` + strings.Repeat("9", 17) + `"}]`,
		"a weekday too long":         `[{"field":"at","value":"","day":{"weekday":"` + strings.Repeat("x", 17) + `"}}]`,
	} {
		if _, err := Decode(answerWith(values)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestTheFormatOfADateFieldIsShownToTheModel(t *testing.T) {
	out := Render(Request{TurnText: "x", OpenFields: []OpenField{
		{Field: "at", Format: "local-date-time", Description: "When."},
		{Field: "text", Description: "What."},
	}})
	if !strings.Contains(out, `<open_value field="at" format="local-date-time">When.</open_value>`) ||
		!strings.Contains(out, `<open_value field="text">What.</open_value>`) {
		t.Errorf("rendering:\n%s", out)
	}
}

// The instructions about dates are sent only with a question about a date: any other turn is judged on the prompt without them.
func TestTheDateInstructionsAreSentOnlyWhileADateIsAsked(t *testing.T) {
	model := &captured{}
	for _, tc := range []struct {
		fields []OpenField
		dates  bool
	}{
		{nil, false},
		{[]OpenField{{Field: "party_size"}}, false},
		{[]OpenField{{Field: "text"}, {Field: "at", Format: "local-date-time"}}, true},
	} {
		_, _ = Interpreter{Model: model, Attempts: 1}.InterpretWith(context.Background(), "x", nil, nil, Open{Fields: tc.fields})
		if got := strings.Contains(model.system, "<date_fields>"); got != tc.dates {
			t.Errorf("%v: date instructions sent = %v", tc.fields, got)
		}
		if !strings.Contains(model.system, "</examples>") || strings.HasSuffix(model.system, "\n") {
			t.Errorf("the rest of the prompt stays whole: %q", model.system[max(0, len(model.system)-60):])
		}
	}
}

type captured struct{ system string }

func (c *captured) Infer(_ context.Context, r Request) (json.RawMessage, error) {
	c.system = r.SystemPrompt
	return json.RawMessage(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`), nil
}
