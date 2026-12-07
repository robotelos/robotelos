// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/simuser"
)

// scriptedModel answers in turn and keeps what it was shown.
type scriptedModel struct {
	answers []string
	shown   []string
}

func (m *scriptedModel) Propose(_ context.Context, _, user string, _ json.RawMessage) (json.RawMessage, error) {
	m.shown = append(m.shown, user)
	if len(m.shown) > len(m.answers) {
		return nil, errors.New("no more answers")
	}
	return json.RawMessage(m.answers[len(m.shown)-1]), nil
}

func TestASpecWithAUserBlockIsPlayedByAModelUser(t *testing.T) {
	s := simulatedSpec("model-user", 5, 10, evals.Criterion{Kind: evals.CritAgentSaid, Value: "You said: we are 4"})
	s.User = &evals.UserBlock{Mode: evals.UserModel, Goal: "Book a table.", Facts: []evals.UserFact{{ID: "party", About: "how many people", Value: "4"}}}
	answers := []string{
		`{"action":"say","text":"we are 4","choice":"","facts_used":["party"]}`,
		`{"action":"done","text":"","choice":"","facts_used":[]}`,
	}
	play := func(budget int) (e2e.RunResult, *scriptedModel, *simuser.ModelUser) {
		m := &scriptedModel{answers: answers}
		u, err := simuser.New(simuser.Config{Model: m, Block: *s.User, Budget: budget})
		if err != nil {
			t.Fatal(err)
		}
		o := fast
		o.SimulatedUser = func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser { return u }
		return runOneChecked(t, userTarget(t), s, o), m, u
	}

	run, m, u := play(0)
	if run.Verdict != evals.VerdictPass || stopOf(t, run) != evals.StopDone || strings.Join(userSaid(run), "|") != "hello|we are 4" {
		t.Fatalf("%v %q %q", run.Verdict, run.Error, userSaid(run))
	}
	if len(m.shown) != 2 || !strings.Contains(m.shown[1], "Service: You said: we are 4") {
		t.Errorf("the model is shown the conversation: %q", m.shown)
	}
	if st := u.Stats(); st.Turns != 2 || st.ModelCalls != 2 || !slices.Equal(st.FactsUsed, []string{"party"}) {
		t.Errorf("%+v", st)
	}

	run, m, _ = play(1)
	if run.Verdict != evals.VerdictIncomplete || stopOf(t, run) != evals.StopUserBudget || len(m.shown) != 1 || len(userSaid(run)) != 2 {
		t.Fatalf("%v %q %q after %d calls", run.Verdict, run.Error, userSaid(run), len(m.shown))
	}
}
