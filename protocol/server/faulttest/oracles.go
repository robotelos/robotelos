// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package faulttest

import (
	"context"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// CheckJournal asserts the invariants every conversation must keep, whatever
// failed on the way (docs/architecture/fault-injection-strategy.md, section 6):
// sequence numbers are contiguous from 1, no event id appears twice, no command
// id produced more than one event, and no outcome event reports a failure the
// agent did not have. wantOutcomes is how many outcome events are expected.
func CheckJournal(tb testing.TB, s store.Store, account, conversation string, wantOutcomes int) []store.StoredEvent {
	tb.Helper()
	var all []store.StoredEvent
	err := s.View(store.WithAccount(context.Background(), account), conversation, func(r store.Reader) error {
		after := uint64(0)
		for {
			batch := r.Range(after, 500)
			if len(batch) == 0 {
				return nil
			}
			all = append(all, batch...)
			after = batch[len(batch)-1].Seq
		}
	})
	if err != nil {
		tb.Fatalf("read journal: %v", err)
	}
	ids := map[string]bool{}
	commands := map[string]int{}
	outcomes := 0
	for i, e := range all {
		if e.Seq != uint64(i+1) {
			tb.Fatalf("the journal is not contiguous: position %d has sequence %d", i+1, e.Seq)
		}
		if ids[e.Event.EventID] {
			tb.Fatalf("event %s appears twice in the journal", e.Event.EventID)
		}
		ids[e.Event.EventID] = true
		if e.CommandID != "" && e.Event.Type == protocol.TypeMessage {
			commands[e.CommandID]++
		}
		if e.Event.Type == protocol.TypeOutcome {
			outcomes++
		}
	}
	for id, n := range commands {
		if n != 1 {
			tb.Fatalf("command %s produced %d message events, want exactly 1", id, n)
		}
	}
	if outcomes != wantOutcomes {
		tb.Fatalf("%d outcome events, want %d: an infrastructure error may have been turned into an agent failure", outcomes, wantOutcomes)
	}
	return all
}
