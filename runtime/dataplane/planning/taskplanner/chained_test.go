// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
)

// Two bookings of one kind chained by a dependency with nothing passed between them look like a choice written as a sequence: both would
// be sent. The model is told once (CHAINED_ALTERNATIVE); code does not rewrite the plan, because it cannot know that a second booking was
// not wanted (design-planner-fallback-ordering.md, point 3).

// chainedDays is the answer with Saturday after Friday and no set; dep is what the Saturday step depends on.
func chainedDays(dep string) json.RawMessage {
	sat := `{"key":"sat","capability":"x.book","input":{"date":"2026-11-21","time":"19:00"},"provenance":{` +
		`"date":{"source":"user","confidence":1,"quote":"Saturday"},"time":{"source":"user","confidence":1,"quote":"at 19:00"}}` + dep + `}`
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[` +
		dayBranch("fri", "2026-11-20", "Friday") + `,` + sat + `]}`)
}

const chainedRequest = "Book a table on Friday at 19:00, or on Saturday if Friday is not possible"

func TestTwoBookingsChainedWithoutASetGoBackOnce(t *testing.T) {
	cat := bookCatalogWithDay(t)
	w := orderWhen(t, chainedRequest)
	d := NextPlanningFor([]json.RawMessage{chainedDays(`,"dependsOn":["fri"]`)}, cat, w)
	if d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0] != (Issue{Code: CodeChainedAlternative, Path: "steps[1].dependsOn[0]"}) {
		t.Fatalf("a chain that looks like a choice goes back to the model: %+v", d)
	}
	// The model keeps the chain: it is taken as two bookings in sequence, never stopped as the same fault twice.
	d = NextPlanningFor([]json.RawMessage{chainedDays(`,"dependsOn":["fri"]`), chainedDays(`,"dependsOn":["fri"]`)}, cat, w)
	if d.Kind != DecidePlan {
		t.Errorf("a chain the model wrote again is accepted: %+v", d)
	}
}

func TestAChainInTheLastCallIsAccepted(t *testing.T) {
	cat := bookCatalogWithDay(t)
	w := orderWhen(t, chainedRequest)
	noStatement := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":""},"steps":[` + dayBranch("fri", "2026-11-20", "Friday") + `]}`)
	noSteps := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[]}`)
	d := NextPlanningFor([]json.RawMessage{noStatement, noSteps, chainedDays(`,"dependsOn":["fri"]`)}, cat, w)
	if d.Kind != DecidePlan {
		t.Errorf("no call is left: the plan is accepted, not stopped: %+v", d)
	}
	d = NextPlanningFor([]json.RawMessage{noStatement, chainedDays(`,"dependsOn":["fri"]`)}, cat, w)
	if d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0].Code != CodeChainedAlternative {
		t.Errorf("with a call left the chain goes back: %+v", d)
	}
}

func TestIndependentBookingsAndASetAreNoChain(t *testing.T) {
	cat := bookCatalogWithDay(t)
	w := orderWhen(t, chainedRequest)
	if d := NextPlanningFor([]json.RawMessage{chainedDays("")}, cat, w); d.Kind != DecidePlan {
		t.Errorf("two independent bookings: %+v", d)
	}
	set := twoDays("fri", "sat", dayBranch("fri", "2026-11-20", "Friday"), dayBranch("sat", "2026-11-21", "Saturday"))
	if d := NextPlanningFor([]json.RawMessage{set}, cat, w); d.Kind != DecidePlan {
		t.Errorf("a set: %+v", d)
	}
}

// purposeCatalog has a table booking and a hold of a table that serve one purpose, a read of a table that serves it too, and a confirm
// that needs the hold's output.
func purposeCatalog(t *testing.T) *Registry {
	t.Helper()
	obj := func(props map[string]any, required ...any) map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
	}
	day := map[string]any{"type": "string", "format": "date"}
	exists := &Outcome{Field: "status", Op: "exists"}
	return registry(t,
		CapabilityDef{
			ID: "t.book", Version: "1", Description: "Books a table.", Kind: KindAction, Approval: AskUnattended, InputSchema: obj(map[string]any{"date": day}, "date"),
			Outputs: []string{"status"}, Outcome: exists, Serves: []string{"dining"},
		},
		CapabilityDef{
			ID: "t.hold", Version: "1", Description: "Holds a table.", Kind: KindAction, Approval: AskUnattended, InputSchema: obj(map[string]any{"date": day}, "date"),
			Outputs: []string{"status", "hold"}, OutputTypes: map[string]PortType{"hold": {Type: "table.hold", Of: []string{"date"}}}, Outcome: exists, Serves: []string{"dining"},
		},
		CapabilityDef{
			ID: "t.confirm", Version: "1", Description: "Confirms a held table.", Kind: KindAction, Approval: AskUnattended,
			InputSchema: obj(map[string]any{"date": day, "hold": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}}, "date", "hold"),
			InputTypes:  map[string]PortType{"hold": {Type: "table.hold", Of: []string{"date"}}},
			Outputs:     []string{"status"}, Outcome: exists, Serves: []string{"dining"},
		},
		CapabilityDef{
			ID: "t.look", Version: "1", Description: "Looks for a table.", Kind: KindQuery, InputSchema: obj(map[string]any{"date": day}, "date"),
			Outputs: []string{"status"}, Outcome: exists, Serves: []string{"dining"},
		},
	)
}

func purposeAnswer(steps string) json.RawMessage {
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table"},"steps":[` + steps + `]}`)
}

