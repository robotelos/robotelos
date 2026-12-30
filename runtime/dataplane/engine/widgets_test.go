// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func widgetEngine(t *testing.T) *Engine {
	t.Helper()
	obj := func(id string, outs []string, p *taskplanner.Presentation) taskplanner.CapabilityDef {
		return taskplanner.CapabilityDef{
			ID: id, Version: "1", Description: "Reads " + id + ".", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			Outputs:     outs, Outcome: &taskplanner.Outcome{Field: outs[0], Op: "exists"}, Presents: p,
		}
	}
	reg, err := taskplanner.NewRegistry(
		obj("machines.list", []string{"machines", "count"}, &taskplanner.Presentation{Widget: taskplanner.WidgetList, From: "machines", Title: "name", Status: "state", Icons: map[string]string{"down": "error"}}),
		obj("quotes.compare", []string{"quotes"}, &taskplanner.Presentation{Widget: taskplanner.WidgetTable, From: "quotes", Details: []string{"supplier", "price"}}),
		obj("weather.get", []string{"forecast"}, nil),
	)
	if err != nil {
		t.Fatal(err)
	}
	return &Engine{cfg: Config{Catalog: reg}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestWidgetsComeFromThePresentedOutputOfEachStepInPlanOrder(t *testing.T) {
	e := widgetEngine(t)
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "q", Capability: "quotes.compare", Produces: map[string]string{"buy.quotes": "quotes"}},
		{Key: "w", Capability: "weather.get", Produces: map[string]string{"day.weather": "forecast"}},
		{Key: "m1", Capability: "machines.list", Produces: map[string]string{"hall.count": "count", "hall.a": "machines"}},
		{Key: "m2", Capability: "machines.list", Produces: map[string]string{"hall.b": "machines"}},
	}}
	recorded := map[string]json.RawMessage{
		"buy.quotes":  json.RawMessage(`[{"supplier":"Nordstahl","price":12.5}]`),
		"day.weather": json.RawMessage(`[{"name":"rain"}]`),
		"hall.count":  json.RawMessage(`[{"name":"counted"}]`),
		"hall.a":      json.RawMessage(`[{"name":"Press 1","state":"up"}]`),
		"hall.b":      json.RawMessage(`[{"name":"Lathe 2","state":"down"}]`),
	}
	got := e.widgetsOf(&runState{ID: "run_1", Plan: plan}, recorded)
	if len(got) != 2 || got[0]["id"] != "srf_table:quotes.compare" || got[1]["id"] != "srf_list:machines.list" {
		t.Fatalf("widgets %v, want the table then the one list", got)
	}
	if f := got[1]["fallback"].(string); !strings.Contains(f, "Lathe 2") || strings.Contains(f, "Press 1") || strings.Contains(f, "counted") {
		t.Errorf("the list's fallback %q, want the later step's machines only", f)
	}
	if f := got[0]["fallback"].(string); !strings.Contains(f, "Nordstahl") {
		t.Errorf("the table's fallback %q", f)
	}
}

func TestAResultWithNothingToShowOrNoWayToShowItHasNoWidget(t *testing.T) {
	e := widgetEngine(t)
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{
		{Key: "q", Capability: "quotes.compare", Produces: map[string]string{"buy.quotes": "quotes"}},
		{Key: "m", Capability: "machines.list", Produces: map[string]string{"hall.machines": "machines"}},
	}}
	for name, recorded := range map[string]map[string]json.RawMessage{
		"empty":       {"buy.quotes": json.RawMessage(`[]`), "hall.machines": json.RawMessage(`[]`)},
		"not a list":  {"buy.quotes": json.RawMessage(`{"supplier":"x"}`), "hall.machines": json.RawMessage(`"Press 1"`)},
		"not written": {},
	} {
		if got := e.widgetsOf(&runState{ID: "run_1", Plan: plan}, recorded); len(got) != 0 {
			t.Errorf("%s: widgets %v", name, got)
		}
	}
	if got := e.widgetsOf(&runState{ID: "run_1"}, nil); got != nil {
		t.Errorf("no plan: %v", got)
	}
}

