// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func TestPersonaTextShowsTraitsAndSpeech(t *testing.T) {
	var out bytes.Buffer
	p := &controlplanev1.Persona{
		Id: "p1", Name: "caller", Language: "German", Traits: []string{"curt", "in a hurry"},
		Speech: &controlplanev1.PersonaSpeech{Style: "hesitant", Fillers: []string{"um"}, SelfCorrections: []string{"no, wait"}, PauseMs: 250, Rate: 0.5},
	}
	if err := personaText(&out, p); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"language:German", "traits: curt; in a hurry", "style: hesitant", "fillers: um", "self_corrections: no, wait", "pause_ms: 250", "rate: 0.5"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("text lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	if err := personaText(&out, &controlplanev1.Persona{Id: "p2", Name: "bare"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "traits") || strings.Contains(out.String(), "speech") || strings.Count(out.String(), "\n") != 1 {
		t.Errorf("a persona without traits and speech prints one line:\n%s", out.String())
	}
}