func TestAChainOfCapabilitiesWithAPurposeInCommonGoesBackAndABindingOrAReadIsNoChain(t *testing.T) {
	cat := purposeCatalog(t)
	for _, tc := range []struct {
		name    string
		steps   string
		chained bool
	}{
		{"a purpose in common", `{"key":"a","capability":"t.book","input":{"date":"2026-11-20"}},{"key":"b","capability":"t.hold","input":{"date":"2026-11-21"},"dependsOn":["a"]}`, true},
		{"a dependency with a binding", `{"key":"a","capability":"t.hold","input":{"date":"2026-11-20"}},{"key":"b","capability":"t.confirm","input":{"date":"2026-11-20"},"dependsOn":["a"]}`, false},
		{"a read before a booking", `{"key":"a","capability":"t.look","input":{"date":"2026-11-20"}},{"key":"b","capability":"t.book","input":{"date":"2026-11-20"},"dependsOn":["a"]}`, false},
		{"a booking before a read", `{"key":"a","capability":"t.book","input":{"date":"2026-11-20"}},{"key":"b","capability":"t.look","input":{"date":"2026-11-21"},"dependsOn":["a"]}`, false},
	} {
		d := NextPlanningFor([]json.RawMessage{purposeAnswer(tc.steps)}, cat, When{})
		got := d.Kind == DecideAsk && len(d.Feedback) == 1 && d.Feedback[0].Code == CodeChainedAlternative
		if got != tc.chained {
			t.Errorf("%s: chained %v, want %v: %+v", tc.name, got, tc.chained, d)
		}
		if !tc.chained && d.Kind != DecidePlan {
			t.Errorf("%s: a plan: %+v", tc.name, d)
		}
	}
	unrelated := registry(t, reminderDef(), restaurantDef())
	d := NextPlanningFor([]json.RawMessage{json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"x"},"steps":[
	  {"key":"table","capability":"restaurant.book","input":{"party_size":2}},
	  {"key":"remind","capability":"reminder.create","input":{"text":"x","at":"2026-11-17T09:00:00"},"dependsOn":["table"]}]}`)}, unrelated, When{})
	if d.Kind != DecidePlan {
		t.Errorf("two actions of different kinds without a purpose in common are no chain: %+v", d)
	}
}

func TestARevisionWithAChainGoesBackAndRaisesNoDroppedOutcome(t *testing.T) {
	cat := bookCatalogWithDay(t)
	w := orderWhen(t, chainedRequest)
	var old Plan
	old.Goal.Statement = "A table"
	chain := chainedDays(`,"dependsOn":["fri"]`)
	d := NextRevisionFor([]json.RawMessage{chain}, cat, w, old, nil)
	if d.Kind != DecideAsk || len(d.Feedback) != 1 || d.Feedback[0].Code != CodeChainedAlternative {
		t.Fatalf("a chain in a revision goes back: %+v", d)
	}
	if d := NextRevisionFor([]json.RawMessage{chain, chain}, cat, w, old, nil); d.Kind != DecidePlan {
		t.Errorf("once only: %+v", d)
	}
	if got := RaisedDroppedOutcomes([]json.RawMessage{chain}, cat, w, old, nil, nil); len(got) != 0 {
		t.Errorf("a chain is no dropped outcome: %+v", got)
	}
	d = NextFactRevision([]json.RawMessage{chain}, cat, w, old, nil, nil)
	if d.Kind != DecideAsk || len(d.Dropped) != 0 {
		t.Errorf("a fact revision gives the chain back and has dropped nothing: %+v", d)
	}
}
