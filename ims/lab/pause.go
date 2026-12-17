// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"strings"
	"time"
)

// processState is what the kernel says about a process.
type processState struct {
	state   string // T means stopped by a signal
	started string // another process with the same number has another time
}

const pausedState = "T"

// readProcessState reads the text of /proc/<pid>/stat. The name of the program stands in brackets and can hold brackets too.
func readProcessState(stat string) processState {
	fields := strings.Fields(stat[strings.LastIndex(stat, ")")+1:]) // from field 3 on
	if len(fields) < 20 {
		return processState{}
	}
	return processState{state: fields[0], started: fields[19]}
}

// stayedPaused compares the state of the paused server before and after the call.
func stayedPaused(before, after processState) error {
	if before.state != pausedState || after != before {
		return problem(proofMissing, "the paused Application Server did not stay paused: %v became %v", before, after)
	}
	return nil
}

// waitUntil looks for the condition until the limit. what says what did not happen. An error of the condition ends it.
func waitUntil(what string, limit time.Duration, condition func() (bool, error)) error {
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		if fulfilled, err := condition(); fulfilled || err != nil {
			return err
		}
		if time.Since(start) >= limit {
			return problem(proofMissing, "%s within %v", what, limit)
		}
	}
}
