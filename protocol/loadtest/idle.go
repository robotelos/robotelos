// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Idle holds many connections open and subscribed with nothing to say, and then sends one probe
// event. It asks what an idle connection costs the server (the poll, the keepalive, the
// goroutines) and whether it survives the time: a connection that a timeout, a proxy or a
// keepalive dropped is an error of the run, and the probe must reach every one that is left.
//
// The cost itself is read from the server's metrics and the process, not from the client; the
// result here is the verdict on liveness and the probe's latency.
type Idle struct {
	Dial        Dialer
	AgentID     string
	Connections int
	Hold        time.Duration
	Drain       time.Duration
	Seed        uint64
}

// Run executes the scenario.
func (i Idle) Run(ctx context.Context) (Result, error) {
	if i.Connections < 1 {
		return Result{}, errors.New("loadtest: idle needs at least one connection")
	}
	res, err := Fanout{
		Dial: i.Dial, AgentID: i.AgentID, Followers: i.Connections, Events: 1, Interval: time.Second,
		Hold: i.Hold, Drain: i.Drain, Seed: i.Seed,
	}.Run(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("idle: %w", err)
	}
	res.Scenario = "idle"
	res.Params = map[string]string{"connections": strconv.Itoa(i.Connections), "hold": i.Hold.String()}
	res.Steady.Duration = i.Hold
	return res, nil
}
