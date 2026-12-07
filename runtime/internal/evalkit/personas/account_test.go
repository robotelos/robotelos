// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personas

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func storedPersona() *controlplanev1.Persona {
	return &controlplanev1.Persona{
		Id: "11111111-1111-4111-8111-111111111111", Name: "hesitant", Description: "unsure caller", Scope: "personal", OwnerUserId: "u-1",
		Language: "German", Tone: "Polite", KnowledgeLevel: "Beginner", EmotionalState: "Confused",
		BehaviorModifiers: []string{"asks twice"}, TtsVoice: "v1", SpokenLanguage: "de-AT", Traits: []string{"slow"},
		Version: 7, CreatedAt: timestamppb.Now(), UpdatedAt: timestamppb.Now(),
		Speech: &controlplanev1.PersonaSpeech{Style: "hesitant", Fillers: []string{"um"}, PauseMs: 200, Rate: 0.5},
	}
}

func TestFromAccountKeepsTheFieldsOfTheSpecAndNothingElse(t *testing.T) {
	got, err := FromAccount(storedPersona())
	if err != nil {
		t.Fatal(err)
	}
	want := &controlplanev1.PersonaSpec{
		Name: "hesitant", Description: "unsure caller", Language: "German", Tone: "Polite", KnowledgeLevel: "Beginner", EmotionalState: "Confused",
		BehaviorModifiers: []string{"asks twice"}, TtsVoice: "v1", SpokenLanguage: "de-AT", Traits: []string{"slow"},
		Speech: &controlplanev1.PersonaSpeech{Style: "hesitant", Fillers: []string{"um"}, PauseMs: 200, Rate: 0.5},
	}
	if !proto.Equal(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if got.GetScope() != "" {
		t.Errorf("the scope is cleared, so that the digest does not depend on it: %q", got.GetScope())
	}
}

func TestFromAccountGivesTheSameSpecForTeamAndPersonalScope(t *testing.T) {
	team, personal := storedPersona(), storedPersona()
	team.Scope, team.OwnerUserId, team.Version = "team", "", 1
	a, err := FromAccount(team)
	if err != nil {
		t.Fatal(err)
	}
	b, err := FromAccount(personal)
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(a, b) {
		t.Fatalf("%v != %v", a, b)
	}
}

func TestFromAccountDoesNotTellAnEmptySpeechFromNone(t *testing.T) {
	none, empty := storedPersona(), storedPersona()
	none.Speech, empty.Speech = nil, &controlplanev1.PersonaSpeech{}
	a, err := FromAccount(none)
	if err != nil {
		t.Fatal(err)
	}
	b, err := FromAccount(empty)
	if err != nil {
		t.Fatal(err)
	}
	if a.Speech != nil || b.Speech != nil || !proto.Equal(a, b) {
		t.Fatalf("%v, %v", a, b)
	}
}

func TestFromAccountDoesNotChangeItsInput(t *testing.T) {
	in := storedPersona()
	before := proto.Clone(in)
	spec, err := FromAccount(in)
	if err != nil {
		t.Fatal(err)
	}
	spec.BehaviorModifiers[0], spec.Speech.Fillers[0] = "changed", "changed"
	if !proto.Equal(in, before) {
		t.Fatalf("the input was changed: %v", in)
	}
}

func TestFromAccountRefusesWhatAFileWouldRefuse(t *testing.T) {
	for name, edit := range map[string]func(*controlplanev1.Persona){
		"no persona": nil,
		"bad tone":   func(p *controlplanev1.Persona) { p.Tone = "Rude" },
		"no name":    func(p *controlplanev1.Persona) { p.Name = "" },
		"bad rate":   func(p *controlplanev1.Persona) { p.Speech.Rate = 2 },
	} {
		t.Run(name, func(t *testing.T) {
			var p *controlplanev1.Persona
			if edit != nil {
				p = storedPersona()
				edit(p)
			}
			if _, err := FromAccount(p); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestASnapshotReadsBackToTheSameSpec(t *testing.T) {
	spec, err := FromAccount(storedPersona())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := Snapshot(spec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(string(raw), "\n\t") || strings.Contains(string(raw), `": `) {
		t.Errorf("the snapshot is compact and stable: %s", raw)
	}
	again, err := Snapshot(spec)
	if err != nil || string(again) != string(raw) {
		t.Fatalf("not stable: %s vs %s (%v)", raw, again, err)
	}
	back, err := FromSnapshot(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(back, spec) {
		t.Fatalf("%v != %v", back, spec)
	}
	if _, err := FromSnapshot([]byte(`{"name":"x","tonne":"Polite"}`)); err == nil {
		t.Error("a snapshot with an unknown key is accepted")
	}
}
