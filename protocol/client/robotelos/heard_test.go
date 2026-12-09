// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"encoding/json"
	"errors"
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
