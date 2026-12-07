// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personas

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestReadAcceptsBothNamings(t *testing.T) {
	for name, doc := range map[string]string{
		"snake": `{"name":"a","knowledge_level":"Expert","speech":{"fillers":["x"],"self_corrections":["y"],"pause_ms":5,"rate":0.5}}`,
		"camel": `{"name":"a","knowledgeLevel":"Expert","speech":{"fillers":["x"],"selfCorrections":["y"],"pauseMs":5,"rate":0.5}}`,
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Read(strings.NewReader(doc))
			if err != nil {
				t.Fatal(err)
			}
			s := p.GetSpeech()
			if p.GetKnowledgeLevel() != "Expert" || s.GetPauseMs() != 5 || len(s.GetSelfCorrections()) != 1 || s.GetSelfCorrections()[0] != "y" {
				t.Fatalf("got %v", p)
			}
		})
	}
}

func TestReadRefuses(t *testing.T) {
	for name, c := range map[string]struct{ doc, want string }{
		"unknown key":        {`{"name":"a","tonne":"Polite"}`, "tonne"},
		"unknown speech key": {`{"name":"a","speech":{"filler":["x"]}}`, "filler"},
		"no name":            {`{}`, "name"},
		"bad tone":           {`{"name":"a","tone":"Rude"}`, "tone"},
		"rate over bound":    {`{"name":"a","speech":{"rate":2}}`, "rate"},
		"negative pause":     {`{"name":"a","speech":{"pause_ms":-1}}`, "pause_ms"},
		"long filler":        {`{"name":"a","speech":{"fillers":["` + strings.Repeat("x", 201) + `"]}}`, "fillers"},
		"not JSON":           {`name: a`, "PersonaSpec"},
		"too large":          {`{"name":"a"}` + strings.Repeat(" ", MaxBytes), "larger than"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Read(strings.NewReader(c.doc))
			if err == nil || !strings.Contains(err.Error(), c.want) || p != nil {
				t.Fatalf("got %v, %v; want an error with %q", p, err, c.want)
			}
		})
	}
}

func TestReadAcceptsExactlyTheLimit(t *testing.T) {
	doc := `{"name":"a"}`
	if _, err := Read(strings.NewReader(doc + strings.Repeat(" ", MaxBytes-len(doc)))); err != nil {
		t.Fatal(err)
	}
}

func TestReadKeepsTheReaderError(t *testing.T) {
	want := errors.New("broken")
	if _, err := Read(iotest.ErrReader(want)); !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good.json"), filepath.Join(dir, "bad.json")
	for path, doc := range map[string]string{good: `{"name":"a"}`, bad: `{"unknown_x":"a"}`} {
		if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := Load(good); err != nil || p.GetName() != "a" {
		t.Fatalf("got %v, %v", p, err)
	}
	if _, err := Load(bad); err == nil || !strings.Contains(err.Error(), "bad.json") || !strings.Contains(err.Error(), "unknown_x") {
		t.Fatalf("got %v", err)
	}
	if _, err := Load(filepath.Join(dir, "none.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("got %v", err)
	}
}
