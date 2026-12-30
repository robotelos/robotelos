// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releases_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/rand"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
)

func baseSource() releases.Source {
	temp := 0.7
	return releases.Source{
		Agent:  releases.AgentInfo{ID: "agent-1", Name: "support"},
		Spec:   releases.Spec{Temperature: &temp, ExecutionType: "standard"},
		Model:  releases.ModelRef{VersionID: "mv-1", Provider: "fake", Model: "fake-1", Parameters: map[string]any{"top_p": 0.9, "seed": 7}},
		Prompt: &releases.PromptRef{VersionID: "pv-1", Content: "You are helpful."},
		Skills: []releases.SkillRef{
			{VersionID: "sv-b", Content: "second", Metadata: map[string]any{"k": "v"}},
			{VersionID: "sv-a", Content: "first"},
		},
		Tools: []releases.ToolRef{
			{VersionID: "tv-2", Definition: map[string]any{"name": "b", "inputSchema": map[string]any{"type": "object"}}},
			{VersionID: "tv-1", Definition: map[string]any{"name": "a"}},
		},
		SubAgents: []releases.SubAgentRef{
			{AgentID: "agent-9", AgentName: "billing", VersionID: "av-9", ReleaseDigest: "sha256:" + strings.Repeat("9", 64)},
		},
	}
}

func mustCompile(t *testing.T, src releases.Source) releases.Artifact {
	t.Helper()
	a, err := releases.Compile(src)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return a
}

func TestCompileIsDeterministic(t *testing.T) {
	first := mustCompile(t, baseSource())
	for i := range 20 {
		again := mustCompile(t, baseSource())
		if again.Digest != first.Digest || !bytes.Equal(again.Bytes, first.Bytes) {
			t.Fatalf("compile %d differs: %s vs %s", i, again.Digest, first.Digest)
		}
	}
}

func TestDigestHasTheStoredFormat(t *testing.T) {
	a := mustCompile(t, baseSource())
	if !strings.HasPrefix(a.Digest, "sha256:") || len(a.Digest) != len("sha256:")+64 {
		t.Fatalf("digest = %q", a.Digest)
	}
	if a.SchemaVersion != releases.SchemaVersion {
		t.Fatalf("schema version = %d", a.SchemaVersion)
	}
}

func TestOrderOfDependenciesDoesNotChangeTheDigest(t *testing.T) {
	want := mustCompile(t, baseSource()).Digest
	src := baseSource()
	src.Skills[0], src.Skills[1] = src.Skills[1], src.Skills[0]
	src.Tools[0], src.Tools[1] = src.Tools[1], src.Tools[0]
	if got := mustCompile(t, src).Digest; got != want {
		t.Fatalf("digest depends on the order of dependencies: %s vs %s", got, want)
	}
}

func TestEveryBehaviourRelevantChangeChangesTheDigest(t *testing.T) {
	base := mustCompile(t, baseSource()).Digest
	changes := map[string]func(*releases.Source){
		"prompt text":     func(s *releases.Source) { s.Prompt.Content = "You are terse." },
		"prompt version":  func(s *releases.Source) { s.Prompt.VersionID = "pv-2" },
		"model":           func(s *releases.Source) { s.Model.Model = "fake-2" },
		"model parameter": func(s *releases.Source) { s.Model.Parameters["top_p"] = 0.5 },
		"temperature":     func(s *releases.Source) { v := 0.1; s.Spec.Temperature = &v },
		"skill content":   func(s *releases.Source) { s.Skills[0].Content = "changed" },
		"tool definition": func(s *releases.Source) { s.Tools[0].Definition["name"] = "z" },
		"sub-agent pin":   func(s *releases.Source) { s.SubAgents[0].ReleaseDigest = "sha256:" + strings.Repeat("8", 64) },
		"extra skill": func(s *releases.Source) {
			s.Skills = append(s.Skills, releases.SkillRef{VersionID: "sv-c", Content: "x"})
		},
		"personality": func(s *releases.Source) { s.Personality = &releases.PromptRef{VersionID: "pp", Content: "warm"} },
		"max steps":   func(s *releases.Source) { v := 3; s.Spec.MaxSteps = &v },
	}
	for name, change := range changes {
		src := baseSource()
		change(&src)
		if got := mustCompile(t, src).Digest; got == base {
			t.Errorf("changing %s did not change the digest", name)
		}
	}
}

