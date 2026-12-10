// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"context"
	"testing"
	"time"
)

// An interrupted run (Ctrl-C cancels this context) leaves a record that says so, and exits 5.
func TestACancelledRunHasARecordAndExits5(t *testing.T) {
	for name, args := range map[string][]string{
		"single": {"--scenario", "idle", "--followers", "2", "--hold", "30s"},
		"suite":  {"--suite", "baseline"},
	} {
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		timer := time.AfterFunc(500*time.Millisecond, cancel)
		var out, errb bytes.Buffer
		code := runContext(ctx, append(args, "--out", dir), &out, &errb)
		timer.Stop()
		cancel()
		cancelled := 0
		for _, r := range records(t, dir) {
			if r.Cancelled && r.Error == "" {
				cancelled++
			}
		}
		if code != 5 || cancelled != 1 {
			t.Errorf("%s: exit %d, %d cancelled records: %s", name, code, cancelled, errb.String())
		}
	}
}
