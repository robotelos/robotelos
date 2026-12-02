// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/transport"
)

func smallMany(d Dialer) ManyConversations {
	return ManyConversations{Dial: d, AgentID: "mock", Conversations: 4, FollowersPer: 2, Events: 12, Warmup: 3, Interval: 3 * time.Millisecond, Drain: 5 * time.Second}
}

// Several conversations run at once on one server. Each follower sees only its own
// conversation's events, once and in order, and the result sums the groups.
func TestManyConversationsDeliversEverythingToItsOwnFollowers(t *testing.T) {
	res, err := smallMany(inProcess(t, nil)).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := res.Steady
	if p.Lost+p.Duplicates+p.Reordered+p.Errors != 0 {
		t.Fatalf("faults on a clean run: %+v", p)
	}
	if p.Events != 4*12 || p.Deliveries != 4*2*12 || p.Latency.Count() != 4*2*12 {
		t.Fatalf("events %d, deliveries %d, latencies %d; want 48, 96, 96", p.Events, p.Deliveries, p.Latency.Count())
	}
	if res.Scenario != "many-conversations" || res.Params["conversations"] != "4" || res.Params["followers_per"] != "2" {
		t.Fatalf("scenario %q params %v", res.Scenario, res.Params)
	}
}

// A fault in the groups makes the whole run invalid. The order in which concurrent groups dial
// is not fixed, so every connection loses its sixth push; a sender receives none.
func TestManyConversationsAFaultInTheGroupsFailsTheRun(t *testing.T) {
	d := inProcess(t, func(_ int, c transport.Conn) transport.Conn {
		return &shapedConn{Conn: c, dropPush: 6, isPushMsg: isFramesPush}
	})
	m := smallMany(d)
	m.Drain = 300 * time.Millisecond
	res, err := m.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Usable() || res.Steady.Lost+res.Steady.Errors == 0 {
		t.Fatalf("a fault in one group went unnoticed: %+v", res.Steady)
	}
}

func TestManyConversationsRejectsABadScenarioAndReportsAGroupError(t *testing.T) {
	good := smallMany(inProcess(t, nil))
	for name, mod := range map[string]func(*ManyConversations){
		"no conversations": func(m *ManyConversations) { m.Conversations = 0 },
		"no followers":     func(m *ManyConversations) { m.FollowersPer = 0 },
		"no dialer":        func(m *ManyConversations) { m.Dial = nil },
		"unknown agent":    func(m *ManyConversations) { m.AgentID = "no-such-agent" },
	} {
		m := good
		mod(&m)
		if _, err := m.Run(t.Context()); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// The merged phase sums every count, takes the worst schedule delay, and makes one
// distribution of the latencies.
func TestMergePhases(t *testing.T) {
	h1, h2 := NewHistogram(), NewHistogram()
	h1.Record(time.Millisecond)
	h2.Record(time.Second)
	a := Result{Steady: Phase{Duration: time.Second, Events: 1, Deliveries: 2, Lost: 3, Duplicates: 4, Reordered: 5, Errors: 6, MaxScheduleLag: 7 * time.Millisecond, Latency: h1}}
	b := Result{Steady: Phase{Duration: 2 * time.Second, Events: 10, Deliveries: 20, Lost: 30, Duplicates: 40, Reordered: 50, Errors: 60, MaxScheduleLag: 3 * time.Millisecond, Latency: h2}}
	c := Result{Steady: Phase{Events: 100}} // a group without a histogram
	got := mergePhases([]Result{a, b, c})
	if got.Duration != 2*time.Second || got.Events != 111 || got.Deliveries != 22 || got.Lost != 33 ||
		got.Duplicates != 44 || got.Reordered != 55 || got.Errors != 66 || got.MaxScheduleLag != 7*time.Millisecond {
		t.Fatalf("merged %+v", got)
	}
	if got.Latency.Count() != 2 || got.Latency.Max() < 900*time.Millisecond {
		t.Fatalf("latency: count %d max %v", got.Latency.Count(), got.Latency.Max())
	}
}
