// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
)

// A person who asks to hear the question again (robotelos/robotelos#522) makes the act REPEAT_QUESTION. It carries no words, and a yes
// in the same turn approves nothing: the person asked to hear what they would agree to.

const repeatJSON = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REPEAT_QUESTION"}]}`

func TestARequestToRepeatIsAnActWithoutWords(t *testing.T) {
	in, err := interaction.Decode([]byte(repeatJSON))
	if err != nil {
		t.Fatal(err)
	}
	if out := interaction.Decide(in); !out.Repeat || out.Approve || out.Answer || out.Work || out.Cancel {
		t.Errorf("a request to repeat does nothing else: %+v", out)
	}
	for name, raw := range map[string]string{
		"twice":   `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REPEAT_QUESTION"},{"key":"b","kind":"REPEAT_QUESTION"}]}`,
		"waiting": `{"format":"interaction-v1","disposition":"WAIT","acts":[{"key":"a","kind":"REPEAT_QUESTION"}]}`,
	} {
		if _, err := interaction.Decode([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestARepeatWithAYesApprovesNothingAndARepeatWithANoRejects(t *testing.T) {
	in, err := interaction.Decode([]byte(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REPEAT_QUESTION"},{"key":"b","kind":"APPROVE"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if out := interaction.Decide(in); !out.Repeat || out.Approve {
		t.Errorf("repeat and yes: %+v, want the repeat and no yes", out)
	}
	in, err = interaction.Decode([]byte(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REPEAT_QUESTION"},{"key":"b","kind":"REJECT"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if out := interaction.Decide(in); out.Repeat || !out.Reject {
		t.Errorf("repeat and no: %+v, want the no and no repeat", out)
	}
	in, err = interaction.Decode([]byte(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REPEAT_QUESTION"},{"key":"b","kind":"CANCEL_WORK"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if out := interaction.Decide(in); out.Repeat || !out.Cancel {
		t.Errorf("repeat and stop: %+v, want the stop", out)
	}
}

// Without a question that is open there is nothing to repeat: the model is told to use another act.
func TestARepeatNeedsAnOpenQuestion(t *testing.T) {
	for name, tc := range map[string]struct {
		open    interaction.Open
		correct bool
	}{
		"nothing open":     {interaction.Open{}, true},
		"an approval open": {interaction.Open{Approval: []string{"book a taxi"}}, false},
		"a value open":     {interaction.Open{Fields: []interaction.OpenField{{Field: "time", Description: "pick-up time", Assumed: "18:30"}}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := &recordingModel{answers: []string{repeatJSON, `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`}}
			if _, err := (interaction.Interpreter{Model: m}).InterpretWith(context.Background(), "say that again", nil, nil, tc.open); err != nil {
				t.Fatal(err)
			}
			corrected := len(m.reqs) == 2 && strings.Contains(m.reqs[1].Correction, "REPEAT_QUESTION")
			if corrected != tc.correct {
				t.Errorf("corrected %v, want %v (%d calls)", corrected, tc.correct, len(m.reqs))
			}
		})
	}
}

// recordingModel answers in turn and keeps each request.
type recordingModel struct {
	answers []string
	reqs    []interaction.Request
}

func (m *recordingModel) Infer(_ context.Context, req interaction.Request) (json.RawMessage, error) {
	m.reqs = append(m.reqs, req)
	a := m.answers[min(len(m.reqs)-1, len(m.answers)-1)]
	return json.RawMessage(a), nil
}
