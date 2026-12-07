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

// The rules a request must meet are declared on the messages in skills.proto (buf.validate) and checked by
// protovalidate on every transport. These tests pin the declaration. Rules that read stored state (the version) stay in
// the service.

func validSkill() *controlplanev1.SkillSpec {
	return &controlplanev1.SkillSpec{Name: "refund-policy", Scope: "team", Instructions: "Explain refunds", Modality: "text", Channels: []string{"web"}}
}

func TestAValidSkillRequestPasses(t *testing.T) {
	features, _ := structpb.NewStruct(map[string]any{"contextDependent": true})
	rich := validSkill()
	rich.Description = "A skill"
	rich.Modality = "both"
	rich.Channels = []string{"web", "phone"}
	rich.Examples = []string{"refund my order"}
	rich.Features = features
	rich.ToolIds = []string{"t1", "t2"}
	for name, message := range map[string]proto.Message{
		"create":                     &controlplanev1.CreateSkillRequest{AccountId: "a", Spec: validSkill()},
		"create rich":                &controlplanev1.CreateSkillRequest{AccountId: "a", Spec: rich},
		"update":                     &controlplanev1.UpdateSkillRequest{AccountId: "a", SkillId: "s", Spec: validSkill(), ExpectedVersion: new(int32(3))},
		"a bare spec":                &controlplanev1.CreateSkillRequest{AccountId: "a", Spec: &controlplanev1.SkillSpec{Name: "x", Instructions: "i"}},
		"a one character name":       &controlplanev1.CreateSkillRequest{AccountId: "a", Spec: &controlplanev1.SkillSpec{Name: "a", Instructions: "i"}},
		"list":                       &controlplanev1.ListSkillsRequest{AccountId: "a", Query: "refund", Scope: "personal", PageSize: 15, PageToken: "token", OrderBy: "name desc"},
		"list with a huge page size": &controlplanev1.ListSkillsRequest{AccountId: "a", PageSize: 1000},
		"get":                        &controlplanev1.GetSkillRequest{AccountId: "a", SkillId: "s", Version: 2},
		"versions":                   &controlplanev1.ListSkillVersionsRequest{AccountId: "a", SkillId: "s"},
		"duplicate":                  &controlplanev1.DuplicateSkillRequest{AccountId: "a", SkillId: "s"},
		"delete with a version":      &controlplanev1.DeleteSkillRequest{AccountId: "a", SkillId: "s", ExpectedVersion: new(int32(2))},
		"delete forced":              &controlplanev1.DeleteSkillRequest{AccountId: "a", SkillId: "s", Force: true},
	} {
		if err := validate(t, message); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestASkillSpecThatBreaksARuleIsRefusedNamingTheField(t *testing.T) {
	cases := map[string]struct {
		change func(*controlplanev1.SkillSpec)
		field  string
	}{
		"empty name":                  {func(s *controlplanev1.SkillSpec) { s.Name = "" }, "name"},
		"name with a capital":         {func(s *controlplanev1.SkillSpec) { s.Name = "Refund" }, "name"},
		"name with a space":           {func(s *controlplanev1.SkillSpec) { s.Name = "refund policy" }, "name"},
		"name with an underscore":     {func(s *controlplanev1.SkillSpec) { s.Name = "refund_policy" }, "name"},
		"name starting with a hyphen": {func(s *controlplanev1.SkillSpec) { s.Name = "-refund" }, "name"},
		"name ending with a hyphen":   {func(s *controlplanev1.SkillSpec) { s.Name = "refund-" }, "name"},
		"name with a double hyphen":   {func(s *controlplanev1.SkillSpec) { s.Name = "refund--policy" }, "name"},
		"name over 64 characters":     {func(s *controlplanev1.SkillSpec) { s.Name = strings.Repeat("a", 65) }, "name"},
		"empty instructions":          {func(s *controlplanev1.SkillSpec) { s.Instructions = "" }, "instructions"},
		"instructions of absurd size": {func(s *controlplanev1.SkillSpec) { s.Instructions = strings.Repeat("c", 300000) }, "instructions"},
		"unknown modality":            {func(s *controlplanev1.SkillSpec) { s.Modality = "video" }, "modality"},
		"unknown scope":               {func(s *controlplanev1.SkillSpec) { s.Scope = "global" }, "scope"},
		"repeated channel":            {func(s *controlplanev1.SkillSpec) { s.Channels = []string{"web", "web"} }, "channels"},
		"empty channel":               {func(s *controlplanev1.SkillSpec) { s.Channels = []string{""} }, "channels"},
		"too many channels":           {func(s *controlplanev1.SkillSpec) { s.Channels = manyDistinct(21) }, "channels"},
		"too many examples":           {func(s *controlplanev1.SkillSpec) { s.Examples = manyDistinct(201) }, "examples"},
		"empty example":               {func(s *controlplanev1.SkillSpec) { s.Examples = []string{""} }, "examples"},
		"description of absurd size":  {func(s *controlplanev1.SkillSpec) { s.Description = strings.Repeat("d", 5000) }, "description"},
		"too many tools":              {func(s *controlplanev1.SkillSpec) { s.ToolIds = manyDistinct(101) }, "tool_ids"},
		"a tool twice":                {func(s *controlplanev1.SkillSpec) { s.ToolIds = []string{"t1", "t1"} }, "tool_ids"},
		"an empty tool id":            {func(s *controlplanev1.SkillSpec) { s.ToolIds = []string{""} }, "tool_ids"},
	}
	for name, c := range cases {
		spec := validSkill()
		c.change(spec)
		err := validate(t, &controlplanev1.CreateSkillRequest{AccountId: "a", Spec: spec})
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: the error does not name %q: %v", name, c.field, err)
		}
	}
}

func manyDistinct(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = strings.Repeat("x", i+1)
	}
	return out
}

