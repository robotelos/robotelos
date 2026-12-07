// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// An opt-in measurement of the planner prompt against a real model. It skips unless
// ROBOTELOS_EVAL_OLLAMA_URL is set. It runs the same loop as the engine (frozen call, the model,
// NextPlanning, up to three calls with feedback) and checks the outcome against what the case
// expects, with the expected times computed from the fixed "now", never written as dates of
// the day the test runs.

type liveCase struct {
	say    string
	want   string            // PLAN, CLARIFY or UNSUPPORTED
	steps  []string          // for PLAN: the capabilities, in key order
	values map[string]string // for PLAN: "capability.field" -> expected value
	field  string            // for CLARIFY: the field that is missing
}

// liveRegistry is the product's own catalog: the live planner is measured with what the agent has, not with a copy.
func liveRegistry(t *testing.T) *taskplanner.Registry {
	t.Helper()
	return capabilities.Registry()
}

// now is Monday 2026-11-16, 14:05 in Berlin.
var liveCases = []liveCase{
	{say: "Remind me tomorrow at 9 to call Anna", want: "PLAN", steps: []string{"reminder.create"}, values: map[string]string{"reminder.create.at": "2026-11-17T09:00:00"}},
	{say: "Erinnere mich morgen um 8 Uhr an den Zahnarzt", want: "PLAN", steps: []string{"reminder.create"}, values: map[string]string{"reminder.create.at": "2026-11-17T08:00:00"}},
	{say: "Remind me in two hours to take the laundry out", want: "PLAN", steps: []string{"reminder.create"}, values: map[string]string{"reminder.create.at": "2026-11-16T16:05:00"}},
	{say: "Remind me on Friday at 5pm to send the invoice", want: "PLAN", steps: []string{"reminder.create"}, values: map[string]string{"reminder.create.at": "2026-11-20T17:00:00"}},
	{say: "Remind me next Monday at 8:30 about the standup", want: "PLAN", steps: []string{"reminder.create"}, values: map[string]string{"reminder.create.at": "2026-11-23T08:30:00"}},
	{say: "Erinnere mich heute Abend um 9 daran, die Wäsche aufzuhängen", want: "PLAN", steps: []string{"reminder.create"}, values: map[string]string{"reminder.create.at": "2026-11-16T21:00:00"}},
	{say: "Book a table for two at 19:00", want: "PLAN", steps: []string{"restaurant.reserve"}, values: map[string]string{"restaurant.reserve.time": "19:00", "restaurant.reserve.party_size": "2"}},
	{
		say: "Remind me tomorrow at 9 to call Anna and book a table for four at 20:00 tonight", want: "PLAN",
		steps: []string{"reminder.create", "restaurant.reserve"}, values: map[string]string{"reminder.create.at": "2026-11-17T09:00:00", "restaurant.reserve.party_size": "4"},
	},
	{say: "Erinnere mich an die Hausverwaltung", want: "CLARIFY", field: "at"},
	{say: "Remind me to call Anna", want: "CLARIFY", field: "at"},
	{say: "Reserviere einen Tisch um halb acht", want: "CLARIFY", field: "party_size"},
	{say: "Send an email to my landlord that the rent is late", want: "UNSUPPORTED"},
}

