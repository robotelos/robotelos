// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
)

// factRegistry has a table, a reminder, and two ways to get somewhere that serve the same purpose.
func factRegistry(t *testing.T) *Registry {
	t.Helper()
	defs := transportRegistry(t).List()
	reg, err := NewRegistry(append(defs, restaurantDef())...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// The plans the revisions below start from. The goal statement names every value a new step uses, so that the check of the values
// (planAsks) has nothing to ask and only the outcomes decide.
const (
	statement = "A table for 2, a taxi at 18:30 or 19:00, or the way to Luigi's, and a note"
	// tableThenTaxiOld: the taxi depends on the table, so a change of the table puts both in question.
	tableThenTaxiOld = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + statement + `"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"},"dependsOn":["table"]}]}`
	// twoTaxisOld: two rides that both depend on the table.
	twoTaxisOld = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + statement + `"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"},"dependsOn":["table"]},
	  {"key":"back_taxi","capability":"taxi.book","input":{"time":"19:00"},"dependsOn":["table"]}]}`
	// tableTaxiAndWalkOld: the way on foot does not depend on the table and is not touched by the change.
	tableTaxiAndWalkOld = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + statement + `"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"},"dependsOn":["table"]},
	  {"key":"walk","capability":"route.walk","input":{"to":"Luigi's"}}]}`
	// tableThenRideOld: the ride is a set of a taxi and the way on foot, after the table.
	tableThenRideOld = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"` + statement + `"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"},"dependsOn":["table"]},
	  {"key":"on_foot","capability":"route.walk","input":{"to":"Luigi's"},"dependsOn":["table"]}],
	  "alternatives":[{"key":"ride","branches":["by_taxi","on_foot"]}]}`
)

// revised is an answer of the planner for the rest of the work, made of the given steps.
func revised(steps ...string) json.RawMessage {
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[` + strings.Join(steps, ",") + `]}`)
}

const (
	tableLater = `{"key":"table_later","capability":"restaurant.book","input":{"party_size":2}}`
	taxiLater  = `{"key":"taxi_later","capability":"taxi.book","input":{"time":"19:00"},"dependsOn":["table_later"]}`
	walkLater  = `{"key":"walk_later","capability":"route.walk","input":{"to":"Luigi's"},"dependsOn":["table_later"]}`
	noteLater  = `{"key":"note","capability":"reminder.create","input":{"text":"a note","at":"2026-11-17T19:00:00"}}`
)

func dropped(keys ...string) []Issue {
	var out []Issue
	for i := 0; i+1 < len(keys); i += 2 {
		out = append(out, Issue{Code: CodeDroppedOutcome, Path: "outcomes." + keys[i], Detail: keys[i+1]})
	}
	return out
}

