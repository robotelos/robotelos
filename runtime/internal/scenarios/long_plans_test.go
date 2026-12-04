//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/narrator"
)

// Measurement M0 of issue 48 (https://github.com/robotelos/robotelos/issues/48): plans of four to six steps, with a scripted planner and no model.
// Every test PINS what the engine does today, so that main stays green; the comment above it says what is measured and which issue
// turns it around.
//
// Base request: "Book a table for four at Luigi's on Friday at 19:00. Get me a taxi there for 18:30 and a taxi back home at 22:00, and
// remind me at 17:30 to get ready." The catalog is the product's (capabilities.Registry).

const eveningRequest = "Book a table for four at Luigi's on Friday at 19:00. Get me a taxi there for 18:30 and a taxi back home at 22:00, and remind me at 17:30 to get ready."

// EveningProposal is the base request as a scripted semantic-v1 proposal: four steps, bounded by MaxSteps (16) and not by MaxPlanSteps
// (3), which only the model's own answer (semantic-v2) is bound by. Written order: table, taxi there, reminder, taxi back.
const eveningProposal = `{
  "planFormat": "semantic-v1", "intent": "GOAL",
  "goal": {"statement": "A table, two taxis and a reminder for Friday",
           "successCriteria": [{"key": "table", "fact": "table.status", "op": "equals", "value": "confirmed"},
                               {"key": "there", "fact": "taxi_there.status", "op": "equals", "value": "confirmed"},
                               {"key": "reminded", "fact": "reminder.status", "op": "equals", "value": "created"},
                               {"key": "back", "fact": "taxi_back.status", "op": "equals", "value": "confirmed"}]},
  "steps": [
    {"key": "table", "capability": "restaurant.reserve", "input": {"date": "2030-06-14", "party_size": 4, "time": "19:00", "restaurant_name": "Luigi's"},
     "dependsOn": [], "produces": {"table.status": "status"}},
    {"key": "taxi_there", "capability": "taxi.book", "input": {"date": "2030-06-14", "time": "18:30", "destination": "Luigi's"},
     "dependsOn": ["table"], "produces": {"taxi_there.status": "status"}},
    {"key": "reminder", "capability": "reminder.create", "input": {"text": "Get ready", "at": "2030-06-14T17:30:00"},
     "dependsOn": ["table"], "produces": {"reminder.status": "status"}},
    {"key": "taxi_back", "capability": "taxi.book", "input": {"date": "2030-06-14", "time": "22:00"},
     "dependsOn": ["table"], "produces": {"taxi_back.status": "status"}}]
}`

// stepOfOp is the step key of an operation key (c/<plan>/<step>).
func stepOfOp(opKey string) string { return opKey[strings.LastIndex(opKey, "/")+1:] }

// evening is a provider for all three capabilities that records the order in which steps are sent and refuses one step.
type evening struct {
	mu     sync.Mutex
	refuse string
	sent   []string
	inner  map[string]engine.Provider
}

func (e *evening) provider(capability string) engine.Provider { return eveningFor{e, capability} }

type eveningFor struct {
	*evening
	capability string
}

func (p eveningFor) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	step := stepOfOp(c.OpKey)
	p.mu.Lock()
	p.sent = append(p.sent, step)
	refused := step == p.refuse
	p.mu.Unlock()
	if refused {
		return nil, fmt.Errorf("no booking for %s: %w", step, engine.ErrRefused)
	}
	return p.inner[p.capability].Invoke(ctx, c)
}

func (p eveningFor) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	return p.inner[p.capability].Lookup(ctx, c)
}

func (e *evening) order() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.sent)
}

// eveningWorld is a world with the product catalog, the four-step proposal and a provider that refuses the step named (none when empty).
func eveningWorld(t *testing.T, refuse string) (*world, *evening) {
	t.Helper()
	w := plannerWorld(t, eveningProposal)
	e := &evening{refuse: refuse, inner: map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "reminder.create": reminderStub{}}}
	w.providers = map[string]engine.Provider{}
	for c := range e.inner {
		w.providers[c] = e.provider(c)
	}
	w.interp.On(eveningRequest, InterpretWork)
	return w, e
}

