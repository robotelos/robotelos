// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/controlplane/usage"
)

// The API states whether the meter holds an allowance; an unknown or missing state is unspecified and never reads as applied.
func TestTheAllowanceCarriesItsMeterState(t *testing.T) {
	for state, want := range map[usage.AllowanceState]controlplanev1.UsageAllowanceMeterState{
		usage.AllowanceApplied:       controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_APPLIED,
		usage.AllowanceWaiting:       controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_WAITING_FOR_METER,
		usage.AllowanceRefusedByPlan: controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_REFUSED_BY_PLAN,
		"":                           controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_UNSPECIFIED,
		"something":                  controlplanev1.UsageAllowanceMeterState_USAGE_ALLOWANCE_METER_STATE_UNSPECIFIED,
	} {
		if got := allowancePB(usage.Allowance{MeterState: state}).GetMeterState(); got != want {
			t.Errorf("state %q -> %v, want %v", state, got, want)
		}
	}
}
