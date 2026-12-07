// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/firebase/genkit/go/ai"
	"github.com/firebase/genkit/go/genkit"
	gollama "github.com/firebase/genkit/go/plugins/ollama"
)

// ErrModelNotServed marks a request for a model this process cannot serve: the provider is not the
// one the process is configured with, or the model server says the model does not exist. It is not an
// outage: asking again does not help, and a circuit breaker must not count it.
var ErrModelNotServed = errors.New("models: the model is not served by this process")

// Complete asks one model once for free text: the instructions are the system message, the messages
// are the conversation so far (the last one is what the person said), and the answer is the text the
// model wrote. Unlike the structured calls it sends no schema. It never retries.
//
// provider names the provider the caller wants; empty means the one this process is configured with.
// Any other provider, or an empty model name, gives ErrModelNotServed, as does a model server that
// answers that the model does not exist. A server that is down or overloaded gives an error for
// which IsOutage is true. The text of the instructions and messages is not logged or recorded;
// only a keyed digest of them is put on the span, when a digest key is configured.
func (m *Models) Complete(ctx context.Context, provider string, spec Spec, instructions string, messages []Message) (string, error) {
	if provider != "" && provider != m.cfg.Provider {
		return "", fmt.Errorf("models: provider %q is not configured: %w", provider, ErrModelNotServed)
	}
	if spec.Name == "" {
		return "", fmt.Errorf("models: no model is named: %w", ErrModelNotServed)
	}
	if len(messages) == 0 {
		return "", errors.New("models: a completion needs at least one message")
	}
	turns := make([]*ai.Message, 0, len(messages)+1)
	turns = append(turns, &ai.Message{Role: ai.RoleSystem, Content: []*ai.Part{ai.NewTextPart(instructions)}})
	for i, turn := range messages {
		role := ai.Role(turn.Role)
		if role != ai.RoleUser && role != ai.RoleModel {
			return "", fmt.Errorf("models: message %d has an unknown role", i)
		}
		turns = append(turns, &ai.Message{Role: role, Content: []*ai.Part{ai.NewTextPart(turn.Text)}})
	}
	conversation, err := json.Marshal(messages)
	if err != nil {
		return "", fmt.Errorf("models: encode the conversation: %w", err)
	}
	digest := requestDigest(m.cfg.DigestKey, spec, instructions, string(conversation), nil)
	var text string
	err = m.tel.observe(ctx, "complete", m.cfg.Provider, spec.Name, digest, func(ctx context.Context) (*ai.GenerationUsage, error) {
		resp, err := m.sendComplete(ctx, spec, turns)
		if err != nil {
			return nil, fmt.Errorf("models: complete with %s: %w", spec.Name, err)
		}
		text = resp.Text()
		return resp.Usage, nil
	})
	if err != nil {
		return "", err
	}
	return text, nil
}

func (m *Models) sendComplete(ctx context.Context, spec Spec, turns []*ai.Message) (*ai.ModelResponse, error) {
	temperature := spec.Temperature
	var resp *ai.ModelResponse
	var err error
	if m.cfg.Provider == ProviderAzure {
		resp, err = genkit.Generate(withTemperature(ctx, temperature), m.g,
			ai.WithModelName("openai/"+spec.Name), ai.WithMessages(turns...))
	} else {
		options := &gollama.GenerateContentConfig{Think: gollama.ThinkEnabled(false), Temperature: &temperature, Seed: spec.Seed}
		if n := spec.NumCtx; n > 0 {
			options.NumCtx = &n
		}
		resp, err = genkit.Generate(ctx, m.g, ai.WithModelName("ollama/"+spec.Name), ai.WithMessages(turns...), ai.WithConfig(options))
	}
	if err != nil {
		return nil, fmt.Errorf("generate: %w", err)
	}
	return resp, nil
}
