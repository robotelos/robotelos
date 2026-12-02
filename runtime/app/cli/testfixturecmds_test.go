// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func specFile(t *testing.T, body string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "persona.json")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// A spec file is a PersonaSpec and nothing else: a key the proto does not have is refused, not dropped.
func TestAPersonaSpecFileWithAnUnknownKeyIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ body, key string }{
		"a misspelled key":           {`{"name":"caller","behaviour_modifiers":["x"]}`, "behaviour_modifiers"},
		"a misspelled speech key":    {`{"name":"caller","speech":{"pause":5}}`, "pause"},
		"the output of show -o json": {`{"id":"p1","name":"caller","version":1}`, "id"},
	} {
		file := specFile(t, c.body)
		created := run(t.Context(), []string{"persona", "create", "a1", "--spec-file", file}, io.Discard, io.Discard, noEnv)
		updated := run(t.Context(), []string{"persona", "update", "a1", "p1", "--spec-file", file}, io.Discard, io.Discard, noEnv)
		for verb, err := range map[string]error{"create": created, "update": updated} {
			if err == nil || !strings.Contains(err.Error(), `unknown field "`+c.key+`"`) || !strings.Contains(err.Error(), "PersonaSpec") {
				t.Errorf("%s with %s = %v, want an error naming %q and PersonaSpec", verb, name, err, c.key)
			}
		}
	}
}

func TestAPersonaSpecFileTakesProtoAndJSONNames(t *testing.T) {
	for name, body := range map[string]string{
		"proto names": `{"name":"caller","knowledge_level":"Expert","speech":{"self_corrections":["no"],"pause_ms":5}}`,
		"JSON names":  `{"name":"caller","knowledgeLevel":"Expert","speech":{"selfCorrections":["no"],"pauseMs":5}}`,
	} {
		got, err := readPersonaSpecFile(specFile(t, body))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.GetKnowledgeLevel() != "Expert" || got.GetSpeech().GetPauseMs() != 5 || len(got.GetSpeech().GetSelfCorrections()) != 1 {
			t.Errorf("%s read as %v", name, got)
		}
	}
	if _, err := readPersonaSpecFile(filepath.Join(t.TempDir(), "absent.json")); err == nil {
		t.Error("an absent file was read")
	}
}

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
