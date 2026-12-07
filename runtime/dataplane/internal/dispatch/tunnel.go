// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts"
)

// dialConnectTunnel opens a TLS connection to proxyAddr and asks it, with an
// HTTP CONNECT request, for a tunnel to t.Authority. The returned connection
// carries the bytes the proxy relays after its 200 response, so the caller can
// speak HTTP/2 (gRPC) over it.
func dialConnectTunnel(ctx context.Context, proxyAddr string, cfg *tls.Config, t *hosts.Tunnel) (net.Conn, error) {
	if cfg == nil {
		return nil, errors.New("tunnel requires TLS configuration")
	}
	var d net.Dialer
	raw, err := d.DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, fmt.Errorf("dial atenet ingress %s: %w", proxyAddr, err)
	}
	conn := tls.Client(raw, cfg)
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	// Cancellation has to reach every blocking step after the dial: the TLS handshake
	// and the read of the CONNECT response. Closing the connection is the only way to
	// end a blocked read, so the watch closes it when the context ends.
	stopWatch := context.AfterFunc(ctx, func() { _ = raw.Close() })
	fail := func(err error) (net.Conn, error) {
		stopWatch()
		_ = raw.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("%w: %w", ctxErr, err)
		}
		return nil, err
	}
	if err := conn.HandshakeContext(ctx); err != nil {
		return fail(fmt.Errorf("tls handshake with atenet ingress: %w", err))
	}

	if _, err := conn.Write([]byte(connectRequest(t))); err != nil {
		return fail(fmt.Errorf("send CONNECT to %s: %w", t.Authority, err))
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodConnect})
	if err != nil {
		return fail(fmt.Errorf("read CONNECT response for %s: %w", t.Authority, err))
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("atenet ingress refused CONNECT to %s: %s", t.Authority, resp.Status))
	}
	// The watch is stopped before the tunnel is handed out. If it already closed the
	// connection, the context ended in the same instant and the tunnel is unusable.
	if !stopWatch() {
		_ = raw.Close()
		return nil, fmt.Errorf("CONNECT to %s was cancelled: %w", t.Authority, ctx.Err())
	}
	_ = conn.SetDeadline(time.Time{})
	return &bufferedConn{Conn: conn, reader: reader}, nil
}

// connectRequest encodes the CONNECT request. Headers are sorted so the
// request bytes are deterministic.
func connectRequest(t *hosts.Tunnel) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n", t.Authority, t.Authority)
	keys := make([]string, 0, len(t.Headers))
	for k := range t.Headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "%s: %s\r\n", k, t.Headers[k])
	}
	b.WriteString("\r\n")
	return b.String()
}

// tunnelKey identifies a tunnel so calls to the same actor port share one
// connection.
func tunnelKey(ep hosts.Endpoint) string {
	return ep.Address + "|" + connectRequest(ep.Tunnel)
}

// bufferedConn returns bytes the CONNECT response reader already buffered before
// reads from the underlying connection.
type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) {
	return c.reader.Read(p) //nolint:wrapcheck // io.Reader contract: io.EOF must be returned unwrapped
}
