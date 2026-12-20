// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releases_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

// reactSource is a react agent on an Ollama model that the publish-time admission accepts.
func reactSource() releases.Source {
	return releases.Source{
		Agent: releases.AgentInfo{ID: "a1", Name: "support"},
		Spec:  releases.Spec{Strategy: "react"},
		Model: releases.ModelRef{VersionID: "mv-1", Provider: "ollama", Model: "llama3", AuthStrategy: "none"},
	}
}

func named(versionID, name string) releases.SkillRef {
	return releases.SkillRef{VersionID: versionID, Content: "c", Metadata: map[string]any{"name": name}}
}

func crmTool(versionID, name string) releases.ToolRef {
	return releases.ToolRef{
		VersionID: versionID, Definition: map[string]any{"name": name, "inputSchema": map[string]any{"type": "object"}},
		Server: &releases.ServerRef{ID: "s1", VersionID: "svv-1", Name: "crm", Transport: "streamable_http"},
	}
}

func TestAReactReleaseOnOllamaCompiles(t *testing.T) {
	src := reactSource()
	src.Skills = []releases.SkillRef{named("sv-1", "triage")}
	src.Tools = []releases.ToolRef{crmTool("tv-1", "search")}
	a := mustCompile(t, src)
	if err := releases.AdmitReact(a.Bytes); err != nil {
		t.Fatalf("AdmitReact of a compiled release: %v", err)
	}
}

// Every provider but Ollama is refused for a react release, with a message that names the provider and no address or
// secret of the model.
func TestAReactReleaseOnAnotherProviderIsRefused(t *testing.T) {
	for _, provider := range []string{"azure", "openai", "anthropic", "google", "aws", "huggingface", "cohere", "unknown", "Ollama"} {
		src := reactSource()
		src.Model.Provider = provider
		src.Model.AuthStrategy = "api_key"
		src.Model.SecretRef = "secret://models/hidden-ref"
		src.Model.AuthConfig = map[string]any{"baseURL": "https://hidden.example.com"}
		_, err := releases.Compile(src)
		if !errors.Is(err, releases.ErrInvalidSource) || !errors.Is(err, releaseadmit.ErrProviderNotSupported) {
			t.Errorf("%s: err = %v, want an invalid source that names the provider", provider, err)
			continue
		}
		if !strings.Contains(err.Error(), `model provider "`+provider+`" is not yet supported for the react strategy`) {
			t.Errorf("%s: message %q", provider, err)
		}
		for _, hidden := range []string{"hidden.example.com", "hidden-ref"} {
			if strings.Contains(err.Error(), hidden) {
				t.Errorf("%s: message names %s: %v", provider, hidden, err)
			}
		}
	}
}

// A goal_task release is not checked: neither the provider nor the react rules apply to it.
func TestAGoalTaskReleaseIsNotCheckedByTheReactAdmission(t *testing.T) {
	for _, strategy := range []string{"", "goal_task"} {
		src := reactSource()
		src.Spec.Strategy = strategy
		src.Model.Provider = "openai"
		src.Skills = []releases.SkillRef{{VersionID: "sv-1", Content: "nameless"}}
		a := mustCompile(t, src)
		if err := releases.AdmitReact(a.Bytes); err != nil {
			t.Errorf("%q: AdmitReact = %v, want not checked", strategy, err)
		}
	}
}

// A rule of the react admission names the skill or tool by its version id in the compiled release, which the compiler
// sorts by version id: the source is given in another order so that an index of the source would name the wrong one.
func TestARefusedReactReleaseNamesTheVersionIDs(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(*releases.Source)
		want string
	}{
		"a nameless skill": {
			edit: func(s *releases.Source) {
				s.Skills = []releases.SkillRef{named("sv-b", "billing"), {VersionID: "sv-a", Content: "c"}}
			},
			want: "skill version sv-a has no name",
		},
		"a nameless skill, last": {
			edit: func(s *releases.Source) {
				s.Skills = []releases.SkillRef{{VersionID: "sv-z", Content: "c"}, named("sv-b", "billing")}
			},
			want: "skill version sv-z has no name",
		},
		"two skills of one name": {
			edit: func(s *releases.Source) {
				s.Skills = []releases.SkillRef{named("sv-c", "Triage"), named("sv-b", "billing"), named("sv-a", "triage")}
			},
			want: "skill versions sv-a and sv-c share a name in the same modality",
		},
		"a permit without a server": {
			edit: func(s *releases.Source) {
				skill := named("sv-b", "billing")
				skill.Tools = []releases.SkillToolRef{{ToolID: "t2", Name: "lookup"}, {ToolID: "t1", Name: "search", Server: "crm"}}
				s.Skills = []releases.SkillRef{skill, named("sv-a", "triage")}
			},
			want: "skill version sv-b: its allowed tool t2 has no toolId, name or server",
		},
		"a tool of the reserved name": {
			edit: func(s *releases.Source) {
				s.Tools = []releases.ToolRef{crmTool("tv-2", "fetch_skill"), crmTool("tv-1", "search")}
			},
			want: "tool version tv-2 takes the reserved name fetch_skill",
		},
		"a tool without a server": {
			edit: func(s *releases.Source) {
				s.Tools = []releases.ToolRef{{VersionID: "tv-3", Definition: map[string]any{"name": "lookup"}}, crmTool("tv-1", "search")}
			},
			want: "tool version tv-3 names no server",
		},
		"too many skills": {
			edit: func(s *releases.Source) {
				for i := range 33 {
					s.Skills = append(s.Skills, named("sv-"+string(rune('A'+i)), "skill-"+string(rune('A'+i))))
				}
			},
			want: "the release has 33 skills, more than 32",
		},
		"a field it cannot read": {
			edit: func(s *releases.Source) {
				s.Skills = []releases.SkillRef{named("sv-b", "billing"), {VersionID: "sv-c", Content: "c", Metadata: map[string]any{"name": 7}}, named("sv-a", "triage")}
			},
			want: "it holds fields this runtime cannot read: skill version sv-c (metadata.name)",
		},
		"a parameter other than temperature": {
			edit: func(s *releases.Source) { s.Model.Parameters = map[string]any{"seed": 7} },
			want: `model parameters ["seed"] are not supported by a react step`,
		},
		"an unusable model address": {
			edit: func(s *releases.Source) { s.Model.AuthConfig = map[string]any{"baseURL": "not-an-address"} },
			want: "it has a model address that cannot be used",
		},
	} {
		src := reactSource()
		tc.edit(&src)
		_, err := releases.Compile(src)
		if !errors.Is(err, releases.ErrInvalidSource) {
			t.Errorf("%s: err = %v, want ErrInvalidSource", name, err)
			continue
		}
		if !strings.Contains(err.Error(), "the react strategy cannot run this release: "+tc.want) {
			t.Errorf("%s: message %q, want it to contain %q", name, err, tc.want)
		}
		if strings.Contains(err.Error(), "skills[") || strings.Contains(err.Error(), "tools[") {
			t.Errorf("%s: message names an index: %q", name, err)
		}
	}
}

