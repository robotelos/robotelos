// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/robotelos/robotelos/evalkit/e2e"
	"github.com/robotelos/robotelos/evalkit/internal/judge"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// The flags of the model judge and the variables that stand in for them on a new run.
const (
	flagJudgeModel = "judge-model"
	flagJudgeURL   = "judge-model-url"

	envJudgeModel    = "ROBOTELOS_E2E_JUDGE_MODEL"
	envJudgeModelURL = "ROBOTELOS_E2E_JUDGE_MODEL_URL"
)

// judgeTemperature is what the judge samples with. judgeNumCtx is the smallest context window it asks for: it holds the rubric, the largest input
// that is judged (judge.MaxInputBytes) and the answer.
const (
	judgeTemperature = 0.0
	judgeNumCtx      = 16384
)

// judgeModel is the judge a run was given; the zero value: none.
type judgeModel struct {
	name, url string
	timeout   time.Duration // 0: the default of the models and of the runner
}

// judgeSettings reads and checks the judge of the arguments. A resume does not read the environment: the job says who judges. Unlike the
// model user, the judge does nothing to the target, so it needs no sandbox and no job directory.
func judgeSettings(given func(string) bool, c Config, name, address string) (judgeModel, error) {
	var none judgeModel
	flagged := given(flagJudgeModel) || given(flagJudgeURL)
	if !c.resume {
		name = cmp.Or(name, os.Getenv(envJudgeModel))
		address = cmp.Or(address, os.Getenv(envJudgeModelURL))
	}
	switch {
	case name == "" && flagged:
		return none, errors.New("--judge-model-url needs --judge-model")
	case name == "":
		return none, nil
	case address == "":
		return none, errors.New("--judge-model needs --judge-model-url (or " + envJudgeModelURL + "), the address of an Ollama server")
	}
	if err := checkModelURL(flagJudgeURL, address); err != nil {
		return none, err
	}
	out := judgeModel{name: name, url: address}
	if v := strings.TrimSpace(os.Getenv(models.EnvTimeout)); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return none, errors.New(models.EnvTimeout + " must be a positive duration such as 45s")
		}
		out.timeout = d
	}
	return out, nil
}

// open is the judge of the runner; nil without a judge model.
func (j judgeModel) open(ctx context.Context, c Config) (*e2e.Judge, error) {
	if j.name == "" {
		return nil, nil
	}
	open := c.openJudgeModel
	if open == nil {
		open = openJudgeOllama
	}
	numCtx, err := models.NumCtx(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("open the judge model: %w", err)
	}
	model, err := open(ctx, models.Config{
		Provider: models.ProviderOllama, OllamaURL: j.url, Timeout: j.timeout,
		Planner: models.Spec{Name: j.name, Temperature: judgeTemperature, NumCtx: max(numCtx, judgeNumCtx)},
	})
	if err != nil {
		return nil, fmt.Errorf("open the judge model: %w", err)
	}
	return &e2e.Judge{Model: model, Name: j.name, Timeout: j.timeout}, nil
}

func openJudgeOllama(ctx context.Context, c models.Config) (judge.Model, error) {
	return openOllama(ctx, c)
}
