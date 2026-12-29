// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

const (
	capModelID  = "11111111-1111-1111-1111-111111111111"
	capServerID = "55555555-5555-5555-5555-555555555555"
)

func busyPin() CapabilityPin {
	return CapabilityPin{
		Capability: "calendar.busy", ServerID: capServerID, Tool: "freebusy", Access: "read",
		Input:  map[string]string{"from": "start", "to": "end"},
		Output: map[string]string{"busy": "events", "busy.start": "events.begin", "busy.end": "events.until"},
	}
}

func busySpec() Spec {
	return Spec{
		ModelVersionID: capModelID, Strategy: "goal_task",
		Servers:      []ServerPin{{ServerID: capServerID, Tools: []string{"freebusy"}}},
		Capabilities: []CapabilityPin{busyPin()},
	}
}

func TestSpecRefusesCapabilitiesItCannotCarry(t *testing.T) {
	if err := busySpec().validate(); err != nil {
		t.Fatalf("a valid capability was refused: %v", err)
	}
	for name, tc := range map[string]struct {
		change func(*Spec)
		want   string
	}{
		"unknown capability": {func(s *Spec) { s.Capabilities[0].Capability = "mail.send" }, "unknown capability"},
		"duplicate":          {func(s *Spec) { s.Capabilities = append(s.Capabilities, busyPin()) }, "twice"},
		"react":              {func(s *Spec) { s.Strategy = "react" }, "goal_task"},
		"state machine":      {func(s *Spec) { s.Strategy, s.ExecutionType = "", "state_machine" }, "goal_task"},
		"unknown access":     {func(s *Spec) { s.Capabilities[0].Access = "" }, "access"},
		"server not pinned":  {func(s *Spec) { s.Servers = nil }, "not pinned"},
		"tool not pinned":    {func(s *Spec) { s.Servers[0].Tools = []string{"other"} }, "not pinned"},
	} {
		s := busySpec()
		tc.change(&s)
		err := s.validate()
		if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want ErrInvalid with %q", name, err, tc.want)
		}
	}
}

func busyTool() toolFacts {
	return toolFacts{
		versionID: "tv",
		inputSchema: map[string]any{"type": "object", "required": []any{"start", "end"}, "properties": map[string]any{
			"start": map[string]any{"type": "string"}, "end": map[string]any{"type": "string", "format": "date-time"}, "zone": map[string]any{"type": "string"},
		}},
		outputSchema: map[string]any{"type": "object", "properties": map[string]any{
			"events": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
				"begin": map[string]any{}, "until": map[string]any{},
			}}},
			"nested": map[string]any{"type": "object", "properties": map[string]any{
				"events": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"begin": map[string]any{}, "until": map[string]any{}}}},
			}},
			"groups": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
				"events": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"begin": map[string]any{}, "until": map[string]any{}}}},
			}}},
			"count": map[string]any{"type": "integer"},
		}},
		annotations: map[string]any{"readOnlyHint": true},
	}
}

