//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// Scenarios of goals that are achieved over time (epic #592). The goal is an ordinary achieve Goal with an ordinary plan; one
// step of the plan watches: it waits for a time, or it reads a source every period until a condition on what it read holds, or
// until its horizon. The run is parked on a durable wait between two reads and costs nothing; the model is asked once, to plan.

// Source is anything that can be read and that changes: a shop, a page, a booking system. A read answers with the next scripted answer, a
// JSON object, and the last one repeats. Failing makes the next reads be refused; Broken makes their answers get lost.
type Source struct {
	mu      sync.Mutex
	Answers []string
	reads   int
	calls   int // every call, answered or not
	Failing int
	// Broken makes the next reads fail with an error that does not say whether anything happened (a lost answer), so that the
	// Operation is UNKNOWN and not FAILED.
	Broken int
	// Delay is how long a read takes.
	Delay time.Duration
}

// prices scripts a source whose answers are a price each.
func prices(values ...float64) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = fmt.Sprintf(`{"price": %v}`, v)
	}
	return out
}

func (p *Source) Calls() int { p.mu.Lock(); defer p.mu.Unlock(); return p.calls }

func (p *Source) Reads() int { p.mu.Lock(); defer p.mu.Unlock(); return p.reads }

func (p *Source) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	if p.Delay > 0 {
		time.Sleep(p.Delay)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.Broken > 0 {
		p.Broken--
		return nil, fmt.Errorf("the connection was lost")
	}
	if p.Failing > 0 {
		p.Failing--
		return nil, fmt.Errorf("the source is down: %w", engine.ErrRefused)
	}
	i := min(p.reads, len(p.Answers)-1)
	p.reads++
	return json.RawMessage(p.Answers[i]), nil
}

func (*Source) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// watchCatalog is the table and the taxi, a shop that can be read, and the clock that can be waited for.
func watchCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := RestaurantRegistry().List()
	defs = append(defs,
		taskplanner.CapabilityDef{
			ID: "shop.price.get", Version: "1", Description: "Reads the price of a product in a shop.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"product"},
				"properties": map[string]any{"product": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}}},
			Outputs: []string{"price"}, Outcome: &taskplanner.Outcome{Field: "price", Op: "exists"},
		},
		taskplanner.CapabilityDef{
			ID: "catalog.item.get", Version: "1", Description: "Reads what a catalogue says about an item: its status, its variants and its stock.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"item"},
				"properties": map[string]any{"item": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}}},
			Outputs: []string{"status", "variants", "stock", "version"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"},
		},
		taskplanner.CapabilityDef{
			ID: "time.wait", Version: "1", Description: "Waits until a time.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}}, Outputs: []string{"at"}, Outcome: &taskplanner.Outcome{Field: "at", Op: "exists"},
		})
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func inSeconds(n int) string {
	return time.Now().UTC().Add(time.Duration(n) * time.Second).Format(time.RFC3339)
}

// priceWatch is the plan of "tell me when the camera costs less than 800": one step that reads the price every second until it does.
func priceWatch(horizon string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Tell me when the camera costs less than 800",
	  "successCriteria":[{"key":"seen","fact":"price.now","op":"exists"}]},
	  "steps":[{"key":"watch","capability":"shop.price.get","input":{"product":"camera"},"dependsOn":[],"produces":{"price.now":"price"},
	    "watch":{"everySeconds":1,"until":"` + horizon + `","field":"price","op":"lt","value":800}}]}`
}

// priceWatchWith is the price watch with more keys in its watch object.
func priceWatchWith(horizon, extra string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Tell me when the camera costs less than 800",
	  "successCriteria":[{"key":"seen","fact":"price.now","op":"exists"}]},
	  "steps":[{"key":"watch","capability":"shop.price.get","input":{"product":"camera"},"dependsOn":[],"produces":{"price.now":"price"},
	    "watch":{"everySeconds":1,"until":"` + horizon + `","field":"price","op":"lt","value":800,` + extra + `}}]}`
}

