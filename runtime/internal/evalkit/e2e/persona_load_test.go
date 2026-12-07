// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
)

func loadable(id, extra string) string {
	return `{"id":"` + id + `","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},` + extra + `
	  "start":{"say":"hello","intent":"chat"},"success_criteria":[{"kind":"agent_messages_at_least","n":1}],"stop_conditions":{"max_turns":1,"max_seconds":10}}`
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAPersonaRefNamesAFileInThePersonasFolderBesideTheSpec(t *testing.T) {
	file := filepath.Join("specs", "a.json")
	got, err := e2e.PersonaPath(file, "personas/de/p.json")
	want, _ := filepath.Abs(filepath.Join("specs", "personas", "de", "p.json"))
	if err != nil || got != want {
		t.Errorf("%q %v, want %q", got, err, want)
	}
	for _, ref := range []string{"p.json", "../personas/p.json", "personas/../p.json", "personas/a/../p.json", "/personas/p.json", `C:\personas\p.json`, `personas/..\p.json`, "personas", "personas/", ""} {
		if p, err := e2e.PersonaPath(file, ref); err == nil {
			t.Errorf("%q gave %q", ref, p)
		}
	}
}

func TestLoadingSpecsGivesTheirPersonaFiles(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, "s", "a.json"), loadable("a", `"persona_ref":"personas/p.json",`))
	put(t, filepath.Join(root, "s", "b.json"), loadable("b", ""))
	put(t, filepath.Join(root, "s", "personas", "p.json"), `{"name":"P"}`)
	want := filepath.Join(root, "s", "personas", "p.json")
	specs, paths, err := e2e.LoadSpecsWithPersonas(filepath.Join(root, "s"))
	if err != nil || len(specs) != 2 || len(paths) != 1 || paths["a"] != want {
		t.Fatalf("%d %v %v", len(specs), paths, err)
	}
	specs, paths, err = e2e.LoadSpecFilesWithPersonas(root, []string{"s/b.json", "s/a.json"})
	if err != nil || len(specs) != 2 || specs[0].ID != "a" || len(paths) != 1 || paths["a"] != want {
		t.Fatalf("%v %v %v", specs, paths, err)
	}
	put(t, filepath.Join(root, "bad", "a.json"), loadable("a", `"persona_ref":"../p.json",`))
	if _, _, err := e2e.LoadSpecsWithPersonas(filepath.Join(root, "bad")); err == nil {
		t.Error("a ref outside the folder was taken")
	}
	// A directory pattern does not read the personas as specs.
	put(t, filepath.Join(root, "g", "one", "a.json"), loadable("a", ""))
	put(t, filepath.Join(root, "g", "personas", "p.json"), `{"name":"P"}`)
	if got, err := e2e.LoadSpecs(filepath.Join(root, "g", "*")); err != nil || len(got) != 1 {
		t.Errorf("glob: %v %v", got, err)
	}
}

func TestTheExamplePersonasLoad(t *testing.T) {
	files, err := filepath.Glob("testdata/model-user/personas/*.json")
	if err != nil || len(files) < 2 {
		t.Fatalf("%v %v", files, err)
	}
	spoken := false
	for _, f := range files {
		p, err := personas.Load(f)
		if err != nil {
			t.Fatal(err)
		}
		spoken = spoken || (len(p.GetSpeech().GetFillers()) > 0 && len(p.GetSpeech().GetSelfCorrections()) > 0)
	}
	if !spoken {
		t.Error("no example has fillers and self-corrections")
	}
}
