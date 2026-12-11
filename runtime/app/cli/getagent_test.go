// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"errors"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

const (
	agentModelID   = "00000000-0000-0000-0000-0000000000f1"
	agentPromptID  = "00000000-0000-0000-0000-0000000000f2"
	agentPersonaID = "00000000-0000-0000-0000-0000000000f3"
	agentSkillID   = "00000000-0000-0000-0000-0000000000f4"
	agentSubID     = "00000000-0000-0000-0000-0000000000f5"
	agentServerID  = "00000000-0000-0000-0000-0000000000f6"
	agentServerVer = "00000000-0000-0000-0000-0000000000f7"
)

func mustStruct(t *testing.T, m map[string]any) *structpb.Struct {
	t.Helper()
	s, err := structpb.NewStruct(m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// fullAgentSpec sets every key an Agent file has, with a temperature that is set to 0.
func fullAgentSpec(t *testing.T) *controlplanev1.AgentSpec {
	t.Helper()
	return &controlplanev1.AgentSpec{
		ModelVersionId: agentModelID, PromptVersionId: agentPromptID, PersonalityVersionId: agentPersonaID,
		Temperature: new(float64(0)), MaxSteps: new(int32(5)), MaxOutputTokens: new(int32(300)), ExecutionType: "standard",
		Strategy:        new(controlplanev1.AgentStrategy_AGENT_STRATEGY_REACT),
		SkillVersionIds: []string{agentSkillID}, SubAgentReleaseIds: []string{agentSubID},
		McpServers:      []*controlplanev1.McpServerPin{{ServerId: agentServerID, ServerVersionId: agentServerVer, Tools: []string{"echo"}}},
		InterruptOn:     mustStruct(t, map[string]any{"tools": true}),
		RuntimeBehavior: mustStruct(t, map[string]any{"mode": "fast"}),
		VoiceSettings:   mustStruct(t, map[string]any{"voice": "alloy"}),
	}
}

// docKeys decodes one printed document and returns it with the sorted keys of its spec.
func docKeys(t *testing.T, out string) (map[string]any, []string) {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("the output is no yaml: %v\n%s", err, out)
	}
	spec, _ := doc["spec"].(map[string]any)
	keys := make([]string, 0, len(spec))
	for k := range spec {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return doc, keys
}

func TestGetAgentYAMLWritesTheDraftAsAnAgentFileWithIDs(t *testing.T) {
	e := newCLIEnv(t)
	e.agents.storedSpec = fullAgentSpec(t)
	e.agents.storedSpec.McpServers[0].ServerName = "mock"
	out := getOut(t, e, "agent", "support", "-o", "yaml")
	doc, keys := docKeys(t, out)
	want := []string{"executionType", "interruptOn", "maxOutputTokens", "maxSteps", "model", "personality", "prompt", "runtimeBehavior", "servers", "skills", "strategy", "subAgents", "temperature", "voiceSettings"}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Errorf("spec keys = %v, want %v\n%s", keys, want, out)
	}
	if doc["apiVersion"] != apiVersion || doc["kind"] != "Agent" {
		t.Errorf("head = %v %v", doc["apiVersion"], doc["kind"])
	}
	meta, _ := doc["metadata"].(map[string]any)
	if meta["name"] != "support" || meta["description"] != "first line" || meta["category"] != "ops" || meta["scope"] != "team" {
		t.Errorf("metadata = %v", meta)
	}
	for _, line := range []string{
		"  model: " + agentModelID, "  prompt: " + agentPromptID, "  personality: " + agentPersonaID, "    - " + agentSkillID, "    - " + agentSubID,
		"    - server: " + agentServerID + "\n      version: " + agentServerVer + "\n      tools:\n        - echo",
		"  temperature: 0\n", "  maxSteps: 5", "  maxOutputTokens: 300", "  strategy: react", "    voice: alloy",
		"status:\n  revision: 3\n",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("the file misses %q:\n%s", line, out)
		}
	}
}

func TestGetAgentYAMLLeavesUnsetValuesOut(t *testing.T) {
	e := newCLIEnv(t)
	e.agents.storedSpec = &controlplanev1.AgentSpec{
		ModelVersionId: agentModelID, InterruptOn: &structpb.Struct{}, RuntimeBehavior: &structpb.Struct{}, VoiceSettings: &structpb.Struct{},
	}
	out := getOut(t, e, "agent", "support", "-o", "yaml")
	if _, keys := docKeys(t, out); strings.Join(keys, ",") != "model" {
		t.Errorf("spec keys = %v, want only model:\n%s", keys, out)
	}
	if strings.Contains(out, "{}") || strings.Contains(out, ": 0\n") {
		t.Errorf("an unset value is written:\n%s", out)
	}
}

func TestGetAgentYAMLAppliesUnchanged(t *testing.T) {
	for name, spec := range map[string]func(*testing.T) *controlplanev1.AgentSpec{
		"minimal": func(*testing.T) *controlplanev1.AgentSpec {
			return &controlplanev1.AgentSpec{ModelVersionId: agentModelID}
		},
		"full": fullAgentSpec,
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			e.agents.storedSpec = spec(t)
			out := getOut(t, e, "agent", "support", "-o", "yaml")
			applied, err := applyStdin(t, e, out)
			if err != nil || !strings.Contains(applied, "agent/support unchanged (draft revision 3)") {
				t.Fatalf("apply of the printed file: %v %q\n%s", err, applied, out)
			}
			if sent := e.agents.draft.GetSpec(); !proto.Equal(sent, e.agents.storedSpec) {
				t.Errorf("the spec sent = %v\nwant %v", sent, e.agents.storedSpec)
			}
			if e.agents.update != nil {
				t.Errorf("the record was updated: %v", e.agents.update)
			}
		})
	}
}

