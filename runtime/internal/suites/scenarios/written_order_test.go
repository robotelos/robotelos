//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Issue 495: the planner wrote a table, a taxi there and a taxi back, and only the taxi back depends on the table. The steps that are
// ready run in the order the planner wrote them, so the table is sent first and its refusal stops the run before any taxi is sent.

const tableAndTwoTaxisRequest = "Book a table for four at Luigi's on Friday at 19:00 with a taxi there and a taxi back."

// tableAndTwoTaxis is the proposal of issue 495 with its steps in the order given: each one is a step of the plan, and only
// book_taxi_back depends on reserve_table.
func tableAndTwoTaxis(order ...string) string {
	all := map[string]string{
		"reserve_table": `{"key": "reserve_table", "capability": "restaurant.reserve", "input": {"date": "2030-06-14", "party_size": 4, "time": "19:00", "restaurant_name": "Luigi's"},
		  "dependsOn": [], "produces": {"reserve_table.status": "status"}}`,
		"book_taxi_to": `{"key": "book_taxi_to", "capability": "taxi.book", "input": {"date": "2030-06-14", "time": "18:30", "destination": "Luigi's"},
		  "dependsOn": [], "produces": {"book_taxi_to.status": "status"}}`,
		"book_taxi_back": `{"key": "book_taxi_back", "capability": "taxi.book", "input": {"date": "2030-06-14", "time": "22:00"},
		  "dependsOn": ["reserve_table"], "produces": {"book_taxi_back.status": "status"}}`,
	}
	var steps []string
	for _, k := range order {
		steps = append(steps, all[k])
	}
	return `{"planFormat": "semantic-v1", "intent": "GOAL",
	  "goal": {"statement": "A table and two taxis for Friday",
	           "successCriteria": [{"key": "table", "fact": "reserve_table.status", "op": "equals", "value": "confirmed"},
	                               {"key": "there", "fact": "book_taxi_to.status", "op": "equals", "value": "confirmed"},
	                               {"key": "back", "fact": "book_taxi_back.status", "op": "equals", "value": "confirmed"}]},
	  "steps": [` + strings.Join(steps, ",") + `]}`
}

// writtenOrderRun runs the proposal with the table refused and returns the steps in the order they were sent and the operations.
func writtenOrderRun(t *testing.T, proposal string) ([]string, string) {
	t.Helper()
	w := plannerWorld(t, proposal)
	e := &evening{refuse: "reserve_table", inner: map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi}}
	w.providers = map[string]engine.Provider{}
	for c := range e.inner {
		w.providers[c] = e.provider(c)
	}
	w.interp.On(tableAndTwoTaxisRequest, InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.Start(w.ctx, "concierge", "Evening")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, tableAndTwoTaxisRequest); err != nil {
		t.Fatal(err)
	}
	// A refusal with nothing done stops the run; with an effect already made (the taxi first) it pauses the run for a revision.
	w.eventually("the refusal of the table to be settled", func() bool {
		return strings.Contains(w.operations(), "reserve_table:FAILED") && w.str(`SELECT status FROM robotelos_engine_runs`) != "RUNNING" ||
			w.stopReport() != "" && w.str(`SELECT coalesce(max(state), '') FROM robotelos_engine_operations WHERE op_key = 'r/stop/refused'`) == "SUCCEEDED"
	})
	return e.order(), w.operations()
}

func TestATableWrittenFirstAndRefusedSendsNoTaxi(t *testing.T) {
	sent, ops := writtenOrderRun(t, tableAndTwoTaxis("reserve_table", "book_taxi_to", "book_taxi_back"))
	if !slices.Equal(sent, []string{"reserve_table"}) {
		t.Errorf("sent %v, want only the table: it was written first", sent)
	}
	if ops != "reserve_table:FAILED" {
		t.Errorf("operations %q, want no taxi operation at all", ops)
	}
}

// A revision puts the steps that stay before the new ones (issue 495). The restaurant takes the table back while the taxi waits for
// the yes; the taxi is not touched by the change and stays, still pending, and the revision adds a table an hour later that does not
// depend on it. The kept taxi, which the person is being asked about, is sent before the new table, not overtaken by it.
func TestAKeptPendingStepIsSentBeforeAStepTheRevisionAdded(t *testing.T) {
	w, _ := factWorld(t, TableAndTaxi, LaterTable)
	e := &evening{inner: map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi}}
	for c := range e.inner {
		w.providers[c] = e.provider(c)
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(askToGo, "yes or no")
	w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
	if err := w.factChanged("table.status", "confirmed", "cancelled", "evt_gone"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the plan to be revised", func() bool { return w.str(`SELECT plan_revision FROM robotelos_engine_runs`) == "2" })
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if sent := e.order(); !slices.Equal(sent, []string{"table", "taxi", "table_later"}) {
		t.Errorf("sent %v, want the table, then the kept taxi, then the new table", sent)
	}
}

// The limit of the fix: the written order is only a tie-break. A taxi written before the table, without a dependency on it, is
// still sent before the table is refused.
func TestATaxiWrittenFirstWithoutADependencyIsStillSent(t *testing.T) {
	sent, ops := writtenOrderRun(t, tableAndTwoTaxis("book_taxi_to", "reserve_table", "book_taxi_back"))
	if !slices.Equal(sent, []string{"book_taxi_to", "reserve_table"}) {
		t.Errorf("sent %v, want the taxi there and then the table, as written", sent)
	}
	if ops != "book_taxi_to:SUCCEEDED,reserve_table:FAILED" {
		t.Errorf("operations %q", ops)
	}
}
