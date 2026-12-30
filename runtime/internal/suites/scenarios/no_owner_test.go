//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// New work that nobody can own is not taken (ADR 0065 decision 2, robotelos/robotelos#594): the person is told in words that it was not
// started, and nothing of it is stored. Every sender of the protocol is authenticated, so the case is reached here by an agent that does
// not name itself, which leaves the work without an owner in the same way.
func TestNO1_WorkThatNobodyCanOwnIsNotStartedAndTheAnswerSaysSo(t *testing.T) {
	for name, ask := range map[string]string{"a table": "Book a table for two at 19:00", "a ride": "Get me a taxi to the station at 19:00"} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.interp.On(ask, InterpretWork)
			w.agent.AgentID = ""
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv, err := w.client.Start(w.ctx, "concierge", "Nobody")
			if err != nil {
				t.Fatal(err)
			}
			if err := conv.Send(w.ctx, ask); err != nil {
				t.Fatal(err)
			}
			w.eventually("the person to be told that nothing was started", func() bool {
				return slices.ContainsFunc(w.narr.Requests(), func(r narrator.Request) bool {
					return slices.ContainsFunc(r.Facts, func(f narrator.Fact) bool {
						return f.Kind == narrator.KindWorkLimit && f.Data["reason"] == "NOT_SIGNED_IN"
					})
				})
			})
			if n := w.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 0 {
				t.Errorf("%d runs were stored, want none", n)
			}
			if w.model.Calls() != 0 {
				t.Errorf("a planner was asked %d times", w.model.Calls())
			}
		})
	}
}

// Work from before owners goes on, but a schedule it plans is new work that nobody can own: none is set up, and the reason is told.
func TestNO2_WorkFromBeforeOwnersSetsUpNoSchedule(t *testing.T) {
	w := setupWorld(t, nil, standingAnswerOf(`{"task":"Tell me the status of the permit","everySeconds":7200}`))
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.submitWithoutStarter("Tell me the status of the permit every two hours")
	w.eventually("the reason to be told", func() bool {
		return slices.ContainsFunc(w.narr.Requests(), func(r narrator.Request) bool {
			return slices.ContainsFunc(r.Facts, func(f narrator.Fact) bool {
				return f.Kind == narrator.KindWorkLimit && f.Data["reason"] == "NOT_SIGNED_IN"
			})
		})
	})
	if n := w.standings(); n != 0 {
		t.Errorf("%d schedules were set up, want none", n)
	}
}
