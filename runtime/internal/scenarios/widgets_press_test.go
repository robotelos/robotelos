//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// schedulesWorld is a person alice with two schedules she set up in the conversation, the camera price (running) and the permit
// (paused), who asks what runs for her. The model answers each planning call with plans, in order.
func schedulesWorld(t *testing.T, plans ...string) (*world, *robotelos.Conversation) {
	t.Helper()
	return schedulesWorldIn(t, false, plans...)
}

// schedulesWorldIn is schedulesWorld in a group conversation when group is set.
func schedulesWorldIn(t *testing.T, group bool, plans ...string) (*world, *robotelos.Conversation) {
	t.Helper()
	w := newWorld(t, plans...)
	w.catalog = watchCatalog(t)
	s := w.schedules()
	w.providers = map[string]engine.Provider{
		"shop.price.get":          &Source{Answers: prices(900)},
		capabilities.ScheduleList: s, capabilities.SchedulePause: s, capabilities.ScheduleResume: s, capabilities.ScheduleEnd: s,
	}
	w.interp.On(whatRuns, InterpretWork)
	conv, err := w.client.Start(w.ctx, "concierge", "Briefings")
	if group {
		conv, err = w.client.StartGroup(w.ctx, "Briefings", "concierge")
	}
	if err != nil {
		t.Fatal(err)
	}
	mine := func(text string) func(*engine.Standing) {
		return func(s *engine.Standing) { s.Text, s.Origin.Subject = text, alice.ID }
	}
	w.stand("std_price", conv.ID(), time.Hour, 48*time.Hour, mine("Tell me the camera price"))
	w.stand("std_permit", conv.ID(), time.Hour, 48*time.Hour, mine("Tell me the status of the permit"))
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person' WHERE standing_id = 'std_permit'`)
	w.start(w.engine("engine-1", engine.Hooks{}))
	return w, conv
}

const whatRuns = "What runs for me?"

// listPlan is the plan of "what runs for me?".
var listPlan = `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + whatRuns + `",
  "successCriteria":[{"key":"listed","fact":"schedule.count","op":"exists"}]},
  "steps":[{"key":"list","capability":"` + capabilities.ScheduleList + `","input":{},"dependsOn":[],"produces":{"schedule.list":"schedules","schedule.count":"count"}}]}`

func statusOf(w *world, id string) string {
	return w.str(`SELECT status FROM robotelos_standing_goals WHERE standing_id = $1`, id)
}

// planned counts the planning calls of the model: a press plans without one.
func planned(w *world) int {
	return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE kind = 'model' AND capability = 'planner'`)
}

// nextRevision reads on until the widget id is at a later revision than after, and returns it.
func (w *world) nextRevision(conv *robotelos.Conversation, id string, after int) client.Surface {
	w.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		for _, s := range conv.Projection().Surfaces {
			if s.ID == id && s.Revision > after {
				return s
			}
		}
		ctx, cancel := context.WithTimeout(w.ctx, 200*time.Millisecond)
		_, _ = conv.Next(ctx)
		cancel()
	}
	w.t.Fatalf("the widget %s did not change after revision %d", id, after)
	return client.Surface{}
}

// WG3: the person pauses a schedule with its button. The press runs as a goal through the Goal Manager, planned without the model: the
// schedule is paused, the list is read again and shown at its next revision beside the report, with the button that resumes it. A
// button of the revision before does nothing. The same change made in words shows in the widget the same way.
func TestWG3_APersonPausesAScheduleWithItsButton(t *testing.T) {
	const pauseWords = "Pause the permit"
	words := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + pauseWords + `",
	  "successCriteria":[{"key":"paused","fact":"schedule.status","op":"equals","value":"paused"}]},
	  "steps":[{"key":"pause","capability":"` + capabilities.SchedulePause + `","input":{"task":"the permit"},"dependsOn":[],"produces":{"schedule.status":"status"}}]}`
	w, conv := schedulesWorld(t, listPlan, words)
	id := "srf_list:" + capabilities.ScheduleList
	first := w.widgetOf(conv, id, w.askIn(conv, whatRuns))
	if planned(w) != 1 {
		t.Fatalf("%d planning calls for the question, want 1", planned(w))
	}

	if err := conv.Act(w.ctx, id, "pause-r0"); err != nil {
		t.Fatal(err)
	}
	second := w.nextRevision(conv, id, first.Revision)
	if got := statusOf(w, "std_price"); got != "PAUSED" {
		t.Fatalf("the camera price is %s after its pause button, want PAUSED", got)
	}
	c := componentsOf(t, second)
	if second.Revision != 2 || c["r0_i"]["name"] != "pause" || strings.Join(second.Actions, " ") != "resume-r0 end-r0 resume-r1 end-r1" {
		t.Errorf("after the press: revision %d, icon %v, actions %v", second.Revision, c["r0_i"], second.Actions)
	}
	if second.AnchorEventID == first.AnchorEventID {
		t.Error("the widget read again is not beside the report of the press")
	}
	if planned(w) != 1 {
		t.Errorf("%d planning calls, want the press planned without the model", planned(w))
	}

	// The button of the first revision is no longer there: its press is stale and changes nothing.
	rc, err := w.client.Low().SurfaceAction(w.ctx, conv.ID(), "cmd_old_button", id, first.Revision, "end-r0")
	if err != nil || rc.Disposition != protocol.Stale {
		t.Fatalf("a press of the old button: %+v %v, want stale", rc, err)
	}

	// The same kind of change in words: the permit is resumed by its button, then paused again in words, and the widget shows it.
	if err := conv.Act(w.ctx, id, "resume-r1"); err != nil {
		t.Fatal(err)
	}
	third := w.nextRevision(conv, id, second.Revision)
	if got := statusOf(w, "std_permit"); got != "ACTIVE" || componentsOf(t, third)["r1_i"]["name"] != "play" {
		t.Fatalf("after resume: %s, icon %v", got, componentsOf(t, third)["r1_i"])
	}
	w.interp.On(pauseWords, InterpretWork)
	if err := conv.Send(w.ctx, pauseWords); err != nil {
		t.Fatal(err)
	}
	fourth := w.nextRevision(conv, id, third.Revision)
	if got := statusOf(w, "std_permit"); got != "PAUSED" || componentsOf(t, fourth)["r1_i"]["name"] != "pause" {
		t.Errorf("paused in words: %s, the widget's icon %v", got, componentsOf(t, fourth)["r1_i"])
	}
	if got := statusOf(w, "std_price"); got != "PAUSED" {
		t.Errorf("the camera price is %s: a press or the words changed another schedule", got)
	}
}

