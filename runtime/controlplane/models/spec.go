// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package models owns the AI models an account can use: their versions, their declared limits and capabilities, and
// the reference to the credential. It decides what a valid model is; the database repeats the same limits as
// constraints and enforces who may change one. The value of a credential is never part of this package's input or
// output: it is written at the credential intake, which asks CredentialKind to judge it.
package models

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// maxCredentialBytes is the largest credential the intake accepts: a service account file is the largest kind.
const maxCredentialBytes = 16 << 10

// Spec is what a caller states about a model. It carries no credential.
type Spec struct {
	Name            string
	ModelType       string
	Provider        string
	ProviderModelID string
	AuthStrategy    string
	AuthConfig      map[string]any
	Labels          map[string]string
	ContextWindow   *int32
	MaxOutputTokens *int32
	Capabilities    []string
}

// Model is one model with its current version.
type Model struct {
	ID              string
	Name            string
	ModelType       string
	Provider        string
	ProviderModelID string
	AuthStrategy    string
	AuthConfig      map[string]any
	Labels          map[string]string
	IsActive        bool
	ContextWindow   *int32
	MaxOutputTokens *int32
	Capabilities    []string
	// HasCredential says whether the credential intake holds a value for SecretRef. The value is never read here.
	HasCredential bool
	Version       int32
	VersionID     string // the id of the current version, which an agent version pins
	// SecretRef is the logical name of the credential (secret://models/<id>), the same for every version, so a
	// rotation changes the value behind it and nothing a release carries.
	SecretRef string
	CreatedAt time.Time
	UpdatedAt time.Time
}

const (
	// ProviderOllama is a local Ollama server; its models take AuthStrategyNone.
	ProviderOllama = "ollama"
	// AuthStrategyNone means the model has no credential and no secret reference.
	AuthStrategyNone = "none"
)

// SecretRefPrefix starts the reference of every model's credential.
const SecretRefPrefix = "secret://models/"

// SecretRefOf is the reference of a model's credential.
func SecretRefOf(modelID string) string { return SecretRefPrefix + modelID }

// normalize applies the defaults and the rules that read more than one field. The rules of single fields
// (length, allowed values, limits above zero) are declared on the messages in models.proto and enforced by
// protovalidate before a request reaches this package; the database repeats them as constraints.
func (s Spec) normalize() (Spec, error) {
	// A name shaped like an id is read as an id (issue #230); every kind refuses it on create and rename.
	if err := core.CheckNameIsNoID(s.Name); err != nil {
		return Spec{}, err
	}
	if s.ModelType == "" {
		s.ModelType = "chat"
	}
	if err := s.checkProvider(); err != nil {
		return Spec{}, err
	}
	// Never nil: a nil slice is stored as NULL, and the column does not accept it.
	s.Capabilities = append([]string{}, slices.Compact(slices.Sorted(slices.Values(s.Capabilities)))...)
	if s.Labels == nil {
		s.Labels = map[string]string{}
	}
	if s.AuthConfig == nil {
		s.AuthConfig = map[string]any{}
	}
	return s, nil
}

// versionConfig is what a version pins: the fields whose change makes a new version. A rename, new labels, a new
// model type and a rotated credential are not part of it.
type versionConfig struct {
	Provider        string
	ProviderModelID string
	AuthStrategy    string
	AuthConfig      string // JSON, as stored
	ContextWindow   *int32
	MaxOutputTokens *int32
	Capabilities    []string
}

// matches reports whether spec states the same configuration as the stored version. A stored config that
// cannot be read never matches, so the update then stores a new, readable version.
func (v versionConfig) matches(spec Spec) bool {
	var stored map[string]any
	if err := json.Unmarshal([]byte(v.AuthConfig), &stored); err != nil {
		return false
	}
	// Encoding a map sorts its keys, so equal settings give equal text whatever their order.
	storedText, err := json.Marshal(stored)
	if err != nil {
		return false
	}
	wanted, err := json.Marshal(spec.AuthConfig)
	if err != nil {
		return false
	}
	return v.Provider == spec.Provider && v.ProviderModelID == spec.ProviderModelID && v.AuthStrategy == spec.AuthStrategy &&
		bytes.Equal(storedText, wanted) && samePointer(v.ContextWindow, spec.ContextWindow) &&
		samePointer(v.MaxOutputTokens, spec.MaxOutputTokens) && slices.Equal(v.Capabilities, spec.Capabilities)
}

func samePointer(a, b *int32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// checkProvider applies what is known about a provider regardless of any runtime: a model that cannot
// exist, or that could never answer, is refused when it is stored instead of failing at its first call.
func (s Spec) checkProvider() error {
	// Anthropic offers no image model.
	if s.Provider == "anthropic" && s.ModelType == "image" {
		return core.Errorf(core.ErrInvalid, "provider anthropic has no image models; the model type is image")
	}
	// A local Ollama server takes no credential, so auth strategy none belongs to provider ollama and to nothing
	// else. The auth config needs no base URL: the gateway takes the address of the server from its own settings.
	if (s.AuthStrategy == AuthStrategyNone) != (s.Provider == ProviderOllama) {
		return core.Errorf(core.ErrInvalid, "auth strategy %s goes with provider %s and no other; an Ollama server takes no credential", AuthStrategyNone, ProviderOllama)
	}
	// Azure serves a model under a deployment of a resource. Without the endpoint and the deployment name
	// the request goes to a path Azure does not serve, and the symptom is no reply at all.
	if s.Provider == "azure" {
		for _, key := range []string{"baseURL", "deploymentName"} {
			if v, ok := s.AuthConfig[key].(string); !ok || strings.TrimSpace(v) == "" {
				return core.Errorf(core.ErrInvalid, "provider azure needs %s in the auth config", key)
			}
		}
	}
	return nil
}

// CheckCredential judges a value against the authentication strategy of the model it is for: the key itself, one
// line, for api_key, and a JSON object of the secret fields for the others. It runs at the credential intake, where
// the value arrives. A refusal says what is wrong and never repeats the value.
func CheckCredential(authStrategy string, value []byte) error {
	if authStrategy == AuthStrategyNone {
		return core.Errorf(core.ErrInvalid, "a model with auth strategy %s takes no credential", AuthStrategyNone)
	}
	value = bytes.TrimSpace(value)
	switch {
	case len(value) == 0:
		return core.Errorf(core.ErrInvalid, "the credential is empty")
	case len(value) > maxCredentialBytes:
		return core.Errorf(core.ErrInvalid, "the credential is longer than %d bytes", maxCredentialBytes)
	case !utf8.Valid(value) || bytes.IndexByte(value, 0) >= 0:
		return core.Errorf(core.ErrInvalid, "the credential is not text")
	}
	if authStrategy == "api_key" {
		if bytes.ContainsAny(value, "\r\n") {
			return core.Errorf(core.ErrInvalid, "an api_key credential is one line, the key itself")
		}
		if value[0] == '{' {
			return core.Errorf(core.ErrInvalid, "an api_key credential is the key itself, not a JSON object")
		}
		return nil
	}
	var fields map[string]any
	if err := json.Unmarshal(value, &fields); err != nil || len(fields) == 0 {
		return core.Errorf(core.ErrInvalid, "%s", fmt.Sprintf("a %s credential is a JSON object of its secret fields", authStrategy))
	}
	return nil
}
