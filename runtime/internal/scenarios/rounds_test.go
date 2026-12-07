//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Issue 37 (owner decision): the person is asked in rounds of at most five values. No step with a missing value is ever sent, and
// nothing is booked before every value of the step is given. A round holds whole steps, in plan order, while the number of asks stays
// at or under five; a step with more asks forms a round of its own. The next round is told when the earlier one is answered. The
// narrator writes every question: the code adds no sentence of its own. The scripted planner and interpreter stand for the model.

// twoTables is two tables of three missing values each, the second after the first: six asks, so two rounds of one whole step.
func twoTables() string {
	prov := `"provenance":{"date":{"source":"default","confidence":0,"quote":""},"time":{"source":"default","confidence":0,"quote":""},"party_size":{"source":"default","confidence":0,"quote":""}}`
	in, in2 := `"input":{"date":"2030-06-14","time":"00:00","party_size":1}`, `"input":{"date":"2030-06-15","time":"00:30","party_size":2}`
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Two tables"},"steps":[` +
		`{"key":"table1","capability":"restaurant.reserve",` + in + `,` + prov + `},` +
		`{"key":"table2","capability":"restaurant.reserve","dependsOn":["table1"],` + in2 + `,` + prov + `}]}`
}

// approveUntil says yes to every confirmation of a day that is asked, until cond holds. A day the person has just given is confirmed
// before a step is booked for it.
func (w *world) approveUntil(what string, cond func() bool) {
	w.t.Helper()
	n := 0
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		if w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1 {
			n++
			if err := w.decide("APPROVE", fmt.Sprintf("evt_round_yes_%d", n)); err != nil && !strings.Contains(err.Error(), "nothing to approve") {
				w.t.Fatal(err)
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	w.t.Fatalf("timed out waiting for %s:\n%s", what, w.liveState())
}

func (w *world) achievedWithApprovals() {
	w.t.Helper()
	w.approveUntil("the Goal", func() bool { return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 1 })
}

// roundOf is the round of each waiting step, as the engine recorded it (a question without one is in round 1).
func (w *world) roundsOf() string {
	return w.str(`SELECT string_agg(task_key || ':' || coalesce(payload::jsonb->>'round', '1'), ',' ORDER BY task_key)
	                FROM robotelos_engine_waits WHERE kind = 'INPUT' AND task_key <> ''`)
}

func (w *world) stepOps(step string) int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/' || $1`, step)
}

func (w *world) roundReports() int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/open/%'`)
}