// operations lists the capability operations that exist, by step, with their state.
func (w *world) operations() string {
	return w.str(`SELECT coalesce(string_agg(regexp_replace(op_key, '^c/.*/', '') || ':' || state, ',' ORDER BY regexp_replace(op_key, '^c/.*/', '')), '')
	                FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`)
}

// stopReport is the reason and the effects of the first "work.stopped" fact the narrator was given, or "" when there is none.
func (w *world) stopReport() string {
	for _, r := range w.narr.Requests() {
		for _, f := range r.Facts {
			if f.Kind == narrator.KindWorkStopped {
				var done []string // what had taken effect, named by the capability's own description
				effects, _ := f.Data["effects"].([]map[string]any)
				for _, m := range effects {
					what, _ := m["what"].(string)
					for _, word := range []string{"table", "taxi", "reminder"} {
						if strings.Contains(what, word) {
							done = append(done, word)
							break
						}
					}
				}
				if effects == nil {
					if list, ok := f.Data["effects"].([]any); ok {
						for _, e := range list {
							what := fmt.Sprint(e)
							for _, word := range []string{"table", "taxi", "reminder"} {
								if strings.Contains(what, word) {
									done = append(done, word)
									break
								}
							}
						}
					}
				}
				return fmt.Sprintf("%v|%s", f.Data["reason"], strings.Join(done, ","))
			}
		}
	}
	return ""
}

// B3 and B4, control. Measures: the four-step proposal of the base request with nothing refused. Pinned: the scripted semantic-v1
// proposal of four steps is admitted (MaxSteps 16, not MaxPlanSteps 3); the steps that wait only for the table are sent by key, so the
// reminder first, then the taxi back, then the taxi there, not in the written order. No issue yet (follow-up): a decision on the order of independent steps flips
// the order.
func TestLongPlansPinFourStepProposalRunsByKeyAndNotInWrittenOrder(t *testing.T) {
	w, e := eveningWorld(t, "")
	w.start(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.Start(w.ctx, "concierge", "Evening")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, eveningRequest); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if got, want := e.order(), []string{"table", "reminder", "taxi_back", "taxi_there"}; !slices.Equal(got, want) {
		t.Errorf("sent in the order %v, want %v", got, want)
	}
	if got, want := w.operations(), "reminder:SUCCEEDED,table:SUCCEEDED,taxi_back:SUCCEEDED,taxi_there:SUCCEEDED"; got != want {
		t.Errorf("operations %q, want %q", got, want)
	}
}

// B4. Measures: a refusal injected at each of the four steps in turn, in the order they are sent (table, reminder, taxi back, taxi
// there). Pinned: the refused step and everything before it exist as operations; every later step has no operation at all, although the
// reminder and the taxis depend only on the table. The run stops with the reason REFUSED. Known fault: issue 49 (a refusal stops steps
// that do not depend on it); issue 49 flips the rows in which later steps are not sent.
func TestLongPlansPinARefusalAtEachOfFourStepsStopsTheLaterOnes(t *testing.T) {
	for _, tc := range []struct {
		refuse     string
		sent       []string
		operations string
		report     string
	}{
		{"table", []string{"table"}, "table:FAILED", "REFUSED|"},
		{"reminder", []string{"table", "reminder"}, "reminder:FAILED,table:SUCCEEDED", "REFUSED|table"},
		{"taxi_back", []string{"table", "reminder", "taxi_back"}, "reminder:SUCCEEDED,table:SUCCEEDED,taxi_back:FAILED", "REFUSED|reminder,table"},
		{"taxi_there", []string{"table", "reminder", "taxi_back", "taxi_there"}, "reminder:SUCCEEDED,table:SUCCEEDED,taxi_back:SUCCEEDED,taxi_there:FAILED", "REFUSED|taxi,reminder,table"},
	} {
		t.Run("refused_"+tc.refuse, func(t *testing.T) {
			w, e := eveningWorld(t, tc.refuse)
			w.start(w.engine("engine-1", engine.Hooks{}))
			conv, err := w.client.Start(w.ctx, "concierge", "Evening")
			if err != nil {
				t.Fatal(err)
			}
			if err := conv.Send(w.ctx, eveningRequest); err != nil {
				t.Fatal(err)
			}
			w.eventually("the stop to be reported", func() bool {
				return w.stopReport() != "" && w.str(`SELECT coalesce(max(state), '') FROM robotelos_engine_operations WHERE op_key = 'r/stop/refused'`) == "SUCCEEDED"
			})
			if got := e.order(); !slices.Equal(got, tc.sent) {
				t.Errorf("sent %v, want %v", got, tc.sent)
			}
			if got := w.operations(); got != tc.operations {
				t.Errorf("operations %q, want %q", got, tc.operations)
			}
			if got := w.stopReport(); got != tc.report {
				t.Errorf("stop report %q, want %q", got, tc.report)
			}
			t.Logf("refused %s: sent %v, operations %q, report %q, run %s, goal %s", tc.refuse, e.order(), w.operations(), w.stopReport(),
				w.str(`SELECT status FROM robotelos_engine_runs`), w.str(`SELECT coalesce(max(status), 'none') FROM robotelos_goals`))
		})
	}
}

