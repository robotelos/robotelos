// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"strings"
	"testing"
)

func TestJudgeAgreementIsATestCommandAndTheHelpNamesIt(t *testing.T) {
	if code, out := testRun(t, "test", "judge-agreement"); code != 2 || !strings.Contains(out, "robotelos test judge-agreement LABELS.json") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if code, out := testRun(t, "test", "--help"); code != 0 || !strings.Contains(out, "judge-agreement") {
		t.Errorf("the help of test names judge-agreement: exit %d\n%s", code, out)
	}
}