// priceWatchOp is the price watch with its own condition: field, operator and the rest of the watch object.
func priceWatchOp(horizon, condition string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Tell me when the camera price changes",
	  "successCriteria":[{"key":"seen","fact":"price.now","op":"exists"}]},
	  "steps":[{"key":"watch","capability":"shop.price.get","input":{"product":"camera"},"dependsOn":[],"produces":{"price.now":"price"},
	    "watch":{"everySeconds":1,"until":"` + horizon + `",` + condition + `}}]}`
}

// tableAtTime is "book the table when the booking opens": wait for the time, then reserve.
func tableAtTime(at string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Reserve a table for two at 19:00",
	  "successCriteria":[{"key":"reserved","fact":"reservation.status","op":"equals","value":"confirmed"}]},
	  "steps":[{"key":"open","capability":"time.wait","input":{},"dependsOn":[],"watch":{"until":"` + at + `"}},
	           {"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","party_size":2,"time":"19:00"},"dependsOn":["open"],
	            "produces":{"reservation.status":"status","reservation.id":"reservation_id"}}]}`
}

// watchWorld is a world whose planner answers the plan and whose catalog has the shop and the clock.
func watchWorld(t *testing.T, plan string, prices *Source) *world {
	t.Helper()
	w := newWorld(t, plan)
	w.catalog = watchCatalog(t)
	w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "shop.price.get": prices}
	w.interp.On("Tell me when the camera costs less than 800", InterpretWork)
	return w
}

// stoppable starts an engine that the test can stop, as a deploy or a crash does.
func (w *world) stoppable(e *engine.Engine) (stop func()) {
	ctx, cancel := context.WithCancel(w.ctx)
	done := make(chan error, 1)
	go func() { done <- e.Run(ctx) }()
	w.t.Cleanup(cancel)
	return func() { cancel(); <-done }
}

func (w *world) reads(capability string) int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1`, capability)
}

// W5: the engine dies between two reads: a second engine goes on, and no read is made twice for one cycle.
func TestW5_AnEngineRestartInTheMiddleOfAWatchDoesNotRepeatACycle(t *testing.T) {
	shop := &Source{Answers: prices(900, 900, 790)}
	w := watchWorld(t, priceWatch(inSeconds(60)), shop)
	stop := w.stoppable(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.Start(w.ctx, "concierge", "Camera")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "Tell me when the camera costs less than 800"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the first read", func() bool { return shop.Reads() >= 1 })
	stop()
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "ACHIEVED" })
	// The ledger holds one Operation per cycle by its key, so a duplicate row cannot exist. What can go wrong is the provider: a cycle
	// sent twice. A crash while a read is DISPATCHING may legitimately send a RetrySafe read again, so the claim is "at most one more
	// read than cycles", and never fewer reads than cycles.
	cycles := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'shop.price.get' AND state = 'SUCCEEDED'`)
	if reads := shop.Reads(); reads < cycles || reads > cycles+1 {
		t.Errorf("the shop was read %d times for %d cycles", reads, cycles)
	}
	if cycles < 2 {
		t.Errorf("%d cycles, want at least 2", cycles)
	}
}

// R6: an engine that does not implement the watch step must not claim a run whose plan has one. It would call the source once, find the
// goal's criterion (a price exists) satisfied, and achieve a goal that is final. The run waits for an engine that knows the step.
func TestR6_AnEngineThatDoesNotKnowTheWatchStepDoesNotClaimARunWithOne(t *testing.T) {
	shop := &Source{Answers: prices(900, 850, 790)}
	w := watchWorld(t, priceWatch(inSeconds(60)), shop)
	w.start(w.engine("engine-old", engine.Hooks{NoWatch: true}))
	conv, err := w.client.Start(w.ctx, "concierge", "Camera")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "Tell me when the camera costs less than 800"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to be planned", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE plan IS NOT NULL`) == 1
	})
	time.Sleep(2 * time.Second)
	if shop.Reads() != 0 || w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'shop.price.get'`) != 0 {
		t.Fatalf("an engine that does not know the step acted on it: %d reads", shop.Reads())
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got == "ACHIEVED" {
		t.Fatal("the goal was achieved by an engine that does not know the step")
	}
	// An engine that knows it takes the run over and watches to the end.
	w.start(w.engine("engine-new", engine.Hooks{}))
	w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "ACHIEVED" })
	if shop.Reads() != 3 {
		t.Errorf("%d reads, want 3", shop.Reads())
	}
}

// tableLate is tableAtTime with what a late wake-up means: onMiss and the lateness that is still allowed.
func tableLate(at, onMiss string, lateAfterSeconds int) string {
	return strings.Replace(tableAtTime(at), `"watch":{"until":"`+at+`"}`,
		fmt.Sprintf(`"watch":{"until":"%s","onMiss":%q,"lateAfterSeconds":%d}`, at, onMiss, lateAfterSeconds), 1)
}

// outage runs the request on an engine, stops that engine once the run sleeps on its wait, and returns after the time and more have
// passed with no engine running. The caller starts the one that finds the run late.
func (w *world) outage(until time.Time, extra time.Duration) {
	w.t.Helper()
	stop := w.stoppable(w.engine("engine-1", engine.Hooks{}))
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "Book a table for two at 19:00"); err != nil {
		w.t.Fatal(err)
	}
	w.eventually("the run to sleep on its wait", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'TIMER' AND status = 'OPEN'`) == 1
	})
	stop()
	time.Sleep(time.Until(until.Add(extra)))
}

