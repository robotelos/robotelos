// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

// RunStatus is the status of an engine run.
type RunStatus string

// Run statuses: the values the CHECK on robotelos_engine_runs.status allows.
const (
	runRunning   RunStatus = "RUNNING"
	runCompleted RunStatus = "COMPLETED"
	runPaused    RunStatus = "PAUSED"
	runCancelled RunStatus = "CANCELLED"
)

// Wait statuses: the values the CHECK on robotelos_engine_waits.status allows.
const (
	waitOpen       = "OPEN"
	waitResolved   = "RESOLVED"
	waitExpired    = "EXPIRED"
	waitCancelled  = "CANCELLED"
	waitSuperseded = "SUPERSEDED"
)
