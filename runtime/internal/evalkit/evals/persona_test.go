// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals_test

import (
	"reflect"
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

func TestDecodeTakesAPersonaRefWithoutReadingIt(t *testing.T) {
	s, err := evals.Decode([]byte(`{"id":"a","version":1,"use_case":"c","goal":"g","persona":{"name":"P"},
	  "persona_ref":"no/such/file.json","start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_said","value":"x"}],"stop_conditions":{"max_turns":1,"max_seconds":1}}`))
	if err != nil || s.PersonaRef != "no/such/file.json" || s.Persona.Name != "P" {
		t.Fatalf("%q %+v: %v", s.PersonaRef, s.Persona, err)
	}
}

const sentence = "please book one quiet table near the window for our small family dinner at River Café on Friday evening"

func played(id string, persona *controlplanev1.PersonaSpec) []evals.Utterance {
	step := func(u evals.Utterance) evals.Utterance { u.Intent = evals.IntentChat; return u }
	u := evals.NewScriptedUser(evals.Spec{
		ID: id, Start: step(evals.Utterance{Say: sentence, Entities: []string{"River Café"}}),
		Branches: []evals.Branch{
			{ID: "type", Then: step(evals.Utterance{Type: sentence})},
			{ID: "race", Then: step(evals.Utterance{Race: []evals.RaceStep{{Say: sentence}, {Type: sentence}}})},
			{ID: "tap", Then: step(evals.Utterance{Tap: &evals.Tap{Position: 1}})},
		},
	})
	u.Speaks(persona)
	var out []evals.Utterance
	for {
		x, _, ok := u.Next(nil)
		if !ok {
			return out
		}
		out = append(out, x)
	}
}

func TestAScriptedUserSaysItsWordsWithTheSpeechOfThePersona(t *testing.T) {
	persona := &controlplanev1.PersonaSpec{Name: "P", Speech: &controlplanev1.PersonaSpeech{Fillers: []string{"um"}}}
	plain, got := played("a", nil), played("a", persona)
	said := got[0].Say
	if said == sentence || !strings.Contains(said, " um ") || strings.ReplaceAll(said, " um", "") != sentence || !strings.Contains(said, "River Café") {
		t.Fatalf("%q", said)
	}
	if !reflect.DeepEqual(got[1:], plain[1:]) {
		t.Errorf("only say text changes:\n%+v\n%+v", got[1:], plain[1:])
	}
	if plain[0].Say != sentence || !reflect.DeepEqual(played("a", &controlplanev1.PersonaSpec{Name: "P"}), plain) {
		t.Errorf("without speech nothing changes: %q", plain[0].Say)
	}
	if again := played("a", persona)[0].Say; again != said {
		t.Errorf("not repeatable: %q, %q", said, again)
	}
	other := false
	for _, id := range []string{"b", "c", "d", "e"} {
		other = other || played(id, persona)[0].Say != said
	}
	if !other {
		t.Errorf("the id of the spec is not part of the seed")
	}
}
