// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

func TestAnAnswerToAnOpenQuestionIsALabelOfItsOwn(t *testing.T) {
	in := interaction.Interpretation{Format: interaction.Format, Disposition: interaction.Respond, Acts: []interaction.Act{{Key: "a", Kind: interaction.ActAnswerInput}}}
	if got := evalkit.LabelOf(in); got != evalkit.Answer {
		t.Errorf("%q", got)
	}
}

// openSpy answers by whether a question was open: an answer when it was, chat when it was not.
type openSpy struct{ seen [][]string }

func (o *openSpy) Infer(_ context.Context, r interaction.Request) (json.RawMessage, error) {
	o.seen = append(o.seen, r.OpenInput)
	if len(r.OpenInput) > 0 {
		return json.RawMessage(`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT"}]}`), nil
	}
	return json.RawMessage(chatJSON), nil
}

func TestACaseCarriesTheOpenQuestionItsTurnWasSaidInto(t *testing.T) {
	m := &openSpy{}
	cs := []evalkit.Case{
		{ID: "a1", Say: "at 19:00", Want: evalkit.Answer, OpenInput: []string{"At what time the table is wanted"}},
		{ID: "c1", Say: "hi there", Want: evalkit.Chat},
	}
	r := evalkit.RunInterpreter(context.Background(), m, cs, evalkit.Options{K: 1})
	if r.Metrics.Exact != 2 {
		t.Errorf("%+v", r.Metrics)
	}
	if len(m.seen) != 2 || len(m.seen[0]) != 1 || len(m.seen[1]) != 0 {
		t.Errorf("only the case that has an open question tells it to the model: %v", m.seen)
	}
}

func TestAnAnswerIsNotWorkInTheConfusionOfTheWorkDecision(t *testing.T) {
	m := &openSpy{}
	r := evalkit.RunInterpreter(context.Background(), m, []evalkit.Case{
		{ID: "a1", Say: "at 19:00", Want: evalkit.Answer, OpenInput: []string{"x"}},
	}, evalkit.Options{K: 1})
	if r.Metrics.Work.FP != 0 || r.Metrics.Work.FN != 0 || r.Metrics.Work.TN != 1 {
		t.Errorf("an answer creates no work of its own: %+v", r.Metrics.Work)
	}
}

func TestAWishToStopIsALabelOfItsOwnUnlessItComesWithWork(t *testing.T) {
	cancel := interaction.Interpretation{Format: interaction.Format, Disposition: interaction.Respond, Acts: []interaction.Act{{Key: "a", Kind: interaction.ActCancelWork}}}
	if got := evalkit.LabelOf(cancel); got != evalkit.Cancel {
		t.Errorf("%q", got)
	}
	both := interaction.Interpretation{Format: interaction.Format, Disposition: interaction.Respond, Acts: []interaction.Act{
		{Key: "a", Kind: interaction.ActCancelWork}, {Key: "b", Kind: interaction.ActRequestWork, Objective: "book a table"},
	}}
	if got := evalkit.LabelOf(both); got != evalkit.Work {
		t.Errorf("a new request is work, whatever was stopped before it: %q", got)
	}
}
