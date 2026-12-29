// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit

import (
	"errors"
	"fmt"
	"math"
)

// MaxAdmissionsPerMinute bounds what an agent may say about how many new goals one person may start within a minute.
const MaxAdmissionsPerMinute = 120

// goalsKey and admissionsKey name the setting inside the runtime behavior of an agent: goals.admissionsPerMinute.
const (
	goalsKey      = "goals"
	admissionsKey = "admissionsPerMinute"
)

// AdmissionRatePath is the setting as a path in a release, the form in which an unreadable field is listed.
const AdmissionRatePath = "settings.runtimeBehavior." + goalsKey + "." + admissionsKey

// AdmissionRate reads how many new goals one person may start with the agent within a minute (ADR 0065 decision 6, robotelos/robotelos#594),
// from the runtime behavior of the agent. Zero means that the agent says nothing, and the installation's rate holds. The control plane
// refuses a draft and a release by the same rule by which the data plane reads the release, so what is published can be read.
func AdmissionRate(behavior map[string]any) (int, error) {
	raw, ok := behavior[goalsKey]
	if !ok || raw == nil {
		return 0, nil
	}
	goals, ok := raw.(map[string]any)
	if !ok {
		return 0, errors.New(goalsKey + " must be an object")
	}
	for key := range goals {
		if key != admissionsKey {
			return 0, fmt.Errorf("%s has no setting %q", goalsKey, key)
		}
	}
	raw = goals[admissionsKey]
	if raw == nil {
		return 0, nil
	}
	var n float64
	switch v := raw.(type) {
	case float64:
		n = v
	case int:
		n = float64(v)
	default:
		return 0, fmt.Errorf("%s.%s must be a number", goalsKey, admissionsKey)
	}
	// The comparison is written so that it refuses NaN as well.
	if !(n >= 1 && n <= MaxAdmissionsPerMinute) || n != math.Trunc(n) {
		return 0, fmt.Errorf("%s.%s must be a whole number from 1 to %d", goalsKey, admissionsKey, MaxAdmissionsPerMinute)
	}
	return int(n), nil
}
