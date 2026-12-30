// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// storedCapability is a declaration as runs that were planned before the groups have it in their frozen catalog: every setting beside the
// others (robotelos/robotelos#1058).
const storedCapability = `{
	"id":"room.book","version":"1","description":"Books a room.","inputSchema":{"type":"object"},"outputs":["status","room_id","slot"],
	"optionalOutputs":["slot"],"outcome":{"field":"status","op":"exists"},"internal":["room_id"],"ownWords":["status"],"internalInputs":["ref"],
	"kind":"ACTION","retrySafe":true,"noWatch":true,"watchable":{},"sharedAnswer":true,"approval":"always","engineOnly":true,"wrongDateIsCheap":true,
	"serves":["meeting"],"inputTypes":{"on":{"type":"day"}},"outputTypes":{"room_id":{"type":"room"}},"ends":{"type":"room","input":"id"},
	"answeredLater":{},"lasting":{},"makes":{"type":"room"},"refers":{},"handoff":{},"askable":["size"],"quoted":["words"],
	"spans":{"slot":{"start":"from"}},"telling":"t","news":{},"private":{},"presents":{"widget":"list"}}`

func keys(m map[string]json.RawMessage) []string { return slices.Sorted(maps.Keys(m)) }

// The groups order the declaration in Go only: a stored catalog is read as before, and what is written has the same names on one level.
func TestTheGroupsDoNotChangeAStoredCatalog(t *testing.T) {
	var def taskplanner.CapabilityDef
	dec := json.NewDecoder(strings.NewReader(storedCapability))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&def); err != nil {
		t.Fatal(err)
	}
	v := reflect.ValueOf(def)
	for i := range v.NumField() {
		group := v.Field(i)
		if !v.Type().Field(i).Anonymous {
			continue
		}
		for j := range group.NumField() {
			if group.Field(j).IsZero() {
				t.Errorf("%s of the group %s is not read", group.Type().Field(j).Name, group.Type().Name())
			}
		}
	}
	b, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	var was, is map[string]json.RawMessage
	if err := json.Unmarshal([]byte(storedCapability), &was); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &is); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(keys(was), keys(is)) {
		t.Errorf("written with the names\n%v, stored ones have\n%v", keys(is), keys(was))
	}
}

// Whoever declares a capability is told in which group it is wrong.
func TestAWrongDeclarationNamesItsGroup(t *testing.T) {
	valid := func() taskplanner.CapabilityDef {
		return taskplanner.CapabilityDef{
			ID: "room.book", Version: "1", Description: "Books a room.", Kind: taskplanner.KindAction,
			Input:  taskplanner.Input{InputSchema: map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}}},
			Result: taskplanner.Result{Outputs: []string{"status", "room_id"}, Outcome: &taskplanner.Outcome{Field: "status", Op: "exists"}},
			Rules:  taskplanner.Rules{Approval: taskplanner.AskAlways},
		}
	}
	if _, err := taskplanner.NewRegistry(valid()); err != nil {
		t.Fatal(err)
	}
	for group, spoil := range map[string]func(*taskplanner.CapabilityDef){
		"input":      func(d *taskplanner.CapabilityDef) { d.InputSchema = nil },
		"result":     func(d *taskplanner.CapabilityDef) { d.Outcome = nil },
		"rules":      func(d *taskplanner.CapabilityDef) { d.Approval = "" },
		"effect":     func(d *taskplanner.CapabilityDef) { d.Makes = &taskplanner.Thing{} },
		"repetition": func(d *taskplanner.CapabilityDef) { d.News = &taskplanner.News{} },
		"presents":   func(d *taskplanner.CapabilityDef) { d.Presents = &taskplanner.Presentation{} },
	} {
		def := valid()
		spoil(&def)
		if _, err := taskplanner.NewRegistry(def); err == nil || !strings.Contains(err.Error(), `"room.book": `+group+": ") {
			t.Errorf("%s: %v", group, err)
		}
	}
}
