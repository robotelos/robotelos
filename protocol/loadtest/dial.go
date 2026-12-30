// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/grpcbind"
	"github.com/robotelos/robotelos/protocol/transport/httpsse"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

// connect turns an open connection into an initialized client. A connection that cannot
// initialize is closed, so a refused token surfaces here and not on the first command.
func connect(ctx context.Context, conn transport.Conn) (*client.Client, error) {
	c := client.New(conn)
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("initialize: %w", err)
	}
	return c, nil
}

// DialWebSocket returns a Dialer for a WebSocket endpoint (ws:// or wss://). The client does not ping, so that the cost of
// an idle connection stays that of the server and comparable with earlier results.
func DialWebSocket(url, token string) Dialer {
	return func(ctx context.Context) (*client.Client, error) {
		conn, err := websocket.Dial(ctx, url, token, websocket.WithClientKeepAlive(0, 0))
		if err != nil {
			return nil, fmt.Errorf("websocket: %w", err)
		}
		return connect(ctx, conn)
	}
}

// DialGRPC returns a Dialer for a gRPC address (host:port). The connection is plaintext, as
// grpcbind.Dial is without options: use it on a loopback or a private network.
func DialGRPC(addr, token string) Dialer {
	return func(ctx context.Context) (*client.Client, error) {
		conn, err := grpcbind.Dial(ctx, addr, token)
		if err != nil {
			return nil, fmt.Errorf("grpc: %w", err)
		}
		return connect(ctx, conn)
	}
}

// DialSSE returns a Dialer for the HTTP and SSE binding at baseURL. Each follower holds one
// stream open, so the HTTP client keeps as many idle connections as there are followers; the
// default of two would open a new connection for every command. A redirect is not followed: it
// could take the token elsewhere, or off TLS.
func DialSSE(baseURL, token string) Dialer {
	hc := &http.Client{Transport: &http.Transport{
		MaxIdleConns: 0, MaxIdleConnsPerHost: 1024, IdleConnTimeout: time.Minute,
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context) (*client.Client, error) {
		conn, err := httpsse.Dial(ctx, baseURL, token, hc)
		if err != nil {
			return nil, fmt.Errorf("sse: %w", err)
		}
		return connect(ctx, conn)
	}
}
