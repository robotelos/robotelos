// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package httpsse

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/robotelos/robotelos/protocol/transport"
)

type clientConn struct {
	hc     *http.Client
	base   string
	token  string
	connID string

	in     chan []byte
	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

// noRedirect keeps the bearer token with the address it was given for: a redirect could lead
// to a plain-text one, and a 307 or 308 would replay the post there.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Dial opens the SSE stream at baseURL and returns a transport.Conn. The
// token is sent as a bearer token. hc may be nil, which selects a client that
// does not follow redirects; a given client is used as it is.
func Dial(ctx context.Context, baseURL, token string, hc *http.Client) (transport.Conn, error) {
	if hc == nil {
		hc = noRedirect
	}
	sctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(sctx, http.MethodGet, baseURL+"/v1/stream", http.NoBody)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("build stream request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := hc.Do(req)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open stream: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("open stream: %s", resp.Status)
	}
	c := &clientConn{hc: hc, base: baseURL, token: token, in: make(chan []byte, 256), cancel: cancel, done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		defer func() { _ = resp.Body.Close() }()
		first := true
		err := readEvents(resp.Body, func(event, data string) bool {
			if first {
				first = false
				var hello struct {
					ConnectionID string `json:"connection_id"`
				}
				if event != "connection" || json.Unmarshal([]byte(data), &hello) != nil || hello.ConnectionID == "" {
					ready <- errors.New("stream did not start with a connection event")
					return false
				}
				c.connID = hello.ConnectionID
				ready <- nil
				return true
			}
			select {
			case c.in <- []byte(data):
			case <-c.done:
				return false
			}
			return true
		})
		if first {
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			ready <- err
		}
		_ = c.Close()
	}()
	select {
	case err := <-ready:
		if err != nil {
			cancel()
			return nil, fmt.Errorf("open stream: %w", err)
		}
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	}
	return c, nil
}

// Send posts one request; the response body joins the receive queue.
func (c *clientConn) Send(ctx context.Context, msg []byte) error {
	select {
	case <-c.done:
		return transport.ErrClosed
	default:
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/rpc", bytes.NewReader(msg))
	if err != nil {
		return fmt.Errorf("build rpc request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ConnectionHeader, c.connID)
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("post rpc: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read rpc response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("rpc: %s: %s", resp.Status, bytes.TrimSpace(body))
	}
	select {
	case c.in <- body:
		return nil
	case <-c.done:
		return transport.ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *clientConn) Recv(ctx context.Context) ([]byte, error) {
	select {
	case m := <-c.in:
		return m, nil
	default:
	}
	select {
	case m := <-c.in:
		return m, nil
	case <-c.done:
		return nil, transport.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *clientConn) Close() error {
	c.once.Do(func() {
		close(c.done)
		c.cancel()
	})
	return nil
}