// threeSteps is a table, a taxi and a reminder (the last two after the table) as a semantic-v2 answer, with the values in missing marked
// as the planner's placeholder: the person did not give them.
func threeSteps(tableMissing, taxiMissing, reminderMissing []string) string {
	prov := func(fields []string) string {
		var out []string
		for _, f := range fields {
			out = append(out, fmt.Sprintf(`%q:{"source":"default","confidence":0,"quote":""}`, f))
		}
		return strings.Join(out, ",")
	}
	return `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table, a taxi and a reminder"},"steps":[` +
		`{"key":"table","capability":"restaurant.reserve","input":{"date":"2030-06-14","time":"00:00","party_size":1},"provenance":{` + prov(tableMissing) + `}},` +
		`{"key":"taxi","capability":"taxi.book","dependsOn":["table"],"input":{"date":"2030-06-14","time":"00:00"},"provenance":{` + prov(taxiMissing) + `}},` +
		`{"key":"reminder","capability":"reminder.create","dependsOn":["table"],"input":{"text":"x","at":"2030-06-14T00:00:00"},"provenance":{` + prov(reminderMissing) + `}}]}`
}

// openOf is what the adopted plan marks open, by step key.
func (w *world) openOf() string {
	return w.str(`SELECT string_agg(s->>'key' || ':' || coalesce((s->'open')::text, 'none'), ',' ORDER BY s->>'key')
	                FROM robotelos_engine_runs, json_array_elements(plan->'steps') s`)
}

func withReminder(w *world) {
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "reminder.create": reminderStub{}}
}

