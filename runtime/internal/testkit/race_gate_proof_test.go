// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build race

package testkit

import "testing"

func TestRaceGateProofFailsOnPurpose(t *testing.T) {
	t.Fatal("fails on purpose: shows that a red race job blocks ready to merge (#800); reverted in the next commit")
}
