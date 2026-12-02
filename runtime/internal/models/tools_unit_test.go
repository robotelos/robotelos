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
	if _, err := model.normalizeToolResponse(response, toolByName, 0); err == nil {
		t.Fatal("duplicate provider call ids were accepted")
	}
}
