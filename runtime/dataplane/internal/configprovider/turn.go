// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider

import (
	"context"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/split"
)

// ModelRequest is one call to the model of an agent, built from its release.
type ModelRequest struct {
	Provider     string
	Model        string
	Parameters   map[string]any
	SecretRef    string
	Instructions string
	Personality  string
	Input        string
}

// Responder calls a language model. The runtime's model clients implement it; a test supplies a fake.
type Responder interface {
	Respond(ctx context.Context, req ModelRequest) (string, error)
}

// Reply is the answer of one turn and the release that gave it.
type Reply struct {
	Text    string
	Digest  string
	Variant split.Variant
}

// RunTurn runs one turn of an admitted conversation: the model and instructions come from the release the
// conversation is pinned to, never from anything the control plane says now. It is the smallest use of an
// Admission that proves the release is what runs.
func RunTurn(ctx context.Context, adm Admission, input string, model Responder) (Reply, error) {
	if adm.Config.Strategy != "goal_task" {
		return Reply{}, fmt.Errorf("%w: %q is not wired for execution", ErrUnsupportedStrategy, adm.Config.Strategy)
	}
	if model == nil {
		return Reply{}, errors.New("a model is required")
	}
	c := adm.Config
	text, err := model.Respond(ctx, ModelRequest{
		Provider: c.Model.Provider, Model: c.Model.Name, Parameters: c.Model.Parameters, SecretRef: c.Model.SecretRef,
		Instructions: c.Instructions, Personality: c.Personality, Input: input,
	})
	if err != nil {
		return Reply{}, fmt.Errorf("the model: %w", err)
	}
	return Reply{Text: text, Digest: adm.Choice.Release.Digest, Variant: adm.Choice.Variant}, nil
}
