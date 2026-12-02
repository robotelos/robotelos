// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

// Run statuses: the values the CHECK on robotelos_engine_runs.status allows.
const (
	runRunning   = "RUNNING"
	runCompleted = "COMPLETED"
	runPaused    = "PAUSED"
	runCancelled = "CANCELLED"
)

// Wait statuses: the values the CHECK on robotelos_engine_waits.status allows.
const (
	waitOpen       = "OPEN"
	waitResolved   = "RESOLVED"
	waitExpired    = "EXPIRED"
	waitCancelled  = "CANCELLED"
	waitSuperseded = "SUPERSEDED"
)
