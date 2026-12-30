// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents

import (
	"strings"
	"testing"
)

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"a": true, "support": true, "a-b": true, "9-lives": true, strings.Repeat("a", 64): true,
		"": false, "A": false, "a--b": false, "-a": false, "a-": false, "a b": false, "a_b": false, "é": false, strings.Repeat("a", 65): false, "a\x00": false,
		// Issue #230: a name may not look like an id; near misses stay names.
		"3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b": false, "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9": true, "3f2a9c1g-7b4d-4e8a-9f10-2c5d6e7f8a9b": true,
	} {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", name, got, want)
		}
	}
}

//go:fix inline
//go:fix inline
func TestSpecValidation(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	ok := Spec{ModelVersionID: id, PromptVersionID: id, SkillVersionIDs: []string{id}, Temperature: new(1.0), MaxSteps: new(3)}
	if err := ok.validate(); err != nil {
		t.Fatalf("a valid spec: %v", err)
	}
	for name, mutate := range map[string]func(*Spec){
		"no model":            func(s *Spec) { s.ModelVersionID = "" },
		"malformed prompt id": func(s *Spec) { s.PromptVersionID = "x" },
		"malformed skill id":  func(s *Spec) { s.SkillVersionIDs = []string{"x"} },
		"temperature high":    func(s *Spec) { s.Temperature = new(2.5) },
		"temperature low":     func(s *Spec) { s.Temperature = new(-0.1) },
		"zero steps":          func(s *Spec) { s.MaxSteps = new(0) },
		"a question limit of zero": func(s *Spec) {
			s.RuntimeBehavior = map[string]any{"questions": map[string]any{"maxOpenSeconds": 0.0}}
		},
		"a rate of new goals of zero": func(s *Spec) {
			s.RuntimeBehavior = map[string]any{"goals": map[string]any{"admissionsPerMinute": 0.0}}
		},
		"zero output tokens": func(s *Spec) { s.MaxOutputTokens = new(0) },
		"unknown execution":  func(s *Spec) { s.ExecutionType = "magic" },
		"unknown strategy":   func(s *Spec) { s.Strategy = "swarm" },
		"conflicting legacy strategy": func(s *Spec) {
			s.Strategy = "goal_task"
			s.ExecutionType = "state_machine"
		},
	} {
		s := ok
		mutate(&s)
		if err := s.validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSameSpecIgnoresOrderAndDefaults(t *testing.T) {
	a := Spec{ModelVersionID: "m", SkillVersionIDs: []string{"b", "a"}, ExecutionType: "standard"}
	b := Spec{ModelVersionID: "m", SkillVersionIDs: []string{"a", "b"}}
	if !sameSpec(a, b) {
		t.Fatal("the same content in another order or with the default execution type differs")
	}
	if len(a.SkillVersionIDs) != 2 || a.SkillVersionIDs[0] != "b" {
		t.Fatal("comparing specs reordered the caller's slice")
	}
	c := b
	c.Temperature = new(0.1)
	if sameSpec(b, c) {
		t.Fatal("different content compared equal")
	}
	d := b
	d.Strategy = "goal_task"
	if sameSpec(b, d) {
		t.Fatal("different strategies compared equal")
	}
}

func TestDiffFindsOnlyWhatChanged(t *testing.T) {
	remove, add := diff([]string{"a", "b", "c"}, []string{"b", "c", "d", "d"})
	if len(remove) != 1 || remove[0] != "a" || len(add) != 1 || add[0] != "d" {
		t.Fatalf("remove %v, add %v", remove, add)
	}
	if remove, add := diff(nil, nil); len(remove)+len(add) != 0 {
		t.Fatalf("diff of nothing = %v %v", remove, add)
	}
	if _, err := New(nil); err == nil {
		t.Fatal("a nil pool was accepted")
	}
}
