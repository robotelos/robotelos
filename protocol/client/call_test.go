// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

// endingConn is a Conn whose server answers the first request (when answer is set) and then
// ends the connection, as a server does that refuses a connection over the limit.
type endingConn struct {
	answer *protocol.Error
	client *Client
	in     chan []byte
}

func newEndingConn(answer *protocol.Error) *endingConn {
	return &endingConn{answer: answer, in: make(chan []byte, 2)}
}

// Send queues the answer and then the end of the stream. It returns only after the client has
// seen the connection end, so that the response and the end are both there when call waits.
func (e *endingConn) Send(_ context.Context, msg []byte) error {
	var req protocol.Request
	if err := json.Unmarshal(msg, &req); err != nil {
		return fmt.Errorf("fake conn: %w", err)
	}
	if e.answer != nil {
		raw, err := json.Marshal(protocol.Response{ID: req.ID, OK: false, Error: e.answer})
		if err != nil {
			return fmt.Errorf("fake conn: %w", err)
		}
		e.in <- raw
	}
	close(e.in)
	<-e.client.done
	return nil
}

func (e *endingConn) Recv(ctx context.Context) ([]byte, error) {
	select {
	case m, ok := <-e.in:
		if !ok {
			return nil, io.EOF
		}
		return m, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (e *endingConn) Close() error { return nil }

func initialize(c *Client) error {
	_, err := c.Initialize(context.Background(), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "t"}})
	return err
}

// A response that arrived before the connection ended is the answer, not ErrClosed. The select
// in call used to pick between the two at random.
func TestAnswerBeforeTheEndOfTheConnectionIsKept(t *testing.T) {
	for i := range 64 {
		conn := newEndingConn(&protocol.Error{Code: protocol.CodeLimitExceeded, Message: "too many connections"})
		conn.client = New(conn)
		err := initialize(conn.client)
		pe, ok := errors.AsType[*protocol.Error](err)
		if !ok || pe.Code != protocol.CodeLimitExceeded || pe.Message == "" {
			t.Fatalf("client %d: %v, want limit_exceeded with a message", i, err)
		}
	}
}

// Without an answer the end of the connection is reported at once.
func TestEndOfTheConnectionWithoutAnswerIsErrClosed(t *testing.T) {
	conn := newEndingConn(nil)
	conn.client = New(conn)
	if err := initialize(conn.client); !errors.Is(err, ErrClosed) {
		t.Fatalf("got %v, want ErrClosed", err)
	}
}