// B2. Measures: a plan of three steps with seven missing values (table: date, time, party_size; taxi: date, time; reminder: text, at).
// Pinned: the person is asked once, for five of them (MaxQuestions); the engine marks open only the fields that were asked, so the
// reminder has nothing open; once the five are answered the reminder is sent with the planner's placeholder for its text and its time,
// values nobody gave. Known fault: issue 37. Issue 37 flips the last part: the sixth and seventh value are asked, in a later round, or
// the person is told the request needs too much.
func TestLongPlansPinSevenMissingValuesSendTheSixthAndSeventhAsThePlannersPlaceholder(t *testing.T) {
	const request = "Book a table, a taxi and a reminder for Friday"
	answer := InterpretValues("table.date", "2030-06-14", "table.party_size", "4", "table.time", "19:00", "taxi.date", "2030-06-14", "taxi.time", "18:30")
	w := plannerWorld(t, threeSteps([]string{"date", "time", "party_size"}, []string{"date", "time"}, []string{"text", "at"}))
	withReminder(w)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("state:\n%s", w.liveState())
		}
	})
	w.interp.On(request, InterpretWork).On("four people, the table at 19:00, the taxi at 18:30", answer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	c := w.converse()
	c.say(request, "Quick question")
	w.eventually("the table and the taxi to wait", func() bool { return w.openObligations() == 2 })

	facts := w.askedFacts()
	if len(facts) != 1 || !slices.Equal(fieldsOf(facts[0]), []string{"date", "date", "party_size", "time", "time"}) {
		t.Fatalf("the person is asked once, for five values: %v", facts)
	}
	if got := w.openOf(); got != `reminder:none,table:["date","party_size","time"],taxi:["date","time"]` {
		t.Errorf("the plan marks open only the fields that were asked: %s", got)
	}

	c.send("four people, the table at 19:00, the taxi at 18:30")
	// A day the person has just given is confirmed before a table is booked for it: the person says yes. The reminder is not asked.
	// The same holds for the day of the taxi, so there are two confirmations, one after the other.
	for i := 1; i <= 2; i++ {
		w.eventually("a day to be confirmed", func() bool {
			return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'OPEN'`) == 1 &&
				w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL' AND status = 'RESOLVED'`) == i-1
		})
		if err := w.decide("APPROVE", fmt.Sprintf("evt_yes_%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	w.achieved()
	if got := w.opInput("reminder"); got != `{"at":"2030-06-14T00:00:00","text":"x"}` {
		t.Errorf("the reminder was sent with %s: want the planner's placeholder for the two values nobody gave", got)
	}
	if got := w.opInput("table"); got != `{"date":"2030-06-14","party_size":4,"time":"19:00"}` {
		t.Errorf("the table was sent with %s", got)
	}
}

// Variant (c) of the design: the base request without times, answered one value per message, in the order of the steps and in reverse.
// Only three steps are possible without a model, because the open slots come with the model's own answer (semantic-v2, at most 3
// steps), so the variant is a table, a taxi and a reminder with four values missing: party_size and time of the table, time of the
// taxi, time of the reminder. Measured: the engine routes a correctly named value to its step and sends nothing before the last one is in. NOT measured here: whether a model names the answers to several open questions correctly (B6, left to M1 and M2), because the scripted interpreter names each field.
func TestLongPlansPinFourMissingValuesAnsweredOneByOneInOrderAndInReverse(t *testing.T) {
	type value struct{ field, value, message string }
	inOrder := []value{
		{"table.party_size", "4", "four people"},
		{"table.time", "19:00", "the table at 19:00"},
		{"taxi.time", "18:30", "the taxi at 18:30"},
		{"reminder.at", "2030-06-14T17:30:00", "remind me at 17:30"},
	}
	reversed := slices.Clone(inOrder)
	slices.Reverse(reversed)
	for name, order := range map[string][]value{"in_order": inOrder, "in_reverse": reversed} {
		t.Run(name, func(t *testing.T) {
			const request = "Book a table, a taxi and a reminder for Friday, no times yet"
			w := plannerWorld(t, threeSteps([]string{"party_size", "time"}, []string{"time"}, []string{"at"}))
			withReminder(w)
			w.interp.On(request, InterpretWork)
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("state: %s asked: %v", w.liveState(), w.askedFacts())
				}
			})
			for _, v := range order {
				w.interp.On(v.message, InterpretValues(v.field, v.value))
			}
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(request, "Quick question")
			w.eventually("three steps to wait", func() bool { return w.openObligations() == 3 })
			for i, v := range order {
				c.send(v.message)
				if i == len(order)-1 {
					break
				}
				w.eventually("the value to be taken", func() bool {
					return len(w.askedFacts()) == i+2
				})
				time.Sleep(300 * time.Millisecond)
				if got := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); got != 0 {
					t.Fatalf("%d steps were sent after %d of 4 values", got, i+1)
				}
			}
			w.achieved()
			for suffix, want := range map[string]string{
				"table":    `{"date":"2030-06-14","party_size":4,"time":"19:00"}`,
				"taxi":     `{"date":"2030-06-14","time":"18:30"}`,
				"reminder": `{"at":"2030-06-14T17:30:00","text":"x"}`,
			} {
				if got := w.opInput(suffix); got != want {
					t.Errorf("%s was sent with %s, want %s", suffix, got, want)
				}
			}
		})
	}
}