// After the restaurant took the table back (the table took effect and is stale, the taxi after it was never sent), the revision must
// still deliver every outcome the goal promised and has not durably reached.
func TestARevisionAfterAChangedFactKeepsEveryPromisedOutcome(t *testing.T) {
	reg := factRegistry(t)
	cases := []struct {
		name       string
		old        string
		kept       []string
		stale      []string
		answer     json.RawMessage
		wantKind   DecisionKind
		wantIssues []Issue
	}{
		{
			"the same capability covers the outcome", tableThenTaxiOld,
			[]string{"table"},
			[]string{"table"},
			revised(tableLater, taxiLater), DecidePlan, nil,
		},
		{
			"a capability that serves the same purpose and has an outcome covers it", tableThenTaxiOld,
			[]string{"table"},
			[]string{"table"},
			revised(tableLater, walkLater), DecidePlan, nil,
		},
		{
			"an outcome nothing covers is dropped and the planner is told which", tableThenTaxiOld,
			[]string{"table"},
			[]string{"table"},
			revised(tableLater), DecideAsk, dropped("by_taxi", "taxi.book"),
		},
		{
			"a step for another purpose does not cover it", tableThenTaxiOld,
			[]string{"table"},
			[]string{"table"},
			revised(tableLater, noteLater), DecideAsk, dropped("by_taxi", "taxi.book"),
		},
		{
			"the outcome of a stale step is demanded again, and the stale step cannot cover itself", tableThenTaxiOld,
			[]string{"table"},
			[]string{"table"},
			revised(`{"key":"taxi_later","capability":"taxi.book","input":{"time":"19:00"}}`), DecideAsk, dropped("table", "restaurant.book"),
		},
		{
			"one new step covers one outcome: two taxis need two", twoTaxisOld,
			[]string{"table"},
			[]string{"table"},
			revised(tableLater, taxiLater), DecideAsk, dropped("by_taxi", "taxi.book"),
		},
		{
			"two new taxis cover two taxis", twoTaxisOld,
			[]string{"table"},
			[]string{"table"},
			revised(tableLater, taxiLater, `{"key":"taxi_back","capability":"taxi.book","input":{"time":"18:30"},"dependsOn":["table_later"]}`), DecidePlan, nil,
		},
		{
			"a kept step covers only its own outcome", tableTaxiAndWalkOld,
			[]string{"table", "walk"},
			[]string{"table"},
			revised(tableLater), DecideAsk, dropped("by_taxi", "taxi.book"),
		},
		{
			"a set that goes is one outcome, covered by one step of a capability of it", tableThenRideOld,
			[]string{"table"},
			[]string{"table"},
			revised(tableLater, taxiLater), DecidePlan, nil,
		},
		{
			"a set that goes and is not covered is dropped as one outcome", tableThenRideOld,
			[]string{"table"},
			[]string{"table"},
			revised(tableLater), DecideAsk, dropped("ride", "route.walk,taxi.book"),
		},
		{
			"a new set is one unit and covers one outcome", twoTaxisOld,
			[]string{"table"},
			[]string{"table"},
			json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[` + tableLater + `,` +
				`{"key":"cab","capability":"taxi.book","input":{"time":"19:00"},"dependsOn":["table_later"]},` +
				`{"key":"feet","capability":"route.walk","input":{"to":"Luigi's"},"dependsOn":["table_later"]}],` +
				`"alternatives":[{"key":"ride2","branches":["cab","feet"]}]}`),
			DecideAsk, dropped("by_taxi", "taxi.book"),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			old := admitted(t, reg, c.old)
			d := NextFactRevision([]json.RawMessage{c.answer}, reg, When{}, old, c.kept, c.stale)
			if d.Kind != c.wantKind {
				t.Fatalf("decision %v, want %v: %+v", d.Kind, c.wantKind, d)
			}
			if c.wantKind == DecideAsk && !reflect.DeepEqual(d.Feedback, c.wantIssues) {
				t.Errorf("feedback %+v, want %+v", d.Feedback, c.wantIssues)
			}
			if !reflect.DeepEqual(d.Dropped, c.wantIssues) {
				t.Errorf("dropped %+v, want %+v", d.Dropped, c.wantIssues)
			}
		})
	}
}

// The person may drop part of the goal: a revision of their own words is not checked.
func TestThePersonsOwnChangeMayDropAnOutcome(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	if d := NextRevisionFor([]json.RawMessage{revised(tableLater)}, reg, When{}, old, []string{"table"}); d.Kind != DecidePlan || len(d.Dropped) != 0 {
		t.Errorf("a revision the person asked for may leave the taxi out: %+v", d)
	}
	if d := NextRevisionStale([]json.RawMessage{revised(tableLater)}, reg, When{}, old, []string{"table"}, []string{"table"}); d.Kind != DecidePlan {
		t.Errorf("only the revision of a changed fact checks the outcomes: %+v", d)
	}
}

// The order in which the steps are written does not change the result.
func TestTheOrderOfTheStepsDoesNotChangeWhichOutcomeIsDropped(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, twoTaxisOld)
	reordered := admitted(t, reg, `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"`+statement+`"},"steps":[
	  {"key":"back_taxi","capability":"taxi.book","input":{"time":"19:00"},"dependsOn":["table"]},
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"by_taxi","capability":"taxi.book","input":{"time":"18:30"},"dependsOn":["table"]}]}`)
	a := NextFactRevision([]json.RawMessage{revised(tableLater, taxiLater)}, reg, When{}, old, []string{"table"}, []string{"table"})
	b := NextFactRevision([]json.RawMessage{revised(taxiLater, tableLater)}, reg, When{}, reordered, []string{"table"}, []string{"table"})
	if !reflect.DeepEqual(a.Feedback, b.Feedback) || !reflect.DeepEqual(a.Feedback, dropped("by_taxi", "taxi.book")) {
		t.Errorf("the same outcome is dropped whatever the order: %+v, %+v", a.Feedback, b.Feedback)
	}
}

// When the planner leaves the outcome out again, or the revision ends otherwise after it did, the decision carries what was dropped,
// so that the engine stops the run instead of letting it go on as it was.
func TestADroppedOutcomeIsCarriedToTheDecisionThatEndsTheRevision(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	again := NextFactRevision([]json.RawMessage{revised(tableLater), revised(tableLater)}, reg, When{}, old, []string{"table"}, []string{"table"})
	if again.Kind != DecideStop || !reflect.DeepEqual(again.Dropped, dropped("by_taxi", "taxi.book")) {
		t.Errorf("the same outcome left out twice stops the repair and says which: %+v", again)
	}
	unsupported := json.RawMessage(`{"planFormat":"semantic-v2","status":"UNSUPPORTED","reason":"No capability can do that."}`)
	other := NextFactRevision([]json.RawMessage{revised(tableLater), unsupported}, reg, When{}, old, []string{"table"}, []string{"table"})
	if other.Kind != DecideUnsupported || !reflect.DeepEqual(other.Dropped, dropped("by_taxi", "taxi.book")) {
		t.Errorf("a later end of the revision still carries the outcome that was left out: %+v", other)
	}
	fixed := NextFactRevision([]json.RawMessage{revised(tableLater), revised(tableLater, taxiLater)}, reg, When{}, old, []string{"table"}, []string{"table"})
	if fixed.Kind != DecidePlan {
		t.Errorf("a repaired answer is admitted: %+v", fixed)
	}
	if got := RaisedDroppedOutcomes([]json.RawMessage{revised(tableLater)}, reg, When{}, old, []string{"table"}, []string{"table"}); !reflect.DeepEqual(got, dropped("by_taxi", "taxi.book")) {
		t.Errorf("what the answers so far left out: %+v", got)
	}
	if got := RaisedDroppedOutcomes(nil, reg, When{}, old, []string{"table"}, []string{"table"}); len(got) != 0 {
		t.Errorf("no answer leaves nothing out: %+v", got)
	}
}

// Without an answer there is nothing to decide on: the revision stops and nothing is reported as dropped.
func TestAFactRevisionWithoutAnAnswerStops(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	d := NextFactRevision(nil, reg, When{}, old, []string{"table"}, []string{"table"})
	if d.Kind != DecideStop || d.Reason == "" || len(d.Dropped) != 0 {
		t.Errorf("no answer stops with a reason and drops nothing: %+v", d)
	}
}

// An answer that cannot be read raises no issue of its own, and does not hide the outcome a later answer left out.
func TestAnUnreadableAnswerDoesNotHideALaterDroppedOutcome(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	answers := []json.RawMessage{json.RawMessage(`not json`), revised(tableLater)}
	if got := RaisedDroppedOutcomes(answers, reg, When{}, old, []string{"table"}, []string{"table"}); !reflect.DeepEqual(got, dropped("by_taxi", "taxi.book")) {
		t.Errorf("the taxi the second answer left out is still reported: %+v", got)
	}
}

// proposalOf is a revision that adds the given steps and promises the criteria of the given keys (copied from the criteria of old).
func proposalOf(old Plan, steps []ProposedStep, promised map[string]string) Revision {
	rev := Revision{}
	rev.Proposal.Steps = steps
	for _, s := range steps {
		rev.Added = append(rev.Added, s.Key)
	}
	for _, c := range old.Goal.Criteria {
		if k, ok := promised[c.Key]; ok {
			c.Key = k
			rev.Proposal.Goal.SuccessCriteria = append(rev.Proposal.Goal.SuccessCriteria, c)
		}
	}
	return rev
}

// The edges of the check of the outcomes: what it does not judge, and what does not count as a cover.
func TestDroppedOutcomesEdges(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)

	t.Run("nothing is demanded when every step is kept and none is stale", func(t *testing.T) {
		rev := Revision{Kept: []string{"table", "by_taxi"}}
		if got := DroppedOutcomes(old, rev, nil, reg); got != nil {
			t.Errorf("no outcome is in question: %+v", got)
		}
	})

	t.Run("a criterion no step promises is not judged", func(t *testing.T) {
		// The old plan has a third criterion, "ghost", that no step owns; the revision covers the table and the taxi.
		withGhost := old
		i := slices.IndexFunc(old.Goal.Criteria, func(c goals.Criterion) bool { return c.Key == "table" })
		ghost := old.Goal.Criteria[i]
		ghost.Key = "ghost"
		withGhost.Goal.Criteria = append(slices.Clone(old.Goal.Criteria), ghost)
		rev := proposalOf(old,
			[]ProposedStep{{Key: "table_later", Capability: "restaurant.book"}, {Key: "taxi_later", Capability: "taxi.book"}},
			map[string]string{"table": "table_later", "by_taxi": "taxi_later"})
		if got := DroppedOutcomes(withGhost, rev, []string{"table"}, reg); len(got) != 0 {
			t.Errorf("the criterion without a step is not reported: %+v", got)
		}
	})

	t.Run("an added step the revision does not promise covers nothing", func(t *testing.T) {
		// taxi_later is added, but the goal of the revision has no criterion for it.
		rev := proposalOf(old,
			[]ProposedStep{{Key: "table_later", Capability: "restaurant.book"}, {Key: "taxi_later", Capability: "taxi.book"}},
			map[string]string{"table": "table_later"})
		if got := DroppedOutcomes(old, rev, []string{"table"}, reg); !reflect.DeepEqual(got, dropped("by_taxi", "taxi.book")) {
			t.Errorf("a step without a promised outcome cannot stand for the taxi: %+v", got)
		}
	})

	t.Run("a demanded capability the catalog does not know is covered only by itself", func(t *testing.T) {
		taxi, _ := reg.Lookup("taxi.book")
		table, _ := reg.Lookup("restaurant.book")
		// bus.info has an outcome and serves transport, but taxi.book is gone from the catalog, so its purpose is unknown.
		cat := mapCatalog{"restaurant.book": table, "bus.info": {ID: "bus.info", Serves: taxi.Serves, Outcome: &Outcome{Field: "status", Op: "exists"}}}
		rev := proposalOf(old,
			[]ProposedStep{{Key: "table_later", Capability: "restaurant.book"}, {Key: "bus", Capability: "bus.info"}},
			map[string]string{"table": "table_later", "by_taxi": "bus"})
		if got := DroppedOutcomes(old, rev, []string{"table"}, cat); !reflect.DeepEqual(got, dropped("by_taxi", "taxi.book")) {
			t.Errorf("an unknown capability shares no purpose: %+v", got)
		}
		cat["taxi.book"] = taxi
		if got := DroppedOutcomes(old, rev, []string{"table"}, cat); len(got) != 0 {
			t.Errorf("once the catalog knows the taxi, the bus serves its purpose: %+v", got)
		}
	})
}

// mapCatalog is a catalog that does not check its entries, for a capability the registry would refuse.
type mapCatalog map[string]CapabilityDef

func (m mapCatalog) Lookup(id string) (CapabilityDef, bool) { d, ok := m[id]; return d, ok }
func (m mapCatalog) List() []CapabilityDef                  { return nil }

// A capability that serves the same purpose but cannot say that it succeeded (no outcome) does not cover an outcome.
func TestAPurposeWithoutAnOutcomeDoesNotCover(t *testing.T) {
	reg := factRegistry(t)
	old := admitted(t, reg, tableThenTaxiOld)
	taxi, _ := reg.Lookup("taxi.book")
	table, _ := reg.Lookup("restaurant.book")
	cat := mapCatalog{"taxi.book": taxi, "restaurant.book": table, "bus.info": {ID: "bus.info", Serves: []string{"transport"}}}
	rev := Revision{Kept: []string{"table"}, Cancelled: []string{"by_taxi"}, Added: []string{"bus", "table_later"}}
	rev.Proposal.Steps = []ProposedStep{{Key: "table_later", Capability: "restaurant.book"}, {Key: "bus", Capability: "bus.info"}}
	rev.Proposal.Goal.SuccessCriteria = append(rev.Proposal.Goal.SuccessCriteria, old.Goal.Criteria...)
	for i := range rev.Proposal.Goal.SuccessCriteria {
		rev.Proposal.Goal.SuccessCriteria[i].Key = map[string]string{"table": "table_later", "by_taxi": "bus"}[rev.Proposal.Goal.SuccessCriteria[i].Key]
	}
	if got := DroppedOutcomes(old, rev, []string{"table"}, cat); !reflect.DeepEqual(got, dropped("by_taxi", "taxi.book")) {
		t.Errorf("a step without an outcome cannot stand for the taxi: %+v", got)
	}
	cat["bus.info"] = CapabilityDef{ID: "bus.info", Serves: []string{"transport"}, Outcome: &Outcome{Field: "status", Op: "exists"}}
	if got := DroppedOutcomes(old, rev, []string{"table"}, cat); len(got) != 0 {
		t.Errorf("with an outcome it can: %+v", got)
	}
}
