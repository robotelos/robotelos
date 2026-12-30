// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit

import (
	"math"
	"strings"
	"testing"
)

func TestAnAgentMayNameItsRateOfNewGoals(t *testing.T) {
	for name, c := range map[string]struct {
		behavior map[string]any
		want     int
	}{
		"nothing":       {nil, 0},
		"no goals":      {map[string]any{"questions": map[string]any{}}, 0},
		"no rate":       {map[string]any{"goals": map[string]any{}}, 0},
		"a rate":        {map[string]any{"goals": map[string]any{"admissionsPerMinute": float64(3)}}, 3},
		"the most":      {map[string]any{"goals": map[string]any{"admissionsPerMinute": 120}}, 120},
		"the least":     {map[string]any{"goals": map[string]any{"admissionsPerMinute": float64(1)}}, 1},
		"null is unset": {map[string]any{"goals": map[string]any{"admissionsPerMinute": nil}}, 0},
	} {
		got, err := AdmissionRate(c.behavior)
		if err != nil || got != c.want {
			t.Errorf("%s: %d %v, want %d", name, got, err, c.want)
		}
	}
}

func TestARateThatCannotBeReadIsRefusedWithAReason(t *testing.T) {
	for name, c := range map[string]struct {
		goals any
		want  string
	}{
		"no object":     {"fast", "must be an object"},
		"another key":   {map[string]any{"perMinute": 3}, `no setting "perMinute"`},
		"text":          {map[string]any{"admissionsPerMinute": "3"}, "must be a number"},
		"zero":          {map[string]any{"admissionsPerMinute": float64(0)}, "from 1 to 120"},
		"too many":      {map[string]any{"admissionsPerMinute": float64(121)}, "from 1 to 120"},
		"a fraction":    {map[string]any{"admissionsPerMinute": 2.5}, "whole number"},
		"not a number":  {map[string]any{"admissionsPerMinute": math.NaN()}, "whole number"},
		"below nothing": {map[string]any{"admissionsPerMinute": float64(-1)}, "from 1 to 120"},
	} {
		_, err := AdmissionRate(map[string]any{"goals": c.goals})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want a reason with %q", name, err, c.want)
		}
	}
}
