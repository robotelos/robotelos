// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestTheRouterHoldsNoWordsAndSendsEveryTurnButAnEmptyOneToTheInterpreter(t *testing.T) {
	// The code reads no language: a thank-you, a greeting and a request are all the interpreter's to classify.
	for _, s := range []string{
		"Thanks!", "thank you", "OK", "Hi", "good morning", "Bye!", "Danke", "hire a plumber", "thanks, and also book a table for two",
		"Book a table for two at 19:00", "what can you do?", "no", "nein",
	} {
		if r := Route(Turn{Text: s}); r.Kind != InterpretNeeded {
			t.Errorf("%q must go to the interpreter, got %+v", s, r)
		}
	}
	if r := Route(Turn{Text: " ... "}); r.Kind != NoDomainAction || r.Disposition != Silent {
		t.Errorf("an empty turn is silent: %+v", r)
	}
}

func TestDecodeIsStrictAndValidates(t *testing.T) {
	good := `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`
	if _, err := Decode([]byte(good)); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"unknown field":                     strings.Replace(good, `"acts"`, `"tools":["x"],"acts"`, 1),
		"a reply written by the classifier": strings.Replace(good, `"acts"`, `"responseHint":"Hi","acts"`, 1),
		"trailing data":                     good + `{}`,
		"wrong format":                      strings.Replace(good, "interaction-v1", "v0", 1),
		"unknown kind":                      strings.Replace(good, `"SOCIAL"`, `"APPROVAL_RESPONSE"`, 1),
		"bad disposition":                   strings.Replace(good, `"RESPOND"`, `"SHOUT"`, 1),
		"work without objective":            `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK"}]}`,
		"two works":                         `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"x"},{"key":"b","kind":"REQUEST_WORK","objective":"y"}]}`,
		"silent with work":                  `{"format":"interaction-v1","disposition":"SILENT","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"x"}]}`,
		"not json":                          `hello`,
	}
	for name, raw := range cases {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		} else if !errors.Is(err, ErrMalformed) && !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v is neither malformed nor invalid", name, err)
		}
	}
}

func interp(disposition string, acts ...Act) Interpretation {
	return Interpretation{Format: Format, Disposition: disposition, Acts: acts}
}

