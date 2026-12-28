// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

const agentNamesHead = "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\n  description: first line\n  category: ops\nspec:\n"

// namesEnv holds the fakes an agent file with names is resolved against.
type namesEnv struct {
	e       *cliEnv
	models  *storeModels
	prompts *storePrompts
	skills  *storeSkills
}

func newNamesEnv(t *testing.T) *namesEnv {
	t.Helper()
	e := newCLIEnv(t)
	return &namesEnv{e: e, models: newStoreModels(t, e), prompts: newStorePrompts(t, e), skills: newStoreSkills(e)}
}

func (n *namesEnv) model(name, versionID string, change ...func(*controlplanev1.Model)) {
	m := n.models.seed(name, change...)
	m.VersionId = versionID
}

func (n *namesEnv) prompt(name, scope, promptType, versionID string) {
	p := n.prompts.seed(name, scope, "text")
	p.PromptType, p.VersionId = promptType, versionID
}

func (n *namesEnv) skill(name, scope, versionID string) {
	s := n.skills.seed(name, scope, "do it")
	s.VersionId = versionID
}

func (n *namesEnv) apply(t *testing.T, spec string) (string, error) {
	t.Helper()
	stdout, _, err := n.e.run("apply", "-f", writeFile(t, "agent.yaml", agentNamesHead+spec), "--account", "a1")
	return stdout, err
}

// wrote reports whether the agent fake saw a write.
func (n *namesEnv) wrote() bool {
	for _, c := range n.e.agents.snapshot() {
		if strings.HasPrefix(c, "UpdateAgentDraft:") || strings.HasPrefix(c, "CreateAgent:") || strings.HasPrefix(c, "UpdateAgent:") {
			return true
		}
	}
	return false
}

func TestApplyAgentResolvesNamesToTheCurrentVersions(t *testing.T) {
	n := newNamesEnv(t)
	n.model("smart", "mv-smart")
	n.prompt("greeter", "team", "chat", "pv-greeter")
	n.prompt("calm", "team", "personality", "pv-calm")
	n.skill("triage", "team", "sv-triage")
	n.e.agents.others = []*controlplanev1.Agent{{Id: "00000000-0000-0000-0000-0000000000b2", Name: "helper", CurrentReleaseId: "rel-helper"}}

	stdout, err := n.apply(t, "  model: smart\n  prompt: greeter\n  personality: calm\n  skills: [triage]\n  subAgents: [helper]\n")
	if err != nil {
		t.Fatal(err)
	}
	got := n.e.agents.draft.GetSpec()
	if got.GetModelVersionId() != "mv-smart" || got.GetPromptVersionId() != "pv-greeter" || got.GetPersonalityVersionId() != "pv-calm" ||
		strings.Join(got.GetSkillVersionIds(), ",") != "sv-triage" || strings.Join(got.GetSubAgentReleaseIds(), ",") != "rel-helper" {
		t.Errorf("spec sent = %v", got)
	}
	for _, want := range []string{
		"agent/support updated (draft revision 4)", "(model smart -> mv-smart)", "(prompt greeter -> pv-greeter)",
		"(personality calm -> pv-calm)", "(skill triage -> sv-triage)", "(sub-agent helper -> rel-helper)",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output %q lacks %q", stdout, want)
		}
	}
}

func TestApplyAgentPassesIDsThroughWithoutALookup(t *testing.T) {
	n := newNamesEnv(t)
	const id = "00000000-0000-0000-0000-0000000000c1"
	stdout, err := n.apply(t, "  model: "+id+"\n  prompt: "+id+"\n  personality: "+id+"\n  skills: ["+id+"]\n  subAgents: ["+id+"]\n")
	if err != nil {
		t.Fatal(err)
	}
	got := n.e.agents.draft.GetSpec()
	if got.GetModelVersionId() != id || got.GetPromptVersionId() != id || got.GetPersonalityVersionId() != id ||
		got.GetSkillVersionIds()[0] != id || got.GetSubAgentReleaseIds()[0] != id {
		t.Errorf("spec sent = %v, want the ids unchanged", got)
	}
	if calls := append(append(n.models.callLog(), n.prompts.callLog()...), n.skills.callLog()...); len(calls) != 0 {
		t.Errorf("lookups for ids: %v", calls)
	}
	if strings.Contains(stdout, "->") {
		t.Errorf("output %q names a resolution for an id", stdout)
	}
}

