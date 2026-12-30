// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// uuidShapedNames reads the one case table of issue #230 (runtime/controlplane/core/testdata), so the CEL rule of the
// protos and the Go rule cannot drift.
func uuidShapedNames(t *testing.T) (refused, accepted []string) {
	t.Helper()
	raw, err := os.ReadFile("../core/testdata/uuid-shaped-names.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct{ Refused, Accepted []string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	return cases.Refused, cases.Accepted
}

// withName is every request of issues #230, #478 and #675 that names a resource, with the given name or slug.
func withName(name string) map[string]proto.Message {
	prompt, skill, model, server := validPrompt(), validSkill(), validModel(), validMcpServer()
	prompt.Name, skill.Name, model.Name, server.Name = name, name, name, name
	return map[string]proto.Message{
		"create agent":                 &controlplanev1.CreateAgentRequest{AccountId: "a", Name: name, Spec: validAgentSpec()},
		"rename agent":                 &controlplanev1.UpdateAgentRequest{AccountId: "a", AgentId: "x", Name: name, Force: true},
		"prompt":                       prompt,
		"skill":                        skill,
		"model":                        model,
		"mcp server":                   server,
		"create fleet":                 &controlplanev1.CreateFleetRequest{Name: name, FleetClass: "nonprod"},
		"create platform team account": &controlplanev1.CreatePlatformTeamAccountRequest{Name: "Team", Slug: name},
		"put runtime pool":             &controlplanev1.PutRuntimePoolRequest{FleetId: "f", Name: name},
		"create persona":               &controlplanev1.CreatePersonaRequest{AccountId: "a", Spec: &controlplanev1.PersonaSpec{Name: name}},
		"update persona":               &controlplanev1.UpdatePersonaRequest{AccountId: "a", PersonaId: "p", Spec: &controlplanev1.PersonaSpec{Name: name}, Force: true},
	}
}

// A name shaped like an id, in any case, breaks the CEL rule name.not_uuid (slug.not_uuid for an account), and the
// message names the rule.
func TestANameThatLooksLikeAnIdBreaksTheCELRule(t *testing.T) {
	refused, _ := uuidShapedNames(t)
	for _, name := range refused {
		for kind, message := range withName(name) {
			err := validate(t, message)
			if err == nil || !brokeNotUUID(err) || !strings.Contains(err.Error(), "must not look like an id") {
				t.Errorf("%s named %q: %v, want the not_uuid rule with its message", kind, name, err)
			}
		}
	}
}

// Names that only come near an id do not break the CEL rule (other rules of a kind may still refuse them).
func TestANameThatOnlyComesNearAnIdKeepsTheCELRule(t *testing.T) {
	_, accepted := uuidShapedNames(t)
	for _, name := range accepted {
		for kind, message := range withName(name) {
			if err := validate(t, message); brokeNotUUID(err) {
				t.Errorf("%s named %q breaks the not_uuid rule: %v", kind, name, err)
			}
		}
	}
}

// brokeNotUUID reports whether err holds a violation of the rule name.not_uuid or slug.not_uuid.
func brokeNotUUID(err error) bool {
	var invalid *protovalidate.ValidationError
	if !errors.As(err, &invalid) {
		return false
	}
	for _, v := range invalid.Violations {
		if id := v.Proto.GetRuleId(); id == "name.not_uuid" || id == "slug.not_uuid" {
			return true
		}
	}
	return false
}

// The persona rule sits on the create and update requests only (#675): a PersonaSpec on its own, as an evaluation
// persona file or a resumed job carries it, keeps a name shaped like an id.
func TestAPersonaSpecAloneKeepsANameShapedLikeAnId(t *testing.T) {
	refused, _ := uuidShapedNames(t)
	for _, name := range refused {
		if err := validate(t, &controlplanev1.PersonaSpec{Name: name}); err != nil {
			t.Errorf("persona spec named %q: %v, want valid", name, err)
		}
	}
}
