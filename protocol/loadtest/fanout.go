// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
)

// Dialer opens an initialized client. It is the seam between a scenario and a transport: an
// in-process server, a WebSocket URL or a gRPC address each provide one, and the scenario does
// not know which.
type Dialer func(ctx context.Context) (*client.Client, error)

// Fanout is one conversation with many followers and one sender. It measures what one event
// costs per subscriber: the latency from the intended send time to the arrival at each follower.
// Every event is numbered, and each follower must see every number once and in order.
type Fanout struct {
	Dial      Dialer
	AgentID   string        // the agent the conversation is created with
	Followers int           // subscribed connections, apart from the sender
	Events    int           // events in the measured phase
	Warmup    int           // events before it; sent and checked, not measured
	Interval  time.Duration // between two sends
	Drain     time.Duration // how long to wait for the last event at every follower
	Seed      uint64        // recorded in the result
	RunID     string        // makes the command IDs of this run unique; random when empty
	Hold      time.Duration // how long the followers sit connected before the first send
}

// follower is what one subscribed connection observed. The reader goroutine owns it until it
// ends; the runner reads it afterwards.
type follower struct {
	hist       *Histogram
	seq        SequenceChecker
	deliveries int64
	errors     int64
	complete   chan struct{} // closed when the last event arrived
	once       sync.Once
}

const textPrefix = "lt|"

// stamp is the text of event seq, meant to be sent at intended.
func stamp(seq int, intended time.Time) string {
	return textPrefix + strconv.Itoa(seq) + "|" + strconv.FormatInt(intended.UnixNano(), 10)
}

// parseStamp reads a stamp; ok is false for any other text.
func parseStamp(s string) (seq uint64, intended time.Time, ok bool) {
	rest, found := strings.CutPrefix(s, textPrefix)
	if !found {
		return 0, time.Time{}, false
	}
	a, b, found := strings.Cut(rest, "|")
	if !found {
		return 0, time.Time{}, false
	}
	n, err1 := strconv.ParseUint(a, 10, 64)
	ns, err2 := strconv.ParseInt(b, 10, 64)
	if err1 != nil || err2 != nil {
		return 0, time.Time{}, false
	}
	return n, time.Unix(0, ns), true
}

// stampOf extracts the stamp from a frame, if it carries one.
func stampOf(fr protocol.Frame) (seq uint64, intended time.Time, ok bool) {
	return stampOfEvent(fr.Event)
}

// stampOfEvent extracts the stamp from an event, if it carries one.
func stampOfEvent(ev protocol.Event) (seq uint64, intended time.Time, ok bool) {
	if ev.Type != protocol.TypeMessage {
		return 0, time.Time{}, false
	}
	var mc protocol.MessageContent
	if json.Unmarshal(ev.Content, &mc) != nil || len(mc.Parts) == 0 || mc.Parts[0].Text == nil {
		return 0, time.Time{}, false
	}
	return parseStamp(*mc.Parts[0].Text)
}

func (f Fanout) validate() error {
	switch {
	case f.Dial == nil:
		return errors.New("loadtest: fanout needs a Dialer")
	case f.Followers < 1:
		return errors.New("loadtest: fanout needs at least one follower")
	case f.Events < 1:
		return errors.New("loadtest: fanout needs at least one event")
	case f.Interval <= 0:
		return errors.New("loadtest: fanout needs a send interval")
	case f.Hold < 0:
		return errors.New("loadtest: fanout cannot hold for a negative time")
	}
	return nil
}

