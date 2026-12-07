// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

// The lint reads a spec the way a run does: an end that cannot be met is reported with the file, and exit code 2.
func TestRobotelosTestLintReportsAnEndThatCannotBeMet(t *testing.T) {
	for name, extra := range map[string]string{
		"unknown end":      `"end":"sometime",`,
		"end without user": `"end":"on_goal","expected_effects":[{"capability":"c","count":1}],`,
	} {
		path := writeSpec(t, t.TempDir(), "end.json", specJSON("end", `{"kind":"agent_said","value":"hello"}`, extra))
		code, out := testRun(t, "test", "lint", path)
		if code != 2 || !strings.Contains(out, "end.json") || !strings.Contains(out, "end") {
			t.Errorf("%s: exit %d\n%s", name, code, out)
		}
	}
}
