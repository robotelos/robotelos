// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import "time"

// The class of a run (Request.Class, robotelos/robotelos#772): whether a person waits for it. It is set when the run is submitted, by
// what started it, and never changes. The claim (RunOnce) takes a due interactive run before due background work, so that a burst of
// scheduled or observed work never makes a person who is chatting wait behind it.
//
// Background work is a run of ClassBackground (a slot or a notice of a standing goal, SpawnDue) and also a run whose plan watches a
// source: a person started it, but nobody waits for its readings. A run with a pending command of a person is never background work.
const (
	ClassInteractive = ""           // a person's message started the run
	ClassBackground  = "background" // a schedule or an observation started it; nobody waits for it now
)

// DefaultBackgroundWait is the fairness bound when Config.BackgroundWait is zero: a background run that has been due this long is
// claimed by its due time like an interactive one, so a steady stream of interactive runs cannot starve it.
const DefaultBackgroundWait = 30 * time.Second
