// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The rules of a model are declared on the messages in models.proto and enforced by protovalidate on every transport.

func validModel() *controlplanev1.ModelSpec {
	return &controlplanev1.ModelSpec{Name: "gpt", Provider: "openai", ProviderModelId: "gpt-4.1", AuthStrategy: "api_key"}
}

func TestAModelThatIsWellFormedPasses(t *testing.T) {
	w := int32(1000)
	full := validModel()
	full.ModelType, full.ContextWindow, full.MaxOutputTokens = "embedding", &w, &w
	full.Labels, full.Capabilities = map[string]string{"team": "a"}, []string{"vision", "pdf"}
	for name, message := range map[string]proto.Message{
		"create a bare model": &controlplanev1.CreateModelRequest{AccountId: "a", Spec: validModel()},
		"create a full model": &controlplanev1.CreateModelRequest{AccountId: "a", Spec: full},
		"an ollama model with no credential": &controlplanev1.CreateModelRequest{AccountId: "a", Spec: &controlplanev1.ModelSpec{
			Name: "local", Provider: "ollama", ProviderModelId: "llama3", AuthStrategy: "none",
		}},
		"update with a version":  &controlplanev1.UpdateModelRequest{AccountId: "a", ModelId: "m", Spec: validModel(), ExpectedVersion: new(int32(1))},
		"update forced":          &controlplanev1.UpdateModelRequest{AccountId: "a", ModelId: "m", Spec: validModel(), Force: true},
		"archive with a version": &controlplanev1.ArchiveModelRequest{AccountId: "a", ModelId: "m", ExpectedVersion: new(int32(3))},
		"unarchive forced":       &controlplanev1.UnarchiveModelRequest{AccountId: "a", ModelId: "m", Force: true},
		"delete with a version":  &controlplanev1.DeleteModelRequest{AccountId: "a", ModelId: "m", ExpectedVersion: new(int32(3))},
		"a credential link":      &controlplanev1.CreateModelCredentialLinkRequest{AccountId: "a", ModelId: "m"},
	} {
		if err := validate(t, message); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAChangeToAModelThatNamesNoVersionAndDoesNotForceIsRefusedNamingTheRule(t *testing.T) {
	for name, message := range map[string]proto.Message{
		"update":    &controlplanev1.UpdateModelRequest{AccountId: "a", ModelId: "m", Spec: validModel()},
		"archive":   &controlplanev1.ArchiveModelRequest{AccountId: "a", ModelId: "m"},
		"unarchive": &controlplanev1.UnarchiveModelRequest{AccountId: "a", ModelId: "m"},
		"delete":    &controlplanev1.DeleteModelRequest{AccountId: "a", ModelId: "m"},
	} {
		err := validate(t, message)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), "expected_version must be at least 1 unless force is set") {
			t.Errorf("%s: the error does not name the rule: %v", name, err)
		}
	}
}

func TestTheFieldsOfAModelAreChecked(t *testing.T) {
	zero := int32(0)
	with := func(change func(*controlplanev1.ModelSpec)) *controlplanev1.CreateModelRequest {
		s := validModel()
		change(s)
		return &controlplanev1.CreateModelRequest{AccountId: "a", Spec: s}
	}
	for name, message := range map[string]proto.Message{
		"no spec":                &controlplanev1.CreateModelRequest{AccountId: "a"},
		"no account":             &controlplanev1.CreateModelRequest{Spec: validModel()},
		"an empty name":          with(func(s *controlplanev1.ModelSpec) { s.Name = "" }),
		"a name of 65":           with(func(s *controlplanev1.ModelSpec) { s.Name = strings.Repeat("n", 65) }),
		"a name with edge space": with(func(s *controlplanev1.ModelSpec) { s.Name = " gpt" }),
		"a type that is no type": with(func(s *controlplanev1.ModelSpec) { s.ModelType = "audio" }),
		"an unknown provider":    with(func(s *controlplanev1.ModelSpec) { s.Provider = "acme" }),
		"no provider model":      with(func(s *controlplanev1.ModelSpec) { s.ProviderModelId = "" }),
		"an unknown strategy":    with(func(s *controlplanev1.ModelSpec) { s.AuthStrategy = "password" }),
		"a context window of 0":  with(func(s *controlplanev1.ModelSpec) { s.ContextWindow = &zero }),
		"an output limit of 0":   with(func(s *controlplanev1.ModelSpec) { s.MaxOutputTokens = &zero }),
		"an unknown capability":  with(func(s *controlplanev1.ModelSpec) { s.Capabilities = []string{"telepathy"} }),
		"a duplicate capability": with(func(s *controlplanev1.ModelSpec) { s.Capabilities = []string{"pdf", "pdf"} }),
		"an empty label key":     with(func(s *controlplanev1.ModelSpec) { s.Labels = map[string]string{"": "x"} }),
		"a label value of 257":   with(func(s *controlplanev1.ModelSpec) { s.Labels = map[string]string{"k": strings.Repeat("v", 257)} }),
		"a negative version":     &controlplanev1.UpdateModelRequest{AccountId: "a", ModelId: "m", Spec: validModel(), ExpectedVersion: new(int32(-1))},
		"no model on a link":     &controlplanev1.CreateModelCredentialLinkRequest{AccountId: "a"},
	} {
		if err := validate(t, message); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
