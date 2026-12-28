// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/evalkit/e2e"
	"github.com/robotelos/robotelos/evalkit/evals"
)

// Ask judges one finished conversation for a runner that plays specs in process (robotelos/robotelos#974): the request, the effects and
// what the agent could use go with it, and without a judge nothing is asked.
func TestAskJudgesOneConversationWithItsRequest(t *testing.T) {
	m := &judgeModel{answer: `{"verdict":"PASS","reason":"it did what was asked"}`}
	j := &e2e.Judge{Model: m, Name: "judge"}
	tr := evals.Transcript{{Seq: 1, Role: "user", Text: "find me one"}, {Seq: 2, Role: "agent", Text: "Here is one."}}
	got := j.Ask(context.Background(), evals.RubricServesTheRequest, "find me one", tr, []e2e.JudgedEffect{{Capability: "x.read", Input: []byte(`{}`)}}, e2e.JudgedOffer{Capabilities: []string{"x.read", "y.write"}, Tried: []string{"y.write"}})
	if got.Verdict != "PASS" || got.Model != "judge" || len(m.users) != 1 {
		t.Fatalf("%+v after %d calls", got, len(m.users))
	}
	if !strings.Contains(m.users[0], `"request":"find me one"`) || !strings.Contains(m.users[0], `"capability":"x.read"`) ||
		!strings.Contains(m.users[0], `"capabilities":["x.read","y.write"]`) || !strings.Contains(m.users[0], `"tried":["y.write"]`) {
		t.Errorf("sent %s", m.users[0])
	}
	var none *e2e.Judge
	if got := none.Ask(context.Background(), evals.RubricServesTheRequest, "find me one", tr, nil, e2e.JudgedOffer{}); got.Verdict != "NOT_JUDGED" {
		t.Errorf("without a judge: %+v", got)
	}
}