// T1: no engine was running when the time came, and one comes back late. The step says what that means.
func TestT1_ALateWakeUpSkipsWhatTheStepSaysToSkipAndSaysSoOnce(t *testing.T) {
	until := time.Now().UTC().Add(6 * time.Second).Truncate(time.Second)
	w := watchWorld(t, tableLate(until.Format(time.RFC3339), "skip", 1), &Source{Answers: prices(1)})
	w.interp.On("Book a table for two at 19:00", InterpretWork)
	w.outage(until, 2*time.Second) // two seconds past the time, one second more than the step allows
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.eventually("the person to be told", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event::text LIKE '%had passed%'`) == 1
	})
	if n, _ := w.rest.Counts(); n != 0 {
		t.Errorf("%d reservations: the step said to skip a late wake-up", n)
	}
	w.eventually("the run to end", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "ABANDONED" })
	time.Sleep(time.Second)
	if n := w.count(`SELECT count(*) FROM robotelos_conversation_events WHERE event::text LIKE '%had passed%'`); n != 1 {
		t.Errorf("the person was told %d times, want once", n)
	}
}

// A wake-up within the lateness the step allows acts, as one on time does.
func TestT1_AWakeUpWithinTheAllowedLatenessActs(t *testing.T) {
	until := time.Now().UTC().Add(6 * time.Second).Truncate(time.Second)
	w := watchWorld(t, tableLate(until.Format(time.RFC3339), "skip", 30), &Source{Answers: prices(1)})
	w.interp.On("Book a table for two at 19:00", InterpretWork)
	w.outage(until, time.Second)
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.eventually("the table to be reserved", func() bool { n, _ := w.rest.Counts(); return n == 1 })
}

// Without onMiss a late wake-up acts: the earlier behaviour, now pinned.
func TestT1_ALateWakeUpActsWhenTheStepDoesNotSay(t *testing.T) {
	until := time.Now().UTC().Add(6 * time.Second).Truncate(time.Second)
	w := watchWorld(t, tableAtTime(until.Format(time.RFC3339)), &Source{Answers: prices(1)})
	w.interp.On("Book a table for two at 19:00", InterpretWork)
	w.outage(until, 2*time.Second)
	w.start(w.engine("engine-2", engine.Hooks{}))
	w.eventually("the table to be reserved", func() bool { n, _ := w.rest.Counts(); return n == 1 })
}

// itemWatch is the plan of "tell me when something about an item is so": one step that reads the item every second until the condition
// holds. condition is the JSON of the watch without its period and horizon.
func itemWatch(item, condition, horizon string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Tell me when ` + item + ` is as asked",
	  "successCriteria":[{"key":"seen","fact":"item.seen","op":"exists"}]},
	  "steps":[{"key":"watch","capability":"catalog.item.get","input":{"item":"` + item + `"},"dependsOn":[],"produces":{"item.seen":"status"},
	    "watch":{"everySeconds":1,"until":"` + horizon + `",` + condition + `}}]}`
}

// itemProviders serves the items from a source.
func itemProviders(w *world, src *Source) map[string]engine.Provider {
	return map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "catalog.item.get": src}
}
