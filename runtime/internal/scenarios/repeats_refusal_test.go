//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Issue #293, part A: a revision that only repeats a step the restaurant refused with evidence is rejected by code.

// TwoRefusedThenTaxi tries a table for two (the restaurant refuses it with evidence), then one for three, then a taxi that waits for
// the person's yes: the run is going on, with a refusal behind it.
const TwoRefusedThenTaxi = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for two or three at 19:00 on 2030-06-15 and a taxi at 18:30"},
  "steps":[{"key":"try_two","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
           {"key":"try_three","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":3}},
           {"key":"by_taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"},"dependsOn":["table"]}],
  "alternatives":[{"key":"table","branches":["try_two","try_three"]}]}`

// TwoAgain asks for the table that was refused, under another key.
const TwoAgain = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for two at 19:00"},
  "steps":[{"key":"two_again","capability":"restaurant.reserve","input":{"time":"19:00","party_size":2,"date":"2030-06-15"}}]}`

// TwoOnceMore is the same request under a third key.
const TwoOnceMore = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table for two at 19:00"},
  "steps":[{"key":"two_once_more","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}}]}`

const askTableAndTaxi = "Book a table for two or three at 19:00 on 2030-06-15 and a taxi at 18:30"

func refusalWorld(t *testing.T, answers ...string) (*world, *evidenceRestaurantByParty, *walker) {
	t.Helper()
	w := plannerWorld(t, answers...)
	w.catalog = transportCatalog(t)
	w.interp.On(askTableAndTaxi, InterpretWork)
	p := &evidenceRestaurantByParty{Restaurant: w.rest, refuse: map[int]bool{2: true}}
	walk := &walker{}
	w.providers = map[string]engine.Provider{"restaurant.reserve": p, "taxi.book": w.taxi, "route.walk": walk}
	return w, p, walk
}

// The planner proposes the refused table again, is told by code, and answers with something else; the process dies after the first call
// of the revision, and the call is made again with the same recorded input, refused steps included.
func TestARevisionThatRepeatsARefusedStepIsRepairedEvenAcrossACrash(t *testing.T) {
	w, p, walk := refusalWorld(t, TwoRefusedThenTaxi, TwoAgain, TwoAgain, OnFootInstead)
	a := w.start(w.engine("engine-A", crashAt("mr1/", true)))
	w.ask(askTableAndTaxi, "yes or no")
	w.eventually("the refusal, the table for three and the approval", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_two' AND state = 'FAILED' AND outcome_code = 'NOT_APPLIED'`) == 1 &&
			w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_three' AND state = 'SUCCEEDED'`) == 1 &&
			w.approvalStatus() == "OPEN/"
	})
	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	w.crashed(a)
	w.start(w.engine("engine-B", engine.Hooks{}))
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/cmd_%/_'`); n != 2 {
		t.Errorf("two planning Operations of the revision, under the key of the command: %d", n)
	}
	refused := w.str(`SELECT input::jsonb -> 'input' -> 'refused' FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/cmd_%/1'`)
	if !strings.Contains(refused, "restaurant.reserve") || !strings.Contains(refused, `\"party_size\": 2`) && !strings.Contains(refused, `\"party_size\":2`) {
		t.Errorf("the first call of the revision holds the refused table: %s", refused)
	}
	if strings.Contains(refused, "party_size\":3") || strings.Contains(refused, "taxi") {
		t.Errorf("only what was refused with evidence is in the list: %s", refused)
	}
	if again := w.str(`SELECT input::jsonb -> 'input' -> 'refused' FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/cmd_%/2'`); again != refused {
		t.Errorf("the repair carries the same list: %s, was %s", again, refused)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/cmd_%/2' AND input::text LIKE '%REPEATS_REFUSAL%'`); n != 1 {
		t.Errorf("the second call tells the planner that it repeated a refusal: %d", n)
	}
	if p.seen(p.invoked, 2) != 1 {
		t.Errorf("the refused table was sent once and never again: %d", p.seen(p.invoked, 2))
	}
	if walk.calls.Load() != 1 {
		t.Errorf("the repaired plan was carried out: %d", walk.calls.Load())
	}
	if got := w.str(`SELECT status || '/' || outcome FROM robotelos_engine_commands WHERE kind = 'REPLAN'`); got != "APPLIED/REVISED" {
		t.Errorf("the change was applied: %s", got)
	}
}

// The planner keeps proposing the refused table: the change is refused, nothing is sent, and the person is told. A second change is then
// planned afresh, with a new planning call, instead of being judged on the answers of the first.
func TestAChangeThatOnlyRepeatsARefusalIsRefusedAndTheNextChangeIsPlannedAfresh(t *testing.T) {
	w, p, walk := refusalWorld(t, TwoRefusedThenTaxi, TwoAgain, TwoOnceMore, OnFootInstead)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(askTableAndTaxi, "yes or no")
	w.eventually("the refusal, the table for three and the approval", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_two' AND state = 'FAILED' AND outcome_code = 'NOT_APPLIED'`) == 1 &&
			w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%/try_three' AND state = 'SUCCEEDED'`) == 1 &&
			w.approvalStatus() == "OPEN/"
	})
	if err := w.amend("Two people after all", "evt_two"); err != nil {
		t.Fatal(err)
	}
	c.hear("cannot")
	w.eventually("the change to be rejected", func() bool {
		return w.str(`SELECT status FROM robotelos_engine_commands WHERE kind = 'REPLAN'`) == "REJECTED"
	})
	if n := w.model.Calls(); n != 3 {
		t.Errorf("the planner was asked for the plan and twice for the change: %d", n)
	}
	if p.seen(p.invoked, 2) != 1 {
		t.Errorf("the refused table was not sent again: %d", p.seen(p.invoked, 2))
	}
	if got := w.approvalStatus(); got != "OPEN/" {
		t.Errorf("the work goes on as it was: %s", got)
	}

	if err := w.amend(amendment, "evt_walk"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	if n := w.model.Calls(); n != 4 {
		t.Errorf("the second change made a planning call of its own: %d", n)
	}
	if n := w.count(`SELECT count(DISTINCT split_part(op_key, '/', 2)) FROM robotelos_engine_operations WHERE op_key LIKE 'mr1/%'`); n != 2 {
		t.Errorf("each change has its own planning Operations: %d", n)
	}
	if walk.calls.Load() != 1 || p.seen(p.invoked, 2) != 1 {
		t.Errorf("the second change was carried out and the refused table never sent again: walk %d, two %d", walk.calls.Load(), p.seen(p.invoked, 2))
	}
}
