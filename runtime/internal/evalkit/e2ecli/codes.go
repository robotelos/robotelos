// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import "github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"

// exitCode is the exit status of a finished run. A cancelled run is Cancelled first, unless the
// codes disable it (a negative Cancelled). With a baseline, a regression or a failed budget is
// Failed; a run with an UNKNOWN trial (an attempt with an intent and no result) is then the error
// code, whatever the baseline says, because what it did to the target is not known: it is never a
// pass. Any other failure inside the tolerance passes. Without a baseline the worst of the metrics
// wins: Failed, then Error (an UNKNOWN trial counts as one), then Incomplete (which includes runs
// that could not run at all). A sweep passes haveBaseline false and the metrics of its own baseline.
func exitCode(c ExitCodes, m e2e.Metrics, haveBaseline, regressed, budgetFailed, cancelled bool) int {
	switch {
	case cancelled && c.Cancelled >= 0:
		return c.Cancelled
	case haveBaseline && (regressed || budgetFailed):
		return c.Failed
	case m.Unknown > 0 && (haveBaseline || (m.Failed == 0 && !budgetFailed)):
		return c.Error
	case haveBaseline:
		return c.Pass
	case m.Failed > 0 || budgetFailed:
		return c.Failed
	case m.Errors > 0:
		return c.Error
	case m.Unrunnable > 0 || m.Incomplete > 0:
		return c.Incomplete
	}
	return c.Pass
}