func TestTheVersionNumberIsNotPartOfTheDigest(t *testing.T) {
	// Identical content published twice has the same digest: the digest identifies content.
	a, b := baseSource(), baseSource()
	a.Version, b.Version = 1, 2
	if mustCompile(t, a).Digest != mustCompile(t, b).Digest {
		t.Fatal("the version number changed the digest")
	}
}

func TestArtifactIsValidJSONAndFlat(t *testing.T) {
	a := mustCompile(t, baseSource())
	var doc map[string]any
	if err := json.Unmarshal(a.Bytes, &doc); err != nil {
		t.Fatalf("artifact is not JSON: %v", err)
	}
	for _, key := range []string{"apiVersion", "kind", "schemaVersion", "agent", "model", "instructions", "skills", "tools", "subAgents", "settings"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("artifact lacks %q", key)
		}
	}
	if doc["kind"] != "AgentRelease" {
		t.Errorf("kind = %v", doc["kind"])
	}
	// Flat: the prompt text is inside, so the data plane needs no other lookup.
	if !strings.Contains(string(a.Bytes), "You are helpful.") || !strings.Contains(string(a.Bytes), "second") {
		t.Fatal("the resolved prompt and skill content are not in the artifact")
	}
}

func TestVerifyDetectsTampering(t *testing.T) {
	a := mustCompile(t, baseSource())
	if err := releases.Verify(a.Bytes, a.Digest); err != nil {
		t.Fatalf("Verify of an intact artifact: %v", err)
	}
	tampered := []byte(strings.Replace(string(a.Bytes), "You are helpful.", "You are evil.", 1))
	if err := releases.Verify(tampered, a.Digest); !errors.Is(err, releases.ErrDigestMismatch) {
		t.Fatalf("Verify of a tampered artifact = %v, want ErrDigestMismatch", err)
	}
	if err := releases.Verify(a.Bytes, "sha256:"+strings.Repeat("0", 64)); !errors.Is(err, releases.ErrDigestMismatch) {
		t.Fatalf("Verify against another digest = %v", err)
	}
}

func TestValidationRefusesAnIncompleteSource(t *testing.T) {
	cases := map[string]func(*releases.Source){
		"no model":             func(s *releases.Source) { s.Model = releases.ModelRef{} },
		"no agent":             func(s *releases.Source) { s.Agent = releases.AgentInfo{} },
		"bad execution type":   func(s *releases.Source) { s.Spec.ExecutionType = "magic" },
		"sub-agent not pinned": func(s *releases.Source) { s.SubAgents[0].ReleaseDigest = "" },
		"sub-agent bad digest": func(s *releases.Source) { s.SubAgents[0].ReleaseDigest = "md5:1" },
		"duplicate skill":      func(s *releases.Source) { s.Skills[1].VersionID = s.Skills[0].VersionID },
		"tool without name":    func(s *releases.Source) { s.Tools[0].Definition = map[string]any{} },
		"temperature too high": func(s *releases.Source) { v := 3.0; s.Spec.Temperature = &v },
		"a question limit in words": func(s *releases.Source) {
			s.Spec.RuntimeBehavior = map[string]any{"questions": map[string]any{"maxOpenSeconds": "two days"}}
		},
		"a rate of new goals in words": func(s *releases.Source) {
			s.Spec.RuntimeBehavior = map[string]any{"goals": map[string]any{"admissionsPerMinute": "many"}}
		},
		"negative max steps": func(s *releases.Source) { v := -1; s.Spec.MaxSteps = &v },
	}
	for name, change := range cases {
		src := baseSource()
		change(&src)
		if _, err := releases.Compile(src); !errors.Is(err, releases.ErrInvalidSource) {
			t.Errorf("%s: Compile = %v, want ErrInvalidSource", name, err)
		}
	}
}

