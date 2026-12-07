// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const (
	amendJSON  = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"AMEND_WORK"}]}`
	answerJSON = `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"time","value":"18:15"}]}]}`
)

// A model that uses an act the context does not allow is told so, once, and asked again: "the taxi at 18:15" while a value of the taxi is
// asked is an answer, and AMEND_WORK is only for work that is open (measured: qwen3:8b wrote it anyway, with nothing open). The correction is
// our text, never the person's; the second answer is taken.
func TestAnActTheContextDoesNotAllowIsCorrectedOnce(t *testing.T) {
	m := &fakeModel{answers: []any{json.RawMessage(amendJSON), json.RawMessage(answerJSON)}}
	in, err := (Interpreter{Model: m}).InterpretWith(context.Background(), "the taxi at 18:15", nil, nil,
		Open{Fields: []OpenField{{Field: "time", Description: "the time of the taxi"}}})
	if err != nil || m.calls != 2 {
		t.Fatalf("calls %d, err %v", m.calls, err)
	}
	if in.Acts[0].Kind != ActAnswerInput {
		t.Errorf("the corrected answer was not taken: %+v", in.Acts)
	}
	if !strings.Contains(m.last.Correction, "AMEND_WORK") || !strings.Contains(Render(m.last), "<correction>") {
		t.Errorf("the second request carries no correction: %q", m.last.Correction)
	}
}

// What is allowed is not corrected, and a model that repeats the mistake is not failed: the caller, who knows the state, decides what the
// act means. No more than one correction is made.
func TestAnAllowedActIsNotCorrectedAndARepeatedMistakeIsKept(t *testing.T) {
	m := &fakeModel{answers: []any{json.RawMessage(amendJSON)}}
	in, err := (Interpreter{Model: m}).InterpretWith(context.Background(), "make it eight", nil, nil, Open{Work: []string{"book a table"}})
	if err != nil || m.calls != 1 || in.Acts[0].Kind != ActAmendWork {
		t.Fatalf("an amendment of open work was corrected: calls %d, %+v (%v)", m.calls, in.Acts, err)
	}
	m = &fakeModel{answers: []any{json.RawMessage(amendJSON)}}
	in, err = (Interpreter{Model: m}).InterpretWith(context.Background(), "x y z", nil, nil, Open{Fields: []OpenField{{Field: "time"}}})
	if err != nil || m.calls != 2 || in.Acts[0].Kind != ActAmendWork {
		t.Fatalf("a repeated mistake: calls %d, %+v (%v)", m.calls, in.Acts, err)
	}
}

// Without anything open, answers, yes and no are not allowed either, and the correction names what is allowed there.
func TestEveryActThatNeedsSomethingOpenIsCheckedAgainstIt(t *testing.T) {
	for _, tc := range []struct {
		kind string
		open Open
		bad  bool
	}{
		{ActAnswerInput, Open{}, true},
		{ActAnswerInput, Open{Input: []string{"a"}}, false},
		{ActAnswerInput, Open{Fields: []OpenField{{Field: "f"}}}, false},
		{ActApprove, Open{}, true},
		{ActApprove, Open{Approval: []string{"x"}}, false},
		{ActReject, Open{}, true},
		{ActReject, Open{Approval: []string{"x"}}, false},
		{ActAmendWork, Open{}, true},
		{ActAmendWork, Open{Work: []string{"w"}}, false},
		{ActRequestWork, Open{}, false},
		{ActSocial, Open{}, false},
		{ActCancelWork, Open{}, false},
	} {
		in := Interpretation{Acts: []Act{{Key: "a", Kind: tc.kind}}}
		if got := contextViolation(in, tc.open); (got != "") != tc.bad {
			t.Errorf("%s with %+v: violation %q, want violation %v", tc.kind, tc.open, got, tc.bad)
		}
	}
}
