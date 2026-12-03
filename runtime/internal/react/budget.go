// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package react

import "github.com/robotelos/robotelos/runtime/internal/steps"

// Why codes of the step limit.
const (
	whyMaxSteps      = "max_steps"
	whyMaxStepsUnset = "max_steps_unset"
)

// nextModelStep asks for model step n after n-1 settled steps. Up to the limit a step offers
// tools; the step after the limit is final and offers none. A limit below one is never read as
// "no limit": the caller must set it.
func nextModelStep(n int, exists map[string]steps.Op, spec Spec) steps.Request {
	if spec.MaxSteps < 1 {
		return stop(whyMaxStepsUnset)
	}
	if _, taken := exists[steps.ModelKey(n)]; taken {
		return stop(whyKeyConflict)
	}
	return steps.Model{Key: steps.ModelKey(n), Step: n, Final: n-1 >= spec.MaxSteps}
}
