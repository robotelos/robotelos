// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit_test

import (
	"math"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

func TestTemperatureAcceptsOnlyATemperatureFromZeroToTwo(t *testing.T) {
	for name, tc := range map[string]struct {
		params map[string]any
		want   float64
		ok     bool
	}{
		"none":         {params: nil},
		"empty":        {params: map[string]any{}},
		"zero":         {params: map[string]any{"temperature": 0.0}, want: 0, ok: true},
		"the maximum":  {params: map[string]any{"temperature": releaseadmit.MaxTemperature}, want: 2, ok: true},
		"in the range": {params: map[string]any{"temperature": 0.7}, want: 0.7, ok: true},
	} {
		got, ok, err := releaseadmit.Temperature(tc.params)
		if err != nil || ok != tc.ok || got != tc.want {
			t.Errorf("%s: Temperature = %v, %v, %v; want %v, %v, nil", name, got, ok, err, tc.want, tc.ok)
		}
	}
	for name, params := range map[string]map[string]any{
		"above the maximum": {"temperature": 2.0000001},
		"below zero":        {"temperature": -0.0000001},
		"not a number":      {"temperature": "0.2"},
		"NaN":               {"temperature": math.NaN()},
		"another key":       {"top_p": 0.9},
		"another key too":   {"temperature": 0.2, "seed": 7.0},
	} {
		if _, ok, err := releaseadmit.Temperature(params); err == nil || ok || !strings.Contains(err.Error(), "model parameter") {
			t.Errorf("%s: ok %v, err %v; want an error that names the model parameter", name, ok, err)
		}
	}
}