func TestApplyAgentRefusesBeforeAnyWrite(t *testing.T) {
	setup := func(n *namesEnv) {
		n.model("old", "mv-old", func(m *controlplanev1.Model) { m.IsActive = false })
		n.prompt("dup", "team", "chat", "pv-team")
		n.prompt("dup", "personal", "chat", "pv-personal")
		n.prompt("voice", "team", "personality", "pv-voice-a")
		n.prompt("voice", "personal", "personality", "pv-voice-b")
		n.prompt("plain", "team", "chat", "pv-plain")
		n.skill("twice", "team", "sv-team")
		n.skill("twice", "personal", "sv-personal")
		n.e.agents.others = []*controlplanev1.Agent{{Id: "00000000-0000-0000-0000-0000000000b3", Name: "norelease"}}
	}
	for name, c := range map[string]struct {
		spec string
		want []string
	}{
		"unknown model":              {"  model: nope\n", []string{"spec.model", `"nope"`}},
		"archived model":             {"  model: old\n", []string{"spec.model", `"old"`, "archived"}},
		"unknown prompt":             {"  prompt: nope\n", []string{"spec.prompt", `"nope"`}},
		"ambiguous prompt":           {"  prompt: dup\n", []string{"spec.prompt", `"dup"`, "team and personal", "version id"}},
		"unknown personality":        {"  personality: nope\n", []string{"spec.personality", `"nope"`}},
		"chat prompt as personality": {"  personality: plain\n", []string{"spec.personality", `"plain"`}},
		"ambiguous personality":      {"  personality: voice\n", []string{"spec.personality", `"voice"`, "team and personal", "version id"}},
		"unknown skill":              {"  skills: [ok, nope]\n", []string{"spec.skills[0]", `"ok"`}},
		"ambiguous skill":            {"  skills: [twice]\n", []string{"spec.skills[0]", `"twice"`, "team and personal", "version id"}},
		"unknown sub-agent":          {"  subAgents: [ghost]\n", []string{"spec.subAgents[0]", `"ghost"`}},
		"sub-agent no release":       {"  subAgents: [norelease]\n", []string{"spec.subAgents[0]", `"norelease"`, "release"}},
	} {
		t.Run(name, func(t *testing.T) {
			n := newNamesEnv(t)
			setup(n)
			_, err := n.apply(t, c.spec)
			if err == nil {
				t.Fatal("apply succeeded, want a refusal")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
			if n.wrote() {
				t.Errorf("agent calls = %v, want no write", n.e.agents.snapshot())
			}
		})
	}
}

func TestApplyAgentFindsAPromptAppliedEarlierInTheSameFile(t *testing.T) {
	n := newNamesEnv(t)
	doc := "apiVersion: robotelos.io/v1\nkind: Prompt\nmetadata:\n  name: fresh\nspec:\n  type: chat\n  content: hello\n---\n" + agentNamesHead + "  model: 00000000-0000-0000-0000-0000000000f1\n  prompt: fresh\n"
	stdout, _, err := n.e.run("apply", "-f", writeFile(t, "both.yaml", doc), "--account", "a1")
	if err != nil {
		t.Fatal(err)
	}
	if got := n.e.agents.draft.GetSpec().GetPromptVersionId(); got != "pv-p1" {
		t.Errorf("prompt version sent = %q, want the one the file just created", got)
	}
	if !strings.Contains(stdout, "(prompt fresh -> pv-p1)") {
		t.Errorf("output = %q", stdout)
	}
}
