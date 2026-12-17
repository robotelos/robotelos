// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpconn is the shared connection layer of MCP tool calls: it finds the connection of a pinned server
// and performs one call over package mcpclient. It imports neither strategy.
package mcpconn

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

// ErrNotFound means there is no connection for the key. Nothing was sent.
var ErrNotFound = errors.New("no connection to the MCP server")

// Key names the connection of one server, as one release of one agent pins it in one environment.
type Key struct {
	AccountID     string
	AgentID       string
	Environment   string
	ReleaseDigest string
	ServerID      string
	// EffectiveRevision is the revision of the release and its connections the conversation was pinned with (ADR
	// 0049): the connection is the one that revision names, never a later one.
	EffectiveRevision string
}

// ErrNotSent means that CallTool failed before its tools/call request was sent: the key was incomplete, no
// connection was found, or the session could not be opened. Any other error of CallTool may follow a sent request.
var ErrNotSent = mcpclient.ErrNotSent

// ErrIncompleteKey means a part of a key is empty. Nothing was looked up and nothing was sent.
var ErrIncompleteKey = errors.New("the key of the MCP connection is incomplete")

// validate refuses a key with an empty part; the error names the part, never a value.
func (k Key) validate() error {
	for name, v := range map[string]string{
		"account": k.AccountID, "agent": k.AgentID, "environment": k.Environment,
		"release digest": k.ReleaseDigest, "server": k.ServerID, "effective revision": k.EffectiveRevision,
	} {
		if v == "" {
			return fmt.Errorf("mcpconn: %w: no %s", ErrIncompleteKey, name)
		}
	}
	return nil
}

// Connection is where a server is and how it is spoken to.
type Connection struct {
	URL       string
	Transport string
}

// Connections finds the connection of a key. A key without one is ErrNotFound.
type Connections interface {
	Connection(ctx context.Context, key Key) (Connection, error)
}

// Static is a fixed set of connections, for tests. It must not be changed while it is read.
type Static map[Key]Connection

// Connection implements Connections.
func (s Static) Connection(_ context.Context, key Key) (Connection, error) {
	c, ok := s[key]
	if !ok {
		return Connection{}, ErrNotFound
	}
	return c, nil
}

// LookupLimit bounds the lookup of a connection. It runs before the limit of the call itself, so it has its own bound:
// the release check (at most 7.5s), this, the call (60s) and the close (1s) stay inside the 75s lease floor.
const LookupLimit = 3 * time.Second

// Runner performs one call of a tool.
type Runner struct {
	connections Connections
	client      *mcpclient.Client
}

// NewRunner constructs a Runner. The client carries the egress policy of the operator and the limits.
func NewRunner(connections Connections, client *mcpclient.Client) *Runner {
	return &Runner{connections: connections, client: client}
}

// CallTool calls one tool of the server of the key, in a session of its own. A tool that answers with an error
// is a result (IsError). An error of the client is passed on as it is classified there. A non-empty
// idempotencyKey is sent to the server in _meta (mcpclient.IdempotencyKeyMeta); it is never part of an error.
func (r *Runner) CallTool(ctx context.Context, key Key, tool string, arguments map[string]any, idempotencyKey string) (mcpclient.CallResult, error) {
	if err := key.validate(); err != nil {
		return mcpclient.CallResult{}, mcpclient.NotSent(err)
	}
	lctx, cancel := context.WithTimeout(ctx, LookupLimit)
	connection, err := r.connections.Connection(lctx, key)
	cancel()
	if err != nil {
		return mcpclient.CallResult{}, mcpclient.NotSent(fmt.Errorf("mcpconn: find the connection of server %q: %w", key.ServerID, err))
	}
	result, err := r.client.CallToolKeyed(ctx, mcpclient.Target{URL: connection.URL, Transport: connection.Transport}, tool, arguments, idempotencyKey)
	if err != nil {
		return mcpclient.CallResult{}, fmt.Errorf("mcpconn: call a tool of server %q: %w", key.ServerID, err)
	}
	return result, nil
}
