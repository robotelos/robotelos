//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A read that gives a version and a write that is fenced by it. The model plans only the write; the planner derives the read and the binding,
// and the engine puts the version the read recorded into the write when it sends it (docs DESIGN-HTP-METHODS.md, 3.3).

type versionStore struct {
	mu      sync.Mutex
	reads   int
	writes  []json.RawMessage
	version int
}

func (v *versionStore) provider(capability string) engine.Provider {
	return providerFunc(func(_ context.Context, c engine.Call) (json.RawMessage, error) {
		v.mu.Lock()
		defer v.mu.Unlock()
		switch capability {
		case "thing.get":
			v.reads++
			return json.RawMessage(`{"id":"a1","version":` + itoaInt(v.version) + `}`), nil
		default:
			v.writes = append(v.writes, c.Input)
			return json.RawMessage(`{"version":` + itoaInt(v.version+1) + `}`), nil
		}
	})
}

type providerFunc func(context.Context, engine.Call) (json.RawMessage, error)

func (f providerFunc) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	return f(ctx, c)
}

func (providerFunc) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func itoaInt(n int) string { return strconv.Itoa(n) }

func thingCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	idSchema := map[string]any{"type": "string", "minLength": 1.0, "maxLength": 64.0}
	get := taskplanner.CapabilityDef{
		ID: "thing.get", Version: "1", Description: "Reads a thing.", Kind: taskplanner.KindQuery, RetrySafe: true,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []any{"id"}, "properties": map[string]any{"id": idSchema}},
		Outputs:     []string{"id", "version"}, Outcome: &taskplanner.Outcome{Field: "id", Op: "exists"},
		OutputTypes: map[string]taskplanner.PortType{"version": {Type: "thing.version", Of: []string{"id"}}},
	}
	update := taskplanner.CapabilityDef{
		ID: "thing.update", Version: "1", Description: "Changes a thing.", Kind: taskplanner.KindAction, Approval: taskplanner.AskUnattended,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"id", "name", "expectedVersion"},
			"properties": map[string]any{"id": idSchema, "name": idSchema, "expectedVersion": map[string]any{"type": "integer", "minimum": 1.0}},
		},
		Outputs: []string{"version"}, Outcome: &taskplanner.Outcome{Field: "version", Op: "exists"},
		InputTypes: map[string]taskplanner.PortType{"expectedVersion": {Type: "thing.version", Of: []string{"id"}}},
	}
	reg, err := taskplanner.NewRegistry(get, update)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

const renameAnswer = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Rename the thing"},"steps":[` +
	`{"key":"rename","capability":"thing.update","input":{"id":"a1","name":"fresh"},` +
	`"provenance":{"id":{"source":"user","confidence":1,"quote":"a1"},"name":{"source":"user","confidence":1,"quote":"fresh"}}}]}`

