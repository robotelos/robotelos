// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/transport"
)

func smallStorm(d Dialer) ReconnectStorm {
	return ReconnectStorm{Dial: d, AgentID: "mock", Followers: 4, Before: 5, During: 6, Drain: 5 * time.Second}
}

// Every follower drops at once and comes back with its old view while events were sent in the
// gap. Each must end up with every event exactly once, whether the server resumed or sent a
// snapshot, and must get the next live event.
func TestReconnectStormCatchesUpEveryFollower(t *testing.T) {
	res, err := smallStorm(inProcess(t, nil)).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := res.Steady
	if p.Lost+p.Duplicates+p.Reordered+p.Errors != 0 {
		t.Fatalf("faults after a reconnect: %+v", p)
	}
	// the 6 events of the gap and the live probe, at each of the 4 followers
	if p.Events != 7 || p.Deliveries != 4*7 || p.Latency.Count() != 4 {
		t.Fatalf("events %d, deliveries %d, catch-up samples %d; want 7, 28, 4", p.Events, p.Deliveries, p.Latency.Count())
	}
	if p.Latency.Quantile(0.5) <= 0 {
		t.Fatalf("catch-up time %v is not a time", p.Latency.Quantile(0.5))
	}
	if res.Scenario != "reconnect-storm" || res.Params["followers"] != "4" || res.Params["during"] != "6" {
		t.Fatalf("scenario %q params %v", res.Scenario, res.Params)
	}
}

// A follower that loses a push after it came back is an error of the run.
func TestReconnectStormNoticesAFollowerThatLosesAnEventAfterReconnecting(t *testing.T) {
	d := inProcess(t, func(n int, c transport.Conn) transport.Conn {
		if n > 4 { // the sender is 0, the first followers 1 to 4; the rest are the reconnects
			return &shapedConn{Conn: c, dropPush: 1, isPushMsg: isFramesPush}
		}
		return c
	})
	s := smallStorm(d)
	s.Drain = 300 * time.Millisecond
	res, err := s.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Usable() || res.Steady.Lost+res.Steady.Errors == 0 {
		t.Fatalf("a lost event after the reconnect went unnoticed: %+v", res.Steady)
	}
}

func TestReconnectStormRejectsABadScenario(t *testing.T) {
	good := smallStorm(inProcess(t, nil))
	for name, mod := range map[string]func(*ReconnectStorm){
		"no followers":  func(s *ReconnectStorm) { s.Followers = 0 },
		"no gap":        func(s *ReconnectStorm) { s.During = 0 },
		"no dialer":     func(s *ReconnectStorm) { s.Dial = nil },
		"unknown agent": func(s *ReconnectStorm) { s.AgentID = "no-such-agent" },
	} {
		s := good
		mod(&s)
		if _, err := s.Run(t.Context()); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func timelineOf(seqs ...int) protocol.View {
	var v protocol.View
	for _, s := range seqs {
		text := stamp(s, time.Unix(0, 1))
		b, _ := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(text)}})
		v.Timeline = append(v.Timeline, protocol.Event{Type: protocol.TypeMessage, Content: b})
	}
	return v
}

func TestVerifyTimeline(t *testing.T) {
	cases := []struct {
		name          string
		seqs          []int
		wantFaults    Counts
		wantDelivered int64
	}{
		{"complete", []int{1, 2, 3, 4, 5}, Counts{}, 3},
		{"one missing", []int{1, 2, 4, 5}, Counts{Lost: 1}, 2},
		{"missing in the gap and at the end", []int{1, 2}, Counts{Lost: 3}, 0},
		{"repeated", []int{1, 2, 3, 3, 4, 5}, Counts{Duplicates: 1}, 3},
		{"out of order", []int{1, 3, 2, 4, 5}, Counts{Reordered: 1}, 3},
		{"nothing", nil, Counts{Lost: 5}, 0},
	}
	for _, c := range cases {
		faults, delivered := verifyTimeline(timelineOf(c.seqs...), 2, 5)
		if faults != c.wantFaults || delivered != c.wantDelivered {
			t.Errorf("%s: faults %+v delivered %d, want %+v and %d", c.name, faults, delivered, c.wantFaults, c.wantDelivered)
		}
	}
}

func TestHasSeq(t *testing.T) {
	v := timelineOf(1, 2, 3)
	if !hasSeq(v, 3) || !hasSeq(v, 1) || hasSeq(v, 4) {
		t.Fatal("hasSeq does not read the timeline")
	}
	if !hasSeq(protocol.View{}, 0) || hasSeq(protocol.View{}, 1) {
		t.Fatal("an empty view holds event 0 only")
	}
}
