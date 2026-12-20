// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

// Quarantine (epic #592, M7, R3). A run whose next step kills the process that carries it out (a provider's answer that a decoder
// cannot take, a plan that sends the engine into a loop it cannot leave, a bug) would be taken by the next engine after the lease, kill
// it too, and in the end every engine of the fleet, one lease at a time. The run carries the count: a claim that finds the lease of the
// claim before it still set knows that its holder died before it gave the run back (release clears the lease and the count), and adds
// one (crash_streak, in the claim's own UPDATE, so no engine can miss it). A run that reached MaxCrashes is not stepped any more: the only
// thing it does is tell the person why and pause, like any other internal stop. The goal stays ACTIVE, and the person or an operator can
// let it go on, which starts the count again.
//
// The report itself goes through the narrator and the report capability, which may be what kills the engines. A run that keeps killing
// engines after it was quarantined (2 x MaxCrashes) is not claimed at all any more: it is parked without a word, and only an operator who
// resets crash_streak takes it up again. That is the price of not letting one run take the fleet down.
//
// What counts as a death: the lease ran out before the run was given back. An engine whose pass outlived the lease (a step slower than
// the lease) also counts, because another engine took the run from it; such a run is as unable to finish as one that crashes.
// A failed release (the database could not be reached) counts too. Both are rare and need MaxCrashes in a row to matter.

// DefaultMaxCrashes is how many engines in a row may die on one run before it is quarantined.
const DefaultMaxCrashes = 3

// stopQuarantined: the run stopped the engines that worked on it, several times in a row, and is paused (narrator.StopQuarantined).
const stopQuarantined = "QUARANTINED"

// codeQuarantined is the pause code of a quarantined run.
const codeQuarantined = "quarantined"

func maxCrashes(n int) int {
	if n <= 0 {
		return DefaultMaxCrashes
	}
	return n
}

// parkAfter is the count from which a run is not claimed any more: twice the count that quarantines it, so a quarantined run has as
// many tries again to tell the person and pause.
func parkAfter(n int) int { return 2 * maxCrashes(n) }

// quarantined says whether the run killed so many engines in a row that it must not be stepped any more.
func quarantined(n int, st *runState) bool { return st.CrashStreak >= maxCrashes(n) }
