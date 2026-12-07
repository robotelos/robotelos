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

type seeing struct {
	answers map[string]string
	seen    []interaction.Request
}

func (s *seeing) Infer(_ context.Context, r interaction.Request) (json.RawMessage, error) {
	s.seen = append(s.seen, r)
	return json.RawMessage(s.answers[r.TurnText]), nil
}

// A turn that comes while the assistant waits for a yes or a no is labelled as one, and the model is
// told what the person is asked to approve.
func TestAYesOrANoIsALabelAndTheModelIsToldWhatIsAsked(t *testing.T) {
	m := &seeing{answers: map[string]string{
		"yes please": `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"APPROVE"}]}`,
		"better not": `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"REJECT"}]}`,
	}}
	cs := []evalkit.Case{
		{ID: "yes", Say: "yes please", Want: evalkit.Approve, OpenApproval: []string{"Books a taxi at 18:30"}},
		{ID: "no", Say: "better not", Want: evalkit.Reject, OpenApproval: []string{"Books a taxi at 18:30"}},
	}
	r := evalkit.RunInterpreter(context.Background(), m, cs, evalkit.Options{K: 1})
	if r.Metrics.Exact != 2 {
		t.Errorf("both turns are labelled right: %+v", r.Metrics)
	}
	for _, req := range m.seen {
		if len(req.OpenApproval) != 1 || len(req.OpenInput) != 0 {
			t.Errorf("the model is told what is asked: %+v", req)
		}
	}
}

func TestADatasetMayLabelATurnAsAYesOrANo(t *testing.T) {
	raw := `{"version":1,"cases":[{"id":"a","say":"yes","want":"approve","openApproval":["Books a taxi"]},{"id":"b","say":"no","want":"reject","openApproval":["Books a taxi"]}]}`
	cs, err := evalkit.DecodeCases([]byte(raw))
	if err != nil || len(cs) != 2 || len(cs[0].OpenApproval) != 1 {
		t.Errorf("a case may carry what is asked for approval: %+v %v", cs, err)
	}
}

func TestAChangeOfTheWorkIsALabelAndTheModelIsToldWhatIsOpen(t *testing.T) {
	m := &seeing{answers: map[string]string{
		"forget the taxi, i will walk": `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"AMEND_WORK"}]}`,
	}}
	cs := []evalkit.Case{{ID: "amend", Say: "forget the taxi, i will walk", Want: evalkit.Amend, OpenWork: []string{"Get to the restaurant by taxi"}}}
	r := evalkit.RunInterpreter(context.Background(), m, cs, evalkit.Options{K: 1})
	if r.Metrics.Exact != 1 {
		t.Errorf("labelled right: %+v", r.Metrics)
	}
	if len(m.seen) != 1 || len(m.seen[0].OpenWork) != 1 {
		t.Errorf("the model is told what is open: %+v", m.seen)
	}
}
