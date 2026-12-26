// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func TestEveryPartOfItsIdentityMakesAnotherThing(t *testing.T) {
	seen := map[string][5]string{}
	for _, p := range [][5]string{
		{"a", "o", "s", "t", "R-1"},
		{"b", "o", "s", "t", "R-1"},
		{"a", "p", "s", "t", "R-1"},
		{"a", "o", "r", "t", "R-1"},
		{"a", "o", "s", "u", "R-1"},
		{"a", "o", "s", "t", "R-2"},
		{"a", "o", "s", "t", "r-1"},
		{"a", "o", "s", "t", "R-1 "},
		{"ao", "", "s", "t", "R-1"},
		{"a", "os", "", "t", "R-1"},
		{"a", "o", `s","t`, "", "R-1"},
	} {
		id := thingID(p[0], p[1], p[2], p[3], p[4])
		if other, taken := seen[id]; taken {
			t.Errorf("%q and %q have the id %s", p, other, id)
		}
		if id != thingID(p[0], p[1], p[2], p[3], p[4]) {
			t.Errorf("%q has two ids", p)
		}
		seen[id] = p
	}
}

type madeCatalog struct{ taskplanner.CapabilityDef }

func (c madeCatalog) Lookup(id string) (taskplanner.CapabilityDef, bool) {
	return c.CapabilityDef, id == c.ID
}

func (c madeCatalog) List() []taskplanner.CapabilityDef {
	return []taskplanner.CapabilityDef{c.CapabilityDef}
}

type sourced string

func (s sourced) Source() string { return string(s) }
func (sourced) Invoke(context.Context, Call) (json.RawMessage, error) {
	return nil, nil
}

func (sourced) Lookup(context.Context, Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// A capability that ends things can find none when none are kept: the engine does not start with it, rather than say that there is nothing.
func TestAnEngineThatKeepsNothingServesNoCapabilityThatEndsThings(t *testing.T) {
	for _, c := range []struct {
		keep, served bool
		source       sourced
		ok           bool
	}{{true, true, "bistro.example", true}, {true, true, "", false}, {true, true, "none", false}, {false, true, "bistro.example", false}, {false, false, "", true}} {
		providers := map[string]Provider{}
		if c.served {
			providers["table.cancel"] = c.source
		}
		if c.served && c.source == "none" {
			providers["table.cancel"] = struct{ Provider }{c.source} // a provider without a source
		}
		_, err := New(Config{
			DB: &sql.DB{}, Owner: "o", Model: defModel{}, Policy: defPolicy{}, KeepThings: c.keep, Providers: providers,
			Catalog: madeCatalog{taskplanner.CapabilityDef{ID: "table.cancel", Ends: &taskplanner.Ending{Type: "reservation", Input: "id"}}},
		})
		if (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestAProviderThatMakesThingsMustNameAUsableSource(t *testing.T) {
	build := func(p Provider, makes *taskplanner.Thing, keep bool) error {
		_, err := New(Config{
			DB: &sql.DB{}, Owner: "o", Model: defModel{}, Policy: defPolicy{}, KeepThings: keep, Providers: map[string]Provider{"table.book": p},
			Catalog: madeCatalog{taskplanner.CapabilityDef{ID: "table.book", Makes: makes}},
		})
		return err
	}
	thing := &taskplanner.Thing{Type: "reservation", ID: "id"}
	for _, bad := range []sourced{"", "a\x00b", "a\xffb", sourced(strings.Repeat("x", maxThingText+1))} {
		if build(bad, thing, true) == nil {
			t.Errorf("the source %q was accepted", string(bad))
		}
		if err := build(bad, thing, false); err != nil {
			t.Errorf("the source does not matter when no thing is kept: %v", err)
		}
		if err := build(bad, nil, true); err != nil {
			t.Errorf("the source does not matter for a capability that makes nothing: %v", err)
		}
	}
	if err := build(sourced("bistro.example"), thing, true); err != nil {
		t.Error(err)
	}
}
