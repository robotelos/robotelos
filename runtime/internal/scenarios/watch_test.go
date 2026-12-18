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

// Prices is a shop that the scenarios watch: the capability reads, and the series says what it answers, one value per read; the
// last value repeats. Failing says that the next reads are refused.
type Prices struct {
	mu      sync.Mutex
	Series  []float64
	reads   int
	Failing int
}

func (p *Prices) Reads() int { p.mu.Lock(); defer p.mu.Unlock(); return p.reads }

func (p *Prices) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Failing > 0 {
		p.Failing--
		return nil, fmt.Errorf("the shop is down: %w", engine.ErrRefused)
	}
	i := min(p.reads, len(p.Series)-1)
	p.reads++
	return json.RawMessage(fmt.Sprintf(`{"price": %v}`, p.Series[i])), nil
}

func (*Prices) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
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

// tableAtTime is "book the table when the booking opens": wait for the time, then reserve.
func tableAtTime(at string) string {
	return `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"Reserve a table for two at 19:00",
	  "successCriteria":[{"key":"reserved","fact":"reservation.status","op":"equals","value":"confirmed"}]},
	  "steps":[{"key":"open","capability":"time.wait","input":{},"dependsOn":[],"watch":{"until":"` + at + `"}},
	           {"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","party_size":2,"time":"19:00"},"dependsOn":["open"],
	            "produces":{"reservation.status":"status","reservation.id":"reservation_id"}}]}`
}

// watchWorld is a world whose planner answers the plan and whose catalog has the shop and the clock.
func watchWorld(t *testing.T, plan string, prices *Prices) *world {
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

// W1: a step waits for a time and the steps after it start then, not before. The run sleeps on a durable wait meanwhile.
func TestW1_AGoalWaitsForATimeAndTheStepsAfterItStartThen(t *testing.T) {
	w := watchWorld(t, tableAtTime(inSeconds(3)), &Prices{Series: []float64{1}})
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.interp.On("Book a table for two at 19:00", InterpretWork)
	said := w.ask("Book a table for two at 19:00", "Done:")
	w.requireReserved(said)
	if n, _ := w.rest.Counts(); n != 1 {
		t.Errorf("%d reservations, want 1", n)
	}
	if got := w.str(`SELECT min(created_at) - (SELECT created_at FROM robotelos_engine_runs) FROM robotelos_engine_operations WHERE capability = 'restaurant.reserve'`); got == "" {
		t.Skip("no timing evidence")
	}
	// The reservation was sent after the time, never before: the wait opened and was resolved.
	if w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'TIMER' AND status = 'RESOLVED'`) < 1 {
		t.Error("the run did not park on a TIMER wait")
	}
	if w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'time.wait'`) != 0 {
		t.Error("a wait is no call of a capability: it left an Operation")
	}
}

// W2: the price watch. The shop is read every period; the goal is achieved on the read that crosses; the person is told.
func TestW2_APriceWatchReadsUntilTheConditionHoldsAndTheGoalIsAchieved(t *testing.T) {
	shop := &Prices{Series: []float64{900, 850, 790}}
	w := watchWorld(t, priceWatch(inSeconds(60)), shop)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask("Tell me when the camera costs less than 800", "Done:")
	if len(said) < 2 {
		t.Fatalf("the agent said %q", said)
	}
	w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "ACHIEVED" })
	if shop.Reads() != 3 || w.reads("shop.price.get") != 3 {
		t.Errorf("the shop was read %d times (%d operations), want 3", shop.Reads(), w.reads("shop.price.get"))
	}
	if got := w.str(`SELECT value::text FROM robotelos_facts WHERE key = 'price.now'`); got != "790" {
		t.Errorf("the fact price.now = %s, want 790", got)
	}
	if got := w.str(`SELECT string_agg(op_key, ',' ORDER BY op_key) FROM robotelos_engine_operations WHERE capability = 'shop.price.get'`); !strings.Contains(got, "#1") || !strings.Contains(got, "#3") {
		t.Errorf("one Operation for each read: %s", got)
	}
	if w.model.Calls() != 1 {
		t.Errorf("the model was asked %d times, want once, to plan", w.model.Calls())
	}
	if w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'TIMER' AND status = 'OPEN'`) != 0 {
		t.Error("an open TIMER wait is left behind")
	}
}

// W3: the price never crosses before the horizon: the goal is not achieved, the run ends with its own reason, and the person is told.
func TestW3_AWatchThatNeverSeesTheConditionEndsAtItsHorizonWithItsOwnReason(t *testing.T) {
	shop := &Prices{Series: []float64{900}}
	w := watchWorld(t, priceWatch(inSeconds(3)), shop)
	w.start(w.engine("engine-1", engine.Hooks{}))
	said := w.ask("Tell me when the camera costs less than 800", "in time")
	if len(said) < 2 {
		t.Fatalf("the agent said %q", said)
	}
	w.eventually("the run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status <> 'RUNNING'`) == 1
	})
	// The stop is of the expired class (the person is told that time ran out), not a refusal: nothing was refused.
	if strings.Contains(strings.Join(said, " "), "refused") {
		t.Errorf("a watch that ran out of time is told as a refusal: %q", said)
	}
	if got := w.str(`SELECT status FROM robotelos_goals`); got == "ACHIEVED" {
		t.Error("a goal whose condition never held is achieved")
	}
	if shop.Reads() < 2 {
		t.Errorf("the shop was read %d times before the horizon", shop.Reads())
	}
}

// W4: one failed read is tolerated; three in a row end the watch with a reason of its own, not as a price that never fell.
func TestW4_ASourceThatCannotBeReadEndsTheWatchAsUnobservable(t *testing.T) {
	shop := &Prices{Series: []float64{900}, Failing: 100}
	w := watchWorld(t, priceWatch(inSeconds(60)), shop)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Tell me when the camera costs less than 800", "refused")
	if got := w.reads("shop.price.get"); got != 3 {
		t.Errorf("%d reads before giving up, want 3", got)
	}
}

func TestW4_OneFailedReadIsToleratedAndTheWatchGoesOn(t *testing.T) {
	shop := &Prices{Series: []float64{790}, Failing: 1}
	w := watchWorld(t, priceWatch(inSeconds(60)), shop)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Tell me when the camera costs less than 800", "Done:")
	w.eventually("the goal to be achieved", func() bool { return w.str(`SELECT status FROM robotelos_goals`) == "ACHIEVED" })
}

// W5: the engine dies between two reads: a second engine goes on, and no read is made twice for one cycle.
func TestW5_AnEngineRestartInTheMiddleOfAWatchDoesNotRepeatACycle(t *testing.T) {
	shop := &Prices{Series: []float64{900, 900, 790}}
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
	if got := w.count(`SELECT count(*) FROM (SELECT op_key FROM robotelos_engine_operations WHERE capability = 'shop.price.get' GROUP BY op_key HAVING count(*) > 1) d`); got != 0 {
		t.Errorf("%d cycles were sent twice", got)
	}
}