// No refusal repeats what a skill or tool says, its name or its content, nor the address of the model.
func TestARefusedReactReleaseNeverQuotesItsContent(t *testing.T) {
	secret := "do-not-repeat-this"
	for name, edit := range map[string]func(*releases.Source){
		"a long name": func(s *releases.Source) {
			s.Skills = []releases.SkillRef{named("sv-1", secret+strings.Repeat("x", 64))}
		},
		"a long description": func(s *releases.Source) {
			s.Skills = []releases.SkillRef{{VersionID: "sv-1", Content: "c", Metadata: map[string]any{"name": "a", "description": secret + strings.Repeat("x", 512)}}}
		},
		"long content": func(s *releases.Source) {
			s.Skills = []releases.SkillRef{{VersionID: "sv-1", Content: secret + strings.Repeat("x", 32*1024), Metadata: map[string]any{"name": "a"}}}
		},
		"an unknown modality": func(s *releases.Source) {
			sk := named("sv-1", "a")
			sk.Modality = secret
			s.Skills = []releases.SkillRef{sk}
		},
		"a shared name": func(s *releases.Source) {
			s.Skills = []releases.SkillRef{named("sv-1", secret), named("sv-2", secret)}
		},
		"a permit": func(s *releases.Source) {
			sk := named("sv-1", "a")
			sk.Tools = []releases.SkillToolRef{{ToolID: "t1", Name: secret}}
			s.Skills = []releases.SkillRef{sk}
		},
		"an unreadable name": func(s *releases.Source) {
			s.Skills = []releases.SkillRef{{VersionID: "sv-1", Content: secret, Metadata: map[string]any{"name": []any{secret}}}}
		},
		"a tool without a server": func(s *releases.Source) {
			s.Tools = []releases.ToolRef{{VersionID: "tv-1", Definition: map[string]any{"name": secret, "description": secret}}}
		},
		"an address alias": func(s *releases.Source) {
			s.Model.AuthConfig = map[string]any{"endpoint": "https://" + secret + ".example.com"}
		},
	} {
		src := reactSource()
		edit(&src)
		_, err := releases.Compile(src)
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: err = %v, want a refusal that does not quote the release", name, err)
		}
	}
}

// AdmitReact reads the strategy from the artifact itself: an artifact that names none (schema 3 and earlier) is a goal
// release and is not checked; a react artifact that cannot be read is refused.
func TestAdmitReactReadsTheStrategyFromTheArtifact(t *testing.T) {
	if err := releases.AdmitReact([]byte(`{"model":{"provider":"openai","model":"m"},"skills":[{"versionId":"s"}]}`)); err != nil {
		t.Errorf("no strategy: %v", err)
	}
	err := releases.AdmitReact([]byte(`{"model":{"provider":"openai","model":"m"},"settings":{"strategy":"react"}}`))
	if !errors.Is(err, releaseadmit.ErrProviderNotSupported) {
		t.Errorf("react on openai: %v", err)
	}
	if err := releases.AdmitReact([]byte(`{`)); !errors.Is(err, releases.ErrInvalidSource) {
		t.Errorf("not JSON: %v", err)
	}
	err = releases.AdmitReact([]byte(`{"model":{"provider":"ollama","model":"m"},"settings":{"strategy":"react"},"skills":[{"versionId":"s9","metadata":{}}]}`))
	if !errors.Is(err, releaseadmit.ErrReactRule) || !strings.Contains(err.Error(), "skill version s9 has no name") {
		t.Errorf("nameless skill: %v", err)
	}
	err = releases.AdmitReact([]byte(`{"model":{"provider":"ollama","model":"m"},"settings":{"strategy":"react"},"skills":[{"metadata":{"name":"a"}}]}`))
	if !errors.Is(err, releaseadmit.ErrReactRule) || !strings.Contains(err.Error(), "skill version number 1 (in the order of the artifact) has no versionId") {
		t.Errorf("a skill without a version id: %v", err)
	}
}
