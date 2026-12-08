// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding

import (
	"encoding/json"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

// PromptArgumentsExtension is the URI of the card extension that lists an agent's arguments and
// output contract. It is a Robotelos extension: a caller that ignores it still sees a valid card.
const PromptArgumentsExtension = "https://robotelos.dev/a2a/ext/prompt-arguments/v1"

const (
	protocolVersion = "1.0"
	bearerScheme    = "bearer"
	mimeText        = "text/plain"
	mimeJSON        = "application/json"
)

// buildCard maps an Agent to an A2A card. baseURL is the endpoint of this agent.
func buildCard(a Agent, endpoint string) a2a.AgentCard {
	in := []string{mimeText}
	if len(a.Args) > 0 {
		in = append(in, mimeJSON)
	}
	out := []string{mimeText}
	if a.Output.structured() {
		out = []string{mimeJSON}
	}
	card := a2a.AgentCard{
		Name:        a.Name,
		Description: a.Description,
		Version:     a.Version,
		SupportedInterfaces: []*a2a.AgentInterface{{
			URL: endpoint, ProtocolBinding: a2a.TransportProtocolJSONRPC, ProtocolVersion: protocolVersion,
		}},
		// Nothing but the card is served yet, so nothing else is claimed.
		Capabilities:      a2a.AgentCapabilities{Streaming: false, PushNotifications: false},
		DefaultInputModes: in, DefaultOutputModes: out,
		Skills: []a2a.AgentSkill{{
			ID: a.Name, Name: a.Name, Description: a.Description, Tags: []string{},
			InputModes: in, OutputModes: out,
		}},
		SecuritySchemes: a2a.NamedSecuritySchemes{
			bearerScheme: a2a.HTTPAuthSecurityScheme{Scheme: "Bearer"},
		},
		SecurityRequirements: a2a.SecurityRequirementsOptions{
			{bearerScheme: a2a.SecuritySchemeScopes{}},
		},
	}
	if ext, ok := contractExtension(a); ok {
		card.Capabilities.Extensions = []a2a.AgentExtension{ext}
	}
	return card
}

// contractExtension describes the arguments and the output contract. It is absent when the agent
// takes no arguments and answers in text: there is nothing to say. It is required when an
// argument is, because a caller that does not know the arguments cannot call the agent.
func contractExtension(a Agent) (a2a.AgentExtension, bool) {
	if len(a.Args) == 0 && !a.Output.structured() {
		return a2a.AgentExtension{}, false
	}
	args := make([]map[string]any, 0, len(a.Args))
	required := false
	for _, x := range a.Args {
		args = append(args, map[string]any{"name": x.Name, "description": x.Description, "required": x.Required})
		required = required || x.Required
	}
	mode := a.Output.Mode
	if mode == "" {
		mode = OutputText
	}
	output := map[string]any{"mode": string(mode), "strict": a.Output.Strict}
	if len(a.Output.Schema) > 0 && json.Valid(a.Output.Schema) {
		output["schema"] = a.Output.Schema
	}
	switch mode {
	case OutputEnum:
		output["values"] = append([]string{}, a.Output.EnumValues...)
		output["wrapField"] = "value"
	case OutputArray:
		output["wrapField"] = "items"
	}
	return a2a.AgentExtension{
		URI:         PromptArgumentsExtension,
		Description: "Arguments the agent takes and the shape of its answer.",
		Required:    required,
		Params:      map[string]any{"arguments": args, "output": output},
	}, true
}
