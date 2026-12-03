// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server_test

import (
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server"
)

func TestMergeTrace(t *testing.T) {
	const (
		reqTP  = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
		connTP = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	)
	bag := protocol.RunIDBaggageKey + "=run-1"
	cases := []struct {
		name      string
		req, conn *protocol.Trace
		want      *protocol.Trace
	}{
		{"both absent", nil, nil, nil},
		{"both empty", &protocol.Trace{}, &protocol.Trace{}, nil},
		{
			"baggage only keeps the connection parent and its state",
			&protocol.Trace{Baggage: bag}, &protocol.Trace{Traceparent: connTP, Tracestate: "c=1"},
			&protocol.Trace{Traceparent: connTP, Tracestate: "c=1", Baggage: bag},
		},
		{
			"request parent wins and brings its state",
			&protocol.Trace{Traceparent: reqTP, Tracestate: "r=1"}, &protocol.Trace{Traceparent: connTP, Tracestate: "c=1"},
			&protocol.Trace{Traceparent: reqTP, Tracestate: "r=1"},
		},
		{
			"request parent without state does not take the connection state",
			&protocol.Trace{Traceparent: reqTP}, &protocol.Trace{Traceparent: connTP, Tracestate: "c=1"},
			&protocol.Trace{Traceparent: reqTP},
		},
		{
			"request state without parent is dropped",
			&protocol.Trace{Tracestate: "r=1"}, &protocol.Trace{Traceparent: connTP},
			&protocol.Trace{Traceparent: connTP},
		},
		{"request state without any parent is dropped", &protocol.Trace{Tracestate: "r=1"}, nil, nil},
		{"connection state without parent is dropped", nil, &protocol.Trace{Tracestate: "c=1"}, nil},
		{
			"baggage is never taken from the connection", nil, &protocol.Trace{Traceparent: connTP, Baggage: bag},
			&protocol.Trace{Traceparent: connTP},
		},
		{
			"request baggage with request parent", &protocol.Trace{Traceparent: reqTP, Baggage: bag}, nil,
			&protocol.Trace{Traceparent: reqTP, Baggage: bag},
		},
		{"baggage alone", &protocol.Trace{Baggage: bag}, nil, &protocol.Trace{Baggage: bag}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := server.MergeTrace(c.req, c.conn)
			switch {
			case c.want == nil && got != nil:
				t.Fatalf("got %+v, want nil", *got)
			case c.want != nil && got == nil:
				t.Fatalf("got nil, want %+v", *c.want)
			case c.want != nil && *got != *c.want:
				t.Fatalf("got %+v, want %+v", *got, *c.want)
			}
		})
	}
}
