// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package prompts

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/promptcontract"
)

func TestNormalizeAppliesTheDefaultsAndDropsWhatTheModeMakesMeaningless(t *testing.T) {
	bare := Spec{Name: "bare", Content: "x"}.normalize()
	if bare.PromptType != "completion" || bare.Scope != "team" || bare.OutputMode != "text" || !*bare.OutputStrict ||
		bare.Args == nil || bare.Features == nil || bare.OutputExamples == nil {
		t.Fatalf("defaults missing: %+v", bare)
	}
	schema := map[string]any{"type": "object"}
	text := Spec{OutputMode: "text", OutputSchema: schema, OutputEnumValues: []string{"a"}}.normalize()
	if text.OutputSchema != nil || text.OutputEnumValues != nil {
		t.Fatalf("a text prompt kept a schema or enum values: %+v", text)
	}
	object := Spec{OutputMode: "object", OutputSchema: schema, OutputEnumValues: []string{"a"}}.normalize()
	if object.OutputSchema == nil || object.OutputEnumValues != nil {
		t.Fatalf("an object prompt must keep its schema and drop enum values: %+v", object)
	}
	enum := Spec{OutputMode: "enum", OutputSchema: schema}.normalize()
	if enum.OutputSchema != nil || enum.OutputEnumValues == nil {
		t.Fatalf("an enum prompt must drop the schema and have a list of values, even an empty one: %+v", enum)
	}
}

func TestTheFingerprintsIgnoreTheOrderOfKeysAndNothingElse(t *testing.T) {
	a := Spec{Name: "n", Content: "c", OutputMode: "object", OutputSchema: map[string]any{"type": "object", "properties": map[string]any{"a": 1.0, "b": 2.0}}}
	b := Spec{Name: "n", Content: "c", OutputMode: "object", OutputSchema: map[string]any{"properties": map[string]any{"b": 2.0, "a": 1.0}, "type": "object"}}
	if a.versionFingerprint() != b.versionFingerprint() || a.rowFingerprint() != b.rowFingerprint() || a.versionFingerprint() == "" || a.rowFingerprint() == "" {
		t.Fatal("the same schema in another key order must be the same spec")
	}
	// What a version holds changes the version fingerprint and leaves the row's alone.
	for name, change := range map[string]func(*Spec){
		"content":  func(s *Spec) { s.Content = "other" },
		"args":     func(s *Spec) { s.Args = []map[string]any{{"name": "x"}} },
		"messages": func(s *Spec) { s.Messages = []any{"m"} },
		"mode":     func(s *Spec) { s.OutputMode = "text"; s.OutputSchema = nil },
		"strict":   func(s *Spec) { s.OutputStrict = new(false) },
		"examples": func(s *Spec) { s.OutputExamples = []any{"e"} },
	} {
		changed := a
		change(&changed)
		if changed.versionFingerprint() == a.versionFingerprint() {
			t.Errorf("changing the %s did not change the version fingerprint", name)
		}
		if changed.rowFingerprint() != a.rowFingerprint() {
			t.Errorf("changing the %s changed the row fingerprint", name)
		}
	}
	// What the prompt row holds changes the row fingerprint and leaves the version's alone: no version for it.
	for name, change := range map[string]func(*Spec){
		"name":        func(s *Spec) { s.Name = "other" },
		"description": func(s *Spec) { s.Description = "d" },
		"type":        func(s *Spec) { s.PromptType = "chat" },
		"scope":       func(s *Spec) { s.Scope = "personal" },
		"features":    func(s *Spec) { s.Features = map[string]any{"f": true} },
	} {
		changed := a
		change(&changed)
		if changed.rowFingerprint() == a.rowFingerprint() {
			t.Errorf("changing the %s did not change the row fingerprint", name)
		}
		if changed.versionFingerprint() != a.versionFingerprint() {
			t.Errorf("changing the %s changed the version fingerprint: it must not be a version", name)
		}
	}
}

func TestACompleteSpecOfAStoredPromptStatesWhatIsStored(t *testing.T) {
	p := Prompt{
		Name: "n", Description: "d", PromptType: "chat", Scope: "team", Content: "c", Args: []map[string]any{{"name": "a"}},
		OutputMode: "enum", OutputEnumValues: []string{"y", "n"}, OutputStrict: false,
	}
	stated := Spec{
		Name: "n", Description: "d", PromptType: "chat", Scope: "team", Content: "c", Args: []map[string]any{{"name": "a"}},
		OutputMode: "enum", OutputEnumValues: []string{"y", "n"}, OutputStrict: new(false),
	}
	if p.Spec().versionFingerprint() != stated.versionFingerprint() || p.Spec().rowFingerprint() != stated.rowFingerprint() {
		t.Fatalf("the spec of a stored prompt differs from the spec that states it: %s != %s", p.Spec().versionFingerprint(), stated.versionFingerprint())
	}
	if strict := p.Spec().OutputStrict; strict == nil || *strict {
		t.Fatal("a stored prompt that is not strict must not become strict in its spec")
	}
}

func TestACheckedContractIsRefusedWithTheNodesNamedAndIsInvalid(t *testing.T) {
	broken := Spec{OutputMode: "enum"}.normalize()
	_, err := broken.checkContract(nil)
	var contract *ContractError
	if !errors.As(err, &contract) || !errors.Is(err, core.ErrInvalid) || len(contract.Problems) == 0 {
		t.Fatalf("an enum without values = %v, want a ContractError that is core.ErrInvalid", err)
	}
	if contract.Error() == "" {
		t.Fatal("a contract error must say what is wrong")
	}
	ok := Spec{OutputMode: "enum", OutputEnumValues: []string{"a"}}.normalize()
	if warnings, err := ok.checkContract(&promptcontract.Previous{Mode: "enum"}); err != nil || len(warnings) != 0 {
		t.Fatalf("a valid enum = %v, %v", warnings, err)
	}
}

func TestTheLockRefusesAStaleVersionUnlessForced(t *testing.T) {
	if err := optionsOf(nil).check(3); err != nil {
		t.Fatalf("no expectation, no refusal: %v", err)
	}
	if err := optionsOf([]Option{ExpectVersion(3)}).check(3); err != nil {
		t.Fatalf("the version the change was built on = %v", err)
	}
	err := optionsOf([]Option{ExpectVersion(2)}).check(3)
	var conflict *core.VersionConflict
	if !errors.As(err, &conflict) || conflict.Current != 3 || conflict.Attempted != 2 || !errors.Is(err, core.ErrConflict) {
		t.Fatalf("a stale version = %v, want a VersionConflict naming 3 and 2", err)
	}
	if err := optionsOf([]Option{ExpectVersion(2), Force()}).check(3); err != nil {
		t.Fatalf("a forced change = %v", err)
	}
}

func TestANameTakenIsAConflict(t *testing.T) {
	if !errors.Is(ErrNameTaken, core.ErrConflict) {
		t.Fatal("a taken name must be a conflict of the control plane")
	}
}