func TestSecretsMustBeReferencesNeverValues(t *testing.T) {
	leaking := map[string]func(*releases.Source){
		"api key parameter": func(s *releases.Source) { s.Model.Parameters["apiKey"] = "sk-live-123" },
		"nested token":      func(s *releases.Source) { s.Model.Parameters["auth"] = map[string]any{"token": "abc"} },
		"password in array": func(s *releases.Source) { s.Model.Parameters["list"] = []any{map[string]any{"password": "p"}} },
		"runtime behaviour": func(s *releases.Source) { s.Spec.RuntimeBehavior = map[string]any{"client_secret": "x"} },
		"model secret ref":  func(s *releases.Source) { s.Model.SecretRef = "sk-live-123" },
	}
	for name, change := range leaking {
		src := baseSource()
		change(&src)
		if _, err := releases.Compile(src); !errors.Is(err, releases.ErrSecretInRelease) {
			t.Errorf("%s: Compile = %v, want ErrSecretInRelease", name, err)
		}
	}
	ok := baseSource()
	ok.Model.SecretRef = "secret://models/openai"
	ok.Model.Parameters["apiKey"] = "secret://models/openai-key"
	mustCompile(t, ok)
}

func TestCompileDoesNotMutateItsInput(t *testing.T) {
	src := baseSource()
	before, _ := json.Marshal(src)
	mustCompile(t, src)
	after, _ := json.Marshal(src)
	if !bytes.Equal(before, after) {
		t.Fatal("Compile changed its input")
	}
}

// A randomized property test: whatever the content, the order of the unordered parts
// does not change the digest, and Verify accepts what Compile produced.
func TestPropertyOrderIndependenceAndVerify(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for i := range 200 {
		src := randomSource(rng)
		a := mustCompile(t, src)
		shuffled := src
		shuffled.Skills = append([]releases.SkillRef(nil), src.Skills...)
		rng.Shuffle(len(shuffled.Skills), func(i, j int) { shuffled.Skills[i], shuffled.Skills[j] = shuffled.Skills[j], shuffled.Skills[i] })
		shuffled.Tools = append([]releases.ToolRef(nil), src.Tools...)
		rng.Shuffle(len(shuffled.Tools), func(i, j int) { shuffled.Tools[i], shuffled.Tools[j] = shuffled.Tools[j], shuffled.Tools[i] })
		if b := mustCompile(t, shuffled); b.Digest != a.Digest {
			t.Fatalf("iteration %d: shuffled digest differs", i)
		}
		if err := releases.Verify(a.Bytes, a.Digest); err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
	}
}

func randomSource(rng *rand.Rand) releases.Source {
	src := baseSource()
	src.Prompt.Content = randomString(rng)
	src.Skills = nil
	for i := range rng.Intn(5) {
		src.Skills = append(src.Skills, releases.SkillRef{VersionID: "sv-" + randomString(rng) + string(rune('a'+i)), Content: randomString(rng)})
	}
	src.Tools = nil
	for i := range rng.Intn(5) {
		src.Tools = append(src.Tools, releases.ToolRef{VersionID: "tv-" + randomString(rng) + string(rune('a'+i)), Definition: map[string]any{"name": randomString(rng) + "x"}})
	}
	return src
}

func randomString(rng *rand.Rand) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789 \n\"\\é世"
	runes := []rune(alphabet)
	n := rng.Intn(12)
	out := make([]rune, n)
	for i := range out {
		out[i] = runes[rng.Intn(len(runes))]
	}
	return string(out)
}

// The fleet agent decides what it can activate from its own constant; the compiler writes
// another. They must never drift apart, or a fleet would reject releases it should accept.
func TestTheFleetSupportsExactlyTheSchemaTheCompilerWrites(t *testing.T) {
	if fleet.SupportedSchemaVersion != releases.SchemaVersion {
		t.Fatalf("fleet supports schema %d, the compiler writes %d", fleet.SupportedSchemaVersion, releases.SchemaVersion)
	}
	// A release with capabilities is the one exception: nothing executes them yet, so no fleet may take it.
	if fleet.SupportedSchemaVersion >= releases.CapabilitySchemaVersion {
		t.Fatalf("fleet supports schema %d, but nothing executes the capabilities of schema %d", fleet.SupportedSchemaVersion, releases.CapabilitySchemaVersion)
	}
	a := mustCompile(t, baseSource())
	if err := fleet.VerifyDigest(a.Bytes, a.Digest); err != nil {
		t.Fatalf("the fleet cannot verify a digest the compiler wrote: %v", err)
	}
	if fleet.ReleaseDigest(a.Bytes) != releases.Digest(a.Bytes) {
		t.Fatal("the fleet and the compiler compute different digests")
	}
}

