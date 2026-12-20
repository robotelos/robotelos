// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// runStdin runs the CLI with the given standard input.
func (e *cliEnv) runStdin(stdin string, args ...string) (stdout string, err error) {
	var out, errOut bytes.Buffer
	err = runWithInput(context.Background(), args, strings.NewReader(stdin), &out, &errOut, e.getenv, e.deps)
	return out.String(), err
}

// getOut runs get with the account and returns what it printed.
func getOut(t *testing.T, e *cliEnv, args ...string) string {
	t.Helper()
	out, _, err := e.run(append([]string{"get"}, append(args, "--account", "a1")...)...)
	if err != nil {
		t.Fatalf("get %v: %v", args, err)
	}
	return out
}

// applyStdin applies a document read from standard input.
func applyStdin(t *testing.T, e *cliEnv, doc string) (string, error) {
	t.Helper()
	out, err := e.runStdin(doc, "apply", "-f", "-", "--account", "a1")
	return out, err
}

// ---- Prompt ----------------------------------------------------------------------------------------------

const fullPromptFile = `apiVersion: robotelos.io/v1
kind: Prompt
metadata:
  name: greeter
  scope: personal
spec:
  description: says hi
  type: chat
  content: |
    Hi {{who}}
    second line
  args:
    - name: who
      required: true
  messages:
    - {role: user, content: "hello"}
  features:
    contextDependent: true
  outputMode: object
  outputSchema:
    type: object
    properties:
      reply: {type: string}
  outputExamples:
    - {reply: hi}
  outputStrict: false
`

const minimalPromptFile = `apiVersion: robotelos.io/v1
kind: Prompt
metadata:
  name: greeter
spec:
  content: Hi
`

func TestGetPromptListsEveryPage(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.pageSize = 2
	for _, n := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
		store.seed(n, "team", "x")
	}
	out := getOut(t, e, "prompt")
	for _, n := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
		if !strings.Contains(out, n) {
			t.Errorf("the table misses %s:\n%s", n, out)
		}
	}
	if !strings.HasPrefix(out, "NAME") {
		t.Errorf("no table header:\n%s", out)
	}
	if plural := getOut(t, e, "prompts"); plural != out {
		t.Errorf("prompts and prompt differ:\n%s\n%s", plural, out)
	}
}

func TestGetPromptYAMLRoundTripsAsUnchanged(t *testing.T) {
	for name, file := range map[string]string{"minimal": minimalPromptFile, "full": fullPromptFile} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			store := newStorePrompts(t, e)
			if _, err := applyPrompt(t, e, file); err != nil {
				t.Fatal(err)
			}
			before := store.greeterAny()
			out := getOut(t, e, "prompt", "greeter", "-o", "yaml")
			for _, want := range []string{"apiVersion: robotelos.io/v1", "kind: Prompt", "name: greeter", "status:", "version: 1", "outputStrict:"} {
				if !strings.Contains(out, want) {
					t.Errorf("yaml lacks %q:\n%s", want, out)
				}
			}
			if strings.Contains(out, "generation") {
				t.Errorf("yaml carries a generation:\n%s", out)
			}
			got, err := applyStdin(t, e, out)
			if err != nil {
				t.Fatalf("apply of the yaml: %v\n%s", err, out)
			}
			if strings.TrimSpace(got) != "prompt/greeter unchanged version 1" {
				t.Errorf("apply = %q\n%s", got, out)
			}
			if after := store.greeterAny(); !proto.Equal(before, after) {
				t.Errorf("the prompt moved: %v -> %v", before, after)
			}
		})
	}
}

func (s *storePrompts) greeterAny() *controlplanev1.Prompt {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.prompts {
		if p.GetName() == "greeter" {
			return proto.Clone(p).(*controlplanev1.Prompt)
		}
	}
	return nil
}

