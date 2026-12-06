// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func newFront(t *testing.T, backend http.Handler) *httptest.Server {
	t.Helper()
	be := httptest.NewServer(backend)
	t.Cleanup(be.Close)
	u, err := url.Parse(be.URL)
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(Dist(), u)
	if err != nil {
		t.Fatal(err)
	}
	fe := httptest.NewServer(h)
	t.Cleanup(fe.Close)
	return fe
}

func get(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func notFound(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) }

// (a) SPA fallback.
func TestDeepLinkFallsBackToIndex(t *testing.T) {
	fe := newFront(t, http.HandlerFunc(notFound))
	for _, p := range []string{"/", "/agents/42/runs", "/settings"} {
		resp, body := get(t, fe.URL+p)
		if resp.StatusCode != 200 || !strings.Contains(body, `<div id="root">`) {
			t.Errorf("%s: status %d body %q", p, resp.StatusCode, body)
		}
	}
}

func TestUnknownAssetAndAPIAreNotIndex(t *testing.T) {
	fe := newFront(t, http.HandlerFunc(notFound))
	for _, p := range []string{"/assets/missing.js", "/assets/", "/api/nothing"} {
		resp, body := get(t, fe.URL+p)
		if resp.StatusCode != 404 || strings.Contains(body, "<html") {
			t.Errorf("%s: status %d body %q", p, resp.StatusCode, body)
		}
	}
}

func TestStaticRejectsWrites(t *testing.T) {
	fe := newFront(t, http.HandlerFunc(notFound))
	resp, err := http.Post(fe.URL+"/settings", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status %d", resp.StatusCode)
	}
}

// (b) cache headers.
func TestCacheHeaders(t *testing.T) {
	fe := newFront(t, http.HandlerFunc(notFound))
	cases := map[string]string{
		"/assets/app.3f9a1c.js":  "public, max-age=31536000, immutable",
		"/assets/app.3f9a1c.css": "public, max-age=31536000, immutable",
		"/":                      "no-cache",
		"/deep/link":             "no-cache",
		"/index.html":            "no-cache",
	}
	for p, want := range cases {
		resp, _ := get(t, fe.URL+p)
		if got := resp.Header.Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control %q, want %q", p, got, want)
		}
	}
}

// (c) proxy.
func TestProxyForwardsCookiesAndPassesSetCookie(t *testing.T) {
	var gotCookie, gotPath string
	fe := newFront(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCookie, gotPath = r.Header.Get("Cookie"), r.URL.Path
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "new", HttpOnly: true, Path: "/"})
		io.WriteString(w, "ok")
	}))
	req, _ := http.NewRequest("GET", fe.URL+"/api/v1/me", nil)
	req.Header.Set("Cookie", "sid=old")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gotCookie != "sid=old" || gotPath != "/api/v1/me" {
		t.Errorf("backend saw cookie %q path %q", gotCookie, gotPath)
	}
	sc := resp.Header.Get("Set-Cookie")
	if !strings.HasPrefix(sc, "sid=new") || !strings.Contains(sc, "HttpOnly") {
		t.Errorf("Set-Cookie %q", sc)
	}
}

func TestProxyChecksOriginOnStateChangingMethods(t *testing.T) {
	hits := 0
	fe := newFront(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++ }))
	host := strings.TrimPrefix(fe.URL, "http://")
	do := func(method, origin string) int {
		req, _ := http.NewRequest(method, fe.URL+"/api/x", strings.NewReader("{}"))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		before := hits
		if got := do(m, "http://evil.example"); got != 403 || hits != before {
			t.Errorf("%s cross-origin: status %d, backend hits %d", m, got, hits-before)
		}
		if got := do(m, "http://"+host); got != 200 {
			t.Errorf("%s same-origin: status %d", m, got)
		}
	}
	if got := do("POST", "null"); got != 403 {
		t.Errorf("Origin null: status %d", got)
	}
	// Choice: an absent Origin is allowed. Browsers always send Origin on
	// cross-origin and on same-origin POST; a request without it comes from a
	// non-browser client (curl, CLI), which carries no ambient cookie risk.
	if got := do("POST", ""); got != 200 {
		t.Errorf("absent Origin: status %d, documented choice is allow", got)
	}
	// Safe methods are never checked.
	if got := do("GET", "http://evil.example"); got != 200 {
		t.Errorf("GET cross-origin: status %d", got)
	}
}

// (d) SSE.
func TestSSEPassthrough(t *testing.T) {
	var lastID string
	upstreamDone := make(chan struct{})
	release := make(chan struct{})
	fe := newFront(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(upstreamDone)
		lastID = r.Header.Get("Last-Event-ID")
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		io.WriteString(w, "id: 8\ndata: hello\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", fe.URL+"/api/events", nil)
	req.Header.Set("Last-Event-ID", "7")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// The first event must arrive while the upstream is still open: no buffering.
	buf := make([]byte, len("id: 8\ndata: hello\n\n"))
	got := make(chan error, 1)
	go func() { _, err := io.ReadFull(resp.Body, buf); got <- err }()
	select {
	case err := <-got:
		if err != nil || string(buf) != "id: 8\ndata: hello\n\n" {
			t.Fatalf("read %q: %v", buf, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first event was buffered")
	}
	if lastID != "7" {
		t.Errorf("Last-Event-ID %q", lastID)
	}
	cancel() // client disconnect
	select {
	case <-upstreamDone:
	case <-time.After(3 * time.Second):
		t.Fatal("upstream request was not canceled on client disconnect")
	}
}

func TestSSEFlushIntervalIsUnbuffered(t *testing.T) {
	u, _ := url.Parse("http://127.0.0.1:1")
	if got := newProxy(u).FlushInterval; got != -1 {
		t.Errorf("FlushInterval %v, want -1", got)
	}
}

// (e) graceful shutdown.
func TestServeShutsDownGracefullyOnContextCancel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(200 * time.Millisecond)
		io.WriteString(w, "finished")
	})}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, srv, ln, 3*time.Second) }()

	body := make(chan string, 1)
	go func() { _, b := get(t, "http://"+ln.Addr().String()); body <- b }()
	<-started
	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
	if b := <-body; b != "finished" {
		t.Errorf("in-flight request got %q", b)
	}
	if _, err := http.Get("http://" + ln.Addr().String()); err == nil {
		t.Error("server still accepts connections")
	}
}

func TestServeForceClosesAfterGraceExpires(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	started := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	})}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, srv, ln, 100*time.Millisecond) }()
	go http.Get("http://" + ln.Addr().String())
	<-started
	cancel()
	select {
	case <-served:
	case <-time.After(3 * time.Second):
		t.Fatal("Serve hung on a stuck stream")
	}
}