func TestCheckCapabilityAgainstThePinnedTool(t *testing.T) {
	if err := checkCapability(busyPin(), busyTool()); err != nil {
		t.Fatalf("a valid mapping was refused: %v", err)
	}
	nested := busyPin()
	nested.Output = map[string]string{"busy": "nested.events", "busy.start": "nested.events.begin", "busy.end": "nested.events.until"}
	if err := checkCapability(nested, busyTool()); err != nil {
		t.Fatalf("a list below an object was refused: %v", err)
	}
	noOutput := busyTool()
	noOutput.outputSchema = nil
	unchecked := busyPin()
	unchecked.Output = map[string]string{"busy": "anything", "busy.start": "anything.a", "busy.end": "anything.b"}
	if err := checkCapability(unchecked, noOutput); err != nil {
		t.Fatalf("output fields are checked only against an output schema: %v", err)
	}
	for name, tc := range map[string]struct {
		change func(*CapabilityPin, *toolFacts)
		want   string
	}{
		"required contract input unmapped":  {func(c *CapabilityPin, _ *toolFacts) { delete(c.Input, "to") }, `"to" is required`},
		"required tool input unmapped":      {func(_ *CapabilityPin, f *toolFacts) { f.inputSchema["required"] = []any{"start", "end", "zone"} }, `"zone"`},
		"unknown contract input":            {func(c *CapabilityPin, _ *toolFacts) { c.Input["until"] = "zone" }, `no input "until"`},
		"planner input is not a tool input": {func(c *CapabilityPin, _ *toolFacts) { c.Input["on"] = "zone" }, `no input "on"`},
		"unknown tool input":                {func(c *CapabilityPin, _ *toolFacts) { c.Input["to"] = "day" }, `no input field "day"`},
		"two inputs one tool field":         {func(c *CapabilityPin, _ *toolFacts) { c.Input["to"] = "start" }, `same tool field`},
		"input not a string": {func(_ *CapabilityPin, f *toolFacts) {
			f.inputSchema["properties"].(map[string]any)["end"] = map[string]any{"type": "integer"}
		}, "string"},
		"input type unstated": {func(_ *CapabilityPin, f *toolFacts) {
			f.inputSchema["properties"].(map[string]any)["end"] = map[string]any{}
		}, "string"},
		"input is a date": {func(_ *CapabilityPin, f *toolFacts) {
			f.inputSchema["properties"].(map[string]any)["end"] = map[string]any{"type": "string", "format": "date"}
		}, `"date"`},
		"unknown contract output":    {func(c *CapabilityPin, _ *toolFacts) { c.Output["free"] = "events" }, `no output "free"`},
		"derived output mapped":      {func(c *CapabilityPin, _ *toolFacts) { c.Output["day"] = "count" }, "derived"},
		"output unmapped":            {func(c *CapabilityPin, _ *toolFacts) { delete(c.Output, "busy.end") }, `"busy.end"`},
		"two outputs one tool field": {func(c *CapabilityPin, _ *toolFacts) { c.Output["busy.end"] = "events.begin" }, `same tool field`},
		"element not under the list": {func(c *CapabilityPin, _ *toolFacts) { c.Output["busy.end"] = "nested.events.until" }, "under"},
		"unknown tool output": {func(c *CapabilityPin, _ *toolFacts) {
			c.Output = map[string]string{"busy": "items", "busy.start": "items.begin", "busy.end": "items.until"}
		}, `no output field "items"`},
		"unknown nested tool output": {func(c *CapabilityPin, _ *toolFacts) { c.Output["busy.end"] = "events.stop" }, `no output field "events.stop"`},
		"path crosses a list": {func(c *CapabilityPin, _ *toolFacts) {
			c.Output = map[string]string{"busy": "groups.events", "busy.start": "groups.events.begin", "busy.end": "groups.events.until"}
		}, `no output field "groups.events"`},
		"busy is not a list": {func(c *CapabilityPin, _ *toolFacts) {
			c.Output = map[string]string{"busy": "count", "busy.start": "count.begin", "busy.end": "count.until"}
		}, "list"},
		"owner declares write":  {func(c *CapabilityPin, _ *toolFacts) { c.Access = "write" }, "reads"},
		"server says it writes": {func(_ *CapabilityPin, f *toolFacts) { f.annotations["readOnlyHint"] = false }, "readOnlyHint"},
		"no hint is a write":    {func(_ *CapabilityPin, f *toolFacts) { f.annotations = nil }, "readOnlyHint"},
	} {
		pin, tool := busyPin(), busyTool()
		tc.change(&pin, &tool)
		err := checkCapability(pin, tool)
		if !errors.Is(err, core.ErrInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want ErrInvalid with %q", name, err, tc.want)
		}
	}
}

func TestSameSpecIgnoresTheOrderOfCapabilities(t *testing.T) {
	a, b := busySpec(), busySpec()
	other := busyPin()
	other.Capability = "z.other"
	a.Capabilities = []CapabilityPin{busyPin(), other}
	b.Capabilities = []CapabilityPin{other, busyPin()}
	if !sameSpec(a, b) {
		t.Fatal("the order of the entries made two specs differ")
	}
	empty := busySpec()
	empty.Capabilities[0].Output = map[string]string{}
	unset := busySpec()
	unset.Capabilities[0].Output = nil
	if !sameSpec(empty, unset) {
		t.Fatal("an empty mapping differs from none")
	}
	b.Capabilities[0].Input = map[string]string{"from": "zone", "to": "start"}
	b.Capabilities[1].Input = map[string]string{"from": "zone", "to": "start"}
	if sameSpec(a, b) {
		t.Fatal("another mapping is the same spec")
	}
}

func TestCreateAgentDigestTellsCapabilitiesApart(t *testing.T) {
	digest := func(change func(*CapabilityPin)) string {
		s := busySpec()
		change(&s.Capabilities[0])
		d, err := createAgentDigest(CreateAgent{Name: "a", Spec: s})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if digest(func(*CapabilityPin) {}) == digest(func(c *CapabilityPin) { c.Input = map[string]string{"from": "zone", "to": "start"} }) {
		t.Fatal("other capabilities digest the same")
	}
}
