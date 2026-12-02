// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

func TestNormalizeAppliesTheDefaultsAndLeavesWhatIsStated(t *testing.T) {
	got := Spec{Name: "n", Instructions: "i"}.normalize()
	if got.Scope != "team" || got.Modality != "text" || len(got.Channels) != 1 || got.Channels[0] != "web" || got.Examples == nil || got.Features == nil {
		t.Fatalf("defaults = %+v", got)
	}
	stated := Spec{Name: "n", Scope: "personal", Modality: "voice", Channels: []string{"phone"}, Examples: []string{"x"}, Features: map[string]any{"a": 1}}.normalize()
	if stated.Scope != "personal" || stated.Modality != "voice" || stated.Channels[0] != "phone" || len(stated.Examples) != 1 || stated.Features["a"] != 1 {
		t.Fatalf("stated values were changed: %+v", stated)
	}
}

func TestTheFingerprintsIgnoreWhatNormalizationAddsAndTheOrderOfKeys(t *testing.T) {
	bare := Spec{Name: "n", Instructions: "i"}
	explicit := Spec{Name: "n", Instructions: "i", Scope: "team", Modality: "text", Channels: []string{"web"}, Examples: []string{}, Features: map[string]any{}}
	if bare.versionFingerprint() != explicit.versionFingerprint() || bare.rowFingerprint() != explicit.rowFingerprint() {
		t.Fatalf("a bare spec and its explicit form differ:\n%s\n%s", bare.versionFingerprint(), explicit.versionFingerprint())
	}
	a := Spec{Name: "n", Instructions: "i", Features: map[string]any{"x": 1, "y": map[string]any{"b": 2, "a": 1}}}
	b := Spec{Name: "n", Instructions: "i", Features: map[string]any{"y": map[string]any{"a": 1, "b": 2}, "x": 1}}
	if a.versionFingerprint() != b.versionFingerprint() || a.versionFingerprint() == "" {
		t.Fatal("the order of keys changed the fingerprint")
	}
}

// What a version holds changes the version fingerprint and leaves the row's alone, and the other way round: the name,
// the description and the scope are metadata and store no version.
func TestTheVersionFingerprintSeesWhatAVersionHoldsAndTheRowFingerprintWhatTheRowHolds(t *testing.T) {
	base := Spec{Name: "n", Description: "d", Scope: "team", Instructions: "i", Modality: "text", Channels: []string{"web"}, Examples: []string{"e"}, Features: map[string]any{"k": "v"}}
	for name, change := range map[string]func(*Spec){
		"instructions": func(s *Spec) { s.Instructions = "j" },
		"modality":     func(s *Spec) { s.Modality = "both" },
		"channels":     func(s *Spec) { s.Channels = []string{"phone"} },
		"examples":     func(s *Spec) { s.Examples = []string{"f"} },
		"features":     func(s *Spec) { s.Features = map[string]any{"k": "w"} },
	} {
		changed := base
		change(&changed)
		if changed.versionFingerprint() == base.versionFingerprint() {
			t.Errorf("changing the %s did not change the version fingerprint", name)
		}
		if changed.rowFingerprint() != base.rowFingerprint() {
			t.Errorf("changing the %s changed the row fingerprint", name)
		}
	}
	for name, change := range map[string]func(*Spec){
		"name":        func(s *Spec) { s.Name = "m" },
		"description": func(s *Spec) { s.Description = "x" },
		"scope":       func(s *Spec) { s.Scope = "personal" },
	} {
		changed := base
		change(&changed)
		if changed.rowFingerprint() == base.rowFingerprint() {
			t.Errorf("changing the %s did not change the row fingerprint", name)
		}
		if changed.versionFingerprint() != base.versionFingerprint() {
			t.Errorf("changing the %s changed the version fingerprint: a rename must not be a version", name)
		}
	}
}

