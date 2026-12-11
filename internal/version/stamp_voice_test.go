// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

package version_test

import "testing"

// TestVoiceGatewayStamp builds the real voice gateway (cgo: libopus, libsoxr) with the -X stamps
// and checks its --version line, like TestLinkerStampReachesEveryBinary does for the other binaries.
// CI runs it in the voice job, which installs the native libraries.
func TestVoiceGatewayStamp(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	buildAndCheckStamp(t, stampTarget{name: "voice-gateway", pkg: "./cmd/voice-gateway", tags: "voice_native"})
}
