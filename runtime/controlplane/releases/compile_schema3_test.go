// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releases_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/releases"
)

// The current schema carries what the web migration added to the resources an agent is built from: the output contract and the
// messages of a prompt, the modality, channels, examples, features and allowed tools of a skill, and the MCP server of
// every tool (its address, how it authenticates, and the reference of its credential, never the credential).

func schema3Source() releases.Source {
	return releases.Source{
		Agent: releases.AgentInfo{ID: "a1", Name: "support"},
		Spec:  releases.Spec{ExecutionType: "standard"},
		Model: releases.ModelRef{VersionID: "mv-1", Provider: "openai", Model: "gpt-4.1", AuthStrategy: "api_key", SecretRef: "secret://models/m1"},
		Prompt: &releases.PromptRef{
			VersionID: "pv-1", Content: "Hi", Type: "chat",
			Messages: []any{map[string]any{"role": "system", "content": "Hi"}},
			Output:   &releases.OutputContract{Mode: "enum", EnumValues: []string{"yes", "no"}, Strict: true},
		},
		Skills: []releases.SkillRef{{
			VersionID: "sv-1", Content: "Be kind", Modality: "voice", Channels: []string{"phone"}, Examples: []string{"x"},
			Features: map[string]any{"a": 1},
			Tools:    []releases.SkillToolRef{{ToolID: "t1", Name: "forecast", Server: "weather"}},
		}},
		Tools: []releases.ToolRef{{
			VersionID: "tv-1", Definition: map[string]any{"name": "forecast"},
			Server: &releases.ServerRef{
				ID: "s1", VersionID: "svv-1", Name: "weather", Transport: "sse", AuthType: "api_key",
				AuthConfig: map[string]any{"header": "X-Key"},
			},
		}},
	}
}

// The release as the compiler must write it, key by key and byte by byte: a change of the format is a change of this
// text, and so of the schema version.
const currentSchemaGolden = `{"agent":{"id":"a1","name":"support"},"apiVersion":"robotelos.io/v1","instructions":{"personality":null,` +
	`"prompt":{"content":"Hi","messages":[{"content":"Hi","role":"system"}],"output":{"enumValues":["yes","no"],"mode":"enum","strict":true},"type":"chat","versionId":"pv-1"}},` +
	`"kind":"AgentRelease","model":{"authStrategy":"api_key","model":"gpt-4.1","parameters":{},"provider":"openai","secretRef":"secret://models/m1","versionId":"mv-1"},` +
	`"schemaVersion":4,"settings":{"executionType":"standard","guardrails":{"input":[],"output":[]},"interruptOn":{},"runtimeBehavior":{},"strategy":"goal_task"},` +
	`"skills":[{"channels":["phone"],"content":"Be kind","examples":["x"],"features":{"a":1},"metadata":{},"modality":"voice",` +
	`"tools":[{"name":"forecast","server":"weather","toolId":"t1"}],"versionId":"sv-1"}],"subAgents":[],` +
	`"tools":[{"definition":{"name":"forecast"},"server":{"authConfig":{"header":"X-Key"},"authType":"api_key","forwardUserToken":false,"id":"s1","name":"weather",` +
	`"transport":"sse","versionId":"svv-1"},"versionId":"tv-1"}]}`

func TestACurrentReleaseIsWrittenExactlyAsTheFormatSays(t *testing.T) {
	a := mustCompile(t, schema3Source())
	if string(a.Bytes) != currentSchemaGolden {
		t.Fatalf("the release differs from the format:\n got: %s\nwant: %s", a.Bytes, currentSchemaGolden)
	}
	if a.SchemaVersion != 4 || releases.SchemaVersion != 4 {
		t.Fatalf("schema version = %d / %d, want 4", a.SchemaVersion, releases.SchemaVersion)
	}
	if again := mustCompile(t, schema3Source()); again.Digest != a.Digest {
		t.Fatal("the same source gave another digest")
	}
}

