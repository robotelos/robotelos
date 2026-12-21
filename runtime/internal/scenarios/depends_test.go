//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

const (
	// CyclicTrip is a plan in which two steps wait for each other: the planner must be told so.
	cyclicTrip = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table and a taxi"},"steps":[
	  {"key":"z_table","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2},"dependsOn":["a_taxi"]},
	  {"key":"a_taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"},"dependsOn":["z_table"]}]}`
	// OrderedTrip books the taxi only after the table. The key of the taxi sorts first, so the
	// dependency is the only thing that can put the table before it.
	orderedTrip = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"A table and a taxi"},"steps":[
	  {"key":"z_table","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":2}},
	  {"key":"a_taxi","capability":"taxi.book","input":{"date":"2030-06-15","time":"18:30"},"dependsOn":["z_table"]}]}`
)

func eventInt(s sdktrace.ReadOnlySpan, event string, key attribute.Key) (int64, bool) {
	for _, e := range s.Events() {
		if e.Name != event {
			continue
		}
		for _, kv := range e.Attributes {
			if kv.Key == key {
				return kv.Value.AsInt64(), true
			}
		}
	}
	return 0, false
}

// A step that needs another one runs after it, whatever the keys say, and the plan says how
// many dependencies it has. A plan whose steps wait for each other goes back to the model
// once and is counted by the reason it was refused.
func TestAStepRunsAfterTheOnesItNeedsAndTheTelemetryCountsTheEdges(t *testing.T) {
	o := obstest.New(t)
	w := plannerWorld(t, cyclicTrip, orderedTrip)
	w.interp.On(tripTurn, InterpretWork)
	w.telemetry = o.Providers
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask(tripTurn, "On it")
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})

	if n, inv := w.rest.Counts(); n != 1 || inv != 1 {
		t.Errorf("one reservation: %d, %d", n, inv)
	}
	if r, _ := w.taxi.Counts(); r != 1 {
		t.Errorf("one taxi: %d", r)
	}
	table := o.SpansNamed("robotelos.operation restaurant.reserve")
	taxi := o.SpansNamed("robotelos.operation taxi.book")
	if len(table) != 1 || len(taxi) != 1 {
		t.Fatalf("each call is a span: %d table, %d taxi", len(table), len(taxi))
	}
	if !table[0].EndTime().Before(taxi[0].StartTime()) && !table[0].EndTime().Equal(taxi[0].StartTime()) {
		t.Errorf("the taxi starts at %v, before the table has ended at %v", taxi[0].StartTime(), table[0].EndTime())
	}

	w.eventually("the plan to be adopted", func() bool {
		for _, s := range o.SpansNamed("robotelos.run.process") {
			if hasEvent(s, "robotelos.plan.adopted") {
				return true
			}
		}
		return false
	})
	var steps, edges int64 = -1, -1
	for _, s := range o.SpansNamed("robotelos.run.process") {
		if n, ok := eventInt(s, "robotelos.plan.adopted", obs.KeyPlanSteps); ok {
			steps = n
			edges, _ = eventInt(s, "robotelos.plan.adopted", obs.KeyPlanEdges)
		}
	}
	if steps != 2 || edges != 1 {
		t.Errorf("the adopted plan has %d steps and %d dependencies, want 2 and 1", steps, edges)
	}
	if n := o.Count("robotelos.plan.rejected", "robotelos.reason", "dependency_cycle"); n != 1 {
		t.Errorf("the plan with a cycle was refused once, by its reason: %d", n)
	}
	if bad := o.UnboundedMetricAttributes(); len(bad) != 0 {
		t.Errorf("an attribute of a metric is not on the list: %v", bad)
	}
}
