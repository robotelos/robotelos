// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metering_test

import (
	"errors"
	"testing"

	"github.com/robotelos/robotelos/metering"
)

// FuzzPlanValidate: whatever the input, Validate returns without a panic, accepts a plan only when its key is valid, and a
// refusal is always an ErrInvalid.
func FuzzPlanValidate(f *testing.F) {
	f.Add("free", "Free", "EUR", "0", "", int64(0))
	f.Add("", "", "", "", "", int64(-1))
	f.Add("a\x00b", "N", "eur", "1e9", "-1", int64(1<<62))
	f.Add("team_1", "Team", "USD", "49.90", "0.0002", int64(100000))
	f.Fuzz(func(t *testing.T, key, name, cur, fee, price string, credits int64) {
		p := metering.Plan{Key: key, Name: name, Currency: cur, BaseFee: fee, CreditPrice: price, IncludedCredits: credits}
		err := p.Validate()
		if err == nil {
			if !metering.ValidKey(key) || name == "" || credits < 0 {
				t.Fatalf("accepted an invalid plan: %+v", p)
			}
			return
		}
		if !errors.Is(err, metering.ErrInvalid) {
			t.Fatalf("a refusal must be ErrInvalid, got %v", err)
		}
	})
}
