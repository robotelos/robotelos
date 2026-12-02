// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package promptpatch

import (
	"errors"
	"strings"
	"testing"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The cases follow the MCP tests of the earlier version (prompt-output-contract.test.ts): what an update that
// names only some fields keeps, and when a mode switch would leave a contract that was never stated.

func obj(t *testing.T, m map[string]any) *structpb.Struct {
	t.Helper()
	s, err := structpb.NewStruct(m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func list(t *testing.T, values ...any) *structpb.ListValue {
	t.Helper()
	l, err := structpb.NewList(values)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func storedObject(t *testing.T) *controlplanev1.Prompt {
	t.Helper()
	return &controlplanev1.Prompt{
		Id: "p1", Name: "scorer", Description: "scores", PromptType: "chat", Scope: "team", Content: "Score {{text}}",
		Args:       []*structpb.Struct{obj(t, map[string]any{"name": "text"})},
		Features:   obj(t, map[string]any{"a": true}),
		Messages:   list(t, map[string]any{"role": "system"}),
		OutputMode: "object", OutputSchema: obj(t, map[string]any{"type": "object", "required": []any{"score"}}),
		OutputExamples: list(t, map[string]any{"score": 3.0}), OutputStrict: true,
	}
}

func TestAnUpdateOfTheContentAloneInheritsEverythingElse(t *testing.T) {
	spec, err := Merge(storedObject(t), Patch{Content: new("Rate {{text}}")})
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if spec.GetContent() != "Rate {{text}}" || spec.GetName() != "scorer" || spec.GetDescription() != "scores" || spec.GetPromptType() != "chat" || spec.GetScope() != "team" ||
		len(spec.GetArgs()) != 1 || spec.GetFeatures().AsMap()["a"] == nil || len(spec.GetMessages().GetValues()) != 1 ||
		spec.GetOutputMode() != "object" || spec.GetOutputSchema().AsMap()["type"] != "object" || !spec.GetOutputStrict() || len(spec.GetOutputExamples().GetValues()) != 1 {
		t.Fatalf("the update lost something: %v", spec)
	}
}

func TestACallerCanSwitchTheContractOrDropBackToText(t *testing.T) {
	spec, err := Merge(storedObject(t), Patch{OutputSchema: map[string]any{"type": "object", "required": []any{"label"}}})
	if err != nil || spec.GetOutputSchema().AsMap()["required"].([]any)[0] != "label" || spec.GetOutputMode() != "object" {
		t.Fatalf("a new schema in the same mode = %v, %v", spec, err)
	}
	spec, err = Merge(storedObject(t), Patch{OutputMode: new("text")})
	if err != nil || spec.GetOutputMode() != "text" || spec.GetOutputSchema() != nil || len(spec.GetOutputEnumValues()) != 0 {
		t.Fatalf("back to text = %v, %v; want the schema dropped", spec, err)
	}
}

func TestAnExplicitStrictnessBeatsTheStoredOne(t *testing.T) {
	off := false
	spec, err := Merge(storedObject(t), Patch{OutputStrict: &off})
	if err != nil || spec.OutputStrict == nil || spec.GetOutputStrict() {
		t.Fatalf("output_strict=false = %v, %v", spec, err)
	}
}

func TestSwitchingBetweenObjectAndArrayNeedsANewSchema(t *testing.T) {
	_, err := Merge(storedObject(t), Patch{OutputMode: new("array")})
	if !errors.Is(err, ErrPatch) || !strings.Contains(err.Error(), "output_schema") {
		t.Fatalf("object -> array without a schema = %v, want ErrPatch naming output_schema", err)
	}
	array := storedObject(t)
	array.OutputMode, array.OutputSchema = "array", obj(t, map[string]any{"type": "array"})
	if _, err := Merge(array, Patch{OutputMode: new("object")}); !errors.Is(err, ErrPatch) {
		t.Fatalf("array -> object without a schema = %v, want ErrPatch", err)
	}
	spec, err := Merge(storedObject(t), Patch{OutputMode: new("array"), OutputSchema: map[string]any{"type": "array", "items": map[string]any{"type": "string"}}})
	if err != nil || spec.GetOutputMode() != "array" || spec.GetOutputSchema().AsMap()["type"] != "array" {
		t.Fatalf("the switch with a matching schema = %v, %v", spec, err)
	}
	// Restating the mode one is in inherits the schema; leaving for text or enum needs none.
	if spec, err := Merge(storedObject(t), Patch{OutputMode: new("object")}); err != nil || spec.GetOutputSchema() == nil {
		t.Fatalf("restating object = %v, %v", spec, err)
	}
	if _, err := Merge(storedObject(t), Patch{OutputMode: new("enum"), OutputEnumValues: []string{"a"}}); err != nil {
		t.Fatalf("object -> enum with values: %v", err)
	}
}

func TestAShapedModeWithNothingToInheritIsRefused(t *testing.T) {
	text := &controlplanev1.Prompt{Name: "plain", Content: "x", OutputMode: "text", OutputStrict: true}
	for _, mode := range []string{"object", "array"} {
		if _, err := Merge(text, Patch{OutputMode: &mode}); !errors.Is(err, ErrPatch) {
			t.Errorf("text -> %s without a schema = %v, want ErrPatch", mode, err)
		}
	}
	if _, err := Merge(text, Patch{OutputMode: new("object"), OutputSchema: map[string]any{"type": "object"}}); err != nil {
		t.Errorf("text -> object with a schema: %v", err)
	}
}

func TestEnumValuesAreInheritedReplacedAndNeverCarriedIntoAnotherMode(t *testing.T) {
	enum := &controlplanev1.Prompt{Name: "choice", Content: "x", OutputMode: "enum", OutputEnumValues: []string{"yes", "no"}, OutputStrict: true}
	spec, err := Merge(enum, Patch{Content: new("y")})
	if err != nil || strings.Join(spec.GetOutputEnumValues(), ",") != "yes,no" {
		t.Fatalf("a content only edit = %v, %v; want the values inherited", spec, err)
	}
	spec, err = Merge(enum, Patch{OutputEnumValues: []string{"maybe"}})
	if err != nil || strings.Join(spec.GetOutputEnumValues(), ",") != "maybe" {
		t.Fatalf("replacing the values = %v, %v", spec, err)
	}
	// Emptying the list while staying in enum mode is what the service refuses with the contract error.
	spec, err = Merge(enum, Patch{OutputEnumValues: []string{}})
	if err != nil || len(spec.GetOutputEnumValues()) != 0 || spec.GetOutputMode() != "enum" {
		t.Fatalf("emptying the list = %v, %v", spec, err)
	}
	// Leaving enum mode releases the values.
	spec, err = Merge(enum, Patch{OutputMode: new("text")})
	if err != nil || len(spec.GetOutputEnumValues()) != 0 {
		t.Fatalf("enum -> text = %v, %v", spec, err)
	}
	// Entering enum mode takes the values it is given, not those of another mode.
	if _, err := Merge(storedObject(t), Patch{OutputMode: new("enum")}); !errors.Is(err, ErrPatch) {
		t.Fatalf("object -> enum without values = %v, want ErrPatch", err)
	}
}

func TestExamplesSurviveAContentEditAreReplacedByGivingThemAndClearedByAnEmptyList(t *testing.T) {
	stored := storedObject(t)
	spec, _ := Merge(stored, Patch{Content: new("y")})
	if len(spec.GetOutputExamples().GetValues()) != 1 {
		t.Fatalf("examples after a content edit = %v", spec.GetOutputExamples())
	}
	spec, _ = Merge(stored, Patch{OutputExamples: []any{map[string]any{"score": 5.0}, map[string]any{"score": 1.0}}})
	if len(spec.GetOutputExamples().GetValues()) != 2 {
		t.Fatalf("replaced examples = %v", spec.GetOutputExamples())
	}
	spec, _ = Merge(stored, Patch{OutputExamples: []any{}})
	if spec.GetOutputExamples() == nil || len(spec.GetOutputExamples().GetValues()) != 0 {
		t.Fatalf("cleared examples = %v, want an empty list", spec.GetOutputExamples())
	}
}

func TestFieldsAreReplacedWhenGivenAndKeptWhenNot(t *testing.T) {
	spec, err := Merge(storedObject(t), Patch{
		Name: new("scorer-2"), Description: new(""), PromptType: new("completion"), Scope: new("personal"),
		Args: []map[string]any{}, Features: map[string]any{}, Messages: []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if spec.GetName() != "scorer-2" || spec.GetDescription() != "" || spec.GetPromptType() != "completion" || spec.GetScope() != "personal" ||
		len(spec.GetArgs()) != 0 || len(spec.GetFeatures().AsMap()) != 0 || len(spec.GetMessages().GetValues()) != 0 {
		t.Fatalf("given fields were not replaced: %v", spec)
	}
}
