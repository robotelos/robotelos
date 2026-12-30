// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

// catalog is a list of entries that no registry has checked.
type catalog []taskplanner.CapabilityDef

func (c catalog) List() []taskplanner.CapabilityDef { return c }

func (c catalog) Lookup(string) (taskplanner.CapabilityDef, bool) {
	return taskplanner.CapabilityDef{}, false
}

func TestTheTermsCoverWhatTheCapabilitiesDeclare(t *testing.T) {
	authoring, err := RegistryWithAuthoring()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]taskplanner.Catalog{"product": Registry(), "authoring": authoring, "test": RegistryWithTest()} {
		if err := CheckTerms(c, terms.Release()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestACapabilityThatTheTermsDoNotCoverIsFound(t *testing.T) {
	refers := func(relation, to string) *taskplanner.Reference {
		return &taskplanner.Reference{Relation: relation, Types: []string{to}}
	}
	for name, c := range map[string]struct {
		def  taskplanner.CapabilityDef
		want string
	}{
		"makes an unknown type":     {taskplanner.CapabilityDef{Makes: &taskplanner.Thing{Type: "voyage"}}, `no term for the type "voyage"`},
		"ends an unknown type":      {taskplanner.CapabilityDef{Ends: &taskplanner.Ending{Type: "voyage"}}, `no term for the type "voyage"`},
		"refers to an unknown type": {taskplanner.CapabilityDef{Makes: &taskplanner.Thing{Type: ThingRide}, Refers: refers("for", "voyage")}, `no term for the type "voyage"`},
		"a relation nobody drew":    {taskplanner.CapabilityDef{Makes: &taskplanner.Thing{Type: ThingReservation}, Refers: refers("for", ThingRide)}, `no relation "for" from "reservation" to "ride"`},
		"another relation":          {taskplanner.CapabilityDef{Makes: &taskplanner.Thing{Type: ThingRide}, Refers: refers("part_of", ThingReservation)}, `no relation "part_of"`},
	} {
		t.Run(name, func(t *testing.T) {
			if err := CheckTerms(catalog{c.def}, terms.Release()); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

// What a capability takes from an earlier thing (taskplanner.Take) is a value that each capability making such a thing keeps with it.
func TestWhatIsTakenFromAThingIsKeptWithIt(t *testing.T) {
	all := RegistryWithTest().List()
	for _, d := range all {
		if d.Refers == nil {
			continue
		}
		for _, take := range d.Refers.Takes {
			for _, m := range all {
				if m.Makes == nil || m.Makes.Type != take.Type {
					continue
				}
				if take.Starts && len(m.Makes.Starts) == 0 || !take.Starts && !slices.Contains(m.Makes.Keeps, take.Value) {
					t.Errorf("%s takes %q from a %s, which %s does not keep", d.ID, take.Input, take.Type, m.ID)
				}
			}
		}
	}
}
