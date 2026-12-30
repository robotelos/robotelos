// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/foreign"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestWhatRestsOnAThingIsNamedInTheOrderInWhichItTakesPlace(t *testing.T) {
	at := func(id string, hour int) KeptThing {
		return KeptThing{ID: id, Starts: time.Date(2030, 6, 15, hour, 0, 0, 0, time.UTC)}
	}
	things := []KeptThing{{ID: "untimed-b"}, at("late", 20), {ID: "untimed-a"}, at("same-b", 18), at("same-a", 18)}
	slices.SortStableFunc(things, inOrder)
	var got []string
	for _, x := range things {
		got = append(got, x.ID)
	}
	if want := []string{"same-a", "same-b", "late", "untimed-a", "untimed-b"}; !slices.Equal(got, want) {
		t.Errorf("the order is %v, want %v", got, want)
	}
}

// A message that is too long is never posted, so long values are cut, and what has no room is said to be left out.
func TestOnlyWhatAMessageHasRoomForIsNamed(t *testing.T) {
	e := &Engine{}
	long := KeptThing{Type: "ride", Values: map[string]json.RawMessage{"to": mustJSON(strings.Repeat("ä", 200)), "seats": mustJSON(4)}}

	got, cut := e.namable([]KeptThing{long})
	var to string
	if len(got) != 1 || cut || json.Unmarshal(got[0].Values["to"], &to) != nil {
		t.Fatalf("one thing with a long value is named as %v, cut %v", got, cut)
	}
	if to != strings.Repeat("ä", maxKeptRunes)+"..." || string(got[0].Values["seats"]) != "4" {
		t.Errorf("the values are %q and %s, want the text cut and the number as it was", to, got[0].Values["seats"])
	}
	if string(long.Values["to"]) != string(mustJSON(strings.Repeat("ä", 200))) {
		t.Error("the kept thing itself was changed")
	}

	if got, cut := e.namable(slices.Repeat([]KeptThing{long}, taskplanner.MaxListedThings)); !cut || len(got) == 0 || len(got) >= taskplanner.MaxListedThings {
		t.Errorf("%d things with long values are named, cut %v; want fewer than %d and the rest said to exist", len(got), cut, taskplanner.MaxListedThings)
	}
	short := KeptThing{Type: "ride"}
	if got, cut := e.namable(slices.Repeat([]KeptThing{short}, taskplanner.MaxListedThings)); cut || len(got) != taskplanner.MaxListedThings {
		t.Errorf("%d short things are named, cut %v; want all", len(got), cut)
	}
	if got, cut := e.namable(slices.Repeat([]KeptThing{short}, taskplanner.MaxListedThings+1)); !cut || len(got) != taskplanner.MaxListedThings {
		t.Errorf("%d short things are named, cut %v; want %d and the rest said to exist", len(got), cut, taskplanner.MaxListedThings)
	}
}

func TestAFactCarriesWhatIsAffectedAndIsNotChangedItself(t *testing.T) {
	data := map[string]any{"objective": "x", foreign.ForeignWords: []string{"details"}}
	if got := (&affected{thing: &taskplanner.ListedThing{Type: "table"}}).addTo(data); !reflect.DeepEqual(got, data) {
		t.Errorf("nothing rests on the thing, but the fact is %v", got)
	}
	a := &affected{thing: &taskplanner.ListedThing{Type: "table"}, things: []taskplanner.ListedThing{{Type: "ride"}}, more: true, private: 2}
	got := a.addTo(data)
	if got[dataMadeForMore] == nil || got[dataMadeForPrivate] != 2 || got[dataMadeForIt] == nil || got[dataUndoneThing] == nil {
		t.Errorf("the fact is %v, want everything that is affected", got)
	}
	if want := []string{"details", dataUndoneThing, dataMadeForIt}; !reflect.DeepEqual(got[foreign.ForeignWords], want) {
		t.Errorf("marked as foreign: %v, want %v", got[foreign.ForeignWords], want)
	}
	if len(data) != 2 || len(data[foreign.ForeignWords].([]string)) != 1 {
		t.Errorf("the data given was changed: %v", data)
	}
}

// A stored question that named things because the person was alone counts them once somebody else reads along.
func TestAStoredQuestionCountsPrivateThingsForOthers(t *testing.T) {
	var stored map[string]any
	if err := json.Unmarshal([]byte(`{"what":"w","made_for_it":[{"type":"ride"},{"type":"reminder"}],"undone_thing":{"type":"table"},"made_for_it_private":1,"made_for_it_alone":true}`), &stored); err != nil {
		t.Fatal(err)
	}
	got := WithoutPrivate(stored)
	if got[dataMadeForIt] != nil || got[dataUndoneThing] != nil || got[dataMadeForPrivate] != float64(3) || got["what"] != "w" {
		t.Errorf("others would read %v, want three things counted and none named", got)
	}
	if stored[dataMadeForIt] == nil {
		t.Error("the stored question was changed")
	}
	delete(stored, DataMadeForAlone)
	if got := WithoutPrivate(stored); got[dataMadeForIt] == nil {
		t.Errorf("a question that named nothing private lost its list: %v", got)
	}
}

type endingCatalog struct{ noCatalog }

func (endingCatalog) Lookup(id string) (taskplanner.CapabilityDef, bool) {
	return taskplanner.CapabilityDef{
		ID: id, Ends: &taskplanner.Ending{Type: "table", Input: "id"},
		Outcome: &taskplanner.Outcome{Field: "cancelled", Op: goals.OpEquals, Value: json.RawMessage("true")},
	}, true
}

// A provider that did not confirm the cancellation leaves the table as it was, so a later report about it is still news: nothing is written,
// which the missing transaction would show.
func TestACancellationThatWasNotConfirmedLeavesTheEffects(t *testing.T) {
	e := &Engine{cfg: Config{Catalog: endingCatalog{}}}
	o := op{Kind: "capability", Capability: "table.cancel", Input: json.RawMessage(`{"id":"R-1"}`)}
	for _, result := range []string{`{"cancelled":false}`, `{}`, `not json`} {
		if err := e.closeEffects(t.Context(), nil, &runState{}, o, json.RawMessage(result)); err != nil {
			t.Errorf("%s: %v", result, err)
		}
	}
}
