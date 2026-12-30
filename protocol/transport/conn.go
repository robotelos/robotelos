// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package transport defines the seam between the message layer and a
// concrete transport (proposal section 12), and an in-memory transport.
package transport

import (
	"context"
	"fmt"
	"io"
	"sync"
)

// ErrClosed is returned by Send and Recv after the connection closed.
var ErrClosed = io.EOF

// RefusedError is returned by a dial when the server answered but did not accept the login. Dialing again at once with
// the same login is pointless, unlike after an outage. The text holds the status and nothing else that was sent.
type RefusedError struct {
	// Status is the HTTP status of the answer: 401 or 403.
	Status int
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("transport: the server refused the connection (status %d)", e.Status)
}

// Conn carries whole, bounded messages in order between two peers. Send is
// safe for concurrent use. Recv has a single reader. Close is idempotent and
// makes the peer's Recv return ErrClosed after queued messages are read.
type Conn interface {
	Send(ctx context.Context, msg []byte) error
	Recv(ctx context.Context) ([]byte, error)
	Close() error
}

// GenerationSender is an optional binding contract for subscription pushes.
// Cancellation can suppress pending work but must not close the connection.
// A binding may still finish a write that started while the generation was active.
// A terminal push asks the binding to wait for the write instead of returning
// on queue admission, so normal pump cleanup cannot cancel the notice.
type GenerationSender interface {
	SendGeneration(ctx context.Context, msg []byte, terminal bool) error
}

// SessionInputPump is an opt-in capability for transports whose Recv can run
// concurrently with a blocked session handler and returns promptly on context
// cancellation or Close. It also requires immediate close support for bounded
// queue overflow. The server uses it to observe peer disconnects while a
// request is waiting on storage. Other transports retain the inline read path.
type SessionInputPump interface {
	Conn
	ImmediateCloser
	SessionInputPump()
}

// RequestAdmission is an optional binding capability for requests whose
// connection-scoped side effects must not begin after their caller cancels.
// Implementations atomically check the request lifetime at the admission
// point. Once admitted, the operation may complete even if its response caller
// later disconnects.
type RequestAdmission interface {
	AdmitRequest(id string) bool
}

// ImmediateCloser is an optional transport capability for failing a
// connection without waiting for a peer close handshake. CloseNow must be
// safe concurrently with Recv and with another CloseNow call.
type ImmediateCloser interface {
	CloseNow() error
}

// CloseImmediately uses the transport's abortive close when available.
func CloseImmediately(c Conn) error {
	if immediate, ok := c.(ImmediateCloser); ok {
		return immediate.CloseNow()
	}
	return c.Close()
}

type pipeEnd struct {
	in   chan []byte
	out  chan []byte
	done chan struct{}
	peer *pipeEnd
	once sync.Once
}

// Pipe returns two connected in-memory Conns.
func Pipe() (Conn, Conn) {
	a := &pipeEnd{in: make(chan []byte, 64), done: make(chan struct{})}
	b := &pipeEnd{in: make(chan []byte, 64), done: make(chan struct{})}
	a.out, b.out = b.in, a.in
	a.peer, b.peer = b, a
	return a, b
}

func (p *pipeEnd) Send(ctx context.Context, msg []byte) error {
	select {
	case <-p.done:
		return ErrClosed
	case <-p.peer.done:
		return ErrClosed
	default:
	}
	cp := append([]byte(nil), msg...)
	select {
	case p.out <- cp:
		return nil
	case <-p.done:
		return ErrClosed
	case <-p.peer.done:
		return ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *pipeEnd) Recv(ctx context.Context) ([]byte, error) {
	select {
	case m := <-p.in:
		return m, nil
	default:
	}
	select {
	case m := <-p.in:
		return m, nil
	case <-p.done:
		return nil, ErrClosed
	case <-p.peer.done:
		select {
		case m := <-p.in:
			return m, nil
		default:
			return nil, ErrClosed
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *pipeEnd) Close() error {
	p.once.Do(func() { close(p.done) })
	return nil
}
