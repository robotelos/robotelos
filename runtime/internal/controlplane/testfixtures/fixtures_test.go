// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package testfixtures

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func TestPersonaDefaultsAndValidation(t *testing.T) {
	spec := normalizePersona(PersonaSpec{Name: "Caller", Tone: "Professional", KnowledgeLevel: "Intermediate", EmotionalState: "Neutral"})
	if spec.Scope != "team" || spec.Language != "English" || spec.BehaviorModifiers == nil {
		t.Fatalf("expected defaults, got %#v", spec)
	}
	if err := validatePersona(spec); err != nil {
		t.Fatalf("valid persona refused: %v", err)
	}
	for name, change := range map[string]func(*PersonaSpec){
		"blank name":              func(p *PersonaSpec) { p.Name = " " },
		"unsupported tone":        func(p *PersonaSpec) { p.Tone = "Sarcastic" },
		"unknown knowledge level": func(p *PersonaSpec) { p.KnowledgeLevel = "Guru" },
		"unknown emotional state": func(p *PersonaSpec) { p.EmotionalState = "Bored" },
		"unknown language":        func(p *PersonaSpec) { p.Language = "French" },
		"too many traits":         func(p *PersonaSpec) { p.Traits = make([]string, 65) },
		"trait too long":          func(p *PersonaSpec) { p.Traits = []string{strings.Repeat("ä", 201)} },
		"style too long":          func(p *PersonaSpec) { p.Speech.Style = strings.Repeat("ä", 65) },
		"too many fillers":        func(p *PersonaSpec) { p.Speech.Fillers = make([]string, 65) },
		"filler too long":         func(p *PersonaSpec) { p.Speech.Fillers = []string{strings.Repeat("ä", 201)} },
		"too many corrections":    func(p *PersonaSpec) { p.Speech.SelfCorrections = make([]string, 65) },
		"correction too long":     func(p *PersonaSpec) { p.Speech.SelfCorrections = []string{strings.Repeat("ä", 201)} },
		"negative pause":          func(p *PersonaSpec) { p.Speech.PauseMS = -1 },
		"pause too long":          func(p *PersonaSpec) { p.Speech.PauseMS = 10001 },
		"negative rate":           func(p *PersonaSpec) { p.Speech.Rate = -0.1 },
		"rate above one":          func(p *PersonaSpec) { p.Speech.Rate = 1.1 },
		"rate not a number":       func(p *PersonaSpec) { p.Speech.Rate = math.NaN() },
		"invalid scope":           func(p *PersonaSpec) { p.Scope = "global" },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := spec
			change(&invalid)
			if err := validatePersona(invalid); !errors.Is(err, core.ErrInvalid) {
				t.Fatalf("expected invalid argument, got %v", err)
			}
		})
	}
}

func TestPersonaAcceptsUnspecifiedEnumsGermanAndTheSpeechBounds(t *testing.T) {
	full := make([]string, 64)
	for i := range full {
		full[i] = strings.Repeat("ä", 200)
	}
	spec := normalizePersona(PersonaSpec{
		Name: "Anrufer", Language: "German", Traits: full,
		Speech: PersonaSpeech{Style: strings.Repeat("ä", 64), Fillers: full, SelfCorrections: full, PauseMS: 10000, Rate: 1},
	})
	if err := validatePersona(spec); err != nil {
		t.Fatalf("persona at the bounds refused: %v", err)
	}
}

func TestSamePersonaTreatsEmptyAsUnset(t *testing.T) {
	a := PersonaSpec{Name: "Caller"}
	b := PersonaSpec{Name: "Caller", BehaviorModifiers: []string{}, Traits: []string{}, Speech: PersonaSpeech{Fillers: []string{}, SelfCorrections: []string{}}}
	if !samePersona(a, b) {
		t.Fatal("empty lists and an empty speech block must equal unset ones")
	}
	for name, change := range map[string]func(*PersonaSpec){
		"trait":  func(p *PersonaSpec) { p.Traits = []string{"curt"} },
		"tone":   func(p *PersonaSpec) { p.Tone = "Direct" },
		"pause":  func(p *PersonaSpec) { p.Speech.PauseMS = 1 },
		"filler": func(p *PersonaSpec) { p.Speech.Fillers = []string{"um"} },
	} {
		c := a
		change(&c)
		if samePersona(a, c) {
			t.Errorf("a changed %s was taken for no change", name)
		}
	}
}

func TestMockUserDefaultsAndValidation(t *testing.T) {
	spec := normalizeMockUser(MockUserSpec{Name: "Member", UserID: "member-1"})
	if spec.Scope != "team" || spec.ActorKind != "account_member" {
		t.Fatalf("expected defaults, got %#v", spec)
	}
	if err := validateMockUser(spec); err != nil {
		t.Fatalf("valid mock user refused: %v", err)
	}
	for name, change := range map[string]func(*MockUserSpec){
		"missing identity":   func(u *MockUserSpec) { u.UserID = " " },
		"invalid actor kind": func(u *MockUserSpec) { u.ActorKind = "admin" },
		"invalid scope":      func(u *MockUserSpec) { u.Scope = "global" },
	} {
		t.Run(name, func(t *testing.T) {
			invalid := spec
			change(&invalid)
			if err := validateMockUser(invalid); !errors.Is(err, core.ErrInvalid) {
				t.Fatalf("expected invalid argument, got %v", err)
			}
		})
	}
}

func TestCopyNameCapsNameBeforeSuffixAndNumbersCollisions(t *testing.T) {
	long := "012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789"
	first, second := copyName(long, 1), copyName(long, 2)
	if len(first) != 120 || first[115:] != "-copy" {
		t.Fatalf("unexpected copied identity %q with length %d", first, len(first))
	}
	if len(second) != 120 || second[113:] != "-copy-2" {
		t.Fatalf("unexpected numbered identity %q with length %d", second, len(second))
	}
}