func TestTheWriteIsSentWithTheVersionTheReadRecorded(t *testing.T) {
	store := &versionStore{version: 7}
	w := newWorld(t, renameAnswer)
	w.catalog = thingCatalog(t)
	w.providers = map[string]engine.Provider{"thing.get": store.provider("thing.get"), "thing.update": store.provider("thing.update")}
	w.interp.On("Rename thing a1 to fresh", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Rename thing a1 to fresh", "Done:")

	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.reads != 1 || len(store.writes) != 1 {
		t.Fatalf("reads %d, writes %d; want 1 and 1", store.reads, len(store.writes))
	}
	var sent map[string]any
	_ = json.Unmarshal(store.writes[0], &sent)
	if sent["expectedVersion"] != float64(7) || sent["name"] != "fresh" || sent["id"] != "a1" {
		t.Errorf("the write was sent as %s, want the version 7 that the read recorded", store.writes[0])
	}
	// The plan holds the reference and not the value.
	plan := w.str(`SELECT plan::text FROM robotelos_engine_runs LIMIT 1`)
	if !strings.Contains(plan, `"bindings"`) || strings.Contains(plan, `"expectedVersion":7`) {
		t.Errorf("the plan must hold the binding, not the value:\n%s", plan)
	}
}

// With many capabilities the planner chooses from an index first: the planning call holds the contracts of what was chosen and of what their
// typed inputs need (here the read), and nothing else (DESIGN-HTP-METHODS.md 3.4).
func bigCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	base := thingCatalog(t).List()
	for i := range 24 {
		id := "filler.thing" + strconv.Itoa(i)
		base = append(base, taskplanner.CapabilityDef{
			ID: id, Version: "1", Description: "Does filler work number " + strconv.Itoa(i) + ". It needs a query.", Kind: taskplanner.KindQuery, RetrySafe: true,
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"q"},
				"properties": map[string]any{"q": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 20.0}},
			},
			Outputs: []string{"r"}, Outcome: &taskplanner.Outcome{Field: "r", Op: "exists"},
		})
	}
	reg, err := taskplanner.NewRegistry(base...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

const selectUpdate = `{"capabilities":["thing.update"]}`

// A choice that names nothing of the index stops the run: no plan is asked for with an empty catalog.
func TestAChoiceThatIsNotInTheIndexStopsTheRunBeforeAnyPlanning(t *testing.T) {
	w := newWorld(t, `{"capabilities":["thing.unknown"]}`, renameAnswer)
	w.catalog = bigCatalog(t)
	w.interp.On("Rename thing a1 to fresh", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	if err := w.converse().conv.Send(w.ctx, "Rename thing a1 to fresh"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the run to stop", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'PAUSED' AND wake_at IS NULL`) == 1
	})
	if n := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key = 'm1'`); n != 0 || w.model.Calls() != 1 {
		t.Errorf("%d plannings after a choice that cannot be used, %d model calls, want none and 1", n, w.model.Calls())
	}
}

func TestAPlannerThatChoosesFromTheIndexPlansWithTheContractsOfWhatItChose(t *testing.T) {
	store := &versionStore{version: 7}
	w := newWorld(t, selectUpdate, renameAnswer)
	w.catalog = bigCatalog(t)
	w.providers = map[string]engine.Provider{"thing.get": store.provider("thing.get"), "thing.update": store.provider("thing.update")}
	w.interp.On("Rename thing a1 to fresh", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Rename thing a1 to fresh", "Done:")
	w.eventually("the run to complete", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`) == 1
	})

	reqs := w.model.Requests()
	if len(reqs) != 2 || reqs[0].Kind != "select" || reqs[1].Kind != "plan" {
		kinds := []string{}
		for _, r := range reqs {
			kinds = append(kinds, r.Kind)
		}
		t.Fatalf("the model was asked %v, want the choice and then the plan", kinds)
	}
	var plan struct {
		Input struct {
			Catalog []struct{ ID string } `json:"catalog"`
		} `json:"input"`
	}
	if err := json.Unmarshal(reqs[1].Input, &plan); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range plan.Input.Catalog {
		ids = append(ids, d.ID)
	}
	if strings.Join(ids, ",") != "thing.get,thing.update" {
		t.Errorf("the planning call held %v: the write that was chosen and the read its version needs, and nothing else", ids)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.writes) != 1 || !strings.Contains(string(store.writes[0]), `"expectedVersion":7`) {
		t.Errorf("the write = %v", store.writes)
	}
}

// A catalog under the threshold is planned in one call, as before.
func TestASmallCatalogIsPlannedInOneCallAsBefore(t *testing.T) {
	store := &versionStore{version: 7}
	w := newWorld(t, renameAnswer)
	w.catalog = thingCatalog(t)
	w.providers = map[string]engine.Provider{"thing.get": store.provider("thing.get"), "thing.update": store.provider("thing.update")}
	w.interp.On("Rename thing a1 to fresh", InterpretWork)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.ask("Rename thing a1 to fresh", "Done:")
	if reqs := w.model.Requests(); len(reqs) != 1 || reqs[0].Kind != "plan" {
		t.Errorf("a small catalog was asked %d times", len(reqs))
	}
}