func TestTheOrderOfChannelsIsAChangeAndTheOrderOfExamplesToo(t *testing.T) {
	// A channel list and an example list are shown in the order they were written.
	a := Spec{Instructions: "i", Channels: []string{"web", "phone"}, Examples: []string{"1", "2"}}
	b := Spec{Instructions: "i", Channels: []string{"phone", "web"}, Examples: []string{"2", "1"}}
	if a.versionFingerprint() == b.versionFingerprint() {
		t.Fatal("another order of channels and examples must be another version")
	}
}

func TestSkillSpecIsTheSpecThatStoresTheSkillAsItIs(t *testing.T) {
	skill := Skill{Name: "n", Description: "d", Scope: "personal", Instructions: "i", Modality: "both", Channels: []string{"web", "phone"}, Examples: []string{"e"}, Features: map[string]any{"k": 1}}
	want := Spec{Name: "n", Description: "d", Scope: "personal", Instructions: "i", Modality: "both", Channels: []string{"web", "phone"}, Examples: []string{"e"}, Features: map[string]any{"k": 1}}
	if skill.Spec().versionFingerprint() != want.versionFingerprint() || skill.Spec().rowFingerprint() != want.rowFingerprint() {
		t.Fatal("Spec() does not state the skill as stored")
	}
}

func TestANameThatIsTakenIsAConflictOfTheControlPlane(t *testing.T) {
	if !errors.Is(ErrNameTaken, core.ErrConflict) {
		t.Fatal("ErrNameTaken must be a core.ErrConflict")
	}
}

// The tools a version allows are a set: their order and repeats do not matter, and a different set is a different
// version.
func TestTheToolsAVersionAllowsAreASetAndAChangeOfItIsANewVersion(t *testing.T) {
	a := Spec{Name: "n", Instructions: "i", ToolIDs: []string{"b", "a", "b", ""}}.normalize()
	b := Spec{Name: "n", Instructions: "i", ToolIDs: []string{"a", "b"}}.normalize()
	if len(a.ToolIDs) != 2 || a.ToolIDs[0] != "a" || a.ToolIDs[1] != "b" {
		t.Fatalf("tools = %v, want the sorted set", a.ToolIDs)
	}
	if a.versionFingerprint() != b.versionFingerprint() {
		t.Fatal("the order and repeats of the tools changed the version fingerprint")
	}
	none := Spec{Name: "n", Instructions: "i"}.normalize()
	if none.ToolIDs == nil || len(none.ToolIDs) != 0 {
		t.Fatalf("no tools must be an empty list, got %#v", none.ToolIDs)
	}
	if none.versionFingerprint() == a.versionFingerprint() {
		t.Fatal("allowing tools did not change the version fingerprint")
	}
	if none.rowFingerprint() != a.rowFingerprint() {
		t.Fatal("the tools are part of the version, not of the row")
	}
}

func TestOnlyToolIdsAreAcceptedAndNotTooMany(t *testing.T) {
	if err := (Spec{ToolIDs: []string{"11111111-2222-3333-4444-555555555555"}}).validateTools(); err != nil {
		t.Fatalf("a tool id = %v", err)
	}
	if err := (Spec{ToolIDs: []string{"not-an-id"}}).validateTools(); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("a value that is no id = %v, want ErrInvalid", err)
	}
	many := make([]string, maxToolsPerSkill+1)
	for i := range many {
		many[i] = "11111111-2222-3333-4444-" + strings.Repeat("0", 8) + string(rune('a'+i/26)) + string(rune('a'+i%26)) + "00"
	}
	if err := (Spec{ToolIDs: many}).validateTools(); !errors.Is(err, core.ErrInvalid) {
		t.Fatalf("%d tools = %v, want ErrInvalid", len(many), err)
	}
}

func TestSkillSpecStatesTheToolsToo(t *testing.T) {
	skill := Skill{Name: "n", Instructions: "i", ToolIDs: []string{"t1"}}
	if got := skill.Spec().ToolIDs; len(got) != 1 || got[0] != "t1" {
		t.Fatalf("Spec().ToolIDs = %v", got)
	}
}
