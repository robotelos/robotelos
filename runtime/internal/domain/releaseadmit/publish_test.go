// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// The publish rule is an allowlist: a react release is published only on an Ollama model until a release can carry its
// own model key. Every other provider, a known one, an unknown one, another case and none, is refused by name.
func TestOnlyAnOllamaModelMayBePublishedForTheReactStrategy(t *testing.T) {
	if err := releaseadmit.CheckPublish(releaseadmit.ProviderOllama); err != nil {
		t.Fatalf("ollama: %v", err)
	}
	for _, provider := range []string{"azure", "openai", "anthropic", "google", "aws", "huggingface", "cohere", "", "Ollama", "ollama2", "unknown"} {
		err := releaseadmit.CheckPublish(provider)
		var refused *releaseadmit.ProviderError
		if !errors.As(err, &refused) || refused.Provider != provider || !errors.Is(err, releaseadmit.ErrProviderNotSupported) {
			t.Errorf("%q: err = %v, want a ProviderError", provider, err)
			continue
		}
		if want := `model provider "` + provider + `" is not yet supported for the react strategy`; err.Error() != want {
			t.Errorf("%q: text %q, want %q", provider, err.Error(), want)
		}
	}
}

// ReadHead reads the strategy and the model provider of an artifact before anything else of it.
func TestReadHeadReadsTheStrategyAndTheProvider(t *testing.T) {
	h, err := releaseadmit.ReadHead([]byte(`{"model":{"provider":"azure"},"settings":{"strategy":"react"}}`))
	if err != nil || h != (releaseadmit.Head{Strategy: "react", Provider: "azure"}) {
		t.Errorf("head = %+v, %v", h, err)
	}
	if h, err := releaseadmit.ReadHead([]byte(`{}`)); err != nil || h != (releaseadmit.Head{}) {
		t.Errorf("empty: %+v, %v", h, err)
	}
	if _, err := releaseadmit.ReadHead([]byte(`{`)); !errors.Is(err, releaseadmit.ErrReadRelease) {
		t.Errorf("not JSON: err = %v", err)
	}
}

// Every rule about a part of the release names that part by index, as a *RuleError the control plane can map to the
// version id. Its text is unchanged.
func TestARuleErrorNamesThePartsByIndex(t *testing.T) {
	permit := releaseadmit.SkillTool{ToolID: "t", Name: "x", Server: "crm"}
	for name, tc := range map[string]struct {
		config releaseadmit.Config
		want   releaseadmit.RuleError
	}{
		"one tool": {
			config: releaseadmit.Config{Tools: []releaseadmit.Tool{tool("search"), tool("fetch_skill")}},
			want:   releaseadmit.RuleError{Part: releaseadmit.PartTools, Indices: []int{1}, Permit: -1, Reason: "takes the reserved name fetch_skill"},
		},
		"one skill": {
			config: releaseadmit.Config{Skills: []releaseadmit.Skill{skill("a"), skill("")}},
			want:   releaseadmit.RuleError{Part: releaseadmit.PartSkills, Indices: []int{1}, Permit: -1, Reason: "has no name"},
		},
		"two skills": {
			config: releaseadmit.Config{Skills: []releaseadmit.Skill{skill("b"), skill("a"), skill("A")}},
			want:   releaseadmit.RuleError{Part: releaseadmit.PartSkills, Indices: []int{1, 2}, Permit: -1, Reason: "share a name in the same modality"},
		},
		"a permit": {
			config: releaseadmit.Config{Skills: []releaseadmit.Skill{skill("a"), {VersionID: "vb", Name: "b", Tools: []releaseadmit.SkillTool{permit, {ToolID: "u", Name: "y"}}}}},
			want:   releaseadmit.RuleError{Part: releaseadmit.PartSkills, Indices: []int{1}, Permit: 1, Reason: "has no toolId, name or server"},
		},
		"no index": {
			config: releaseadmit.Config{Skills: skills(33)},
			want:   releaseadmit.RuleError{Permit: -1, Reason: "the release has 33 skills, more than 32"},
		},
	} {
		_, err := releaseadmit.CheckReact(tc.config)
		var got *releaseadmit.RuleError
		if !errors.As(err, &got) || !errors.Is(err, releaseadmit.ErrReactRule) {
			t.Errorf("%s: err = %v, want a *RuleError", name, err)
			continue
		}
		if got.Part != tc.want.Part || !reflect.DeepEqual(got.Indices, tc.want.Indices) || got.Permit != tc.want.Permit || got.Reason != tc.want.Reason {
			t.Errorf("%s: got %+v, want %+v", name, *got, tc.want)
		}
	}
	// The text stays the one the data plane has always given.
	_, err := releaseadmit.CheckReact(releaseadmit.Config{Skills: []releaseadmit.Skill{skill("a"), {VersionID: "vb", Name: "b", Tools: []releaseadmit.SkillTool{permit, {ToolID: "u", Name: "y"}}}}})
	if err == nil || err.Error() != "skills[1].tools[1] has no toolId, name or server" {
		t.Errorf("text: %v", err)
	}
	_, err = releaseadmit.CheckReact(releaseadmit.Config{Skills: []releaseadmit.Skill{skill("a"), skill("A")}})
	if err == nil || !strings.HasPrefix(err.Error(), "skills[0] and skills[1] share a name in the same modality") {
		t.Errorf("text: %v", err)
	}
}