func TestAnExplicitStrategyIsPinnedInTheCurrentSchema(t *testing.T) {
	for _, strategy := range []string{"goal_task", "react"} {
		t.Run(strategy, func(t *testing.T) {
			src := schema3Source()
			src.Spec.Strategy = strategy
			if strategy == "react" {
				// A react release is published on Ollama only, and every skill of it has a name (AdmitReact).
				src.Model = releases.ModelRef{VersionID: "mv-1", Provider: "ollama", Model: "llama3", AuthStrategy: "none"}
				src.Skills[0].Metadata = map[string]any{"name": "kind"}
				// Every tool of a react release has an object input schema (task 29).
				src.Tools[0].Definition = map[string]any{"name": "forecast", "inputSchema": map[string]any{"type": "object"}}
			}
			a := mustCompile(t, src)
			var doc struct {
				SchemaVersion int `json:"schemaVersion"`
				Settings      struct {
					Strategy string `json:"strategy"`
				} `json:"settings"`
			}
			if err := json.Unmarshal(a.Bytes, &doc); err != nil {
				t.Fatal(err)
			}
			if doc.SchemaVersion != releases.SchemaVersion || a.SchemaVersion != releases.SchemaVersion {
				t.Fatalf("explicit strategy schema = %d / %d, want %d", doc.SchemaVersion, a.SchemaVersion, releases.SchemaVersion)
			}
			if doc.Settings.Strategy != strategy {
				t.Fatalf("strategy = %q, want %q", doc.Settings.Strategy, strategy)
			}
		})
	}
}