func TestDecideCreatesWorkOnlyFromARequestForWork(t *testing.T) {
	cases := []struct {
		name string
		in   Interpretation
		work bool
		say  bool
	}{
		{"small talk creates nothing", interp(Respond, Act{Key: "a", Kind: ActSocial}), false, true},
		{"a question creates nothing", interp(Respond, Act{Key: "a", Kind: ActQuestion, Question: "What is a goal?"}), false, true},
		{"silence says nothing", interp(Silent), false, false},
		{"waiting says nothing", interp(Wait), false, false},
		{"a request for work creates work", interp(Respond, Act{Key: "a", Kind: ActRequestWork, Objective: "reserve a table"}), true, true},
		{"thanks and work: work", interp(Respond, Act{Key: "a", Kind: ActSocial}, Act{Key: "b", Kind: ActRequestWork, Objective: "reserve"}), true, true},
	}
	for _, tc := range cases {
		got := Decide(tc.in)
		if got.Work != tc.work || (got.Disposition == Respond) != tc.say {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
	if out := Decide(interp(Silent)); len(out.Acts) != 0 {
		t.Errorf("a silent turn carries acts: %+v", out)
	}
}

type fakeModel struct {
	answers []any // json.RawMessage or error
	calls   int
	last    Request
}

func (m *fakeModel) Infer(_ context.Context, req Request) (json.RawMessage, error) {
	m.last = req
	a := m.answers[min(m.calls, len(m.answers)-1)]
	m.calls++
	if err, ok := a.(error); ok {
		return nil, err
	}
	return a.(json.RawMessage), nil
}

const okJSON = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`

func TestInterpreterRetriesTransientFailureAndReportsPersistentFailure(t *testing.T) {
	m := &fakeModel{answers: []any{errors.New("503"), json.RawMessage(okJSON)}}
	if _, err := (Interpreter{Model: m}).Interpret(context.Background(), "hello there friend", nil, nil); err != nil || m.calls != 2 {
		t.Fatalf("transient failure: %v after %d calls", err, m.calls)
	}
	m = &fakeModel{answers: []any{errors.New("503")}}
	if _, err := (Interpreter{Model: m}).Interpret(context.Background(), "x", nil, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("persistent failure: %v", err)
	}
	m = &fakeModel{answers: []any{json.RawMessage(`{"nonsense":true}`)}}
	if _, err := (Interpreter{Model: m}).Interpret(context.Background(), "x", nil, nil); !errors.Is(err, ErrBadOutput) {
		t.Fatalf("bad output: %v", err)
	}
}

func TestInterpreterBoundsWhatTheModelSees(t *testing.T) {
	m := &fakeModel{answers: []any{json.RawMessage(okJSON)}}
	var hist []HistoryItem
	for i := range 20 {
		hist = append(hist, HistoryItem{FromUser: i%2 == 0, Text: strings.Repeat("x", 2000)})
	}
	if _, err := (Interpreter{Model: m}).Interpret(context.Background(), strings.Repeat("y", 20000), hist, []string{"a.b"}); err != nil {
		t.Fatal(err)
	}
	if len(m.last.History) != 6 || len([]rune(m.last.History[0].Text)) != 500 || len([]rune(m.last.TurnText)) != 8192 {
		t.Errorf("history %d items of %d chars, turn %d chars", len(m.last.History), len([]rune(m.last.History[0].Text)), len([]rune(m.last.TurnText)))
	}
	if m.last.PromptVersion != PromptVersion || !strings.Contains(m.last.SystemPrompt, "interaction-v1") || !strings.HasPrefix(m.last.PromptVersion, "interaction-interpreter@") {
		t.Error("the request must carry the prompt and its version")
	}
}

// A model that is held to a strict schema fills every member of an act, also those that its kind
// does not use, and may repeat the key of an example. Neither reaches anything that runs: the words
// of a member of another kind are dropped, and the keys, which mean nothing, are made ours. What an
// act needs of its own kind is still required, and what the model may say is still bounded.
func TestAnActIsKeptWithoutTheMembersOfAnotherKindAndWithKeysOfOurOwn(t *testing.T) {
	for name, tt := range map[string]struct {
		raw  string
		want []Act
	}{
		"duplicate keys": {
			`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT"},{"key":"a","kind":"REQUEST_WORK","objective":"x"}]}`,
			[]Act{{Key: "a", Kind: ActAnswerInput}, {Key: "b", Kind: ActRequestWork, Objective: "x"}},
		},
		"no key": {
			`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"kind":"SOCIAL"}]}`,
			[]Act{{Key: "a", Kind: ActSocial}},
		},
		"a social act with an objective": {
			`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL","objective":"x"}]}`,
			[]Act{{Key: "a", Kind: ActSocial}},
		},
		"a question that also carries an objective": {
			`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"QUESTION","question":"q","objective":"x"}]}`,
			[]Act{{Key: "a", Kind: ActQuestion, Question: "q"}},
		},
		"a request that also carries a question": {
			`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"x","question":"q"}]}`,
			[]Act{{Key: "a", Kind: ActRequestWork, Objective: "x"}},
		},
		"a cancellation with null members": {
			`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"CANCEL_WORK","question":null,"objective":null}]}`,
			[]Act{{Key: "a", Kind: ActCancelWork}},
		},
	} {
		in, err := Decode([]byte(tt.raw))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(in.Acts) != len(tt.want) {
			t.Errorf("%s: %+v", name, in.Acts)
			continue
		}
		for i := range tt.want {
			if !reflect.DeepEqual(in.Acts[i], tt.want[i]) { // an act holds a list of values now, so it is no longer comparable with !=
				t.Errorf("%s: act %d is %+v, want %+v", name, i, in.Acts[i], tt.want[i])
			}
		}
	}
	// What an act needs of its own kind is still needed, even when the other member is filled.
	for name, raw := range map[string]string{
		"a question without its question": `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"QUESTION","objective":"x"}]}`,
		"a request without its objective": `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REQUEST_WORK","question":"q"}]}`,
		"more acts than the bound":        `{"format":"interaction-v1","disposition":"RESPOND","acts":[` + strings.Repeat(`{"key":"a","kind":"SOCIAL"},`, MaxActs) + `{"key":"z","kind":"SOCIAL"}]}`,
	} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
