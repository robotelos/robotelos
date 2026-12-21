// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/firebase/genkit/go/ai"
)

func TestNormalizeToolResponseRejectsDuplicateProviderCallIDs(t *testing.T) {
	model := &Models{}
	spec := ToolSpec{ID: "weather.lookup.v1", Name: "lookup_weather", InputSchema: []byte(`{"type":"object","required":["city"],"properties":{"city":{"type":"string"}},"additionalProperties":false}`)}
	toolByName := map[string]ToolSpec{spec.Name: spec}
	request := func() *ai.Part {
		return ai.NewToolRequestPart(&ai.ToolRequest{
			Name: "lookup_weather", Ref: "provider-call-7",
			Input: map[string]any{"city": "Berlin"},
		})
	}
	response := &ai.ModelResponse{Message: &ai.Message{Role: ai.RoleModel, Content: []*ai.Part{
		ai.NewTextPart("intermediate text"), request(), request(),
	}}}
	if _, err := model.normalizeToolResponse(response, toolStep{toolByName: toolByName}); err == nil {
		t.Fatal("duplicate provider call ids were accepted")
	}
}

func TestWithoutToolsARequestWithoutProviderIdGetsTheRoundAndIndexId(t *testing.T) {
	model := &Models{}
	response := &ai.ModelResponse{Message: &ai.Message{Role: ai.RoleModel, Content: []*ai.Part{
		ai.NewToolRequestPart(&ai.ToolRequest{Name: "anything", Input: map[string]any{"a": 1}}),
		ai.NewToolRequestPart(&ai.ToolRequest{Name: "other", Ref: "provider-1"}),
	}}}
	got, err := model.normalizeToolResponse(response, toolStep{round: 4})
	if err != nil || len(got.Requests) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got.Requests[0].CallID != "tool-call-4-0" || got.Requests[1].CallID != "provider-1" || string(got.Requests[0].Input) != `{"a":1}` {
		t.Errorf("%+v", got.Requests)
	}
}

// The replay of a call that was sent checks the arguments as the engine did before it sent them: one JSON
// object within bounds. Whether they fit the schema was the business of the MCP server.
func TestTheReplayOfASentCallChecksOnlyTheArguments(t *testing.T) {
	spec := ToolSpec{ID: "weather.lookup.v1", Name: "lookup_weather", InputSchema: []byte(`{"type":"object","required":["city"],"properties":{"city":{"type":"string"}},"additionalProperties":false}`)}
	toolByName := map[string]ToolSpec{spec.Name: spec}
	replay := func(input string) ([]*ai.Message, error) {
		return buildToolMessages(ToolModelRequest{System: "s", Prompt: "p", History: []ToolExchange{{
			Requests: []ToolCall{{CallID: "c1", ToolID: spec.ID, Name: spec.Name, Input: []byte(input)}},
			Results:  []ToolResult{{CallID: "c1", ToolID: spec.ID, Name: spec.Name, Output: []byte(`{"ok":true}`)}},
		}}}, toolByName)
	}
	for name, c := range map[string]struct {
		input   string
		want    string // the arguments as replayed; "" = refused
		refused bool
	}{
		"an object that fits":              {input: `{"city":"Rome"}`, want: `{"city":"Rome"}`},
		"an object that breaks the schema": {input: `{"city":5,"zip":1}`, want: `{"city":5,"zip":1}`},
		"the empty object":                 {input: `{}`, want: `{}`},
		"null":                             {input: `null`, want: `{}`},
		"no arguments":                     {input: ``, want: `{}`},
		"an array":                         {input: `["x"]`, refused: true},
		"a string":                         {input: `"x"`, refused: true},
		"over 64 KiB":                      {input: `{"a":"` + strings.Repeat("x", 64*1024) + `"}`, refused: true},
		"nested over 64 levels":            {input: strings.Repeat(`{"a":`, 70) + `1` + strings.Repeat(`}`, 70), refused: true},
	} {
		messages, err := replay(c.input)
		if c.refused {
			if err == nil {
				t.Errorf("%s: replayed", name)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var got map[string]any
		for _, part := range messages[2].Content {
			if part.ToolRequest != nil {
				got = part.ToolRequest.Input.(map[string]any)
			}
		}
		raw, _ := json.Marshal(got)
		if got == nil || string(raw) != c.want {
			t.Errorf("%s: replayed %s, want %s", name, raw, c.want)
		}
	}
}

// A non-object argument that a provider hands on is passed to the engine, which refuses it: the adapter does not
// fail the step.
func TestARequestWithArgumentsThatAreNoObjectIsHandedOn(t *testing.T) {
	model := &Models{}
	spec := ToolSpec{ID: "weather.lookup.v1", Name: "lookup_weather", InputSchema: []byte(`{"type":"object"}`)}
	response := &ai.ModelResponse{Message: &ai.Message{Role: ai.RoleModel, Content: []*ai.Part{
		ai.NewToolRequestPart(&ai.ToolRequest{Name: "lookup_weather", Ref: "c1", Input: []any{"x"}}),
		ai.NewToolRequestPart(&ai.ToolRequest{Name: "other", Ref: "c2", Input: map[string]any{"a": 1}}),
	}}}
	got, err := model.normalizeToolResponse(response, toolStep{toolByName: map[string]ToolSpec{spec.Name: spec}})
	if err != nil || len(got.Requests) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if string(got.Requests[0].Input) != `["x"]` || got.Requests[0].ToolID != spec.ID || got.Requests[1].ToolID != "" || got.Requests[1].Name != "other" {
		t.Errorf("%+v", got.Requests)
	}
}

func TestPreparingAStepWithTwoToolsOfOneNameIsRefused(t *testing.T) {
	model := &Models{cfg: Config{ReAct: Spec{Name: "m"}}}
	tool := ToolSpec{ID: "a", Name: "same", InputSchema: []byte(`{"type":"object"}`)}
	other := ToolSpec{ID: "b", Name: "same", InputSchema: []byte(`{"type":"object"}`)}
	if _, err := model.prepareTools(ToolModelRequest{System: "s", Prompt: "p", Tools: []ToolSpec{tool, other}}); err == nil {
		t.Fatal("two tools of one name were accepted")
	}
}
