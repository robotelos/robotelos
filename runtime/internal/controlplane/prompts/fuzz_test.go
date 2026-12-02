// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func fuzzSpec(name, description, content, mode, schemaJSON, enum, argsJSON string) Spec {
	var schema map[string]any
	if json.Unmarshal([]byte(schemaJSON), &schema) != nil {
		schema = nil
	}
	var args []map[string]any
	if json.Unmarshal([]byte(argsJSON), &args) != nil {
		args = nil
	}
	return Spec{
		Name: name, Description: description, Content: content, OutputMode: mode, OutputSchema: schema,
		OutputEnumValues: strings.Split(enum, ","), Args: args,
	}
}

// FuzzFingerprints: the two fingerprints are what the "new version only when something changed" rule stands on. Over
// any spec they are deterministic, they do not change when the spec is normalized (a client that sends the defaults
// stores the same prompt), a version's fingerprint does not see the row's fields, and the row's does not see the
// version's.
func FuzzFingerprints(f *testing.F) {
	f.Add("n", "d", "Hello {{x}}", "object", `{"type":"object","properties":{"a":{"type":"string"}}}`, "", `[{"name":"x"}]`)
	f.Add("n", "", "", "enum", "", "a,b", "[]")
	f.Add("é世", "\x00", "\u202e", "", "null", "", "null")
	f.Add("n", "d", "c", "array", `{"type":"array","items":{}}`, "", `[{"a":1},{"a":1}]`)
	f.Fuzz(func(t *testing.T, name, description, content, mode, schemaJSON, enum, argsJSON string) {
		s := fuzzSpec(name, description, content, mode, schemaJSON, enum, argsJSON)
		v, r := s.versionFingerprint(), s.rowFingerprint()
		if v == "" || r == "" {
			t.Fatalf("a spec of plain JSON values has no fingerprint: %+v", s)
		}
		if v != s.versionFingerprint() || r != s.rowFingerprint() {
			t.Fatal("a fingerprint is not deterministic")
		}
		n := s.normalize()
		if v != n.versionFingerprint() || r != n.rowFingerprint() {
			t.Fatalf("normalizing changed a fingerprint:\n%s\n%s", v, n.versionFingerprint())
		}
		other := s
		other.Name, other.Description = name+"x", description+"y"
		if v != other.versionFingerprint() {
			t.Fatal("a rename or a new description changed the version fingerprint: it would store a version")
		}
		other = s
		other.Content = content + "x"
		if r != other.rowFingerprint() {
			t.Fatal("new content changed the row fingerprint")
		}
		if v == other.versionFingerprint() {
			t.Fatal("new content did not change the version fingerprint: it would store no version")
		}
	})
}

// FuzzCheckContract: the contract check refuses with a ContractError that is an invalid argument and names its
// problems, or answers warnings; it never panics, and what normalize drops (a schema in text mode) is not judged.
func FuzzCheckContract(f *testing.F) {
	f.Add("object", `{"type":"object"}`, "")
	f.Add("array", `{"type":"object"}`, "")
	f.Add("enum", "", "")
	f.Add("text", `{"type":"nonsense"}`, "x")
	f.Add("sideways", `{}`, "")
	f.Fuzz(func(t *testing.T, mode, schemaJSON, enum string) {
		s := fuzzSpec("n", "", "c", mode, schemaJSON, enum, "null").normalize()
		_, err := s.checkContract(nil)
		if err == nil {
			return
		}
		var ce *ContractError
		if !errors.As(err, &ce) || !errors.Is(err, core.ErrInvalid) || len(ce.Problems) == 0 {
			t.Fatalf("a refused contract must be a ContractError with problems and an invalid argument: %v", err)
		}
		if s.OutputMode == "text" {
			t.Fatalf("a text prompt has no contract to refuse: %v", err)
		}
	})
}
