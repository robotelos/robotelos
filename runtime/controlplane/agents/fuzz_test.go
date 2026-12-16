// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// FuzzValidName: the rule of an agent name never panics, and a name it accepts is what the database accepts too: 1 to 64
// characters of lower case letters, digits and single hyphens, not starting or ending with one, and not shaped like an id (issue #230).
func FuzzValidName(f *testing.F) {
	for _, seed := range []string{"support", "a", "a-b", "a--b", "-a", "a-", "A", "", "ü", "a b", "a\x00", "0", "x-1-y", "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		if !ValidName(name) {
			return
		}
		if len(name) < 1 || len(name) > 64 {
			t.Fatalf("%q is accepted with %d characters", name, len(name))
		}
		if core.IsUUID(name) {
			t.Fatalf("%q is accepted although it looks like an id", name)
		}
		for i, r := range name {
			ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-'
			if !ok {
				t.Fatalf("%q is accepted with the character %q", name, r)
			}
			if r == '-' && (i == 0 || i == len(name)-1 || name[i-1] == '-') {
				t.Fatalf("%q is accepted with a hyphen in a place the database refuses", name)
			}
		}
	})
}

// FuzzCheckMetadata: the limits on the text of an agent hold for every input, and only team and personal are scopes.
func FuzzCheckMetadata(f *testing.F) {
	f.Add("", "", "")
	f.Add("what it is for", "ops", "personal")
	f.Add("x", "y", "shared")
	f.Fuzz(func(t *testing.T, description, category, scope string) {
		got, err := checkMetadata(description, category, scope)
		if err != nil {
			return
		}
		if got != ScopeTeam && got != ScopePersonal {
			t.Fatalf("scope %q was accepted as %q", scope, got)
		}
		if len([]rune(description)) > maxDescriptionLength || len([]rune(category)) > maxCategoryLength {
			t.Fatalf("a description of %d and a category of %d characters were accepted", len([]rune(description)), len([]rune(category)))
		}
		if scope != "" && scope != got {
			t.Fatalf("scope %q became %q", scope, got)
		}
	})
}

// FuzzSpecValidate: checking a spec never panics, and a spec that passes holds only ids of the right form and tool names of the right size.
func FuzzSpecValidate(f *testing.F) {
	f.Add("00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002", "lookup", 0.7, int32(5))
	f.Add("not-a-uuid", "", "", -1.0, int32(0))
	f.Add("", "00000000-0000-0000-0000-000000000002", "x", 2.5, int32(-3))
	f.Fuzz(func(t *testing.T, model, server, tool string, temperature float64, steps int32) {
		maxSteps := int(steps)
		spec := Spec{
			ModelVersionID: model, Temperature: &temperature, MaxSteps: &maxSteps,
			Servers: []ServerPin{{ServerID: server, Tools: []string{tool}}},
		}
		if err := spec.validate(); err != nil {
			return
		}
		if temperature < 0 || temperature > 2 || steps <= 0 || tool == "" || len(tool) > maxToolNameLength {
			t.Fatalf("an invalid spec passed: temperature %v, steps %d, tool %q", temperature, steps, tool)
		}
	})
}

// FuzzSamePins: the comparison of pins is reflexive and symmetric for any input, so a spec never differs from itself.
func FuzzSamePins(f *testing.F) {
	f.Add("s1", "v1", "a,b", "s1", "v1", "a,b")
	f.Add("s1", "v1", "", "s2", "v1", "")
	f.Fuzz(func(t *testing.T, s1, v1, tools1, s2, v2, tools2 string) {
		split := func(s string) []string {
			if s == "" {
				return nil
			}
			return []string{s, s + "x"}
		}
		a := []ServerPin{{ServerID: s1, ServerVersionID: v1, Tools: split(tools1)}}
		b := []ServerPin{{ServerID: s2, ServerVersionID: v2, Tools: split(tools2)}}
		if !samePins(a, a) || !samePins(b, b) {
			t.Fatal("pins differ from themselves")
		}
		if samePins(a, b) != samePins(b, a) {
			t.Fatalf("the comparison is not symmetric for %+v and %+v", a, b)
		}
		if samePins(a, b) && (s1 != s2 || v1 != v2 || !slices.Equal(split(tools1), split(tools2))) {
			t.Fatalf("different pins compared equal: %+v and %+v", a, b)
		}
	})
}

// FuzzSameSpec: the comparison of two specs never panics and a spec equals itself and its own copy, however the lists are ordered.
func FuzzSameSpec(f *testing.F) {
	f.Add("m", "p", "s1", "s2", "srv", "t1", "t2")
	f.Fuzz(func(t *testing.T, model, prompt, skillA, skillB, server, toolA, toolB string) {
		a := Spec{ModelVersionID: model, PromptVersionID: prompt, SkillVersionIDs: []string{skillA, skillB}, Servers: []ServerPin{{ServerID: server, Tools: []string{toolA, toolB}}}}
		b := Spec{ModelVersionID: model, PromptVersionID: prompt, SkillVersionIDs: []string{skillB, skillA}, Servers: []ServerPin{{ServerID: server, Tools: []string{toolA, toolB}}}}
		if !sameSpec(a, a) {
			t.Fatal("a spec differs from itself")
		}
		if !sameSpec(a, b) || !sameSpec(b, a) {
			t.Fatal("the order of the skills changed what a spec means")
		}
		a.Servers = nil
		if sameSpec(a, b) && (model != "" || server != "" || toolA != "") {
			// With no server pinned the specs must differ from one that pins a server.
			t.Fatal("a spec without servers equals one with a server")
		}
	})
}
