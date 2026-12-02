// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The rules a request must meet are declared on the messages in prompts.proto (buf.validate) and checked by
// protovalidate on every transport. These tests pin the declaration. Rules that read several fields (the
// output contract) or stored state (the version, the type a personality keeps) stay in the service.

func validPrompt() *controlplanev1.PromptSpec {
	return &controlplanev1.PromptSpec{Name: "support-agent", PromptType: "chat", Scope: "team", Content: "Hello {{name}}"}
}

func TestAValidPromptRequestPasses(t *testing.T) {
	args, _ := structpb.NewStruct(map[string]any{"name": "name", "required": true})
	rich := validPrompt()
	rich.Description = "A prompt"
	rich.Args = []*structpb.Struct{args}
	rich.OutputMode = "enum"
	rich.OutputEnumValues = []string{"yes", "no"}
	for name, message := range map[string]proto.Message{
		"create":                     &controlplanev1.CreatePromptRequest{AccountId: "a", Spec: validPrompt()},
		"create rich":                &controlplanev1.CreatePromptRequest{AccountId: "a", Spec: rich},
		"update":                     &controlplanev1.UpdatePromptRequest{AccountId: "a", PromptId: "p", Spec: validPrompt(), ExpectedVersion: new(int32(3))},
		"a bare spec":                &controlplanev1.CreatePromptRequest{AccountId: "a", Spec: &controlplanev1.PromptSpec{Name: "x", Content: "c"}},
		"a one character name":       &controlplanev1.CreatePromptRequest{AccountId: "a", Spec: &controlplanev1.PromptSpec{Name: "a", Content: "c"}},
		"list":                       &controlplanev1.ListPromptsRequest{AccountId: "a", Query: "greet", Scope: "personal", PromptType: "chat", PageSize: 15, PageToken: "token", OrderBy: "name desc"},
		"list with a huge page size": &controlplanev1.ListPromptsRequest{AccountId: "a", PageSize: 1000},
		"get":                        &controlplanev1.GetPromptRequest{AccountId: "a", PromptId: "p", Version: 2},
		"versions":                   &controlplanev1.ListPromptVersionsRequest{AccountId: "a", PromptId: "p"},
		"duplicate":                  &controlplanev1.DuplicatePromptRequest{AccountId: "a", PromptId: "p"},
		"delete with a version":      &controlplanev1.DeletePromptRequest{AccountId: "a", PromptId: "p", ExpectedVersion: new(int32(2))},
		"delete forced":              &controlplanev1.DeletePromptRequest{AccountId: "a", PromptId: "p", Force: true},
	} {
		if err := validate(t, message); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestASpecThatBreaksARuleIsRefusedNamingTheField(t *testing.T) {
	cases := map[string]struct {
		change func(*controlplanev1.PromptSpec)
		field  string
	}{
		"empty name":                  {func(s *controlplanev1.PromptSpec) { s.Name = "" }, "name"},
		"name with a capital":         {func(s *controlplanev1.PromptSpec) { s.Name = "Support" }, "name"},
		"name with a space":           {func(s *controlplanev1.PromptSpec) { s.Name = "support agent" }, "name"},
		"name with an underscore":     {func(s *controlplanev1.PromptSpec) { s.Name = "support_agent" }, "name"},
		"name starting with a hyphen": {func(s *controlplanev1.PromptSpec) { s.Name = "-support" }, "name"},
		"name ending with a hyphen":   {func(s *controlplanev1.PromptSpec) { s.Name = "support-" }, "name"},
		"name with a double hyphen":   {func(s *controlplanev1.PromptSpec) { s.Name = "support--agent" }, "name"},
		"name over 64 characters":     {func(s *controlplanev1.PromptSpec) { s.Name = strings.Repeat("a", 65) }, "name"},
		"empty content":               {func(s *controlplanev1.PromptSpec) { s.Content = "" }, "content"},
		"content of absurd size":      {func(s *controlplanev1.PromptSpec) { s.Content = strings.Repeat("c", 300000) }, "content"},
		"unknown type":                {func(s *controlplanev1.PromptSpec) { s.PromptType = "system" }, "prompt_type"},
		"unknown scope":               {func(s *controlplanev1.PromptSpec) { s.Scope = "global" }, "scope"},
		"unknown output mode":         {func(s *controlplanev1.PromptSpec) { s.OutputMode = "xml" }, "output_mode"},
		"empty enum value":            {func(s *controlplanev1.PromptSpec) { s.OutputEnumValues = []string{"a", ""} }, "output_enum_values"},
		"repeated enum value":         {func(s *controlplanev1.PromptSpec) { s.OutputEnumValues = []string{"a", "a"} }, "output_enum_values"},
		"too many arguments":          {func(s *controlplanev1.PromptSpec) { s.Args = make([]*structpb.Struct, 65) }, "args"},
		"description of absurd size":  {func(s *controlplanev1.PromptSpec) { s.Description = strings.Repeat("d", 5000) }, "description"},
	}
	for name, c := range cases {
		spec := validPrompt()
		c.change(spec)
		err := validate(t, &controlplanev1.CreatePromptRequest{AccountId: "a", Spec: spec})
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: the error does not name %q: %v", name, c.field, err)
		}
	}
}

func TestEveryPromptRequestNeedsItsIdentifiersAndSaneParameters(t *testing.T) {
	for name, message := range map[string]proto.Message{
		"list without account":        &controlplanev1.ListPromptsRequest{},
		"list with a bad scope":       &controlplanev1.ListPromptsRequest{AccountId: "a", Scope: "x"},
		"list with a bad type":        &controlplanev1.ListPromptsRequest{AccountId: "a", PromptType: "x"},
		"list with a negative size":   &controlplanev1.ListPromptsRequest{AccountId: "a", PageSize: -1},
		"list with a long token":      &controlplanev1.ListPromptsRequest{AccountId: "a", PageToken: strings.Repeat("t", 2000)},
		"list with a long order":      &controlplanev1.ListPromptsRequest{AccountId: "a", OrderBy: strings.Repeat("o", 300)},
		"list with a long query":      &controlplanev1.ListPromptsRequest{AccountId: "a", Query: strings.Repeat("q", 300)},
		"get without prompt":          &controlplanev1.GetPromptRequest{AccountId: "a"},
		"get with a negative version": &controlplanev1.GetPromptRequest{AccountId: "a", PromptId: "p", Version: -1},
		"versions without account":    &controlplanev1.ListPromptVersionsRequest{PromptId: "p"},
		"create without spec":         &controlplanev1.CreatePromptRequest{AccountId: "a"},
		"create without account":      &controlplanev1.CreatePromptRequest{Spec: validPrompt()},
		"update without prompt":       &controlplanev1.UpdatePromptRequest{AccountId: "a", Spec: validPrompt(), ExpectedVersion: new(int32(1))},
		"update without spec":         &controlplanev1.UpdatePromptRequest{AccountId: "a", PromptId: "p", ExpectedVersion: new(int32(1))},
		"update without a version":    &controlplanev1.UpdatePromptRequest{AccountId: "a", PromptId: "p", Spec: validPrompt()},
		"duplicate without prompt":    &controlplanev1.DuplicatePromptRequest{AccountId: "a"},
		"delete without account":      &controlplanev1.DeletePromptRequest{PromptId: "p", Force: true},
		"delete without a version":    &controlplanev1.DeletePromptRequest{AccountId: "a", PromptId: "p"},
		"update with version 0":       &controlplanev1.UpdatePromptRequest{AccountId: "a", PromptId: "p", Spec: validPrompt(), ExpectedVersion: new(int32(0))},
	} {
		if err := validate(t, message); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A forced update does not name the version it was built on.
	forced := &controlplanev1.UpdatePromptRequest{AccountId: "a", PromptId: "p", Spec: validPrompt(), Force: true}
	if err := validate(t, forced); err != nil {
		t.Errorf("a forced update without an expected version: %v", err)
	}
}
