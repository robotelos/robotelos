// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import (
	"context"
	"encoding/json"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

// RecordedInterpreter puts a cassette in front of an interpreter model.
type RecordedInterpreter struct {
	Inner    interaction.Model // nil in Replay mode
	Cassette *Cassette
}

// Infer implements interaction.Model. The prompt text is not part of the key (its
// reference is), so a prompt edit changes the key without bloating the recording.
func (r RecordedInterpreter) Infer(ctx context.Context, req interaction.Request) (json.RawMessage, error) {
	keyed := req
	keyed.SystemPrompt = ""
	return r.Cassette.Do("interpreter", req.PromptVersion, keyed, func() (json.RawMessage, error) {
		return r.Inner.Infer(ctx, req)
	})
}

// RecordedNarrator puts a cassette in front of a narrator model.
type RecordedNarrator struct {
	Inner    narrator.Model // nil in Replay mode
	Cassette *Cassette
}

// Generate implements narrator.Model.
func (r RecordedNarrator) Generate(ctx context.Context, req narrator.Request) (json.RawMessage, error) {
	keyed := req
	ref := req.Prompt.Ref()
	keyed.Prompt.Text = ""
	return r.Cassette.Do("narrator", ref, keyed, func() (json.RawMessage, error) {
		return r.Inner.Generate(ctx, req)
	})
}
