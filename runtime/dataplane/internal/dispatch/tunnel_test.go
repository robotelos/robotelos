// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts"
)

// connectProxy is a TLS server that answers CONNECT the way atenet-router does
// for an allowed actor: it requires the routing header, returns 200, then relays
// bytes. For the test it echoes one line back with an "echo:" prefix.
func connectProxy(t *testing.T, seen chan<- *http.Request) *httptest.Server {
	t.Helper()
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		seen <- r
		if r.Header.Get(TargetActorHeaderForTest) != "team-a/robotelos-run" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		hijacker, ok := w.(http.Hijacker)
		if !ok {
			t.Error("response writer cannot hijack")
			return
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 200 OK\r\n\r\n")
		_ = rw.Flush()
		line, err := rw.ReadString('\n')
		if err != nil {
			return
		}
		_, _ = rw.WriteString("echo:" + line)
		_ = rw.Flush()
	}))
}

// TargetActorHeaderForTest mirrors the Substrate routing header name.
const TargetActorHeaderForTest = "ate-target-actor"

func proxyTLSConfig(srv *httptest.Server) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: "example.com"}
}

func TestConnectTunnelSendsAuthorityAndRoutingHeader(t *testing.T) {
	seen := make(chan *http.Request, 1)
	srv := connectProxy(t, seen)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := dialConnectTunnel(ctx, srv.Listener.Addr().String(), proxyTLSConfig(srv), &hosts.Tunnel{
		Authority: "robotelos-run:9090",
		Headers:   map[string]string{TargetActorHeaderForTest: "team-a/robotelos-run"},
	})
	if err != nil {
		t.Fatalf("dialConnectTunnel: %v", err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.Write([]byte("ping\n")); err != nil {
		t.Fatal(err)
	}
	reply, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if reply != "echo:ping\n" {
		t.Fatalf("tunnel reply = %q, want echo:ping", reply)
	}

	req := <-seen
	if req.Host != "robotelos-run:9090" {
		t.Fatalf("CONNECT authority = %q, want robotelos-run:9090", req.Host)
	}
	if got := req.Header.Get(TargetActorHeaderForTest); got != "team-a/robotelos-run" {
		t.Fatalf("routing header = %q", got)
	}
}

func TestConnectTunnelReportsRefusal(t *testing.T) {
	seen := make(chan *http.Request, 1)
	srv := connectProxy(t, seen)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := dialConnectTunnel(ctx, srv.Listener.Addr().String(), proxyTLSConfig(srv), &hosts.Tunnel{
		Authority: "robotelos-run:9090",
		Headers:   map[string]string{TargetActorHeaderForTest: "other/actor"},
	})
	if err == nil || !strings.Contains(err.Error(), "refused CONNECT") {
		t.Fatalf("error = %v, want a refused CONNECT", err)
	}
}

func TestConnectRequestIsDeterministic(t *testing.T) {
	tunnel := &hosts.Tunnel{
		Authority: "a:9090",
		Headers:   map[string]string{"z-header": "2", "ate-target-actor": "team-a/a"},
	}
	want := "CONNECT a:9090 HTTP/1.1\r\nHost: a:9090\r\nate-target-actor: team-a/a\r\nz-header: 2\r\n\r\n"
	if got := connectRequest(tunnel); got != want {
		t.Fatalf("connectRequest = %q, want %q", got, want)
	}
}

// A proxy that completes TLS and then never answers CONNECT must not hold the caller
// past its context. Cancellation has to interrupt the wait for the response.
func TestConnectTunnelCancellationInterruptsAStalledResponse(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		<-release // read nothing, answer nothing
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) }) // runs before srv.Close

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	done := make(chan error, 1)
	go func() {
		_, err := dialConnectTunnel(ctx, srv.Listener.Addr().String(), proxyTLSConfig(srv), &hosts.Tunnel{
			Authority: "robotelos-run:9090",
		})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a cancelled CONNECT must fail")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("the error must say the context was cancelled: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation did not interrupt the wait for the CONNECT response")
	}
}
