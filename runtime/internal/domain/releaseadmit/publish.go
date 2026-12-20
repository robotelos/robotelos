// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit

import (
	"encoding/json"
	"errors"
	"fmt"
)

// ProviderOllama is the only model provider the control plane publishes a react release on. It has the value of
// models.ProviderOllama in runtime/controlplane/models and in runtime/dataplane/models; no test pins them together yet.
const ProviderOllama = "ollama"

// ErrProviderNotSupported matches every *ProviderError.
var ErrProviderNotSupported = errors.New("model provider is not yet supported for the react strategy")

// ProviderError means a react release names a model provider the control plane does not publish it on.
type ProviderError struct{ Provider string }

func (e *ProviderError) Error() string {
	return fmt.Sprintf("model provider %q is not yet supported for the react strategy", e.Provider)
}
func (e *ProviderError) Is(target error) bool { return target == ErrProviderNotSupported }

// CheckPublish is the rule the control plane adds to CheckReact when it publishes a react release. It is an allowlist:
// only an Ollama model is accepted, because until a release carries its own model key (BYOK, task 25 / OI8) the data plane serves
// any other provider on the operator's connection only, or not at all. This is a publish-time rule of the control
// plane; the data plane takes the release admission over in a later slice (#470) and has not decided yet whether it
// applies this rule too.
func CheckPublish(provider string) error {
	if provider != ProviderOllama {
		return &ProviderError{Provider: provider}
	}
	return nil
}

// Head is what a caller reads of an artifact before the rest: the strategy it pins (settings.strategy, "" when it
// names none, as an artifact before schema 4) and its model provider.
type Head struct{ Strategy, Provider string }

// ReadHead reads the Head of an artifact. A document that cannot be decoded into it is a *ReadError.
func ReadHead(doc []byte) (Head, error) {
	var a struct {
		Model struct {
			Provider string `json:"provider"`
		} `json:"model"`
		Settings struct {
			Strategy string `json:"strategy"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(doc, &a); err != nil {
		return Head{}, &ReadError{Err: err}
	}
	return Head{Strategy: a.Settings.Strategy, Provider: a.Model.Provider}, nil
}
