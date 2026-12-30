// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releases_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/releases"
)

func capabilitySource() releases.Source {
	src := baseSource()
	src.Spec.Strategy = "goal_task"
	src.Capabilities = []releases.CapabilityRef{{
		Capability: "calendar.busy", ContractVersion: "1", ServerID: "s1", Tool: "a", ToolVersionID: "tv-1", Access: "read",
		ReadOnlyHint: true, Input: map[string]string{"from": "start", "to": "end"}, Output: map[string]string{"busy": "events"},
	}}
	return src
}

func TestAReleaseWithCapabilitiesIsSchema5AndFreezesThem(t *testing.T) {
	a := mustCompile(t, capabilitySource())
	var doc struct {
		SchemaVersion int              `json:"schemaVersion"`
		Capabilities  []map[string]any `json:"capabilities"`
		Tools         []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(a.Bytes, &doc); err != nil {
		t.Fatal(err)
	}
	if a.SchemaVersion != releases.CapabilitySchemaVersion || doc.SchemaVersion != 5 {
		t.Fatalf("schema = %d / %d, want 5", a.SchemaVersion, doc.SchemaVersion)
	}
	want := map[string]any{
		"capability": "calendar.busy", "contractVersion": "1", "server": "s1", "tool": "a", "toolVersionId": "tv-1", "access": "read",
		"readOnlyHint": true, "input": map[string]any{"from": "start", "to": "end"}, "output": map[string]any{"busy": "events"},
	}
	if len(doc.Capabilities) != 1 || !reflect.DeepEqual(doc.Capabilities[0], want) {
		t.Fatalf("capabilities = %v, want %v", doc.Capabilities, want)
	}
	if strings.Contains(string(a.Bytes), "annotations") {
		t.Fatal("the hint went into the tools")
	}
}

// The hint is kept out of tools[] and a release without capabilities is written as before, byte for byte.
func TestAReleaseWithoutCapabilitiesIsUnchanged(t *testing.T) {
	plain := mustCompile(t, baseSource())
	empty := baseSource()
	empty.Capabilities = []releases.CapabilityRef{}
	if got := mustCompile(t, empty); got.Digest != plain.Digest || got.SchemaVersion != 4 || plain.SchemaVersion != 4 {
		t.Fatalf("digest %s schema %d, want %s schema 4", got.Digest, got.SchemaVersion, plain.Digest)
	}
	if strings.Contains(string(plain.Bytes), `"readOnlyHint"`) {
		t.Fatal("a release without capabilities names a hint")
	}
}

func TestCompileRefusesCapabilitiesItCannotFreeze(t *testing.T) {
	for name, change := range map[string]func(*releases.Source){
		"react":                   func(s *releases.Source) { s.Spec.Strategy = "react" },
		"state machine":           func(s *releases.Source) { s.Spec.Strategy, s.Spec.ExecutionType = "", "state_machine" },
		"duplicate":               func(s *releases.Source) { s.Capabilities = append(s.Capabilities, s.Capabilities[0]) },
		"tool not in the release": func(s *releases.Source) { s.Capabilities[0].ToolVersionID = "tv-none" },
	} {
		src := capabilitySource()
		change(&src)
		if _, err := releases.Compile(src); !errors.Is(err, releases.ErrInvalidSource) {
			t.Errorf("%s: err = %v, want ErrInvalidSource", name, err)
		}
	}
}

// Nothing executes a capability yet, so no runtime may take a release that has one.
func TestTheFleetRefusesAReleaseWithCapabilities(t *testing.T) {
	a := mustCompile(t, capabilitySource())
	if _, err := fleet.ReleaseStrategy(a.SchemaVersion, a.Bytes); !errors.Is(err, fleet.ErrUnsupportedSchema) {
		t.Fatalf("ReleaseStrategy = %v, want ErrUnsupportedSchema", err)
	}
}
