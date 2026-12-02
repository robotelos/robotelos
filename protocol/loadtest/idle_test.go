// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/transport"
)

func smallIdle(d Dialer) Idle {
	return Idle{Dial: d, AgentID: "mock", Connections: 6, Hold: 150 * time.Millisecond, Drain: 5 * time.Second}
}

// Connected and subscribed with nothing to do, then one probe event: every connection must
// still be there and get it.
func TestIdleKeepsEveryConnectionAndTheProbeArrives(t *testing.T) {
	res, err := smallIdle(inProcess(t, nil)).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := res.Steady
	if p.Lost+p.Duplicates+p.Reordered+p.Errors != 0 {
		t.Fatalf("faults on a clean run: %+v", p)
	}
	if p.Events != 1 || p.Deliveries != 6 || p.Latency.Count() != 6 {
		t.Fatalf("events %d, deliveries %d, latencies %d; want 1, 6, 6", p.Events, p.Deliveries, p.Latency.Count())
	}
	if p.Duration != 150*time.Millisecond {
		t.Fatalf("duration %v: the measured time of an idle run is the hold", p.Duration)
	}
	if res.Scenario != "idle" || res.Params["connections"] != "6" || res.Params["hold"] != "150ms" {
		t.Fatalf("scenario %q params %v", res.Scenario, res.Params)
	}
}

// A connection that is dropped while it idles is an error of the run, even though nothing was
// sent to lose.
func TestIdleNoticesAConnectionLostWhileIdle(t *testing.T) {
	d := inProcess(t, func(n int, c transport.Conn) transport.Conn {
		if n == 2 {
			return &shapedConn{Conn: c, dieAfter: 40 * time.Millisecond}
		}
		return c
	})
	i := smallIdle(d)
	i.Drain = 300 * time.Millisecond
	res, err := i.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Steady.Errors < 1 || res.Usable() {
		t.Fatalf("a connection lost while idle went unnoticed: %+v", res.Steady)
	}
}

func TestIdleRejectsABadScenario(t *testing.T) {
	good := smallIdle(inProcess(t, nil))
	for name, mod := range map[string]func(*Idle){
		"no connections": func(i *Idle) { i.Connections = 0 },
		"no dialer":      func(i *Idle) { i.Dial = nil },
		"negative hold":  func(i *Idle) { i.Hold = -time.Second },
	} {
		i := good
		mod(&i)
		if _, err := i.Run(t.Context()); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
