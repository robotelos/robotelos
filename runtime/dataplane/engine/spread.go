// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"hash/fnv"
	"strconv"
	"time"
)

// Spread (epic #592, M7, R1). Watches that were begun together (a broadcast, the slots of a standing goal that are due at 9:00 for every
// person) would read their sources together at every period, because each next reading is due one period after the last one ended. Each
// reading is put off by a part of Config.WatchJitter that the run and the cycle decide: the same on every evaluation and in every engine,
// so the due time is still derived from the ledger and not kept anywhere, and different for two runs, so a crowd thins out in a few periods
// and stays thin.
//
// The bounds: a reading is never brought forward by the spread, only put off, and by less than half the period, so two readings of one
// watch are at least a period and at most one and a half periods apart (the horizon still ends the watch on time).

// DefaultWatchJitter is the spread that a deployed engine uses; the tests use none, so that their timings stay exact.
const DefaultWatchJitter = 10 * time.Second

// spread is how long the reading of cycle is put off for the run.
func spread(runID string, cycle int, every, jitter time.Duration) time.Duration {
	limit := min(jitter, every/2)
	if limit <= 0 {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(runID + "#" + strconv.Itoa(cycle)))
	return time.Duration(h.Sum64() % uint64(limit))
}