// A report holds at most protocol.MaxMessageSurfaces widgets: the first steps' are kept, so that the report is never refused for them.
func TestAReportHoldsNoMoreWidgetsThanAMessageMay(t *testing.T) {
	var (
		defs     []taskplanner.CapabilityDef
		plan     = &taskplanner.Plan{}
		recorded = map[string]json.RawMessage{}
	)
	for i := range protocol.MaxMessageSurfaces + 2 {
		id := fmt.Sprintf("hall%d.list", i)
		defs = append(defs, taskplanner.CapabilityDef{
			ID: id, Version: "1", Description: "Reads " + id + ".", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}},
			Outputs:     []string{"machines"}, Outcome: &taskplanner.Outcome{Field: "machines", Op: "exists"},
			Presents: &taskplanner.Presentation{Widget: taskplanner.WidgetList, From: "machines", Title: "name"},
		})
		fact := fmt.Sprintf("hall%d.machines", i)
		plan.Steps = append(plan.Steps, taskplanner.Step{Key: fmt.Sprintf("s%d", i), Capability: id, Produces: map[string]string{fact: "machines"}})
		recorded[fact] = json.RawMessage(`[{"name":"Press"}]`)
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{cfg: Config{Catalog: reg}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	got := e.widgetsOf(&runState{ID: "run_1", Plan: plan}, recorded)
	if len(got) != protocol.MaxMessageSurfaces || got[0]["id"] != "srf_list:hall0.list" || got[len(got)-1]["id"] != fmt.Sprintf("srf_list:hall%d.list", protocol.MaxMessageSurfaces-1) {
		t.Errorf("%d widgets, from %v to %v; want the first %d", len(got), got[0]["id"], got[len(got)-1]["id"], protocol.MaxMessageSurfaces)
	}
}