// WG4: a schedule is its starter's to change. Bob, in the same conversation, sees alice's list and its buttons, but his press of a
// button changes nothing: the goal acts for him, and the schedule is not his.
func TestWG4_APressActsForWhoPressed(t *testing.T) {
	w, conv := schedulesWorldIn(t, true, listPlan)
	if err := conv.Invite(w.ctx, bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	theirs, err := telephoneScenarioClient(t, w, bob, "text").Join(w.ctx, conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	id := "srf_list:" + capabilities.ScheduleList
	agent := ""
	for _, p := range conv.Participants() {
		if p.Kind == "agent" {
			agent = p.ID
		}
	}
	first := w.widgetOf(conv, id, w.askIn(conv, whatRuns, robotelos.Mention(agent)))
	w.widgetOf(theirs, id, first.AnchorEventID)
	if err := theirs.Act(w.ctx, id, "pause-r0"); err != nil {
		t.Fatal(err)
	}
	w.eventually("bob's press to end", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->'press' IS NOT NULL AND status <> 'RUNNING' AND status <> 'PENDING'`) == 1
	})
	if got := statusOf(w, "std_price"); got != "ACTIVE" {
		t.Errorf("bob's press changed alice's schedule: %s", got)
	}
	if subject := w.str(`SELECT request->'origin'->>'Subject' FROM robotelos_engine_runs WHERE request->'press' IS NOT NULL`); subject != bob.ID {
		t.Errorf("the press acted for %q, want bob", subject)
	}
	// The widget shows what was read for alice, so bob's press does not read it again as bob: it would turn into his list.
	if plan := w.str(`SELECT plan FROM robotelos_engine_runs WHERE request->'press' IS NOT NULL`); strings.Contains(plan, capabilities.ScheduleList) {
		t.Errorf("bob's press read alice's widget again: %s", plan)
	}
	// The button was pressed in this revision: pressing it again, by anyone, runs nothing twice.
	if err := conv.Act(w.ctx, id, "pause-r0"); err == nil || !strings.Contains(err.Error(), "pressed already") {
		t.Errorf("the button pressed a second time: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->'press' IS NOT NULL`); n != 1 {
		t.Errorf("%d runs of presses, want 1", n)
	}
}

// hallFleet is an unrelated source: machines of a hall, each running or stopped, and a capability that stops one. It records who stopped what.
type hallFleet struct {
	mu      sync.Mutex
	state   map[string]string
	stopped []string
}

const (
	fleetList = "fleet.machines.list"
	fleetStop = "fleet.machine.stop"
)

func (f *hallFleet) Invoke(_ context.Context, c engine.Call) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch c.Capability {
	case fleetList:
		var items []map[string]any
		for _, name := range []string{"Lathe 2", "Press 1"} {
			items = append(items, map[string]any{"name": name, "state": f.state[name]})
		}
		return marshalled(map[string]any{"machines": items, "count": len(items)})
	case fleetStop:
		var in struct{ Machine string }
		if err := json.Unmarshal(c.Input, &in); err != nil || f.state[in.Machine] == "" {
			return nil, fmt.Errorf("%w: no machine %q", engine.ErrRefused, in.Machine)
		}
		f.state[in.Machine] = "STOPPED"
		f.stopped = append(f.stopped, in.Machine+" by "+c.Subject)
		return marshalled(map[string]any{"state": "STOPPED"})
	}
	return nil, errors.New("fleet: unknown capability")
}

// Lookup finds nothing: a stop that was lost is sent again, and stopping a stopped machine stops nothing more.
func (f *hallFleet) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func marshalled(v any) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("fleet: %w", err)
	}
	return raw, nil
}

func fleetCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := RestaurantRegistry().List()
	empty := map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}}
	defs = append(defs,
		taskplanner.CapabilityDef{
			ID: fleetList, Version: "1", Description: "Lists the machines of the hall and whether each runs.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: empty, Outputs: []string{"machines", "count"}, Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
			Presents: &taskplanner.Presentation{
				Widget: taskplanner.WidgetList, From: "machines", Title: "name", Status: "state", Icons: map[string]string{"RUNNING": "play", "STOPPED": "stop"},
				Actions: []taskplanner.WidgetAction{{ID: "stop", Icon: "stop", Capability: fleetStop, Input: map[string]string{"machine": "name"}, When: []string{"RUNNING"}}},
			},
		},
		taskplanner.CapabilityDef{
			ID: fleetStop, Version: "1", Description: "Stops a machine of the hall.", Kind: taskplanner.KindAction, RetrySafe: true,
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"machine"},
				"properties": map[string]any{"machine": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}},
			},
			Outputs: []string{"state"}, Outcome: &taskplanner.Outcome{Field: "state", Op: "equals", Value: json.RawMessage(`"STOPPED"`)},
		},
	)
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// WG5: the same buttons for an unrelated source. A machine of a hall is stopped by its button: the capability is called once, for the
// person who pressed, with the machine of that row, and the list shows it stopped, without its button.
func TestWG5_AMachineIsStoppedWithItsButton(t *testing.T) {
	const ask = "Which machines run?"
	plan := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + ask + `",
	  "successCriteria":[{"key":"listed","fact":"hall.count","op":"exists"}]},
	  "steps":[{"key":"list","capability":"` + fleetList + `","input":{},"dependsOn":[],"produces":{"hall.machines":"machines","hall.count":"count"}}]}`
	w := newWorld(t, plan)
	w.catalog = fleetCatalog(t)
	hall := &hallFleet{state: map[string]string{"Lathe 2": "RUNNING", "Press 1": "RUNNING"}}
	w.providers = map[string]engine.Provider{fleetList: hall, fleetStop: hall}
	w.interp.On(ask, InterpretWork)
	conv, err := w.client.Start(w.ctx, "concierge", "Hall")
	if err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	id := "srf_list:" + fleetList
	first := w.widgetOf(conv, id, w.askIn(conv, ask))
	if strings.Join(first.Actions, " ") != "stop-r0 stop-r1" {
		t.Fatalf("actions %v", first.Actions)
	}
	if err := conv.Act(w.ctx, id, "stop-r1"); err != nil {
		t.Fatal(err)
	}
	second := w.nextRevision(conv, id, first.Revision)
	c := componentsOf(t, second)
	hall.mu.Lock()
	stopped := strings.Join(hall.stopped, ",")
	hall.mu.Unlock()
	if stopped != "Press 1 by "+alice.ID || c["r1_i"]["name"] != "stop" || strings.Join(second.Actions, " ") != "stop-r0" {
		t.Errorf("stopped %q, icon %v, actions %v", stopped, c["r1_i"], second.Actions)
	}
	if planned(w) != 1 {
		t.Errorf("%d planning calls, want the press planned without the model", planned(w))
	}
}

// WG6: what a button would send breaks the contract of its capability, here a schedule whose task is longer than the words a change
// takes. The press is told once as something that cannot be done; nothing is sent, nothing is tried again and no work stays open
// (robotelos/robotelos#879).
func TestWG6_APressThatBreaksTheContractEndsWithOneAnswer(t *testing.T) {
	w, conv := schedulesWorld(t, listPlan)
	w.exec(`UPDATE robotelos_standing_goals SET request = (request::jsonb || jsonb_build_object('text', $1::text))::json WHERE standing_id = 'std_price'`,
		"Tell me the camera price "+strings.Repeat("and more ", 30))
	id := "srf_list:" + capabilities.ScheduleList
	w.widgetOf(conv, id, w.askIn(conv, whatRuns))
	if err := conv.Act(w.ctx, id, "pause-r0"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the press to be told", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE request->'press' IS NOT NULL AND status = 'COMPLETED'`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations o JOIN robotelos_engine_runs r USING (run_id)
		WHERE r.request->'press' IS NOT NULL AND o.capability = $1`, engine.ReportCapability); n != 1 {
		t.Errorf("%d reports of the press, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = $1`, capabilities.SchedulePause); n != 0 {
		t.Errorf("%d calls of the change, want none", n)
	}
	if got := statusOf(w, "std_price"); got != "ACTIVE" {
		t.Errorf("the schedule is %s, want it untouched", got)
	}
}
