// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !devtools

package cli

import (
	"strings"
	"testing"
)

func TestControlsNeedsADevtoolsBuildAndExitsWithTwo(t *testing.T) {
	code, out := testRun(t, "test", "controls", t.TempDir())
	if code != 2 || !strings.Contains(out, "robotelos test controls needs a build with -tags devtools: go build -tags devtools ./runtime/cmd/robotelos") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}