func buttonEngine(t *testing.T, withStop bool) *Engine {
	t.Helper()
	empty := map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"machine": map[string]any{"type": "string"}}}
	defs := []taskplanner.CapabilityDef{{
		ID: "hall.list", Version: "1", Description: "Lists machines.", Kind: taskplanner.KindQuery, RetrySafe: true, InputSchema: empty,
		Outputs: []string{"machines"}, Outcome: &taskplanner.Outcome{Field: "machines", Op: "exists"},
		Presents: &taskplanner.Presentation{Widget: taskplanner.WidgetList, From: "machines", Title: "name", Status: "state", Actions: []taskplanner.WidgetAction{
			{ID: "stop", Icon: "stop", Capability: "hall.stop", Input: map[string]string{"machine": "name"}, When: []string{"RUNNING"}},
		}},
	}}
	if withStop {
		defs = append(defs, taskplanner.CapabilityDef{
			ID: "hall.stop", Version: "1", Description: "Stops a machine.", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended, RetrySafe: true, InputSchema: empty,
			Outputs: []string{"state", "since"}, Outcome: &taskplanner.Outcome{Field: "state", Op: "equals", Value: json.RawMessage(`"STOPPED"`)},
		})
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return &Engine{cfg: Config{Catalog: reg}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// A widget keeps what its buttons do and the call that read it, beside what it shows; a button whose capability the engine does not have
// is not shown, so that no button is pressed in vain.
func TestAWidgetKeepsWhatItsButtonsDo(t *testing.T) {
	plan := &taskplanner.Plan{Steps: []taskplanner.Step{{Key: "l", Capability: "hall.list", Input: json.RawMessage(`{"hall":"B"}`), Produces: map[string]string{"hall.machines": "machines"}}}}
	recorded := map[string]json.RawMessage{"hall.machines": json.RawMessage(`[{"name":"Lathe 2","state":"RUNNING"}]`)}
	got := buttonEngine(t, true).widgetsOf(&runState{ID: "run_1", Plan: plan}, recorded)
	bound, _ := json.Marshal(got[0]["bound"])
	source, _ := json.Marshal(got[0]["source"])
	if fmt.Sprint(got[0]["actions"]) != "[stop-r0]" || string(bound) != `{"stop-r0":{"capability":"hall.stop","input":{"machine":"Lathe 2"},"title":"Lathe 2"}}` ||
		string(source) != `{"capability":"hall.list","input":{"hall":"B"}}` {
		t.Errorf("the widget keeps %v %s %s", got[0]["actions"], bound, source)
	}
	without := buttonEngine(t, false).widgetsOf(&runState{ID: "run_1", Plan: plan}, recorded)
	if _, ok := without[0]["actions"]; ok || strings.Contains(fmt.Sprint(without[0]["messages"]), "Button") {
		t.Errorf("a button the engine cannot do: %v", without[0])
	}
}

type allowAll struct{}

func (allowAll) Authorize(context.Context, taskplanner.Question) (taskplanner.Ruling, error) {
	return taskplanner.Ruling{}, nil
}

func posted(id, source string, bound map[string]string) postedSurface {
	s := postedSurface{ID: id}
	if source != "" {
		s.Source = &struct {
			Capability string          `json:"capability"`
			Input      json.RawMessage `json:"input"`
		}{Capability: source, Input: json.RawMessage(`{}`)}
	}
	s.Bound = map[string]struct {
		Capability string          `json:"capability"`
		Input      json.RawMessage `json:"input"`
		Title      string          `json:"title"`
	}{}
	for action, capability := range bound {
		s.Bound[action] = struct {
			Capability string          `json:"capability"`
			Input      json.RawMessage `json:"input"`
			Title      string          `json:"title"`
		}{Capability: capability, Title: action}
	}
	return s
}

// A press finds its widget by the widget's id and the button's action id, among the widgets of the report it was shown with.
func TestAPressFindsItsWidgetAndButton(t *testing.T) {
	surfaces := []postedSurface{
		posted("srf_list:other.list", "other.list", map[string]string{"stop-r0": "other.stop"}),
		posted("srf_list:hall.list", "hall.list", map[string]string{"stop-r0": "hall.stop"}),
		posted("srf_list:nosource.list", "", map[string]string{"stop-r0": "hall.stop"}),
	}
	if s, ok := pressedSurface(surfaces, PressRef{Surface: "srf_list:hall.list", Action: "stop-r0"}); !ok || s.Bound["stop-r0"].Capability != "hall.stop" {
		t.Errorf("found %+v %v, want the hall's stop", s, ok)
	}
	for _, p := range []PressRef{{Surface: "srf_list:hall.list", Action: "stop-r1"}, {Surface: "srf_list:gone.list", Action: "stop-r0"}, {Surface: "srf_list:nosource.list", Action: "stop-r0"}} {
		if _, ok := pressedSurface(surfaces, p); ok {
			t.Errorf("%+v found a widget", p)
		}
	}
}

// A widget is read again only for the person it was read for, and only when the call that read it was kept.
func TestAWidgetIsReadAgainOnlyForItsReader(t *testing.T) {
	theirs := posted("srf_list:hall.list", "hall.list", map[string]string{"stop-r0": "hall.stop", "stop-r1": "hall.stop"})
	theirs.Principal = "par_bob"
	surfaces := []postedSurface{posted("srf_list:nosource.list", "", map[string]string{"stop-r0": "hall.stop"}), theirs}
	if got := readableBy(surfaces, "par_ann"); len(got) != 0 {
		t.Errorf("another person's widget can be read again: %+v", got)
	}
	got := readableBy(surfaces, "par_bob")
	if len(got) != 1 || got[0].Capability != "hall.list" || string(got[0].Input) != "{}" || fmt.Sprint(got[0].Buttons) != "[hall.stop hall.stop]" {
		t.Errorf("the widgets of the reader: %+v", got)
	}
}

// refuseOne lets the account use every capability but one.
type refuseOne string

func (r refuseOne) Authorize(_ context.Context, q taskplanner.Question) (taskplanner.Ruling, error) {
	if q.Capability == string(r) {
		return taskplanner.Ruling{}, taskplanner.ErrNotAuthorized
	}
	return taskplanner.Ruling{}, nil
}

// A plan is admitted without the step that reads a widget again when that step is refused: the person did not ask for it. A plan
// refused for a step the person asked for stays refused.
func TestAWidgetReadAgainNeverStopsAChange(t *testing.T) {
	e := buttonEngine(t, true)
	st := &runState{Account: "acct"}
	p, _ := taskplanner.ProposePress(e.cfg.Catalog, taskplanner.Press{Capability: "hall.stop", Input: json.RawMessage(`{"machine":"Lathe 2"}`), Title: "Lathe 2"},
		&taskplanner.WidgetSource{Capability: "hall.list", Input: json.RawMessage(`{}`)})
	e.cfg.Policy = refuseOne("hall.list")
	plan, err := e.admitReadingAgain(t.Context(), st, p)
	if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Capability != "hall.stop" {
		t.Errorf("a press whose widget may not be read: %+v %v, want the press alone", plan.Steps, err)
	}
	e.cfg.Policy = refuseOne("hall.stop")
	if _, err := e.admitReadingAgain(t.Context(), st, p); !errors.Is(err, taskplanner.ErrNotAuthorized) {
		t.Errorf("a press the account may not make: %v, want it refused", err)
	}
	e.cfg.Policy = allowAll{}
	if plan, err := e.admitReadingAgain(t.Context(), st, p); err != nil || len(plan.Steps) != 2 {
		t.Errorf("a press that may read its widget: %+v %v", plan.Steps, err)
	}
}
