// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The rules of an agent request are declared on the messages in platform.proto and checked by protovalidate on every
// transport, before any service runs: the name, the lengths, the scope, the limits of a spec and of a server pin.

func validAgentSpec() *controlplanev1.AgentSpec {
	return &controlplanev1.AgentSpec{
		ModelVersionId:  "m",
		McpServers:      []*controlplanev1.McpServerPin{{ServerId: "srv", Tools: []string{"lookup"}}},
		SkillVersionIds: []string{"s1"},
	}
}

func TestAnAgentRequestThatMeetsTheRulesPasses(t *testing.T) {
	for name, message := range map[string]proto.Message{
		"create":              &controlplanev1.CreateAgentRequest{AccountId: "a", Name: "support", Spec: validAgentSpec()},
		"create, every field": &controlplanev1.CreateAgentRequest{AccountId: "a", Name: "a1-b2", Description: "d", Category: "ops", Scope: "personal", Spec: validAgentSpec()},
		"rename":              &controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "support", ExpectedVersion: new(int32(1))},
		"rename forced":       &controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "support", Force: true},
		"make public":         &controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "support", Visibility: "public", Force: true},
		"make internal":       &controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "support", Visibility: "internal", Force: true},
		"delete":              &controlplanev1.DeleteAgentRequest{AccountId: "a", AgentId: "x", ExpectedVersion: new(int32(3))},
		"delete forced":       &controlplanev1.DeleteAgentRequest{AccountId: "a", AgentId: "x", Force: true},
		"duplicate":           &controlplanev1.DuplicateAgentRequest{AccountId: "a", AgentId: "x", Personal: true},
		"list with filters":   &controlplanev1.ListAgentsRequest{AccountId: "a", Query: "bill", Scope: "team", Category: "ops", PageSize: 100, PageToken: "token", OrderBy: "name desc"},
		"a page size over 100 is served with 100": &controlplanev1.ListAgentsRequest{AccountId: "a", PageSize: 5000},
		"a pin names a version":                   &controlplanev1.CreateAgentRequest{AccountId: "a", Name: "support", Spec: &controlplanev1.AgentSpec{ModelVersionId: "m", McpServers: []*controlplanev1.McpServerPin{{ServerId: "s", ServerVersionId: "v"}}}},
	} {
		if err := validate(t, message); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnAgentRequestThatBreaksARuleIsRefusedNamingIt(t *testing.T) {
	tooLong := strings.Repeat("x", 65)
	many := make([]string, 101)
	for i := range many {
		many[i] = strings.Repeat("a", 3) + string(rune('a'+i%26)) + strings.Repeat("b", i/26+1)
	}
	spec := func(change func(*controlplanev1.AgentSpec)) *controlplanev1.AgentSpec {
		s := validAgentSpec()
		change(s)
		return s
	}
	create := func(name string, s *controlplanev1.AgentSpec) *controlplanev1.CreateAgentRequest {
		return &controlplanev1.CreateAgentRequest{AccountId: "a", Name: name, Spec: s}
	}
	for name, c := range map[string]struct {
		message proto.Message
		field   string
	}{
		"an empty name":                {create("", validAgentSpec()), "name"},
		"an upper case name":           {create("Support", validAgentSpec()), "name"},
		"a name that ends in a hyphen": {create("support-", validAgentSpec()), "name"},
		"two hyphens":                  {create("a--b", validAgentSpec()), "name"},
		"a name over 64":               {create(tooLong, validAgentSpec()), "name"},
		"no spec":                      {&controlplanev1.CreateAgentRequest{AccountId: "a", Name: "ok"}, "spec"},
		"no model":                     {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.ModelVersionId = "" })), "model_version_id"},
		"an unknown scope":             {&controlplanev1.CreateAgentRequest{AccountId: "a", Name: "ok", Scope: "shared", Spec: validAgentSpec()}, "scope"},
		"a long description":           {&controlplanev1.CreateAgentRequest{AccountId: "a", Name: "ok", Description: strings.Repeat("d", 2001), Spec: validAgentSpec()}, "description"},
		"a long category":              {&controlplanev1.CreateAgentRequest{AccountId: "a", Name: "ok", Category: tooLong, Spec: validAgentSpec()}, "category"},
		"a hot temperature":            {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.Temperature = new(2.5) })), "temperature"},
		"no steps":                     {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.MaxSteps = new(int32(0)) })), "max_steps"},
		"too many steps":               {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.MaxSteps = new(int32(51)) })), "max_steps"},
		"an unknown execution type":    {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.ExecutionType = "swarm" })), "execution_type"},
		"a repeated skill":             {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.SkillVersionIds = []string{"s", "s"} })), "skill_version_ids"},
		"too many skills":              {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.SkillVersionIds = many })), "skill_version_ids"},
		"a pin that names no server":   {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.McpServers = []*controlplanev1.McpServerPin{{}} })), "server_id"},
		"a tool repeated in a pin":     {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.McpServers[0].Tools = []string{"a", "a"} })), "tools"},
		"an empty tool name":           {create("ok", spec(func(s *controlplanev1.AgentSpec) { s.McpServers[0].Tools = []string{""} })), "tools"},
		"too many servers": {create("ok", spec(func(s *controlplanev1.AgentSpec) {
			s.McpServers = make([]*controlplanev1.McpServerPin, 51)
			fillPins(s.McpServers)
		})), "mcp_servers"},
		"a rename with no version":      {&controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "ok"}, "expected_version"},
		"a rename on version 0":         {&controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "ok", ExpectedVersion: new(int32(0))}, "expected_version"},
		"an unknown visibility":         {&controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "ok", Visibility: "secret", Force: true}, "visibility"},
		"a visibility in capitals":      {&controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "ok", Visibility: "Public", Force: true}, "visibility"},
		"a rename to an invalid name":   {&controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: "No", Force: true}, "name"},
		"a delete with no version":      {&controlplanev1.DeleteAgentRequest{AccountId: "a", AgentId: "x"}, "expected_version"},
		"a delete on a negative number": {&controlplanev1.DeleteAgentRequest{AccountId: "a", AgentId: "x", ExpectedVersion: new(int32(-1)), Force: true}, "expected_version"},
		"a list with an unknown scope":  {&controlplanev1.ListAgentsRequest{AccountId: "a", Scope: "all"}, "scope"},
		"a duplicate of nothing":        {&controlplanev1.DuplicateAgentRequest{AccountId: "a"}, "agent_id"},
	} {
		err := validate(t, c.message)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: the refusal does not name %q: %v", name, c.field, err)
		}
	}
}

func fillPins(pins []*controlplanev1.McpServerPin) {
	for i := range pins {
		pins[i] = &controlplanev1.McpServerPin{ServerId: "s"}
	}
}