func TestGetPromptWritesAStoredFalseOutputStrict(t *testing.T) {
	e := newCLIEnv(t)
	newStorePrompts(t, e)
	if _, err := applyPrompt(t, e, fullPromptFile); err != nil {
		t.Fatal(err)
	}
	out := getOut(t, e, "prompt", "greeter", "-o", "yaml")
	if !strings.Contains(out, "outputStrict: false") {
		t.Errorf("the stored false is not written:\n%s", out)
	}
	if !strings.Contains(out, "scope: personal") {
		t.Errorf("the scope is not written:\n%s", out)
	}
}

func TestGetPromptAmbiguousScopeNeedsTheFlag(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.seed("greeter", "team", "team text")
	store.seed("greeter", "personal", "personal text")
	_, _, err := e.run("get", "prompt", "greeter", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "--scope") || strings.Contains(err.Error(), "metadata.scope") {
		t.Fatalf("error = %v, want one that names --scope", err)
	}
	out := getOut(t, e, "prompt", "greeter", "--scope", "personal", "-o", "yaml")
	if !strings.Contains(out, "personal text") || strings.Contains(out, "team text") {
		t.Errorf("--scope personal printed:\n%s", out)
	}
}

func TestGetNameIsExactAndMissingIsAnError(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.seed("support", "team", "x")
	out, _, err := e.run("get", "prompt", "sup", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "not found") || strings.Contains(out, "support") {
		t.Errorf("get prompt sup: out=%q err=%v, want not found and no other resource", out, err)
	}
	if _, _, err := e.run("get", "prompt", "nope", "--account", "a1"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v, want a not-found message", err)
	}
}

func TestGetScopeIsRefusedForOtherKinds(t *testing.T) {
	e := newCLIEnv(t)
	for _, kind := range []string{"model", "mcp-server", "agents", "environments"} {
		_, _, err := e.run("get", kind, "--scope", "team", "--account", "a1")
		if err == nil || !strings.Contains(err.Error(), "--scope") {
			t.Errorf("get %s --scope: err = %v, want a refusal that names --scope", kind, err)
		}
	}
	if _, _, err := e.run("get", "prompt", "--scope", "everyone", "--account", "a1"); err == nil || !strings.Contains(err.Error(), "team or personal") {
		t.Errorf("a bad scope: err = %v", err)
	}
}

func TestGetYAMLAndNameStayRefusedForOtherKinds(t *testing.T) {
	e := newCLIEnv(t)
	for _, kind := range [][]string{{"environments"}, {"fleets"}, {"draft", "support"}, {"releases", "support"}} {
		for _, format := range []string{"yaml", "name"} {
			_, _, err := e.run(append(append([]string{"get"}, kind...), "-o", format, "--account", "a1")...)
			if err == nil || !strings.Contains(err.Error(), "unknown output format") {
				t.Errorf("get %v -o %s: err = %v", kind, format, err)
			}
		}
	}
}

func TestGetUnknownKindListsTheNewKinds(t *testing.T) {
	e := newCLIEnv(t)
	_, _, err := e.run("get", "bogus", "--account", "a1")
	if err == nil {
		t.Fatal("want an error")
	}
	for _, k := range []string{"prompt", "prompts", "model", "models", "skill", "skills", "mcp-server", "mcp-servers"} {
		if !strings.Contains(err.Error(), k) {
			t.Errorf("the error does not list %s: %v", k, err)
		}
	}
}

func TestGetPromptListYAMLWritesOneDocumentPerPromptAndNameLines(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.seed("alpha", "team", "A")
	store.seed("bravo", "team", "B")
	out := getOut(t, e, "prompts", "-o", "yaml")
	if strings.Count(out, "kind: Prompt") != 2 || strings.Count(out, "\n---\n") != 1 || strings.HasPrefix(out, "---") {
		t.Errorf("want two documents separated by one ---:\n%s", out)
	}
	if docs, err := splitDocuments("out", []byte(out)); err != nil || len(docs) != 2 {
		t.Errorf("apply cannot read the list: %v %v", docs, err)
	}
	names := getOut(t, e, "prompt", "-o", "name")
	if names != "prompt/alpha\nprompt/bravo\n" {
		t.Errorf("names = %q", names)
	}
	if one := getOut(t, e, "prompt", "alpha", "-o", "name"); one != "prompt/alpha\n" {
		t.Errorf("one = %q", one)
	}
}