// Run executes the scenario and returns its result. An error means the run could not be carried
// out (a connection did not open); faults the run observed are in the result.
func (f Fanout) Run(ctx context.Context) (Result, error) {
	if err := f.validate(); err != nil {
		return Result{}, err
	}
	if f.Drain <= 0 {
		f.Drain = 5 * time.Second
	}
	total := f.Warmup + f.Events

	sender, err := f.Dial(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("dial sender: %w", err)
	}
	defer func() { _ = sender.Close() }()
	runID := f.RunID
	if runID == "" {
		runID = strconv.FormatUint(rand.Uint64(), 36)
	}
	rcp, err := sender.CreateConversation(ctx, "lt-"+runID+"-create", f.AgentID, "load test "+runID)
	if err != nil {
		return Result{}, fmt.Errorf("create conversation: %w", err)
	}
	if rcp.Disposition != protocol.Accepted {
		return Result{}, createRejected(f.AgentID, rcp)
	}

	rctx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { stop(); wg.Wait() }() // no reader outlives the run, also on an early return
	fs := make([]*follower, f.Followers)
	for i := range fs {
		c, err := f.Dial(ctx)
		if err != nil {
			return Result{}, fmt.Errorf("dial follower %d: %w", i, err)
		}
		defer func() { _ = c.Close() }()
		sub, err := c.Subscribe(ctx, rcp.ConversationID, nil)
		if err != nil {
			return Result{}, fmt.Errorf("subscribe follower %d: %w", i, err)
		}
		fo := &follower{hist: NewHistogram(), complete: make(chan struct{})}
		fs[i] = fo
		wg.Go(func() { fo.read(rctx, sub, f.Warmup, total) })
	}

	if f.Hold > 0 { // the followers idle; a connection that drops now counts as an error of the run
		select {
		case <-time.After(f.Hold):
		case <-ctx.Done():
			return Result{}, fmt.Errorf("hold: %w", ctx.Err())
		}
	}

	var sendErrors atomic.Int64
	var maxLag time.Duration
	_, perr := Pace(ctx, total, f.Interval, func(ctx context.Context, k Tick) error {
		if k.Index >= f.Warmup {
			maxLag = max(maxLag, time.Since(k.Intended))
		}
		seq := k.Index + 1
		r, err := sender.SendText(ctx, rcp.ConversationID, "lt-"+runID+"-"+strconv.Itoa(seq), stamp(seq, k.Intended))
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			sendErrors.Add(1) // counted, and the schedule goes on
		case r.Disposition != protocol.Accepted:
			sendErrors.Add(1) // a rejected command is a fault, not a gap to find later
		}
		return nil
	})
	if perr != nil {
		return Result{}, fmt.Errorf("send: %w", perr)
	}

	// One deadline for all followers: what is still missing when it passes is counted as lost.
	dctx, dcancel := context.WithTimeout(ctx, f.Drain)
	defer dcancel()
	for _, fo := range fs {
		select {
		case <-fo.complete:
		case <-dctx.Done():
		}
	}
	stop()
	wg.Wait()

	res := Result{
		Scenario: "fanout", Seed: f.Seed, Env: CurrentEnv(),
		Params: map[string]string{"followers": strconv.Itoa(f.Followers), "interval": f.Interval.String(), "events": strconv.Itoa(f.Events)},
	}
	p := Phase{Duration: time.Duration(f.Events) * f.Interval, Events: int64(f.Events), MaxScheduleLag: maxLag, Latency: NewHistogram(), Errors: sendErrors.Load()}
	var c Counts
	for _, fo := range fs {
		c = c.Add(fo.seq.Finish(uint64(total)))
		p.Deliveries += fo.deliveries
		p.Errors += fo.errors
		p.Latency.Merge(fo.hist)
	}
	p.Lost, p.Duplicates, p.Reordered = c.Lost, c.Duplicates, c.Reordered
	res.Steady = p
	return res, nil
}

// read follows the subscription until ctx ends, checking and timing every numbered event. Events
// numbered above warmup are measured.
func (fo *follower) read(ctx context.Context, sub *client.Subscription, warmup, total int) {
	for {
		fr, err := sub.Next(ctx)
		if err != nil {
			if ctx.Err() == nil {
				fo.errors++
			}
			return
		}
		seq, intended, ok := stampOf(fr)
		if !ok {
			continue
		}
		fo.seq.Observe(seq)
		if int(seq) > warmup {
			fo.hist.Record(time.Since(intended))
			fo.deliveries++
		}
		if int(seq) == total {
			fo.once.Do(func() { close(fo.complete) })
		}
	}
}

// rejected describes a command the server did not accept, with the reason it gave.
func rejected(what string, r protocol.Receipt) error {
	if r.Error != nil {
		return fmt.Errorf("%s: the server answered %q: %w", what, r.Disposition, r.Error)
	}
	return fmt.Errorf("%s: the server answered %q", what, r.Disposition)
}

// createRejected is the error of a conversation the server would not create with agent. When the
// server does not know the agent the error says so: the run does not fall back to another agent.
func createRejected(agent string, r protocol.Receipt) error {
	if r.Error != nil && r.Error.Code == protocol.CodeUnknownTarget {
		return fmt.Errorf("create conversation: the server does not know the agent %q; the run did not fall back to mock: %w", agent, r.Error)
	}
	return rejected(fmt.Sprintf("create conversation with agent %q", agent), r)
}