func TestLivePlannerAgainstOllama(t *testing.T) {
	url := os.Getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL to measure the planner against a real model")
	}
	name := os.Getenv("ROBOTELOS_EVAL_MODEL")
	if name == "" {
		name = "qwen3:8b"
	}
	ctx := context.Background()
	m, err := models.Open(ctx, models.Config{
		OllamaURL: url, Interpreter: models.Spec{Name: name}, Narrator: models.Spec{Name: name}, Planner: models.Spec{Name: name},
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := liveRegistry(t)
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no time zone data")
	}
	now := time.Date(2026, 11, 16, 14, 5, 0, 0, berlin)
	planner := m.Planner()
	// Warm up: the first call loads the model and would distort the latency.
	_, _ = planner.Complete(ctx, engine.ModelRequest{Kind: "plan", Input: callFor(t, reg, now, "Hello", nil)})

	var right, firstTry, calls, invented, unneeded, valuesRight, valuesTotal, fromSlots, ownQuestion int
	var total time.Duration
	for _, c := range liveCases {
		start := time.Now()
		var answers []json.RawMessage
		var feedback []taskplanner.Issue
		var d taskplanner.Decision
		for {
			raw, err := planner.Complete(ctx, engine.ModelRequest{Kind: "plan", Input: callFor(t, reg, now, c.say, feedback)})
			if err != nil {
				t.Fatalf("%q: %v", c.say, err)
			}
			answers = append(answers, raw)
			// As the engine decides it: with the request, so that a number the model calls the person's own is held to it.
			d = taskplanner.NextPlanningFor(answers, reg, taskplanner.When{Request: c.say, Now: now, Zone: "Europe/Berlin"})
			if d.Kind != taskplanner.DecideAsk {
				break
			}
			feedback = d.Feedback
		}
		took := time.Since(start)
		total += took
		calls += len(answers)
		kind := map[taskplanner.DecisionKind]string{
			taskplanner.DecidePlan: "PLAN", taskplanner.DecideClarify: "CLARIFY", taskplanner.DecideUnsupported: "UNSUPPORTED", taskplanner.DecideStop: "STOP",
		}[d.Kind]
		ok := kind == c.want
		note := ""
		switch {
		case ok && kind == "PLAN":
			got := map[string]string{}
			var caps []string
			for _, s := range d.Proposal.Steps {
				caps = append(caps, s.Capability)
				var in map[string]any
				_ = json.Unmarshal(s.Input, &in)
				for k, v := range in {
					got[s.Capability+"."+k] = strings.TrimSuffix(strings.TrimPrefix(toString(v), ""), ".0")
				}
			}
			if strings.Join(caps, ",") != strings.Join(c.steps, ",") {
				ok, note = false, "wrong capabilities "+strings.Join(caps, ",")+" "+string(answers[len(answers)-1])
			}
			for k, want := range c.values {
				valuesTotal++
				if got[k] == want {
					valuesRight++
				} else {
					ok = false
					note = strings.TrimSpace(note + " " + k + "=" + got[k] + " want " + want + ";")
				}
			}
		case ok && kind == "CLARIFY":
			// The question is either the model's own words or the asks that the labels of a plan produced; what matters is that the
			// field that is missing is the one that is asked.
			asked := false
			for _, a := range d.Asks {
				asked = asked || a.Field == c.field
			}
			if !asked {
				ok, note = false, "the field "+c.field+" is not asked"
			}
		case !ok && kind == "PLAN" && c.want == "CLARIFY":
			invented++
			note = "INVENTED a value where a question was right: " + string(answers[len(answers)-1])
		case !ok && kind == "CLARIFY" && c.want == "PLAN":
			unneeded++
			note = "asked where it could have planned"
		}
		if ok {
			right++
			if len(answers) == 1 {
				firstTry++
			}
		}
		// A question can come from the labels of a plan (the plan is kept and can be adopted with open slots) or be the
		// model's own (no plan): the open-slot path of the engine exists only for the first.
		if d.Kind == taskplanner.DecideClarify {
			path := "the model's own question, no plan to adopt"
			if d.FromSlots && len(d.Proposal.Steps) > 0 {
				path = "from the labels of a plan, adoptable with open slots"
				fromSlots++
			} else {
				ownQuestion++
			}
			note = strings.TrimSpace(note + " [" + path + "]")
		}
		t.Logf("%-5v %-11s want %-11s calls %d %5dms  %q %s", ok, kind, c.want, len(answers), took.Milliseconds(), c.say, note)
	}
	t.Logf("questions: %d from the labels of a plan (adoptable with open slots), %d the model's own", fromSlots, ownQuestion)
	t.Logf("model %s, %d cases: right %d, right on the first call %d, invented value %d, unneeded question %d; values right %d of %d; %d calls, mean %v per case",
		name, len(liveCases), right, firstTry, invented, unneeded, valuesRight, valuesTotal, calls, (total / time.Duration(len(liveCases))).Round(time.Millisecond))
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		b, _ := json.Marshal(x)
		return string(b)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func callFor(t *testing.T, reg *taskplanner.Registry, now time.Time, request string, feedback []taskplanner.Issue) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"kind": "plan", "promptVersion": "live", "catalogDigest": reg.Digest(),
		"input": taskplanner.PlanningInput{Catalog: reg.List(), Now: now.UTC(), Zone: "Europe/Berlin", Request: request, Feedback: feedback},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
