// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit

import (
	"fmt"
	"math"
	"sort"
)

// ParamTemperature is the only model parameter a react step applies from its release, on Ollama and on Azure. The
// other keys the model package knows are no release's to set: num_ctx is a setting of the process (ROBOTELOS_MODELS_NUM_CTX) and
// seed is never sent with a react step. A react release that names them, or any other key, is refused rather than silently ignored.
const ParamTemperature = "temperature"

// MaxTemperature is the highest temperature a react release may ask for (the range of Azure OpenAI, 0 to 2).
const MaxTemperature = 2.0

// Temperature reads the temperature of a react release's parameters: ok is false when the release names none. Any
// other key, a value that is not a number, and a number outside 0 to MaxTemperature are an error.
func Temperature(params map[string]any) (t float64, ok bool, err error) {
	var unknown []string
	for k := range params {
		if k != ParamTemperature {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return 0, false, fmt.Errorf("model parameters %q are not supported by a react step (only %q is)", unknown, ParamTemperature)
	}
	raw, ok := params[ParamTemperature]
	if !ok {
		return 0, false, nil
	}
	t, isNumber := raw.(float64)
	if !isNumber || math.IsNaN(t) || t < 0 || t > MaxTemperature {
		return 0, false, fmt.Errorf("model parameter %q must be a number from 0 to %g", ParamTemperature, MaxTemperature)
	}
	return t, true, nil
}
