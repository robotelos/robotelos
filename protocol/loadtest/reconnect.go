// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
)

// ReconnectStorm is every follower of a conversation dropping at once and coming back with the
// view it had, as after a restart of the server or a proxy. Events were sent while they were
// gone. It measures what the catch-up costs: the time until each follower has every event again,
// whether the server resumed the stream or sent a snapshot.
//
// The check is on the follower's final view, not on the frames it saw, because a snapshot
// carries events without frames. Every event from 1 to the probe must be in the timeline
// exactly once and in order.
type ReconnectStorm struct {
	Dial      Dialer
	AgentID   string
	Followers int
	Before    int // events every follower has seen before it drops
	During    int // events sent while all of them are gone
	Drain     time.Duration
	Seed      uint64
	RunID     string
}

type stormMember struct {
	catchUp    time.Duration
	caughtUp   bool // a duration of zero is possible on a coarse clock, so it cannot mean "not yet"
	deliveries int64
	faults     Counts
	errs       int64
}

// Run executes the scenario.
func (s ReconnectStorm) Run(ctx context.Context) (Result, error) {
	switch {
	case s.Dial == nil:
		return Result{}, errors.New("loadtest: reconnect-storm needs a Dialer")
	case s.Followers < 1:
		return Result{}, errors.New("loadtest: reconnect-storm needs at least one follower")
	case s.During < 1:
		return Result{}, errors.New("loadtest: reconnect-storm needs at least one event during the gap")
	}
	if s.Drain <= 0 {
		s.Drain = 5 * time.Second
	}
	runID := s.RunID
	if runID == "" {
		runID = strconv.FormatUint(rand.Uint64(), 36)
	}
	total := s.Before + s.During + 1 // the last is the live probe after the storm

	sender, err := s.Dial(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("dial sender: %w", err)
	}
	defer func() { _ = sender.Close() }()
	rcp, err := sender.CreateConversation(ctx, "lt-"+runID+"-create", s.AgentID, "load test "+runID)
	if err != nil {
		return Result{}, fmt.Errorf("create conversation: %w", err)
	}
	if rcp.Disposition != protocol.Accepted {
		return Result{}, rejected("create conversation", rcp)
	}
	var sendErrors int64
	send := func(seq int) {
		r, err := sender.SendText(ctx, rcp.ConversationID, "lt-"+runID+"-"+strconv.Itoa(seq), stamp(seq, time.Now()))
		if err != nil || r.Disposition != protocol.Accepted {
			sendErrors++
		}
	}

	// Before: the followers join and see the first events.
	dctx, dcancel := context.WithTimeout(ctx, s.Drain)
	defer dcancel()
	views := make([]protocol.View, s.Followers)
	clients := make([]*client.Client, s.Followers)
	subs := make([]*client.Subscription, s.Followers)
	defer func() {
		for _, c := range clients {
			if c != nil {
				_ = c.Close()
			}
		}
	}()
	for i := range clients {
		c, err := s.Dial(ctx)
		if err != nil {
			return Result{}, fmt.Errorf("dial follower %d: %w", i, err)
		}
		clients[i] = c
		if subs[i], err = c.Subscribe(ctx, rcp.ConversationID, nil); err != nil {
			return Result{}, fmt.Errorf("subscribe follower %d: %w", i, err)
		}
	}
	for seq := 1; seq <= s.Before; seq++ {
		send(seq)
	}
	for i, sub := range subs {
		if err := waitForSeq(dctx, sub, s.Before); err != nil {
			return Result{}, fmt.Errorf("follower %d before the storm: %w", i, err)
		}
		views[i] = sub.View()
		_ = clients[i].Close() // the follower drops
	}

	// The gap: everyone is gone, and the conversation goes on.
	for seq := s.Before + 1; seq <= s.Before+s.During; seq++ {
		send(seq)
	}

	// The storm: all followers come back at once.
	members := make([]stormMember, s.Followers)
	var subscribed, done sync.WaitGroup
	subscribed.Add(s.Followers)
	stormStart := time.Now()
	for i := range members {
		done.Go(func() {
			m := &members[i]
			released := false
			release := func() {
				if !released {
					released = true
					subscribed.Done()
				}
			}
			defer release()
			start := time.Now()
			c, err := s.Dial(ctx)
			if err != nil {
				m.errs++
				return
			}
			defer func() { _ = c.Close() }()
			sub, err := c.Subscribe(ctx, rcp.ConversationID, &views[i])
			if err != nil {
				m.errs++
				return
			}
			if err := waitForSeq(dctx, sub, s.Before+s.During); err != nil {
				m.errs++
			} else {
				m.catchUp, m.caughtUp = time.Since(start), true
			}
			release()                                            // joined; the probe may go
			if err := waitForSeq(dctx, sub, total); err != nil { // the live event
				m.errs++
			}
			m.faults, m.deliveries = verifyTimeline(sub.View(), s.Before, total)
		})
	}
	subscribed.Wait()
	send(total)
	done.Wait()
	elapsed := time.Since(stormStart)

	res := Result{
		Scenario: "reconnect-storm", Seed: s.Seed, Env: CurrentEnv(),
		Params: map[string]string{
			"followers": strconv.Itoa(s.Followers), "before": strconv.Itoa(s.Before), "during": strconv.Itoa(s.During),
		},
	}
	p := Phase{Duration: elapsed, Events: int64(s.During + 1), Latency: NewHistogram(), Errors: sendErrors}
	var c Counts
	for _, m := range members {
		c = c.Add(m.faults)
		p.Deliveries += m.deliveries
		p.Errors += m.errs
		if m.caughtUp {
			p.Latency.Record(m.catchUp)
		}
	}
	p.Lost, p.Duplicates, p.Reordered = c.Lost, c.Duplicates, c.Reordered
	res.Steady = p
	return res, nil
}

// hasSeq reports whether the view's timeline holds event seq.
func hasSeq(v protocol.View, seq int) bool {
	if seq <= 0 {
		return true
	}
	for _, ev := range slices.Backward(v.Timeline) {
		if n, _, ok := stampOfEvent(ev); ok && int(n) == seq {
			return true
		}
	}
	return false
}

// waitForSeq reads the subscription until the view holds event seq or ctx ends.
func waitForSeq(ctx context.Context, sub *client.Subscription, seq int) error {
	for !hasSeq(sub.View(), seq) {
		if _, err := sub.Next(ctx); err != nil {
			return fmt.Errorf("waiting for event %d: %w", seq, err)
		}
	}
	return nil
}

// verifyTimeline checks the stamped events of a final view against 1..total: a missing one is
// lost, a repeated one a duplicate, one out of order a reorder. It also counts how many of the
// events after `before` the view holds.
func verifyTimeline(v protocol.View, before, total int) (faults Counts, delivered int64) {
	seen := make(map[int]int, total)
	prev := 0
	for _, ev := range v.Timeline {
		n, _, ok := stampOfEvent(ev)
		if !ok {
			continue
		}
		seq := int(n)
		seen[seq]++
		if seq < prev {
			faults.Reordered++
		}
		prev = max(prev, seq)
	}
	for seq := 1; seq <= total; seq++ {
		switch c := seen[seq]; {
		case c == 0:
			faults.Lost++
		case c > 1:
			faults.Duplicates += int64(c - 1)
		}
		if seq > before && seen[seq] > 0 {
			delivered++
		}
	}
	return faults, delivered
}
