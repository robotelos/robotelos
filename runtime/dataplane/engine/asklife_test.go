// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAQuestionLivesAsLongAsItsAnswerIsOfUse(t *testing.T) {
	now := time.Date(2030, 6, 15, 2, 0, 0, 0, time.UTC)
	in := now.Add
	const usual = 30 * time.Minute
	for _, c := range []struct {
		name           string
		matters, round time.Time
		limit, want    time.Duration
	}{
		{"nothing is known", time.Time{}, time.Time{}, MaxQuestionLife, usual},
		{"a table in the evening", in(17 * time.Hour), time.Time{}, MaxQuestionLife, 17 * time.Hour},
		{"a table next month", in(700 * time.Hour), time.Time{}, MaxQuestionLife, MaxQuestionLife},
		{"a taxi in ten minutes", in(10 * time.Minute), time.Time{}, MaxQuestionLife, 10 * time.Minute},
		{"an agent that waits three days", in(700 * time.Hour), time.Time{}, 72 * time.Hour, 72 * time.Hour},
		{"an agent that waits three days, a taxi in five hours", in(5 * time.Hour), time.Time{}, 72 * time.Hour, 5 * time.Hour},
		{"an agent that waits two hours", in(17 * time.Hour), time.Time{}, 2 * time.Hour, 2 * time.Hour},
		{"an agent that waits ten minutes, nothing known", time.Time{}, time.Time{}, 10 * time.Minute, 10 * time.Minute},
		{"a time that is past", in(-time.Hour), time.Time{}, MaxQuestionLife, usual},
		{"a daily round", time.Time{}, in(20 * time.Hour), MaxQuestionLife, 20 * time.Hour},
		{"a round every ten minutes", time.Time{}, in(10 * time.Minute), MaxQuestionLife, usual},
		{"a round with a matter before the next", in(3 * time.Hour), in(20 * time.Hour), MaxQuestionLife, 3 * time.Hour},
		{"a round with a matter after the next", in(30 * time.Hour), in(20 * time.Hour), MaxQuestionLife, 20 * time.Hour},
	} {
		if got := lifeUntil(now, c.matters, c.round, usual, c.limit); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

type limits map[string]time.Duration

func (l limits) Admit(_ context.Context, _, agent, _ string, _ Origin) (Agent, error) {
	switch agent {
	case "gone":
		return Agent{}, ErrRefused
	case "unread":
		return Agent{}, errors.New("the database is down")
	}
	return Agent{QuestionLimit: l[agent]}, nil
}

// Each agent of an installation has its own limit (robotelos/robotelos#1067).
func TestEveryAgentHasItsOwnQuestionLimit(t *testing.T) {
	e := &Engine{cfg: Config{Agents: limits{"travel": 72 * time.Hour, "errands": time.Hour}, InputTTL: 2 * time.Hour}}
	for agent, want := range map[string]time.Duration{"travel": 72 * time.Hour, "errands": time.Hour, "silent": MaxQuestionLife, "gone": MaxQuestionLife, "": MaxQuestionLife} {
		st := &runState{}
		st.Request.AgentID = agent
		if got, err := e.questionLimit(t.Context(), st); err != nil || got != want {
			t.Errorf("agent %q: %s, %v, want %s", agent, got, err, want)
		}
		// The time that the operator set holds within the limit of the agent.
		if got, err := e.inputTTL(t.Context(), st); err != nil || got != min(2*time.Hour, want) {
			t.Errorf("agent %q: a question without a known time lives %s, %v", agent, got, err)
		}
	}
	st := &runState{}
	st.Request.AgentID = "unread"
	if _, err := e.questionLimit(t.Context(), st); err == nil {
		t.Error("a release that cannot be read was taken for one that says nothing")
	}
}
