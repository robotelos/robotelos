// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

// An app calls an operation the server registered and tells from the features whether it is there. A
// retryable answer is repeated with the same body, so an operation that changes something sees its
// request id twice and can answer the repeat from the first.
func TestAnAppCallsAnOperationTheServerOffers(t *testing.T) {
	var seen atomic.Int32
	srv, err := server.New(server.Config{Operations: map[string]server.Operation{
		"whoami": {Feature: "who", Handle: func(_ context.Context, p server.Principal, body json.RawMessage) (any, *protocol.Error) {
			var in struct {
				RequestID string `json:"request_id"`
			}
			_ = json.Unmarshal(body, &in)
			if seen.Add(1) == 1 {
				return nil, &protocol.Error{Code: protocol.CodeInternal, Retryable: true, RetryAfterMs: 1}
			}
			return map[string]string{"principal": p.ID, "request_id": in.RequestID}, nil
		}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := robotelos.FromConn(ctx, a, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if !c.HasServerFeature("who") || c.HasServerFeature("schedules") {
		t.Fatal("the features do not say which operations the server offers")
	}
	var got map[string]string
	if err := c.Call(ctx, "whoami", map[string]string{"request_id": "r-1"}, &got); err != nil {
		t.Fatal(err)
	}
	if got["principal"] != alice.ID || got["request_id"] != "r-1" || seen.Load() != 2 {
		t.Errorf("answer %v after %d calls, want alice and r-1 after one retry", got, seen.Load())
	}
}
