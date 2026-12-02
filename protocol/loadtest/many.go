// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"
)

// ManyConversations is C conversations at once on one server, each with its own sender and its
// own followers. Where Fanout asks what one event costs per subscriber, this asks what the
// server pays for the number of conversations: wake-up routing, store contention and the
// goroutines per conversation.
//
// It is a composite: every conversation is a Fanout of its own, run concurrently, and the
// results are summed. A fault in any group is a fault of the run.
type ManyConversations struct {
	Dial          Dialer
	AgentID       string
	Conversations int
	FollowersPer  int // followers of each conversation, apart from its sender
	Events        int // measured events per conversation
	Warmup        int
	Interval      time.Duration // between two sends in one conversation
	Drain         time.Duration
	Seed          uint64
}

// Run executes every group and returns the merged result.
func (m ManyConversations) Run(ctx context.Context) (Result, error) {
	if m.Conversations < 1 {
		return Result{}, errors.New("loadtest: many-conversations needs at least one conversation")
	}
	results := make([]Result, m.Conversations)
	errs := make([]error, m.Conversations)
	var wg sync.WaitGroup
	for i := range m.Conversations {
		wg.Go(func() {
			results[i], errs[i] = Fanout{
				Dial: m.Dial, AgentID: m.AgentID, Followers: m.FollowersPer, Events: m.Events, Warmup: m.Warmup,
				Interval: m.Interval, Drain: m.Drain, Seed: m.Seed,
			}.Run(ctx)
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return Result{}, fmt.Errorf("many-conversations: %w", err)
	}

	out := Result{
		Scenario: "many-conversations", Seed: m.Seed, Env: CurrentEnv(),
		Params: map[string]string{
			"conversations": strconv.Itoa(m.Conversations), "followers_per": strconv.Itoa(m.FollowersPer),
			"interval": m.Interval.String(), "events": strconv.Itoa(m.Events),
		},
	}
	out.Steady = mergePhases(results)
	return out, nil
}

// mergePhases sums the steady phases of several runs: counts add up, the schedule delay is the
// worst of them, and the latencies are one distribution.
func mergePhases(rs []Result) Phase {
	p := Phase{Latency: NewHistogram()}
	for _, r := range rs {
		s := r.Steady
		p.Duration = max(p.Duration, s.Duration)
		p.Events += s.Events
		p.Deliveries += s.Deliveries
		p.Lost += s.Lost
		p.Duplicates += s.Duplicates
		p.Reordered += s.Reordered
		p.Errors += s.Errors
		p.MaxScheduleLag = max(p.MaxScheduleLag, s.MaxScheduleLag)
		if s.Latency != nil {
			p.Latency.Merge(s.Latency)
		}
	}
	return p
}
