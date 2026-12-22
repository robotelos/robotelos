// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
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
	got := e.widgetsOf("run_1", plan, recorded)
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
		if got := e.widgetsOf("run_1", plan, recorded); len(got) != 0 {
			t.Errorf("%s: widgets %v", name, got)
		}
	}
	if got := e.widgetsOf("run_1", nil, nil); got != nil {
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
	got := e.widgetsOf("run_1", plan, recorded)
	if len(got) != protocol.MaxMessageSurfaces || got[0]["id"] != "srf_list:hall0.list" || got[len(got)-1]["id"] != fmt.Sprintf("srf_list:hall%d.list", protocol.MaxMessageSurfaces-1) {
		t.Errorf("%d widgets, from %v to %v; want the first %d", len(got), got[0]["id"], got[len(got)-1]["id"], protocol.MaxMessageSurfaces)
	}
}
