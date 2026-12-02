// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

// Under a seeded mix of failures, panics and stalls every message still gets exactly one
// result, in order, and the faults are counted by kind. The server never stops serving.
func TestEveryTurnEndsUnderInjectedFaults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const messages = 40
		chaos := &mockagent.Chaos{Inner: mockagent.Agent{}, Seed: 3, FailRate: 0.2, PanicRate: 0.2, StallRate: 0.1}
		h := newTurnHarness(t, memstore.New(), Config{Workers: 1, Agents: []AgentSpec{{TurnTimeout: 40 * time.Millisecond}}}, chaos)

		for i := range messages {
			h.send(fmt.Sprintf("m%d", i), fmt.Sprintf("n%d", i))
			h.waitResults(i + 1)
		}
		results := h.agentResults()
		if len(results) != messages {
			t.Fatalf("%d results for %d messages: %v", len(results), messages, results)
		}

		stats := chaos.Stats()
		failed := len(slices.DeleteFunc(slices.Clone(results), func(r string) bool { return r != "failed" }))
		if stats.Calls != messages || failed != stats.Fails+stats.Panics+stats.Stalls || failed == 0 || failed == messages {
			t.Fatalf("calls %d, failed results %d, injected %+v: want every injected fault to be one failed result and some turns to succeed", stats.Calls, failed, stats)
		}
		f := h.faults()
		if f[faultPanic] != int64(stats.Panics) || f[faultTimeout] != int64(stats.Stalls) {
			t.Fatalf("faults counted %v, injected %+v", f, stats)
		}
	})
}