// A release carries what the runtime needs to call a model: the provider and its model, how it authenticates, the
// non-secret settings, the limits and the capabilities. A credential is never part of it, only the reference to where
// the secret store keeps it; rotating the value behind the reference changes nothing the digest covers.
func modelSource() releases.Source {
	src := baseSource()
	window, out := 128000, 4096
	src.Model = releases.ModelRef{
		VersionID: "mv-1", Provider: "openai", Model: "gpt-4.1", Parameters: map[string]any{"top_p": 0.9},
		AuthStrategy: "api_key", AuthConfig: map[string]any{"baseURL": "https://api.example.test"},
		ContextWindow: &window, MaxOutputTokens: &out, Capabilities: []string{"vision", "streaming"},
		SecretRef: "secret://models/11111111-1111-1111-1111-111111111111",
	}
	return src
}

func TestTheModelOfAReleaseCarriesItsAuthenticationLimitsAndCapabilitiesAndOnlyTheReferenceToItsSecret(t *testing.T) {
	a := mustCompile(t, modelSource())
	var doc struct {
		SchemaVersion int `json:"schemaVersion"`
		Model         struct {
			Provider        string         `json:"provider"`
			Model           string         `json:"model"`
			AuthStrategy    string         `json:"authStrategy"`
			AuthConfig      map[string]any `json:"authConfig"`
			ContextWindow   int            `json:"contextWindow"`
			MaxOutputTokens int            `json:"maxOutputTokens"`
			Capabilities    []string       `json:"capabilities"`
			SecretRef       string         `json:"secretRef"`
		} `json:"model"`
	}
	if err := json.Unmarshal(a.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	m := doc.Model
	if doc.SchemaVersion != releases.SchemaVersion || a.SchemaVersion != releases.SchemaVersion {
		t.Fatalf("schema version = %d / %d; want current version %d", doc.SchemaVersion, a.SchemaVersion, releases.SchemaVersion)
	}
	if m.Provider != "openai" || m.Model != "gpt-4.1" || m.AuthStrategy != "api_key" || m.AuthConfig["baseURL"] != "https://api.example.test" ||
		m.ContextWindow != 128000 || m.MaxOutputTokens != 4096 || strings.Join(m.Capabilities, ",") != "streaming,vision" ||
		m.SecretRef != "secret://models/11111111-1111-1111-1111-111111111111" {
		t.Fatalf("model = %+v", m)
	}
	// What a model without limits or settings looks like: the keys are left out, not zero.
	bare := baseSource()
	bare.Model = releases.ModelRef{VersionID: "mv-1", Provider: "openai", Model: "gpt-4.1"}
	var plain map[string]any
	_ = json.Unmarshal(mustCompile(t, bare).Bytes, &plain)
	model := plain["model"].(map[string]any)
	for _, key := range []string{"contextWindow", "maxOutputTokens", "secretRef", "authStrategy"} {
		if _, ok := model[key]; ok {
			t.Errorf("a model with no %s carries the key", key)
		}
	}
}

func TestACapabilityOrderDoesNotChangeTheDigest(t *testing.T) {
	a, b := modelSource(), modelSource()
	b.Model.Capabilities = []string{"streaming", "vision"}
	if mustCompile(t, a).Digest != mustCompile(t, b).Digest {
		t.Fatal("the order of capabilities changed the digest")
	}
}

func TestACredentialValueIsRefusedWhereOnlyAReferenceBelongs(t *testing.T) {
	for name, change := range map[string]func(*releases.Source){
		"a key where the reference belongs":  func(s *releases.Source) { s.Model.SecretRef = "sk-live-0123456789" },
		"a key in the settings of the model": func(s *releases.Source) { s.Model.AuthConfig = map[string]any{"apiKey": "sk-live-0123456789"} },
		"a token in the settings of the model": func(s *releases.Source) {
			s.Model.AuthConfig = map[string]any{"nested": map[string]any{"accessToken": "abc"}}
		},
	} {
		src := modelSource()
		change(&src)
		if _, err := releases.Compile(src); !errors.Is(err, releases.ErrSecretInRelease) {
			t.Errorf("%s: Compile = %v, want ErrSecretInRelease", name, err)
		}
	}
	// A reference under such a key is fine: it is not the value.
	src := modelSource()
	src.Model.AuthConfig = map[string]any{"apiKey": "secret://models/x"}
	if _, err := releases.Compile(src); err != nil {
		t.Fatalf("a reference under a credential key: %v", err)
	}
}
