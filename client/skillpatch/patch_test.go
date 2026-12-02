// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skillpatch

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func stored(t *testing.T) *controlplanev1.Skill {
	t.Helper()
	features, err := structpb.NewStruct(map[string]any{"labels": map[string]any{"team": "a"}})
	if err != nil {
		t.Fatal(err)
	}
	return &controlplanev1.Skill{
		Id: "s1", Name: "refund-policy", Description: "explains refunds", Scope: "personal", Instructions: "Explain refunds",
		Modality: "both", Channels: []string{"web", "phone"}, Examples: []string{"a", "b"}, Features: features, ToolIds: []string{"t1", "t2"},
	}
}

func TestAnUpdateOfTheInstructionsAloneInheritsEverythingElse(t *testing.T) {
	spec, err := Merge(stored(t), Patch{Instructions: new("Explain refunds briefly")})
	if err != nil {
		t.Fatal(err)
	}
	if spec.GetInstructions() != "Explain refunds briefly" || spec.GetName() != "refund-policy" || spec.GetDescription() != "explains refunds" ||
		spec.GetScope() != "personal" || spec.GetModality() != "both" || len(spec.GetChannels()) != 2 || len(spec.GetExamples()) != 2 ||
		spec.GetFeatures().AsMap()["labels"] == nil {
		t.Fatalf("the update lost something: %v", spec)
	}
}

func TestFieldsAreReplacedWhenGivenAndKeptWhenNot(t *testing.T) {
	spec, err := Merge(stored(t), Patch{
		Name: new("refunds"), Description: new(""), Scope: new("team"), Modality: new("text"),
		Channels: []string{"web"}, Examples: []string{}, Features: map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if spec.GetName() != "refunds" || spec.GetDescription() != "" || spec.GetScope() != "team" || spec.GetModality() != "text" ||
		len(spec.GetChannels()) != 1 || len(spec.GetExamples()) != 0 || len(spec.GetFeatures().AsMap()) != 0 {
		t.Fatalf("given fields were not replaced: %v", spec)
	}
}

func TestAnEmptyListClearsAndAMissingOneKeeps(t *testing.T) {
	kept, _ := Merge(stored(t), Patch{})
	if len(kept.GetExamples()) != 2 || len(kept.GetChannels()) != 2 {
		t.Fatalf("nothing named must keep the lists: %v", kept)
	}
	cleared, _ := Merge(stored(t), Patch{Examples: []string{}})
	if len(cleared.GetExamples()) != 0 {
		t.Fatalf("an empty list must clear the examples: %v", cleared.GetExamples())
	}
}

func TestAFeaturesValueThatIsNotJSONIsRefused(t *testing.T) {
	_, err := Merge(stored(t), Patch{Features: map[string]any{"bad": make(chan int)}})
	if !errors.Is(err, ErrPatch) {
		t.Fatalf("a channel in features = %v, want ErrPatch", err)
	}
}

func TestTheAllowedToolsAreKeptWhenNotNamedReplacedWhenNamedAndClearedByAnEmptyList(t *testing.T) {
	kept, err := Merge(stored(t), Patch{Instructions: new("x")})
	if err != nil || len(kept.GetToolIds()) != 2 {
		t.Fatalf("nothing named must keep the tools: %v, %v", kept.GetToolIds(), err)
	}
	replaced, _ := Merge(stored(t), Patch{ToolIDs: []string{"t3"}})
	if len(replaced.GetToolIds()) != 1 || replaced.GetToolIds()[0] != "t3" {
		t.Fatalf("named tools must replace the stored ones: %v", replaced.GetToolIds())
	}
	cleared, _ := Merge(stored(t), Patch{ToolIDs: []string{}})
	if len(cleared.GetToolIds()) != 0 {
		t.Fatalf("an empty list must clear the tools: %v", cleared.GetToolIds())
	}
}
