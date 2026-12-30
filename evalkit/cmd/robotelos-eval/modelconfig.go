// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// modelConfig gives the model of a run to every role and reads everything else, the provider
// and its address and key, from the environment with the same variables as the runtime
// (ROBOTELOS_MODELS_*). A run measures one model, so the model is a flag; where it runs is not.
// The --url flag is the Ollama address; it wins over ROBOTELOS_MODELS_OLLAMA_URL.
func modelConfig(getenv func(string) string, url, model string) (models.Config, error) {
	if model == "" {
		return models.Config{}, errors.New("--model is required (an Ollama model, or an Azure deployment)")
	}
	return models.LoadConfig(func(k string) string {
		switch k {
		case models.EnvInterpreter, models.EnvNarrator, models.EnvPlanner:
			return model
		case models.EnvOllamaURL:
			if url != "" {
				return url
			}
		}
		return getenv(k)
	})
}