// Seven values in three steps: five are asked first (the table and the taxi), and the two of the reminder in a second round, once the
// first is answered. The values are given one per message, in the order of the steps and in reverse. Nothing of a step is sent before
// its last value, and no step is sent with the planner's placeholder.
func TestRoundsSevenValuesAreAskedInTwoRoundsAndNothingIsSentEarly(t *testing.T) {
	type value struct{ field, value, message string }
	inOrder := []value{
		{"party_size", "4", "four people"},
		{"table.date", "2030-06-14", "the table on the 14th"},
		{"table.time", "19:00", "the table at 19:00"},
		{"taxi.date", "2030-06-14", "the taxi on the 14th"},
		{"taxi.time", "18:30", "the taxi at 18:30"},
		{"reminder.text", "Get ready", "remind me to get ready"},
		{"reminder.at", "2030-06-14T17:30:00", "remind me at 17:30"},
	}
	reversed := slices.Clone(inOrder)
	slices.Reverse(reversed)
	for name, order := range map[string][]value{"in_order": inOrder, "in_reverse": reversed} {
		t.Run(name, func(t *testing.T) {
			const request = "Book a table, a taxi and a reminder for Friday"
			w := plannerWorld(t, threeSteps([]string{"date", "time", "party_size"}, []string{"date", "time"}, []string{"text", "at"}))
			withReminder(w)
			w.interp.On(request, InterpretWork)
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("state: %s asked: %v interpreter calls: %d open: %v", w.liveState(), w.askedFacts(), w.interp.Calls(), w.interp.OpenInputs())
				}
			})
			last := map[string]int{}
			for i, v := range order {
				w.interp.On(v.message, InterpretValues(v.field, v.value))
				last[strings.Split(v.field, ".")[0]] = i
			}
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(request, "Quick question")
			w.eventually("all three steps to wait", func() bool { return w.openObligations() == 3 })

			if facts := w.askedFacts(); len(facts) != 1 || !slices.Equal(fieldsOf(facts[0]), []string{"date", "date", "party_size", "time", "time"}) {
				t.Fatalf("the person is asked once, for the five values of the first round: %v", facts)
			}
			if got := w.openOf(); got != `reminder:["at","text"],table:["date","party_size","time"],taxi:["date","time"]` {
				t.Errorf("every missing value is marked open, the sixth and seventh too: %s", got)
			}
			if got := w.roundsOf(); got != "reminder:2,table:1,taxi:1" {
				t.Errorf("rounds %s", got)
			}
			for i, v := range order {
				step := strings.Split(v.field, ".")[0]
				if step == "party_size" {
					step = "table"
				}
				versionBefore := w.count(`SELECT coalesce(max(version), 0) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND task_key = $1`, step)
				c.send(v.message)
				w.eventually("the answer to be recorded", func() bool {
					return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND task_key = $1 AND (status <> 'OPEN' OR version > $2)`, step, versionBefore) == 1
				})
				if name == "in_order" && i == 4 {
					// The first round is answered: the second is told as soon as the tree reaches the steps that wait (it holds every step while one lacks values).
					w.approveUntil("the second round to be told", func() bool { return w.roundReports() == 1 })
				}
				if i < last[step] && w.stepOps(step) != 0 {
					t.Fatalf("%s was sent after %d of 7 values, before its own last value", step, i+1)
				}
			}
			w.achievedWithApprovals()
			for step, want := range map[string]string{
				"table":    `{"date":"2030-06-14","party_size":4,"time":"19:00"}`,
				"taxi":     `{"date":"2030-06-14","time":"18:30"}`,
				"reminder": `{"at":"2030-06-14T17:30:00","text":"Get ready"}`,
			} {
				if got := w.opInput(step); got != want {
					t.Errorf("%s was sent with %s, want %s", step, got, want)
				}
			}
			wantReports := 1
			if name == "in_reverse" {
				wantReports = 0 // the reminder was answered before its round came: nothing is left to tell
			}
			if got := w.roundReports(); got != wantReports {
				t.Errorf("%d reports of a later round, want %d", got, wantReports)
			}
		})
	}
}

// Exactly five values: one round, as before. No report of a second round exists.
func TestRoundsFiveValuesAreOneRound(t *testing.T) {
	const request, answer = "Book a table and a taxi for Friday", "four people at 19:00, the taxi at 18:30, on the 14th"
	w := plannerWorld(t, tableAndTaxi())
	withReminder(w)
	w.interp.On(request, InterpretWork).On(answer, InterpretValues("table.date", "2030-06-14", "table.party_size", "4", "table.time", "19:00", "taxi.date", "2030-06-14", "taxi.time", "18:30"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table and the taxi to wait", func() bool { return w.openObligations() == 2 })
	if got := w.roundsOf(); got != "table:1,taxi:1" {
		t.Errorf("rounds %s, want one", got)
	}
	c.send(answer)
	w.achievedWithApprovals()
	if got := w.roundReports(); got != 0 {
		t.Errorf("%d reports of a later round, want none", got)
	}
	if got := len(w.askedFacts()); got != 1 {
		t.Errorf("the person was asked %d times, want once", got)
	}
}

// Three and three: the second step is a round of its own, whole. Its question is told after the first is answered, and it lives
// from then on for as long as a question does (the time it was opened with has been used up by the first round).
func TestRoundsTheSecondRoundHoldsTheWholeSecondStep(t *testing.T) {
	const request = "Book two tables"
	w := plannerWorld(t, twoTables())
	w.interp.On(request, InterpretWork).
		On("the first table", InterpretValues("table1.date", "2030-06-14", "table1.time", "19:00", "table1.party_size", "4")).
		On("the second table", InterpretValues("table2.date", "2030-06-14", "table2.time", "21:00", "table2.party_size", "2"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("both tables to wait", func() bool { return w.openObligations() == 2 })
	if got := w.roundsOf(); got != "table1:1,table2:2" {
		t.Fatalf("rounds %s", got)
	}
	if facts := w.askedFacts(); len(facts) != 1 || len(fieldsOf(facts[0])) != 3 {
		t.Fatalf("the first round asks the three values of the first table: %v", facts)
	}
	// A later round's question outlives the first round's, so that the run cannot lapse between the last answer of round 1 and the
	// telling of round 2.
	if w.str(`SELECT ((SELECT expires_at FROM robotelos_engine_waits WHERE task_key = 'table2') > (SELECT expires_at FROM robotelos_engine_waits WHERE task_key = 'table1'))::text`) != "true" {
		t.Error("the question of round 2 lapses no later than that of round 1")
	}
	// Make the second question nearly used up: telling the round must renew it.
	if _, err := w.admin.ExecContext(w.ctx, `UPDATE robotelos_engine_waits SET expires_at = now() + interval '1 minute' WHERE task_key = 'table2'`); err != nil {
		t.Fatal(err)
	}
	c.send("the first table")
	w.approveUntil("the second round to be told", func() bool { return w.roundReports() == 1 })
	w.eventually("the second round to ask the three values of the second table", func() bool {
		facts := w.askedFacts()
		return len(facts) >= 2 && len(fieldsOf(facts[len(facts)-1])) == 3
	})
	if got := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE task_key = 'table2' AND status = 'OPEN' AND expires_at > now() + interval '10 minutes'`); got != 1 {
		t.Errorf("the second question was not renewed when its round was told")
	}
	if got := w.stepOps("table2"); got != 0 {
		t.Errorf("the second table was sent before its values were given")
	}
	c.send("the second table")
	w.achievedWithApprovals()
	if n, _ := w.rest.Counts(); n != 2 {
		t.Errorf("%d tables, want 2", n)
	}
	if got := w.opInput("table2"); got != `{"date":"2030-06-14","party_size":2,"time":"21:00"}` {
		t.Errorf("the second table was sent with %s", got)
	}
}

// A question of the second round lapses like one of the first: the run ends and no step is sent, least of all with the planner's placeholder.
func TestRoundsALapsedSecondRoundSendsNothing(t *testing.T) {
	// The questions live for a few seconds: the first round is answered at once, and the second, renewed when it is told, lapses unanswered.
	w := plannerWorld(t, twoTables())
	w.inputTTL = 4 * time.Second
	w.interp.On("Book two tables", InterpretWork).
		On("the first table", InterpretValues("table1.date", "2030-06-14", "table1.time", "19:00", "table1.party_size", "4"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book two tables", "Quick question")
	w.eventually("both tables to wait", func() bool { return w.openObligations() == 2 })
	c.send("the first table")
	w.approveUntil("the second round to be told", func() bool { return w.roundReports() == 1 })
	w.approveUntil("the run to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'CANCELLED'`) == 1
	})
	if got := w.str(`SELECT status FROM robotelos_engine_waits WHERE task_key = 'table2'`); got != "EXPIRED" {
		t.Errorf("the second question is %s, want EXPIRED", got)
	}
	if got := w.stepOps("table2"); got != 0 {
		t.Errorf("the second table was sent although its question lapsed")
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); n != 0 {
		t.Errorf("%d steps were sent: the tree holds every step while one lacks values", n)
	}
}

// Part of the second round's values, given first, are kept; only the rest is asked, and the step goes out when the last is in.
func TestRoundsAPartialAnswerInTheSecondRoundIsKept(t *testing.T) {
	w := plannerWorld(t, twoTables())
	w.interp.On("Book two tables", InterpretWork).
		On("the first table", InterpretValues("table1.date", "2030-06-14", "table1.time", "19:00", "table1.party_size", "4")).
		On("the second table, four", InterpretValues("table2.party_size", "4")).
		On("the second table at 21:00 on the 14th", InterpretValues("table2.date", "2030-06-14", "table2.time", "21:00"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book two tables", "Quick question")
	w.eventually("both tables to wait", func() bool { return w.openObligations() == 2 })
	c.send("the first table")
	w.approveUntil("the second round to be told", func() bool { return w.roundReports() == 1 })
	c.send("the second table, four")
	w.eventually("only what is left to be asked", func() bool {
		for _, fact := range w.askedFacts() {
			if slices.Equal(fieldsOf(fact), []string{"date", "time"}) {
				return true
			}
		}
		return false
	})
	if got := w.stepOps("table2"); got != 0 {
		t.Errorf("the second table was sent with part of its values")
	}
	c.send("the second table at 21:00 on the 14th")
	w.achievedWithApprovals()
	if got := w.opInput("table2"); got != `{"date":"2030-06-14","party_size":4,"time":"21:00"}` {
		t.Errorf("the second table was sent with %s", got)
	}
}

// The value that does not fit into the first round, and the only one of its step: the step still waits for it and is not sent.
func TestRoundsAValueThatWasCutAloneStillHoldsItsStep(t *testing.T) {
	w := plannerWorld(t, threeSteps([]string{"date", "time", "party_size"}, []string{"date", "time"}, []string{"text"}))
	w.zone, w.now = "UTC", func() time.Time { return time.Date(2030, 6, 13, 10, 0, 0, 0, time.UTC) }
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("state: %s asked: %v", w.liveState(), w.askedFacts())
		}
	})
	withReminder(w)
	w.interp.On("Book a table, a taxi and a reminder for tomorrow at 17:30", InterpretWork).
		On("the table at 19:00 and the taxi at 18:30", InterpretValues("table.date", "2030-06-14", "table.party_size", "4", "table.time", "19:00", "taxi.date", "2030-06-14", "taxi.time", "18:30")).
		On("remind me to get ready", InterpretValues("reminder.text", "Get ready"))
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say("Book a table, a taxi and a reminder for tomorrow at 17:30", "Quick question")
	w.eventually("three steps to wait", func() bool { return w.openObligations() == 3 })
	if got := w.openOf(); !strings.Contains(got, `reminder:["text"]`) {
		t.Errorf("the value left out of the first round is marked open: %s", got)
	}
	c.send("the table at 19:00 and the taxi at 18:30")
	w.approveUntil("the second round to be told", func() bool { return w.roundReports() == 1 })
	w.eventually("the reminder question to be told", func() bool {
		facts := w.askedFacts()
		return len(facts) >= 2 && slices.Equal(fieldsOf(facts[len(facts)-1]), []string{"text"})
	})
	if got := w.stepOps("reminder"); got != 0 {
		t.Fatalf("the reminder was sent before its text was given")
	}
	c.send("remind me to get ready")
	w.achievedWithApprovals()
	if got := w.opInput("reminder"); got != `{"at":"2030-06-14T17:30:00","text":"Get ready"}` {
		t.Errorf("the reminder was sent with %s", got)
	}
}
