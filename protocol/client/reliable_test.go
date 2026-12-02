// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/transport"
)

func TestRetryableClassification(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		retry     bool
		reconnect bool
	}{
		{"no error", nil, false, false},
		{"retryable protocol error", &protocol.Error{Code: "internal", Retryable: true}, true, false},
		{"permanent protocol error", &protocol.Error{Code: "invalid_command"}, false, false},
		{"closed connection", ErrClosed, true, true},
		{"transport failure", errors.New("send command: broken pipe"), true, true},
		{"cancelled", context.Canceled, false, false},
	}
	for _, c := range cases {
		retry, reconnect := retryable(c.err)
		if retry != c.retry || reconnect != c.reconnect {
			t.Errorf("%s: got retry=%v reconnect=%v, want %v %v", c.name, retry, reconnect, c.retry, c.reconnect)
		}
	}
}

// A server that says "try again in 80 ms" is obeyed even if the client's own
// backoff would be shorter.
func TestRetryAfterFromTheServerIsHonored(t *testing.T) {
	attempts := 0
	dial := func(context.Context) (*Client, error) {
		a, b := transport.Pipe()
		go func() {
			ctx := context.Background()
			for {
				raw, err := b.Recv(ctx)
				if err != nil {
					return
				}
				var req protocol.Request
				if json.Unmarshal(raw, &req) != nil {
					continue
				}
				var resp protocol.Response
				switch req.Op {
				case protocol.OpCommand:
					attempts++
					if attempts == 1 {
						resp = protocol.Response{ID: req.ID, Error: &protocol.Error{Code: "rate_limited", Retryable: true, RetryAfterMs: 80}}
					} else {
						rcp, _ := json.Marshal(protocol.Receipt{ReceiptID: "rcp_1", CommandID: "c", Disposition: protocol.Accepted})
						resp = protocol.Response{ID: req.ID, OK: true, Result: rcp}
					}
				default:
					resp = protocol.Response{ID: req.ID, OK: true, Result: json.RawMessage(`{"protocol_version":"1"}`)}
				}
				out, _ := json.Marshal(resp)
				_ = b.Send(ctx, out)
			}
		}()
		c := New(a)
		if _, err := c.Initialize(context.Background(), protocol.InitializeRequest{}); err != nil {
			return nil, err
		}
		return c, nil
	}
	r := NewReliable(dial, RetryPolicy{MaxAttempts: 3, BaseDelay: time.Millisecond, MaxDelay: 2 * time.Millisecond, AttemptTimeout: 2 * time.Second})
	defer func() { _ = r.Close() }()

	start := time.Now()
	rcp, err := r.Command(context.Background(), protocol.Command{CommandID: "c", Type: protocol.CmdSubmitMessage})
	if err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("command: %+v, %v", rcp, err)
	}
	if elapsed := time.Since(start); elapsed < 80*time.Millisecond {
		t.Fatalf("retried after %v, the server asked for at least 80 ms", elapsed)
	}
	if attempts != 2 {
		t.Fatalf("want 2 attempts, got %d", attempts)
	}
}
