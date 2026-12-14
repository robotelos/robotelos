// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
)

func TestMarkHeardSendsOneCommandWithTargetAndForcedEstimate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := connect(t)
	conv, err := c.Start(ctx, "mock", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := conv.Ask(ctx, "hello")
	if err != nil {
		t.Fatal(err)
	}
	// The caller asks for a method the server refuses; the client fixes it to "estimate".
	h := protocol.HeardContent{Interrupted: true, PlayedMs: 5, TotalMs: 10, Method: "aligned"}
	if err := conv.MarkHeard(ctx, reply.EventID, h); err != nil {
		t.Fatalf("MarkHeard: %v", err)
	}
	// Let the marker frame reach the subscription.
	nctx, ncancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer ncancel()
	_, _ = conv.Next(nctx)

	var markers []protocol.Event
	for _, e := range conv.Subscription().View().Timeline {
		if e.Type == protocol.TypeHeard {
			markers = append(markers, e)
		}
	}
	if len(markers) != 1 {
		t.Fatalf("markers: %d, want 1", len(markers))
	}
	var got protocol.HeardContent
	if err := json.Unmarshal(markers[0].Content, &got); err != nil {
		t.Fatal(err)
	}
	if got.Method != protocol.HeardMethodEstimate || !got.Interrupted || got.PlayedMs != 5 || got.TotalMs != 10 {
		t.Fatalf("content: %+v", got)
	}
	if len(markers[0].Relations) != 1 || markers[0].Relations[0].EventID != reply.EventID {
		t.Fatalf("relations: %+v", markers[0].Relations)
	}
	for _, m := range conv.Projection().Messages {
		if m.EventID == reply.EventID && (m.PlayedMs != 5 || m.TotalMs != 10 || !m.Interrupted) {
			t.Fatalf("projection: %+v", m)
		}
	}
}

func TestMarkHeardRefusedCommandReturnsTheTypedError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := connect(t)
	conv, err := c.Start(ctx, "mock", "Demo")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := conv.Ask(ctx, "hello")
	if err != nil {
		t.Fatal(err)
	}
	err = conv.MarkHeard(ctx, reply.EventID, protocol.HeardContent{PlayedMs: 9, TotalMs: 3})
	var ce *robotelos.CommandError
	if !errors.As(err, &ce) || ce.Receipt.Error == nil || ce.Receipt.Error.Code != protocol.CodeInvalidCommand {
		t.Fatalf("error: %v", err)
	}
}

// The server handles a marker but its answer is lost and the connection drops: the client sends it
// again on a new connection, and because the command id was made before the retrying call the
// retry is the same command, so the marker is stored once.
func TestMarkHeardRetryAfterALostResponseIsStoredOnce(t *testing.T) {
	l := listenTwo(t)
	cut := newCutter(t, strings.TrimPrefix(strings.Split(l.WebSocketURL, "/v1")[0], "ws://"))
	c, err := robotelos.Connect(ctx(t), wsOptions(cut))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Start(ctx(t), "mock", "x")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := conv.Ask(ctx(t), "hello")
	if err != nil {
		t.Fatal(err)
	}
	before := cut.accepted()
	cut.dropNextResponse()
	if err := conv.MarkHeard(ctx(t), reply.EventID, protocol.HeardContent{Interrupted: true, PlayedMs: 5, TotalMs: 10}); err != nil {
		t.Fatalf("MarkHeard after the lost response: %v", err)
	}
	if cut.accepted() <= before {
		t.Fatalf("no new connection after the lost response (%d before, %d after): the retry was not exercised", before, cut.accepted())
	}
	// Give a second marker, if the retry had made one, time to arrive before counting.
	n := 0
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		nctx, ncancel := context.WithTimeout(ctx(t), 100*time.Millisecond)
		_, _ = conv.Next(nctx)
		ncancel()
		n = 0
		for _, e := range conv.Subscription().View().Timeline {
			if e.Type == protocol.TypeHeard {
				n++
			}
		}
	}
	if n != 1 {
		t.Fatalf("the marker was stored %d times, want 1", n)
	}
}
