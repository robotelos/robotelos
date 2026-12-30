// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// The bounds of what an agent may say about how long its questions stay open.
const (
	MinQuestionLimit = time.Minute
	MaxQuestionLimit = 30 * 24 * time.Hour
)

// questionsKey and maxOpenKey name the setting inside the runtime behavior of an agent: questions.maxOpenSeconds.
const (
	questionsKey = "questions"
	maxOpenKey   = "maxOpenSeconds"
)

// QuestionLimitPath is the setting as a path in a release, the form in which an unreadable field is listed.
const QuestionLimitPath = "settings.runtimeBehavior." + questionsKey + "." + maxOpenKey

// QuestionLimit reads how long a question of the agent to the person stays open at most (robotelos/robotelos#1067), from the runtime
// behavior of the agent. Zero means that the agent says nothing, and the default of the platform holds. The control plane refuses a
// draft and a release by the same rule by which the data plane reads the release, so what is published can be read.
func QuestionLimit(behavior map[string]any) (time.Duration, error) {
	raw, ok := behavior[questionsKey]
	if !ok || raw == nil {
		return 0, nil
	}
	questions, ok := raw.(map[string]any)
	if !ok {
		return 0, errors.New(questionsKey + " must be an object")
	}
	for key := range questions {
		if key != maxOpenKey {
			return 0, fmt.Errorf("%s has no setting %q", questionsKey, key)
		}
	}
	raw = questions[maxOpenKey]
	if raw == nil {
		return 0, nil
	}
	var seconds float64
	switch n := raw.(type) {
	case float64:
		seconds = n
	case int:
		seconds = float64(n)
	default:
		return 0, fmt.Errorf("%s.%s must be a number", questionsKey, maxOpenKey)
	}
	// The comparison is written so that it refuses NaN as well.
	if !(seconds >= MinQuestionLimit.Seconds() && seconds <= MaxQuestionLimit.Seconds()) || seconds != math.Trunc(seconds) {
		return 0, fmt.Errorf("%s.%s must be a whole number from %d to %d", questionsKey, maxOpenKey, int(MinQuestionLimit.Seconds()), int(MaxQuestionLimit.Seconds()))
	}
	return time.Duration(seconds) * time.Second, nil
}