func TestAnOmittedStrategyIsResolvedToGoalTaskInTheRelease(t *testing.T) {
	a := mustCompile(t, schema3Source())
	var doc struct {
		SchemaVersion int `json:"schemaVersion"`
		Settings      struct {
			Strategy string `json:"strategy"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(a.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != releases.SchemaVersion || doc.Settings.Strategy != "goal_task" {
		t.Fatalf("release version/strategy = %d/%q, want %d/goal_task", doc.SchemaVersion, doc.Settings.Strategy, releases.SchemaVersion)
	}
}

func TestAReleaseRejectsUnknownAndConflictingStrategies(t *testing.T) {
	for name, change := range map[string]func(*releases.Source){
		"unknown strategy": func(s *releases.Source) { s.Spec.Strategy = "swarm" },
		"explicit strategy with the state_machine execution type": func(s *releases.Source) {
			s.Spec.ExecutionType = "state_machine"
			s.Spec.Strategy = "goal_task"
		},
	} {
		t.Run(name, func(t *testing.T) {
			src := schema3Source()
			change(&src)
			if _, err := releases.Compile(src); !errors.Is(err, releases.ErrInvalidSource) {
				t.Fatalf("Compile = %v, want ErrInvalidSource", err)
			}
		})
	}
}

// A state_machine agent chose no strategy: it keeps compiling, and runs as the Goal strategy as it always has.
func TestAStateMachineAgentWithoutAStrategyStillCompilesAsGoalTask(t *testing.T) {
	src := schema3Source()
	src.Spec.ExecutionType = "state_machine"
	a := mustCompile(t, src)
	var doc struct {
		Settings struct {
			ExecutionType string `json:"executionType"`
			Strategy      string `json:"strategy"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(a.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Settings.ExecutionType != "state_machine" || doc.Settings.Strategy != "goal_task" {
		t.Fatalf("settings = %+v, want state_machine pinned as goal_task", doc.Settings)
	}
}

func TestAPlainTextPromptAndASkillWithoutFeaturesStayAsCompactAsBefore(t *testing.T) {
	src := baseSource()
	a := mustCompile(t, src)
	var doc struct {
		Instructions struct {
			Prompt map[string]any `json:"prompt"`
		} `json:"instructions"`
		Skills []map[string]any `json:"skills"`
		Tools  []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(a.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"type", "args", "messages", "output"} {
		if _, ok := doc.Instructions.Prompt[key]; ok {
			t.Errorf("a prompt that states no %s carries one", key)
		}
	}
	for _, key := range []string{"modality", "channels", "examples", "features", "tools"} {
		if _, ok := doc.Skills[0][key]; ok {
			t.Errorf("a skill that states no %s carries one", key)
		}
	}
	if _, ok := doc.Tools[0]["server"]; ok {
		t.Error("a tool without a server carries one")
	}
}

func TestEveryNewFieldOfASchema3ReleaseChangesTheDigest(t *testing.T) {
	base := mustCompile(t, schema3Source()).Digest
	for name, change := range map[string]func(*releases.Source){
		"prompt type":            func(s *releases.Source) { s.Prompt.Type = "completion" },
		"prompt message":         func(s *releases.Source) { s.Prompt.Messages = []any{map[string]any{"role": "user", "content": "Hi"}} },
		"prompt argument":        func(s *releases.Source) { s.Prompt.Args = []any{map[string]any{"name": "city"}} },
		"output mode":            func(s *releases.Source) { s.Prompt.Output.Mode = "object" },
		"output enum value":      func(s *releases.Source) { s.Prompt.Output.EnumValues = []string{"yes", "maybe"} },
		"output strictness":      func(s *releases.Source) { s.Prompt.Output.Strict = false },
		"output schema":          func(s *releases.Source) { s.Prompt.Output.Schema = map[string]any{"type": "object"} },
		"output example":         func(s *releases.Source) { s.Prompt.Output.Examples = []any{"yes"} },
		"skill modality":         func(s *releases.Source) { s.Skills[0].Modality = "text" },
		"skill channel":          func(s *releases.Source) { s.Skills[0].Channels = []string{"web"} },
		"skill example":          func(s *releases.Source) { s.Skills[0].Examples = []string{"y"} },
		"skill feature":          func(s *releases.Source) { s.Skills[0].Features = map[string]any{"a": 2} },
		"skill allowed tool":     func(s *releases.Source) { s.Skills[0].Tools = nil },
		"tool server transport":  func(s *releases.Source) { s.Tools[0].Server.Transport = "streamable_http" },
		"tool server auth":       func(s *releases.Source) { s.Tools[0].Server.AuthConfig = map[string]any{"header": "X-Other"} },
		"tool server forwarding": func(s *releases.Source) { s.Tools[0].Server.ForwardUserToken = true },
		"tool server version":    func(s *releases.Source) { s.Tools[0].Server.VersionID = "svv-2" },
	} {
		src := schema3Source()
		change(&src)
		if got := mustCompile(t, src).Digest; got == base {
			t.Errorf("changing the %s did not change the digest", name)
		}
	}
}

func TestOrderOfTheAllowedToolsOfASkillDoesNotChangeTheDigest(t *testing.T) {
	a, b := schema3Source(), schema3Source()
	a.Skills[0].Tools = []releases.SkillToolRef{{ToolID: "t1", Name: "forecast", Server: "weather"}, {ToolID: "t2", Name: "alert", Server: "weather"}}
	b.Skills[0].Tools = []releases.SkillToolRef{{ToolID: "t2", Name: "alert", Server: "weather"}, {ToolID: "t1", Name: "forecast", Server: "weather"}}
	if mustCompile(t, a).Digest != mustCompile(t, b).Digest {
		t.Fatal("the order of the allowed tools changed the digest")
	}
}

func TestAServerOfAToolHoldsNeitherAnAddressNorACredential(t *testing.T) {
	for name, change := range map[string]func(*releases.Source){
		"a value in the settings of the auth":     func(s *releases.Source) { s.Tools[0].Server.AuthConfig = map[string]any{"password": "pw"} },
		"a token in the settings of the auth":     func(s *releases.Source) { s.Tools[0].Server.AuthConfig = map[string]any{"apiToken": "abc"} },
		"a credential in the features of a skill": func(s *releases.Source) { s.Skills[0].Features = map[string]any{"apiKey": "sk-live-1"} },
	} {
		src := schema3Source()
		change(&src)
		if _, err := releases.Compile(src); !errors.Is(err, releases.ErrSecretInRelease) {
			t.Errorf("%s: Compile = %v, want ErrSecretInRelease", name, err)
		}
	}
	// The contract is all a release says of a server: where it is and what it is called with arrive with the deployment,
	// so one release is the same artifact in every environment.
	a := mustCompile(t, schema3Source())
	for _, absent := range []string{"url", "secretRef", "https://"} {
		if strings.Contains(strings.Split(string(a.Bytes), `"tools":`)[1], absent) {
			t.Fatalf("the server of a tool carries %q", absent)
		}
	}
}

func TestAToolServerMustBeCompleteAndAnAllowedToolNamed(t *testing.T) {
	for name, change := range map[string]func(*releases.Source){
		"a server without a name":        func(s *releases.Source) { s.Tools[0].Server.Name = "" },
		"an allowed tool without an id":  func(s *releases.Source) { s.Skills[0].Tools[0].ToolID = "" },
		"an allowed tool without a name": func(s *releases.Source) { s.Skills[0].Tools[0].Name = "" },
		"an output mode that is none":    func(s *releases.Source) { s.Prompt.Output.Mode = "xml" },
	} {
		src := schema3Source()
		change(&src)
		if _, err := releases.Compile(src); !errors.Is(err, releases.ErrInvalidSource) {
			t.Errorf("%s: Compile = %v, want ErrInvalidSource", name, err)
		}
	}
}