func TestGetPromptJSONAndText(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.seed("alpha", "team", "A")
	one := getOut(t, e, "prompt", "alpha", "-o", "json")
	if !strings.Contains(one, `"alpha"`) || strings.HasPrefix(strings.TrimSpace(one), "[") {
		t.Errorf("one json:\n%s", one)
	}
	list := getOut(t, e, "prompt", "-o", "json")
	if !strings.HasPrefix(strings.TrimSpace(list), "[") {
		t.Errorf("list json:\n%s", list)
	}
	text := getOut(t, e, "prompt", "alpha")
	if !strings.Contains(text, "alpha") || !strings.Contains(text, "team") {
		t.Errorf("one text:\n%s", text)
	}
}

// ---- apply: status and stdin -------------------------------------------------------------------------------

func TestApplyIgnoresATopLevelStatusOfTheFourKinds(t *testing.T) {
	e := newCLIEnv(t)
	newStorePrompts(t, e)
	withStatus := minimalPromptFile + "status:\n  version: 7\n  updatedAt: whenever\n"
	out, err := applyPrompt(t, e, withStatus)
	if err != nil || !strings.Contains(out, "prompt/greeter created") {
		t.Errorf("prompt: out=%q err=%v", out, err)
	}
	newStoreModels(t, e)
	if out, err := applyModel(t, e, modelFile+"status:\n  version: 3\n  archived: false\n"); err != nil || !strings.Contains(out, "created") {
		t.Errorf("model: out=%q err=%v", out, err)
	}
	e2, _, _ := skillEnv(t)
	if out, err := applySkill(t, e2, minimalSkillFile+"status:\n  version: 3\n"); err != nil || !strings.Contains(out, "created") {
		t.Errorf("skill: out=%q err=%v", out, err)
	}
	e3, _ := mcpApplyEnv(t)
	if out, err := applyMcp(t, e3, mcpFile+"status:\n  version: 3\n"); err != nil || !strings.Contains(out, "created") {
		t.Errorf("mcp: out=%q err=%v", out, err)
	}
}

func TestApplyStillRefusesMisspeltKeysBesideStatus(t *testing.T) {
	e := newCLIEnv(t)
	newStorePrompts(t, e)
	for name, doc := range map[string]string{
		"spec":      strings.Replace(minimalPromptFile, "  content: Hi\n", "  content: Hi\n  contnt: x\n", 1) + "status:\n  version: 1\n",
		"metadata":  strings.Replace(minimalPromptFile, "  name: greeter\n", "  name: greeter\n  nme: x\n", 1) + "status:\n  version: 1\n",
		"top level": minimalPromptFile + "statuss:\n  version: 1\n",
	} {
		if _, err := applyPrompt(t, e, doc); err == nil || !strings.Contains(err.Error(), "field") {
			t.Errorf("%s: err = %v, want a refusal of the unknown field", name, err)
		}
	}
}

func TestApplyReadsStandardInputForDash(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	out, err := applyStdin(t, e, minimalPromptFile)
	if err != nil || !strings.Contains(out, "prompt/greeter created version 1") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if len(store.creates) != 1 {
		t.Errorf("creates = %d", len(store.creates))
	}
	if _, err := e.runStdin("", "apply", "-f", "-", "--account", "a1"); err == nil || !strings.Contains(err.Error(), "no resources") {
		t.Errorf("empty stdin: err = %v", err)
	}
}

// ---- Model -------------------------------------------------------------------------------------------------