func TestEverySkillRequestNeedsItsIdentifiersAndSaneParameters(t *testing.T) {
	for name, message := range map[string]proto.Message{
		"list without account":        &controlplanev1.ListSkillsRequest{},
		"list with a bad scope":       &controlplanev1.ListSkillsRequest{AccountId: "a", Scope: "x"},
		"list with a negative size":   &controlplanev1.ListSkillsRequest{AccountId: "a", PageSize: -1},
		"list with a long token":      &controlplanev1.ListSkillsRequest{AccountId: "a", PageToken: strings.Repeat("t", 2000)},
		"list with a long order":      &controlplanev1.ListSkillsRequest{AccountId: "a", OrderBy: strings.Repeat("o", 300)},
		"list with a long query":      &controlplanev1.ListSkillsRequest{AccountId: "a", Query: strings.Repeat("q", 300)},
		"get without skill":           &controlplanev1.GetSkillRequest{AccountId: "a"},
		"get with a negative version": &controlplanev1.GetSkillRequest{AccountId: "a", SkillId: "s", Version: -1},
		"versions without account":    &controlplanev1.ListSkillVersionsRequest{SkillId: "s"},
		"create without spec":         &controlplanev1.CreateSkillRequest{AccountId: "a"},
		"create without account":      &controlplanev1.CreateSkillRequest{Spec: validSkill()},
		"update without skill":        &controlplanev1.UpdateSkillRequest{AccountId: "a", Spec: validSkill(), ExpectedVersion: new(int32(1))},
		"update without spec":         &controlplanev1.UpdateSkillRequest{AccountId: "a", SkillId: "s", ExpectedVersion: new(int32(1))},
		"update without a version":    &controlplanev1.UpdateSkillRequest{AccountId: "a", SkillId: "s", Spec: validSkill()},
		"duplicate without skill":     &controlplanev1.DuplicateSkillRequest{AccountId: "a"},
		"delete without account":      &controlplanev1.DeleteSkillRequest{SkillId: "s", Force: true},
		"delete without a version":    &controlplanev1.DeleteSkillRequest{AccountId: "a", SkillId: "s"},
		"update with version 0":       &controlplanev1.UpdateSkillRequest{AccountId: "a", SkillId: "s", Spec: validSkill(), ExpectedVersion: new(int32(0))},
	} {
		if err := validate(t, message); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A forced update does not name the version it was built on.
	forced := &controlplanev1.UpdateSkillRequest{AccountId: "a", SkillId: "s", Spec: validSkill(), Force: true}
	if err := validate(t, forced); err != nil {
		t.Errorf("a forced update without an expected version: %v", err)
	}
}
