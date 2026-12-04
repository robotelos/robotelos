// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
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
	got, err := model.normalizeToolResponse(response, toolStep{noTools: true, round: 4})
	if err != nil || len(got.Requests) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got.Requests[0].CallID != "tool-call-4-0" || got.Requests[1].CallID != "provider-1" || string(got.Requests[0].Input) != `{"a":1}` {
		t.Errorf("%+v", got.Requests)
	}
}