const fullModelFile = modelFile + `  authConfig:
    baseURL: https://x.test
  contextWindow: 1000
  maxOutputTokens: 200
  labels:
    team: a
  capabilities: [vision, streaming]
`

func TestGetModelYAMLHasTheApplyKeysAndAuthConfig(t *testing.T) {
	e := newCLIEnv(t)
	newStoreModels(t, e)
	if _, err := applyModel(t, e, fullModelFile); err != nil {
		t.Fatal(err)
	}
	out := getOut(t, e, "model", "gpt", "-o", "yaml")
	for _, want := range []string{
		"apiVersion: robotelos.io/v1", "kind: Model", "name: gpt", "type: chat", "provider: openai", "providerModelId: gpt-4.1",
		"authStrategy: api_key", "authConfig:", "baseURL: https://x.test", "contextWindow: 1000", "maxOutputTokens: 200", "team: a", "status:", "archived: false", "version: 1", "updatedAt:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("yaml lacks %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{"generation", "secret"} {
		if strings.Contains(out, bad) {
			t.Errorf("yaml has %q:\n%s", bad, out)
		}
	}
}

func TestGetModelYAMLRoundTripsAsUnchanged(t *testing.T) {
	for name, file := range map[string]string{"minimal": modelFile, "full": fullModelFile} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			store := newStoreModels(t, e)
			if _, err := applyModel(t, e, file); err != nil {
				t.Fatal(err)
			}
			before := store.named("gpt")
			out := getOut(t, e, "model", "gpt", "-o", "yaml")
			got, err := applyStdin(t, e, out)
			if err != nil {
				t.Fatalf("apply of the yaml: %v\n%s", err, out)
			}
			if strings.TrimSpace(got) != "model/gpt unchanged version 1" {
				t.Errorf("apply = %q\n%s", got, out)
			}
			if after := store.named("gpt"); !proto.Equal(before, after) {
				t.Errorf("the model moved: %v -> %v", before, after)
			}
		})
	}
}

func TestGetModelJSONClearsAuthConfigAndSecretRefOnEveryRow(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	secret := func(m *controlplanev1.Model) {
		m.SecretRef = "secret://models/very-secret"
		m.HasCredential = true
		m.AuthConfig, _ = structpb.NewStruct(map[string]any{"baseURL": "https://x.test"})
	}
	store.seed("gpt", secret)
	store.seed("other", secret)
	for _, args := range [][]string{{"model", "gpt", "-o", "json"}, {"models", "-o", "json"}, {"model", "-o", "json"}} {
		out := getOut(t, e, args...)
		if strings.Contains(out, "x.test") || strings.Contains(out, "very-secret") {
			t.Errorf("get %v -o json leaks:\n%s", args, out)
		}
	}
	for _, args := range [][]string{{"model", "gpt", "-o", "yaml"}, {"models"}, {"model", "gpt"}, {"models", "-o", "name"}} {
		out := getOut(t, e, args...)
		if strings.Contains(out, "very-secret") || strings.Contains(out, "secret://") {
			t.Errorf("get %v leaks the secret reference:\n%s", args, out)
		}
	}
	if yaml := getOut(t, e, "model", "gpt", "-o", "yaml"); !strings.Contains(yaml, "baseURL: https://x.test") {
		t.Errorf("the yaml lacks authConfig:\n%s", yaml)
	}
}

func TestGetModelsIncludesArchivedAndShowsIt(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	store.seed("live")
	store.seed("old", func(m *controlplanev1.Model) { m.IsActive = false })
	list := getOut(t, e, "models")
	if !strings.Contains(list, "old") || !strings.Contains(list, "archived") || !strings.Contains(list, "live") {
		t.Errorf("list:\n%s", list)
	}
	one := getOut(t, e, "model", "old", "-o", "yaml")
	if !strings.Contains(one, "archived: true") {
		t.Errorf("yaml:\n%s", one)
	}
	if names := getOut(t, e, "model", "-o", "name"); names != "model/live\nmodel/old\n" {
		t.Errorf("names = %q", names)
	}
}