func TestGetAgentRefusesStoredGuardrails(t *testing.T) {
	for field, spec := range map[string]*controlplanev1.AgentSpec{
		"guardrails_input":  {ModelVersionId: agentModelID, GuardrailsInput: []*structpb.Value{structpb.NewStringValue("pii")}},
		"guardrails_output": {ModelVersionId: agentModelID, GuardrailsOutput: []*structpb.Value{structpb.NewStringValue("tone")}},
	} {
		e := newCLIEnv(t)
		e.agents.storedSpec = spec
		for _, kind := range []string{"agent", "agents"} {
			args := []string{"get", kind}
			if kind == "agent" {
				args = append(args, "support")
			}
			out, _, err := e.run(append(args, "-o", "yaml", "--account", "a1")...)
			if err == nil || !strings.Contains(err.Error(), field) || !strings.Contains(err.Error(), `"support"`) || out != "" {
				t.Errorf("get %s with %s: out=%q err=%v, want a refusal naming the field and the agent", kind, field, out, err)
			}
		}
	}
}

func TestGetAgentsYAMLWritesOneDocumentPerAgentAndNameLines(t *testing.T) {
	e := newCLIEnv(t)
	e.agents.others = []*controlplanev1.Agent{{Id: "00000000-0000-0000-0000-0000000000a2", Name: "billing", Scope: "personal"}}
	out := getOut(t, e, "agents", "-o", "yaml")
	if strings.Count(out, "kind: Agent") != 2 || strings.Count(out, "\n---\n") != 1 || strings.HasPrefix(out, "---") {
		t.Errorf("want two documents separated by one ---:\n%s", out)
	}
	if !strings.Contains(out, "name: support") || !strings.Contains(out, "name: billing") || !strings.Contains(out, "scope: personal") {
		t.Errorf("the documents miss an agent:\n%s", out)
	}
	if docs, err := splitDocuments("out", []byte(out)); err != nil || len(docs) != 2 {
		t.Errorf("apply cannot read the list: %v %v", docs, err)
	}
	if names := getOut(t, e, "agents", "-o", "name"); names != "agent/support\nagent/billing\n" {
		t.Errorf("names = %q", names)
	}
	if one := getOut(t, e, "agent", "support", "-o", "name"); one != "agent/support\n" {
		t.Errorf("one = %q", one)
	}
}

func TestApplyAgentIgnoresAStatusAndRefusesMisspeltKeys(t *testing.T) {
	e := newCLIEnv(t)
	e.agents.storedSpec = &controlplanev1.AgentSpec{ModelVersionId: agentModelID}
	const head = "apiVersion: robotelos.io/v1\nkind: Agent\nmetadata:\n  name: support\n  description: first line\n  category: ops\nspec:\n  model: " + agentModelID + "\n"
	if out, err := applyStdin(t, e, head+"status:\n  revision: 9\n  changedSinceRelease: true\n"); err != nil || !strings.Contains(out, "unchanged") {
		t.Errorf("status: out=%q err=%v", out, err)
	}
	for name, doc := range map[string]string{
		"spec":      head + "  mdl: x\nstatus:\n  revision: 1\n",
		"metadata":  strings.Replace(head, "  name: support\n", "  name: support\n  nme: x\n", 1),
		"top level": head + "statuss:\n  revision: 1\n",
	} {
		if _, err := applyStdin(t, e, doc); err == nil || !strings.Contains(err.Error(), "field") {
			t.Errorf("%s: err = %v, want a refusal of the unknown field", name, err)
		}
	}
}

func TestGetAgentTextAndJSONStayAsTheyWere(t *testing.T) {
	e := newCLIEnv(t)
	if out := getOut(t, e, "agent", "support"); !strings.Contains(out, agentID+"  support  current release: -") {
		t.Errorf("text = %q", out)
	}
	if out := getOut(t, e, "agent", "support", "-o", "json"); !strings.Contains(out, `"support"`) || strings.Contains(out, "apiVersion") {
		t.Errorf("json = %q", out)
	}
}

func TestWriteYAMLDocsNamesTheResourceThatFailsToEncode(t *testing.T) {
	var buf strings.Builder
	var bad any = failingDoc{}
	err := writeYAMLDocs(&buf, []string{"ok", "greeter"}, []any{map[string]any{"a": 1}, bad})
	if err == nil || !strings.Contains(err.Error(), `"greeter"`) || buf.Len() != 0 {
		t.Errorf("err = %v, out = %q; want the name of the resource and nothing written", err, buf.String())
	}
	if err := writeYAMLDocs(&buf, nil, []any{bad}); err == nil || !strings.Contains(err.Error(), "document 1") {
		t.Errorf("without a name: err = %v, want the document number", err)
	}
}

// failingDoc fails to encode, as a document with a value yaml cannot write would.
type failingDoc struct{}

func (failingDoc) MarshalYAML() (any, error) { return nil, errors.New("cannot encode") }
