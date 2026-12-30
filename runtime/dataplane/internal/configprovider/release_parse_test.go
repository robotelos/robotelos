// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
)

// The release is a goal_task one: its second tool names no server, so the control plane does not publish it for the
// react strategy, and the reader is the same for both strategies.
func TestParseReadsToolsWithTheirServerAndSkillsWithTheirPermits(t *testing.T) {
	maxSteps := 7
	a, err := releases.Compile(releases.Source{
		Agent: releases.AgentInfo{ID: "a1", Name: "support"}, Version: 1,
		Spec: releases.Spec{
			Strategy: "goal_task", MaxSteps: &maxSteps,
			RuntimeBehavior: map[string]any{"mcpToolExecution": map[string]any{"callTimeoutMs": 1500}},
		},
		Model: releases.ModelRef{VersionID: "m1", Provider: "openai", Model: "gpt-test"},
		Tools: []releases.ToolRef{
			{
				VersionID:  "t1",
				Definition: map[string]any{"name": "search", "description": "Finds.", "inputSchema": map[string]any{"type": "object"}, "needsApproval": false},
				Server:     &releases.ServerRef{ID: "s1", VersionID: "sv1", Name: "crm", Transport: "streamable_http", AuthType: "bearer", ForwardUserToken: true},
			},
			{VersionID: "t2", Definition: map[string]any{"name": "write"}},
		},
		Skills: []releases.SkillRef{{
			VersionID: "k1", Content: "Do it.", Metadata: map[string]any{"name": "triage", "description": "Sorts."},
			Modality: "text", Channels: []string{"web"}, Examples: []string{"sort this"},
			Tools: []releases.SkillToolRef{{ToolID: "id1", Name: "search", Server: "crm"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := configprovider.Parse(releasestore.Release{ReleaseID: "r1", Digest: a.Digest, SchemaVersion: a.SchemaVersion, Artifact: string(a.Bytes)})
	if err != nil {
		t.Fatal(err)
	}
	tools := []configprovider.Tool{
		{
			VersionID: "t1", Name: "search", Description: "Finds.", InputSchema: map[string]any{"type": "object"},
			Server: &configprovider.Server{ID: "s1", VersionID: "sv1", Name: "crm", Transport: "streamable_http", AuthType: "bearer", ForwardUserToken: true},
		},
		{VersionID: "t2", Name: "write", NeedsApproval: true},
	}
	if !reflect.DeepEqual(cfg.Tools, tools) {
		t.Errorf("tools = %+v, want %+v", cfg.Tools, tools)
	}
	skills := []configprovider.Skill{{
		VersionID: "k1", Name: "triage", Description: "Sorts.", Content: "Do it.",
		Tools:    []configprovider.SkillTool{{ToolID: "id1", Name: "search", Server: "crm"}},
		Modality: "text", Channels: []string{"web"}, Examples: []string{"sort this"},
	}}
	if !reflect.DeepEqual(cfg.Skills, skills) {
		t.Errorf("skills = %+v, want %+v", cfg.Skills, skills)
	}
	if cfg.MaxSteps != 7 || cfg.ToolCallTimeout != 1500*time.Millisecond || len(cfg.Unreadable) != 0 {
		t.Errorf("max steps %d, timeout %v, unreadable %v", cfg.MaxSteps, cfg.ToolCallTimeout, cfg.Unreadable)
	}
}

const (
	fixtureSettings = `"settings":{"strategy":"goal_task"}`
	fixtureTools    = `"tools":[{"definition":{"name":"search"},"versionId":"t1"}]`
	fixtureSkills   = `"skills":[]`
)

// parsed parses the fixture release with one part of it replaced.
func parsed(t *testing.T, old, replacement string) configprovider.Config {
	t.Helper()
	if !strings.Contains(artifactJSON, old) {
		t.Fatalf("the fixture has no %s", old)
	}
	cfg, err := configprovider.Parse(release(strings.Replace(artifactJSON, old, replacement, 1)))
	if err != nil {
		t.Fatalf("Parse with %s: %v", replacement, err)
	}
	return cfg
}

func withSetting(t *testing.T, setting string) configprovider.Config {
	t.Helper()
	return parsed(t, fixtureSettings, `"settings":{"strategy":"goal_task",`+setting+`}`)
}

func TestMaxStepsIsClampedToThePlatformCap(t *testing.T) {
	for value, want := range map[string]int{"1": 1, "49": 49, "50": 50, "51": 50, "1e300": 50, "0": 10, "-3": 10, "-1e300": 10, "null": 10} {
		cfg := withSetting(t, `"maxSteps":`+value)
		if cfg.MaxSteps != want || len(cfg.Unreadable) != 0 {
			t.Errorf("maxSteps %s = %d (unreadable %v), want %d", value, cfg.MaxSteps, cfg.Unreadable, want)
		}
	}
	for _, value := range []string{"2.5", `"20"`, "true", "{}"} {
		cfg := withSetting(t, `"maxSteps":`+value)
		if cfg.MaxSteps != 10 || !slices.Equal(cfg.Unreadable, []string{"settings.maxSteps"}) {
			t.Errorf("maxSteps %s = %d, unreadable %v", value, cfg.MaxSteps, cfg.Unreadable)
		}
	}
}

func TestWithoutMaxStepsTheDefaultIsTen(t *testing.T) {
	if cfg := parsed(t, fixtureSettings, fixtureSettings); cfg.MaxSteps != 10 {
		t.Fatalf("max steps = %d, want 10", cfg.MaxSteps)
	}
}

func TestTheToolCallTimeoutComesFromTheReleaseOrIsSixtySeconds(t *testing.T) {
	timeout := func(value string) string {
		return `"runtimeBehavior":{"mcpToolExecution":{"callTimeoutMs":` + value + `}}`
	}
	for value, want := range map[string]time.Duration{
		"1": time.Millisecond, "120000": 2 * time.Minute, "9223372036854": 9223372036854 * time.Millisecond,
		"0": time.Minute, "-5": time.Minute, "9223372036855": time.Minute, "1e300": time.Minute, "null": time.Minute,
	} {
		cfg := withSetting(t, timeout(value))
		if cfg.ToolCallTimeout != want || len(cfg.Unreadable) != 0 {
			t.Errorf("callTimeoutMs %s = %v (unreadable %v), want %v", value, cfg.ToolCallTimeout, cfg.Unreadable, want)
		}
	}
	const root = "settings.runtimeBehavior"
	for setting, path := range map[string]string{
		timeout("1.5"):                             root + ".mcpToolExecution.callTimeoutMs",
		timeout(`"1000"`):                          root + ".mcpToolExecution.callTimeoutMs",
		`"runtimeBehavior":[]`:                     root,
		`"runtimeBehavior":{"mcpToolExecution":3}`: root + ".mcpToolExecution",
	} {
		cfg := withSetting(t, setting)
		if cfg.ToolCallTimeout != time.Minute || !slices.Equal(cfg.Unreadable, []string{path}) {
			t.Errorf("%s = %v, unreadable %v", setting, cfg.ToolCallTimeout, cfg.Unreadable)
		}
	}
	if cfg := parsed(t, fixtureSettings, fixtureSettings); cfg.ToolCallTimeout != time.Minute {
		t.Errorf("without the setting = %v", cfg.ToolCallTimeout)
	}
}

func TestEveryMistypedToolFieldIsListedAndTheReleaseStillParses(t *testing.T) {
	cfg := parsed(t, fixtureTools, `"tools":[7,{"versionId":1,"definition":{"name":2,"description":3,"inputSchema":[],"needsApproval":"no"},`+
		`"server":{"id":1,"versionId":2,"name":3,"transport":4,"authType":5,"forwardUserToken":"true"}},{"definition":[],"server":"crm"},{}]`)
	want := []string{
		"tools[0]",
		"tools[1].versionId",
		"tools[1].definition.name", "tools[1].definition.description", "tools[1].definition.inputSchema", "tools[1].definition.needsApproval",
		"tools[1].server.id", "tools[1].server.versionId", "tools[1].server.name", "tools[1].server.transport", "tools[1].server.authType",
		"tools[1].server.forwardUserToken",
		"tools[2].definition", "tools[2].definition.name", "tools[2].server",
		"tools[3].definition.name",
	}
	if !slices.Equal(cfg.Unreadable, want) {
		t.Errorf("unreadable = %q\nwant %q", cfg.Unreadable, want)
	}
	if len(cfg.Tools) != 3 {
		t.Fatalf("tools = %+v, want the three objects", cfg.Tools)
	}
	for _, tool := range cfg.Tools {
		if !tool.NeedsApproval {
			t.Errorf("tool %+v needs no approval", tool)
		}
	}
}

func TestEveryMistypedSkillFieldIsListedAndTheReleaseStillParses(t *testing.T) {
	cfg := parsed(t, fixtureSkills, `"skills":["x",{"versionId":1,"content":2,"metadata":{"name":3,"description":4},"modality":5,`+
		`"channels":"web","examples":["ok",6],"tools":"search"},{"metadata":[],"tools":[1,{"toolId":2,"name":3,"server":{}}]},{}]`)
	want := []string{
		"skills[0]",
		"skills[1].versionId", "skills[1].content", "skills[1].metadata.name", "skills[1].metadata.description",
		"skills[1].tools", "skills[1].modality", "skills[1].channels", "skills[1].examples[1]",
		"skills[2].metadata", "skills[2].tools[0]",
		"skills[2].tools[1].toolId", "skills[2].tools[1].name", "skills[2].tools[1].server",
	}
	if !slices.Equal(cfg.Unreadable, want) {
		t.Errorf("unreadable = %q\nwant %q", cfg.Unreadable, want)
	}
	if len(cfg.Skills) != 3 || !slices.Equal(cfg.Skills[0].Examples, []string{"ok"}) {
		t.Errorf("skills = %+v", cfg.Skills)
	}
}

func TestToolsAndSkillsThatAreNotArraysAreUnreadableAndAbsentOnesAreEmpty(t *testing.T) {
	for _, value := range []string{`{}`, `"x"`, `3`, `1e999`} {
		cfg := parsed(t, fixtureTools, `"tools":`+value)
		if len(cfg.Tools) != 0 || !slices.Equal(cfg.Unreadable, []string{"tools"}) {
			t.Errorf("tools %s = %+v, unreadable %v", value, cfg.Tools, cfg.Unreadable)
		}
		cfg = parsed(t, fixtureSkills, `"skills":`+value)
		if len(cfg.Skills) != 0 || !slices.Equal(cfg.Unreadable, []string{"skills"}) {
			t.Errorf("skills %s = %+v, unreadable %v", value, cfg.Skills, cfg.Unreadable)
		}
	}
	for _, replacement := range []string{`"tools":null`, `"x":0`} {
		if cfg := parsed(t, fixtureTools, replacement); len(cfg.Tools) != 0 || len(cfg.Unreadable) != 0 {
			t.Errorf("%s: tools %+v, unreadable %v", replacement, cfg.Tools, cfg.Unreadable)
		}
	}
	for _, replacement := range []string{`"skills":null`, `"y":0`} {
		if cfg := parsed(t, fixtureSkills, replacement); len(cfg.Skills) != 0 || len(cfg.Unreadable) != 0 {
			t.Errorf("%s: skills %+v, unreadable %v", replacement, cfg.Skills, cfg.Unreadable)
		}
	}
}

func TestEarlierReleasesWithoutTheseKeysParse(t *testing.T) {
	for version := 1; version <= 3; version++ {
		artifact := fmt.Sprintf(`{"agent":{"id":"a1","name":"support"},"model":{"model":"gpt-test","provider":"openai"},"schemaVersion":%d,"settings":{}}`, version)
		cfg, err := configprovider.Parse(releasestore.Release{ReleaseID: "r1", Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: version, Artifact: artifact})
		if err != nil {
			t.Fatalf("schema %d: %v", version, err)
		}
		if len(cfg.Tools) != 0 || len(cfg.Skills) != 0 || len(cfg.Unreadable) != 0 || cfg.MaxSteps != 10 || cfg.ToolCallTimeout != time.Minute {
			t.Errorf("schema %d: %+v", version, cfg)
		}
	}
}

// A skill without metadata, as Compile writes it when its source carries none ("metadata":{}), and as releases compiled
// before the control plane put the skill's name and description into the metadata (task 26) carry it, is readable. The
// release is a goal_task one: the control plane no longer publishes a react release with a nameless skill.
func TestASkillAsReleasesAreWrittenTodayIsReadable(t *testing.T) {
	a, err := releases.Compile(releases.Source{
		Agent: releases.AgentInfo{ID: "a1", Name: "support"}, Version: 1,
		Spec:   releases.Spec{Strategy: "goal_task"},
		Model:  releases.ModelRef{VersionID: "m1", Provider: "openai", Model: "gpt-test"},
		Skills: []releases.SkillRef{{VersionID: "k1", Content: "Do it."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if written := `"skills":[{"content":"Do it.","metadata":{},"versionId":"k1"}]`; !strings.Contains(string(a.Bytes), written) {
		t.Fatalf("the artifact has no %s: %s", written, a.Bytes)
	}
	cfg, err := configprovider.Parse(releasestore.Release{ReleaseID: "r1", Digest: a.Digest, SchemaVersion: a.SchemaVersion, Artifact: string(a.Bytes)})
	if err != nil {
		t.Fatal(err)
	}
	if want := []configprovider.Skill{{VersionID: "k1", Content: "Do it."}}; !reflect.DeepEqual(cfg.Skills, want) {
		t.Errorf("skills = %+v, want %+v", cfg.Skills, want)
	}
	if len(cfg.Unreadable) != 0 {
		t.Errorf("unreadable = %q, want none", cfg.Unreadable)
	}
}

func TestAMistypedSkillMetadataIsListed(t *testing.T) {
	for metadata, path := range map[string]string{
		`"triage"`:          "skills[0].metadata",
		`{"name":3}`:        "skills[0].metadata.name",
		`{"description":4}`: "skills[0].metadata.description",
	} {
		cfg := parsed(t, fixtureSkills, `"skills":[{"metadata":`+metadata+`}]`)
		if !slices.Equal(cfg.Unreadable, []string{path}) {
			t.Errorf("metadata %s: unreadable = %q, want %s", metadata, cfg.Unreadable, path)
		}
	}
}

// What a release says about how long a question stays open is read by the rule the control plane checked it by; a value that rule refuses
// is listed and not guessed.
func TestTheQuestionLimitComesFromTheRelease(t *testing.T) {
	const path = "settings.runtimeBehavior.questions.maxOpenSeconds"
	for setting, want := range map[string]time.Duration{
		`"runtimeBehavior":{"questions":{"maxOpenSeconds":7200}}`: 2 * time.Hour,
		`"runtimeBehavior":{}`: 0,
	} {
		if cfg := withSetting(t, setting); cfg.QuestionLimit != want || len(cfg.Unreadable) != 0 {
			t.Errorf("%s = %v, unreadable %v", setting, cfg.QuestionLimit, cfg.Unreadable)
		}
	}
	if cfg := withSetting(t, `"runtimeBehavior":{"questions":{"maxOpenSeconds":-1}}`); cfg.QuestionLimit != 0 || !slices.Equal(cfg.Unreadable, []string{path}) {
		t.Errorf("a negative limit = %v, unreadable %v", cfg.QuestionLimit, cfg.Unreadable)
	}
}

// What a release says about the rate of new goals is read by the rule the control plane checked it by; a value that rule refuses is
// listed and not guessed (ADR 0065 decision 6).
func TestTheRateOfNewGoalsComesFromTheRelease(t *testing.T) {
	const path = "settings.runtimeBehavior.goals.admissionsPerMinute"
	for setting, want := range map[string]int{
		`"runtimeBehavior":{"goals":{"admissionsPerMinute":3}}`: 3,
		`"runtimeBehavior":{}`: 0,
	} {
		if cfg := withSetting(t, setting); cfg.AdmissionsPerMinute != want || len(cfg.Unreadable) != 0 {
			t.Errorf("%s = %v, unreadable %v", setting, cfg.AdmissionsPerMinute, cfg.Unreadable)
		}
	}
	if cfg := withSetting(t, `"runtimeBehavior":{"goals":{"admissionsPerMinute":500}}`); cfg.AdmissionsPerMinute != 0 || !slices.Equal(cfg.Unreadable, []string{path}) {
		t.Errorf("a rate above the bound = %v, unreadable %v", cfg.AdmissionsPerMinute, cfg.Unreadable)
	}
}