func TestGetModelNameIsExact(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	store.seed("gpt-4")
	if _, _, err := e.run("get", "model", "gpt", "--account", "a1"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v", err)
	}
}

// ---- Skill -------------------------------------------------------------------------------------------------

func TestGetSkillYAMLRoundTripsAsUnchanged(t *testing.T) {
	for name, file := range map[string]string{"minimal": minimalSkillFile, "full": skillFile} {
		t.Run(name, func(t *testing.T) {
			e, store, _ := skillEnv(t)
			if _, err := applySkill(t, e, file); err != nil {
				t.Fatal(err)
			}
			before := store.named("refund-policy", "team")
			out := getOut(t, e, "skill", "refund-policy", "-o", "yaml")
			if name == "full" && !strings.Contains(out, "server: weather") {
				t.Errorf("tools are not written by name:\n%s", out)
			}
			if strings.Contains(out, "t1") {
				t.Errorf("a tool id is written:\n%s", out)
			}
			got, err := applyStdin(t, e, out)
			if err != nil {
				t.Fatalf("apply of the yaml: %v\n%s", err, out)
			}
			if strings.TrimSpace(got) != "skill/refund-policy unchanged version 1" {
				t.Errorf("apply = %q\n%s", got, out)
			}
			if after := store.named("refund-policy", "team"); !proto.Equal(before, after) {
				t.Errorf("the skill moved: %v -> %v", before, after)
			}
		})
	}
}

func TestGetSkillWritesEveryStoredToolEvenOfAnArchivedServer(t *testing.T) {
	e, store, mcp := skillEnv(t)
	mcp.server("sv2", "legacy", true)
	mcp.tool("t3", "legacy", "old-tool", true)
	store.seed("refund-policy", "team", "Explain", "t1", "t3")
	out := getOut(t, e, "skill", "refund-policy", "-o", "yaml")
	if !strings.Contains(out, "server: legacy") || !strings.Contains(out, "tool: old-tool") || !strings.Contains(out, "tool: forecast") {
		t.Errorf("tools:\n%s", out)
	}
	if strings.Index(out, "forecast") > strings.Index(out, "old-tool") {
		t.Errorf("the tools are not in stored order:\n%s", out)
	}
}

func TestGetSkillFailsNamingAToolThatCannotBeResolved(t *testing.T) {
	e, store, _ := skillEnv(t)
	store.seed("refund-policy", "team", "Explain", "t1", "t-gone")
	_, _, err := e.run("get", "skill", "refund-policy", "-o", "yaml", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "t-gone") {
		t.Fatalf("err = %v, want one that names t-gone", err)
	}
	// text and json do not resolve tools
	if _, _, err := e.run("get", "skill", "refund-policy", "--account", "a1"); err != nil {
		t.Errorf("text: %v", err)
	}
}

func TestGetSkillOtherFailureOfToolLookupIsWrapped(t *testing.T) {
	e, store, mcp := skillEnv(t)
	store.seed("refund-policy", "team", "Explain", "t1")
	mcp.fail = map[string]error{"GetMcpTool": status.Error(codes.Unavailable, "down")}
	_, _, err := e.run("get", "skill", "refund-policy", "-o", "yaml", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "allowed tool t1") || !strings.Contains(err.Error(), "code = Unavailable") {
		t.Errorf("err = %v", err)
	}
}

func TestGetSkillAmbiguousScopeNeedsTheFlag(t *testing.T) {
	e, store, _ := skillEnv(t)
	store.seed("refund-policy", "team", "T")
	store.seed("refund-policy", "personal", "P")
	_, _, err := e.run("get", "skill", "refund-policy", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "set --scope") {
		t.Fatalf("err = %v", err)
	}
	out := getOut(t, e, "skills", "refund-policy", "--scope", "team", "-o", "yaml")
	if !strings.Contains(out, "scope: team") || strings.Contains(out, "scope: personal") {
		t.Errorf("out:\n%s", out)
	}
}

