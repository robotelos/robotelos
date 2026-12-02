// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package dial is the client SDK's one-call connector: it picks the transport
// binding by name. Import it when you want every transport; import a binding
// package directly when you only need one and want fewer dependencies.
package dial

import (
	"context"
	"fmt"

	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/grpcbind"
	"github.com/robotelos/robotelos/protocol/transport/httpsse"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
)

// Transport names accepted by Options.
const (
	WebSocket = "ws"
	GRPC      = "grpc"
	SSE       = "sse"
)

// Options says where and how to connect.
type Options struct {
	Transport string // WebSocket, GRPC or SSE
	URL       string // ws://host/v1/ws, host:port for gRPC, or http://host for SSE
	Token     string // bearer token
}

// Conn opens a transport connection.
func Conn(ctx context.Context, o Options) (transport.Conn, error) {
	switch o.Transport {
	case WebSocket:
		return websocket.Dial(ctx, o.URL, o.Token)
	case GRPC:
		return grpcbind.Dial(ctx, o.URL, o.Token)
	case SSE:
		return httpsse.Dial(ctx, o.URL, o.Token, nil)
	}
	return nil, fmt.Errorf("dial: unknown transport %q", o.Transport)
}

// Client opens a connection and returns a started client. Call Initialize next.
func Client(ctx context.Context, o Options) (*client.Client, error) {
	conn, err := Conn(ctx, o)
	if err != nil {
		return nil, err
	}
	return client.New(conn), nil
}
