// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2adirectory_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2adirectory"
)

func digestOf(artifact string) string {
	sum := sha256.Sum256([]byte(artifact))
	return "sha256:" + hex.EncodeToString(sum[:])
}

const publicRelease = `{"agent":{"id":"a1","name":"invoice-extractor","visibility":"public","description":"Extracts invoice fields."},` +
	`"instructions":{"prompt":{"versionId":"pv","content":"SECRET TEMPLATE {{invoice_text}}",` +
	`"args":[{"name":"invoice_text","description":"Raw text","required":true},{"name":"currency"},{"description":"no name"},"junk"],` +
	`"output":{"mode":"object","strict":true,"schema":{"type":"object"},"enumValues":["x"]}}}}`

func TestParseBuildsTheAgentOfAPublicRelease(t *testing.T) {
	a, err := a2adirectory.Parse(publicRelease, digestOf(publicRelease))
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "invoice-extractor" || a.Description != "Extracts invoice fields." {
		t.Errorf("identity: %+v", a)
	}
	if !strings.HasPrefix(a.Version, "sha256:") || len(a.Version) != len("sha256:")+12 {
		t.Errorf("the version is the short digest of the release, got %q", a.Version)
	}
	if len(a.Args) != 2 || a.Args[0] != (a2abinding.Arg{Name: "invoice_text", Description: "Raw text", Required: true}) || a.Args[1].Name != "currency" {
		t.Errorf("arguments (entries without a name are skipped): %+v", a.Args)
	}
	if a.Output.Mode != a2abinding.OutputObject || !a.Output.Strict || string(a.Output.Schema) != `{"type":"object"}` {
		t.Errorf("output: %+v", a.Output)
	}
}

func TestParseNeverCarriesTheTemplateText(t *testing.T) {
	a, err := a2adirectory.Parse(publicRelease, digestOf(publicRelease))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(strings.Join([]string{a.Name, a.Description, a.Version}, " ")), "secret template") {
		t.Errorf("template leaked: %+v", a)
	}
}

func TestParseRefusesWhatIsNotPublic(t *testing.T) {
	for name, art := range map[string]string{
		"no visibility": `{"agent":{"id":"a","name":"x"}}`,
		"internal":      `{"agent":{"id":"a","name":"x","visibility":"internal"}}`,
		"other value":   `{"agent":{"id":"a","name":"x","visibility":"Public"}}`,
	} {
		if _, err := a2adirectory.Parse(art, digestOf(art)); !errors.Is(err, a2abinding.ErrAgentNotFound) {
			t.Errorf("%s: %v, want ErrAgentNotFound", name, err)
		}
	}
}

func TestParseRefusesAnArtifactThatDoesNotMatchItsDigest(t *testing.T) {
	_, err := a2adirectory.Parse(publicRelease, digestOf(publicRelease+" "))
	if err == nil || errors.Is(err, a2abinding.ErrAgentNotFound) {
		t.Errorf("a tampered artifact is a failure, not a not-found: %v", err)
	}
}

func TestParseOutputModes(t *testing.T) {
	cases := map[string]a2abinding.OutputMode{
		`{"agent":{"name":"x","visibility":"public"}}`:                                                                             a2abinding.OutputText,
		`{"agent":{"name":"x","visibility":"public"},"instructions":{"prompt":{"output":{"mode":"array"}}}}`:                       a2abinding.OutputArray,
		`{"agent":{"name":"x","visibility":"public"},"instructions":{"prompt":{"output":{"mode":"enum","enumValues":["a","b"]}}}}`: a2abinding.OutputEnum,
		`{"agent":{"name":"x","visibility":"public"},"instructions":{"prompt":null}}`:                                              a2abinding.OutputText,
	}
	for art, want := range cases {
		a, err := a2adirectory.Parse(art, digestOf(art))
		if err != nil {
			t.Fatalf("%s: %v", art, err)
		}
		if a.Output.Mode != want {
			t.Errorf("%s: mode %q, want %q", art, a.Output.Mode, want)
		}
	}
	art := `{"agent":{"name":"x","visibility":"public"},"instructions":{"prompt":{"output":{"mode":"enum","enumValues":["a","b"]}}}}`
	a, _ := a2adirectory.Parse(art, digestOf(art))
	if strings.Join(a.Output.EnumValues, ",") != "a,b" {
		t.Errorf("enum values %v", a.Output.EnumValues)
	}
}

func TestParseRefusesAnUnknownOutputModeAndBrokenJSON(t *testing.T) {
	for _, art := range []string{
		`{"agent":{"name":"x","visibility":"public"},"instructions":{"prompt":{"output":{"mode":"yaml"}}}}`,
		`{"agent":`,
		``,
	} {
		_, err := a2adirectory.Parse(art, digestOf(art))
		if err == nil || errors.Is(err, a2abinding.ErrAgentNotFound) {
			t.Errorf("%q: %v, want a failure", art, err)
		}
	}
}