// ---- McpServer ---------------------------------------------------------------------------------------------

func TestGetMcpServerYAMLRoundTripsAsUnchanged(t *testing.T) {
	minimal := "apiVersion: robotelos.io/v1\nkind: McpServer\nmetadata:\n  name: weather\nspec:\n  bindings:\n    - {environment: dev, url: \"https://dev.example.test/mcp\"}\n"
	for name, file := range map[string]string{"minimal": minimal, "full": mcpFileWith("dev", "prod", "all")} {
		t.Run(name, func(t *testing.T) {
			e, store := mcpApplyEnv(t)
			if _, err := applyMcp(t, e, file); err != nil {
				t.Fatal(err)
			}
			before, beforeBindings := store.server(), store.bindingsOf()
			out := getOut(t, e, "mcp-server", "weather", "-o", "yaml")
			if !strings.Contains(out, "environment: dev") || !strings.Contains(out, "url: https://dev.example.test/mcp") {
				t.Errorf("bindings:\n%s", out)
			}
			got, err := applyStdin(t, e, out)
			if err != nil {
				t.Fatalf("apply of the yaml: %v\n%s", err, out)
			}
			if !strings.HasPrefix(got, "mcp-server/weather unchanged version 1") || store.writes() != map[string]int{"minimal": 1, "full": 3}[name] {
				t.Errorf("apply = %q, writes = %d\n%s", got, store.writes(), out)
			}
			if after := store.server(); !proto.Equal(before, after) {
				t.Errorf("the server moved: %v -> %v", before, after)
			}
			for env, b := range store.bindingsOf() {
				if !proto.Equal(b, beforeBindings[env]) {
					t.Errorf("binding %s moved", env)
				}
			}
		})
	}
}

func TestGetMcpServerNeverPrintsASecretReference(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev", "prod")
	for _, args := range [][]string{{"mcp-server", "weather", "-o", "yaml"}, {"mcp-servers", "-o", "yaml"}, {"mcp-server", "weather", "-o", "json"}, {"mcp-server", "weather"}, {"mcp-servers"}} {
		out := getOut(t, e, args...)
		low := strings.ToLower(out)
		if strings.Contains(low, "secret") || strings.Contains(out, "mcp-bindings") {
			t.Errorf("get %v prints a secret reference:\n%s", args, out)
		}
	}
}

func TestGetMcpServerFindsAnArchivedServer(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", true, "dev")
	out := getOut(t, e, "mcp-server", "weather", "-o", "yaml")
	if !strings.Contains(out, "archived: true") {
		t.Errorf("out:\n%s", out)
	}
	if list := getOut(t, e, "mcp-servers"); !strings.Contains(list, "weather") || !strings.Contains(list, "archived") {
		t.Errorf("list:\n%s", list)
	}
	if names := getOut(t, e, "mcp-servers", "-o", "name"); names != "mcp-server/weather\n" {
		t.Errorf("names = %q", names)
	}
	for _, include := range store.includes {
		if !include {
			t.Errorf("a list left out archived servers: %v", store.includes)
		}
	}
}

func TestGetMcpServerNameIsExact(t *testing.T) {
	e, store := mcpApplyEnv(t)
	store.seed("weather", false, "dev")
	if _, _, err := e.run("get", "mcp-server", "weath", "--account", "a1"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v", err)
	}
}

func TestGetErrorsKeepTheirCause(t *testing.T) {
	e := newCLIEnv(t)
	store := newStorePrompts(t, e)
	store.fail = map[string]error{"ListPrompts": status.Error(codes.Unavailable, "down")}
	_, _, err := e.run("get", "prompts", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), "list prompts") || !strings.Contains(err.Error(), "code = Unavailable") {
		t.Errorf("err = %v, want the operation and the server status", err)
	}
}
