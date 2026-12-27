//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Answering what the assistant asked is not changing one's mind (robotelos/robotelos#1011): the answers to its questions do not count
// against the number of times a person may change the plan of the same work.

// SecondTableLater is what the planner answers when the person wants one late table instead.
const SecondTableLater = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Two tables"},"steps":[` +
	`{"key":"table3","capability":"restaurant.reserve","input":{"date":"2030-06-14","time":"22:00","party_size":2},` +
	`"provenance":{"date":{"source":"user","confidence":1,"quote":"2030-06-14"},"time":{"source":"user","confidence":1,"quote":"22:00"},"party_size":{"source":"user","confidence":1,"quote":"2"}}}]}`

// Two rounds of questions are answered, each of which fills the plan, and then the person changes their mind for the first time.
func TestAnsweredQuestionsDoNotUseUpTheChangesOfThePlan(t *testing.T) {
	const request, change = "Book two tables", "Just one table at 22:00 on 2030-06-14 for 2"
	// The first plan takes two calls of the planner; the third is the change.
	w := plannerWorld(t, twoTables(), twoTables(), SecondTableLater)
	w.interp.On(request, InterpretWork).
		On("the first table", InterpretValues("table1.date", "2030-06-14", "table1.time", "19:00", "table1.party_size", "4")).
		On("the second table", InterpretValues("table2.date", "2030-06-14", "table2.time", "21:00", "table2.party_size", "2"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("both tables to wait", func() bool { return w.openObligations() == 2 })
	c.send("the first table")
	w.approveUntil("the second round to be told", func() bool { return w.roundReports() == 1 })
	c.send("the second table")
	w.eventually("the second table to wait for its yes", func() bool {
		return w.openObligations() == 0 && w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1
	})
	if got := w.str(`SELECT plan_revision FROM robotelos_engine_runs`); got != "3" {
		t.Fatalf("the plan is at revision %s after two answers, want 3: the scenario must fill the plan twice", got)
	}

	// The first change the person makes in words is planned: no answer counted against it.
	if err := w.amend(change, "evt_later"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the change to be decided", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'REPLAN' AND status <> 'PENDING'`) == 1
	})
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'REPLAN'`); got != "APPLIED/REVISED" {
		t.Fatalf("the first change in words was %s, want APPLIED/REVISED: answers are not changes", got)
	}
}
