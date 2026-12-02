// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Which failed calls the soak excuses. This file has no build tag: the rule is tested by a plain
// go test, without a database.

// A business outcome is an answer, not a failure: the call was understood and refused for a reason
// the caller can act on.
func businessOutcome(err error) bool {
	switch status.Code(err) {
	case codes.OK, codes.Aborted, codes.AlreadyExists, codes.NotFound, codes.FailedPrecondition:
		return true
	}
	return false
}

type sample struct {
	op  string
	d   time.Duration
	err error
	at  time.Time
}

// faultSpan is one injected fault: when it began and when the API first answered again. A zero
// recovered means that it never did.
type faultSpan struct {
	start, recovered time.Time
}

// soakGrace is how long after the recovery a call may still fail because of the fault: the gRPC
// reconnect backoff of the clients that did not probe.
const soakGrace = 3 * time.Second

// classify splits the failures that are not business outcomes into those a fault excuses and the
// rest. A fault excuses a call that overlaps the time from its start to grace after its recovery, so
// a call that was in flight and times out later stays excused. A fault without a recovery excuses
// every call that has not ended before it.
func classify(samples []sample, spans []faultSpan, grace time.Duration) (excused, unexpected []sample) {
	for _, s := range samples {
		if businessOutcome(s.err) {
			continue
		}
		inWindow := false
		for _, f := range spans {
			if !s.at.Add(s.d).Before(f.start) && (f.recovered.IsZero() || s.at.Before(f.recovered.Add(grace))) {
				inWindow = true
			}
		}
		if inWindow {
			excused = append(excused, s)
		} else {
			unexpected = append(unexpected, s)
		}
	}
	return excused, unexpected
}

func TestClassifySoakFailures(t *testing.T) {
	f := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) // the first fault
	at := f.Add
	failed := func(from, took time.Duration) sample {
		return sample{op: "Deploy", at: at(from), d: took, err: status.Error(codes.Unavailable, "down")}
	}
	span := func(from, recovered time.Duration) faultSpan {
		return faultSpan{start: at(from), recovered: at(recovered)}
	}
	quick := []faultSpan{span(0, 500*time.Millisecond)}
	unrecovered := []faultSpan{{start: f}}
	const ms = time.Millisecond

	tests := []struct {
		name    string
		spans   []faultSpan
		sample  sample
		excused bool
	}{
		{"long after a quick recovery", quick, failed(5*time.Second, 10*ms), false},
		{"during the fault", quick, failed(100*ms, 10*ms), true},
		{"straddles the fault start", quick, failed(-time.Second, 2*time.Second), true},
		{"ends before the fault", quick, failed(-time.Second, 10*ms), false},
		{"starts during the fault and times out later", quick, failed(200*ms, 15*time.Second), true},
		{"just inside the grace", quick, failed(500*ms+soakGrace-ms, 10*ms), true},
		{"just past the grace", quick, failed(500*ms+soakGrace+ms, 10*ms), false},
		{"during a slow recovery", []faultSpan{span(0, 18*time.Second)}, failed(17*time.Second, 10*ms), true},
		{"no recovery excuses the rest of the run", unrecovered, failed(time.Hour, 10*ms), true},
		{"no recovery excuses nothing before the fault", unrecovered, failed(-time.Second, 10*ms), false},
		{"a later fault covers it", []faultSpan{quick[0], span(10*time.Second, 11*time.Second)}, failed(10*time.Second+ms, 10*ms), true},
		{"between two faults", []faultSpan{quick[0], span(10*time.Second, 11*time.Second)}, failed(7*time.Second, 10*ms), false},
		{"a fault after the call ended", []faultSpan{span(time.Minute, time.Minute+time.Second)}, failed(0, 10*ms), false},
		{"no fault at all", nil, failed(0, 10*ms), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			excused, unexpected := classify([]sample{tt.sample}, tt.spans, soakGrace)
			want, other := unexpected, excused
			if tt.excused {
				want, other = excused, unexpected
			}
			if len(want) != 1 || len(other) != 0 {
				t.Errorf("%s at fault%+v: excused %d, unexpected %d, want excused = %v",
					tt.sample.op, tt.sample.at.Sub(f), len(excused), len(unexpected), tt.excused)
			}
		})
	}

	t.Run("business outcomes never count", func(t *testing.T) {
		var samples []sample
		for _, code := range []codes.Code{codes.OK, codes.Aborted, codes.AlreadyExists, codes.NotFound, codes.FailedPrecondition} {
			for _, from := range []time.Duration{100 * ms, time.Minute} {
				samples = append(samples, sample{op: "Deploy", at: at(from), d: ms, err: status.Error(code, "answer")})
			}
		}
		excused, unexpected := classify(samples, quick, soakGrace)
		if len(excused) != 0 || len(unexpected) != 0 {
			t.Errorf("excused %d, unexpected %d, want none of either", len(excused), len(unexpected))
		}
	})
}
