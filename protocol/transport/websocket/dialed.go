// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package websocket

import (
	"context"
	"time"

	ws "github.com/coder/websocket"

	"github.com/robotelos/robotelos/protocol/transport"
)

// DialOption configures Dial.
type DialOption func(*dialOptions)

type dialOptions struct {
	pingInterval, pongTimeout, handshakeTimeout time.Duration
}

const defaultHandshakeTimeout = 10 * time.Second

func newDialOptions(opts []DialOption) dialOptions {
	o := dialOptions{pingInterval: DefaultPingInterval, pongTimeout: DefaultPongTimeout, handshakeTimeout: defaultHandshakeTimeout}
	for _, opt := range opts {
		opt(&o)
	}
	if o.pongTimeout <= 0 {
		o.pongTimeout = DefaultPongTimeout
	}
	return o
}

// WithClientKeepAlive sets how often the client pings the server and how long it waits for the pong before it drops the
// connection. Without the ping, a network that disappears without a close is noticed only when the operating system gives
// up on the socket. An interval of zero or less turns the ping off; a timeout of zero or less selects the default.
//
// A ping that falls due while one Send blocks for more than 5 s (a large message on a slow line), or for longer than the
// pong timeout if that is shorter, fails and ends the connection. A longer pong timeout does not change the 5 s; a longer
// interval makes it rarer; turning the ping off avoids it on this side only, because the answer to a ping of the server has
// the same 5 s. The interrupted Send has an unknown outcome: Follow does not send it again, Reliable does, with the same
// command id.
func WithClientKeepAlive(interval, pongTimeout time.Duration) DialOption {
	return func(o *dialOptions) { o.pingInterval, o.pongTimeout = interval, pongTimeout }
}

// dialedConn is a connection that the client pings. The ping ends with the connection: when it is closed, and when a read
// fails, because without a reader no pong is seen.
type dialedConn struct {
	conn
	stopPing context.CancelFunc
	pingDone chan struct{}
}

var _ transport.SessionInputPump = (*dialedConn)(nil)

func newDialedConn(ctx context.Context, c *ws.Conn, interval, pongTimeout time.Duration) *dialedConn {
	// The context of the dial often ends right after it; the ping lasts as long as the connection.
	ctx, stop := context.WithCancel(context.WithoutCancel(ctx))
	d := &dialedConn{conn: conn{c}, stopPing: stop, pingDone: make(chan struct{})}
	go func() {
		defer close(d.pingDone)
		keepAlive(ctx, c, interval, pongTimeout)
	}()
	return d
}

func (d *dialedConn) Recv(ctx context.Context) ([]byte, error) {
	b, err := d.conn.Recv(ctx)
	if err != nil {
		d.stopPing()
	}
	return b, err
}

func (d *dialedConn) Close() error {
	defer d.endPing()
	return d.conn.Close()
}

func (d *dialedConn) CloseNow() error {
	defer d.endPing()
	return d.conn.CloseNow()
}

// endPing runs after the close: a ping whose context ends while it is written would break the close handshake.
func (d *dialedConn) endPing() {
	d.stopPing()
	<-d.pingDone
}
