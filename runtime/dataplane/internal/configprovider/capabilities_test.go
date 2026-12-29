// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/configprovider"
)

// pinnedRelease is a release as the compiler writes it, with calendar.busy carried by a tool of the release.
func pinnedRelease(t *testing.T) releasestore.Release {
	t.Helper()
	a, err := releases.Compile(releases.Source{
		Agent: releases.AgentInfo{ID: "a1", Name: "support"}, Version: 1,
		Spec:  releases.Spec{Strategy: "goal_task"},
		Model: releases.ModelRef{VersionID: "m1", Provider: "openai", Model: "gpt-test"},
		Tools: []releases.ToolRef{{
			VersionID: "t1", Definition: map[string]any{"name": "agenda_occupied", "inputSchema": map[string]any{"type": "object"}},
			Server: &releases.ServerRef{ID: "s1", VersionID: "sv1", Name: "agenda", Transport: "streamable_http", AuthType: "none"},
		}},
		Capabilities: []releases.CapabilityRef{{
			Capability: "calendar.busy", ContractVersion: "1", ServerID: "s1", Tool: "agenda_occupied", ToolVersionID: "t1", Access: "read", ReadOnlyHint: true,
			Input:  map[string]string{"from": "start", "to": "end"},
			Output: map[string]string{"busy": "slots", "busy.start": "slots.begins", "busy.end": "slots.ends"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.SchemaVersion != fleet.CapabilitySchemaVersion {
		t.Fatalf("the compiler wrote schema %d, want %d", a.SchemaVersion, fleet.CapabilitySchemaVersion)
	}
	return releasestore.Release{ReleaseID: "r1", Digest: a.Digest, SchemaVersion: a.SchemaVersion, Artifact: string(a.Bytes)}
}

// What the compiler froze is what the runtime reads, in development.
func TestTheCapabilityPinsOfAReleaseAreReadAsTheCompilerWroteThem(t *testing.T) {
	cfg, err := configprovider.ParseIn(fleet.CapabilityEnvironment, pinnedRelease(t))
	if err != nil {
		t.Fatal(err)
	}
	want := []configprovider.Capability{{
		Capability: "calendar.busy", ContractVersion: "1", ServerID: "s1", Tool: "agenda_occupied", ToolVersionID: "t1", Access: "read", ReadOnlyHint: true,
		Input:  map[string]string{"from": "start", "to": "end"},
		Output: map[string]string{"busy": "slots", "busy.start": "slots.begins", "busy.end": "slots.ends"},
	}}
	if !reflect.DeepEqual(cfg.Capabilities, want) {
		t.Errorf("capabilities = %+v, want %+v", cfg.Capabilities, want)
	}
}

// Nothing outside development executes a capability of a release, so a release that names one is refused there, never run without it.
func TestAReleaseWithCapabilitiesIsRefusedOutsideDevelopment(t *testing.T) {
	r := pinnedRelease(t)
	for _, environment := range []string{"", "local", "stg", "prod", "DEV", "dev "} {
		if _, err := configprovider.ParseIn(environment, r); !errors.Is(err, configprovider.ErrUnsupportedSchema) {
			t.Errorf("in %q: err = %v, want ErrUnsupportedSchema", environment, err)
		}
	}
	if _, err := configprovider.Parse(r); !errors.Is(err, configprovider.ErrUnsupportedSchema) {
		t.Errorf("Parse: err = %v, want ErrUnsupportedSchema", err)
	}
}

// A pin this runtime cannot use fails the release: a capability that went missing silently would let the agent run without it.
func TestAPinThatCannotBeUsedFailsTheRelease(t *testing.T) {
	good := pinnedRelease(t)
	for name, change := range map[string][2]string{
		"an unknown field":            {`"access":"read"`, `"access":"read","description":"x"`},
		"no contract of this runtime": {`"capability":"calendar.busy"`, `"capability":"calendar.sing"`},
		"another contract version":    {`"contractVersion":"1"`, `"contractVersion":"2"`},
		"no tool":                     {`"tool":"agenda_occupied"`, `"tool":""`},
		"no server":                   {`"server":"s1","tool"`, `"server":"","tool"`},
		"an unknown access":           {`"access":"read"`, `"access":"admin"`},
		"a required input unmapped":   {`"input":{"from":"start","to":"end"}`, `"input":{"from":"start"}`},
		"a write on a read contract":  {`"access":"read"`, `"access":"write"`},
		"no hint that it only reads":  {`"readOnlyHint":true`, `"readOnlyHint":false`},
		"no tool version":             {`"toolVersionId":"t1"`, `"toolVersionId":""`},
		"a tool version not held":     {`"toolVersionId":"t1"`, `"toolVersionId":"t9"`},
		"a tool of another name":      {`"tool":"agenda_occupied"`, `"tool":"agenda_other"`},
		"another server":              {`"server":"s1","tool"`, `"server":"s2","tool"`},
		"react":                       {`"strategy":"goal_task"`, `"strategy":"react"`},
		"null":                        {`"capabilities":[`, `"capabilities":null,"was":[`},
		"no pin at all":               {`"capabilities":[`, `"capabilities":[],"was":[`},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(good.Artifact, change[0]) {
				t.Fatalf("the release has no %s", change[0])
			}
			artifact := strings.Replace(good.Artifact, change[0], change[1], 1)
			r := releasestore.Release{ReleaseID: "r1", Digest: fleet.ReleaseDigest([]byte(artifact)), SchemaVersion: good.SchemaVersion, Artifact: artifact}
			_, err := configprovider.ParseIn(fleet.CapabilityEnvironment, r)
			if !errors.Is(err, configprovider.ErrCapabilityPin) && !(name == "react" && err != nil) {
				t.Errorf("err = %v, want ErrCapabilityPin", err)
			}
			if err != nil && (strings.Contains(err.Error(), "agenda") || strings.Contains(err.Error(), "calendar.sing")) {
				t.Errorf("the error names a value of the release: %v", err)
			}
		})
	}
}

// A release of the schema before, which cannot carry capabilities, is refused when it names some.
func TestCapabilitiesInAReleaseOfAnEarlierSchemaAreRefused(t *testing.T) {
	artifact := strings.Replace(artifactJSON, fixtureSkills, fixtureSkills+`,"capabilities":[{"capability":"calendar.busy"}]`, 1)
	if artifact == artifactJSON {
		t.Fatal("the fixture has no skills")
	}
	if _, err := configprovider.ParseIn(fleet.CapabilityEnvironment, release(artifact)); !errors.Is(err, configprovider.ErrCapabilityPin) {
		t.Errorf("err = %v, want ErrCapabilityPin", err)
	}
}
