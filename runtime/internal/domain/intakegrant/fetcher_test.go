// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package intakegrant_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/domain/intakegrant"
)

type clock struct{ now atomic.Int64 }

func newClock() *clock {
	c := &clock{}
	c.now.Store(epoch.UnixNano())
	return c
}
func (c *clock) Now() time.Time          { return time.Unix(0, c.now.Load()) }
func (c *clock) advance(d time.Duration) { c.now.Add(int64(d)) }

func jwksServer(t *testing.T, body func() string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body()))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTheFetcherCachesTheKeysUntilTheyAreStale(t *testing.T) {
	key, clk := newKey(t, "k1"), newClock()
	var hits atomic.Int32
	srv := jwksServer(t, func() string { return string(jwks(key)) }, &hits)
	f, err := intakegrant.NewFetcher(srv.URL, intakegrant.WithFetchClock(clk.Now), intakegrant.WithCacheTTL(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if b, err := f.Keys(t.Context()); err != nil || !bytes.Equal(b, jwks(key)) {
			t.Fatalf("Keys = %q, %v", b, err)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("%d requests inside the cache time, want 1", hits.Load())
	}
	clk.advance(61 * time.Second)
	if _, err := f.Keys(t.Context()); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Errorf("%d requests after the cache time, want 2", hits.Load())
	}
}

func TestRefreshIsRateLimitedAndSeesARotation(t *testing.T) {
	oldKey, newK, clk := newKey(t, "old"), newKey(t, "new"), newClock()
	var hits atomic.Int32
	var rotated atomic.Bool
	srv := jwksServer(t, func() string {
		if rotated.Load() {
			return string(jwks(newK, oldKey))
		}
		return string(jwks(oldKey))
	}, &hits)
	f, err := intakegrant.NewFetcher(srv.URL, intakegrant.WithFetchClock(clk.Now), intakegrant.WithMinRefresh(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Keys(t.Context()); err != nil {
		t.Fatal(err)
	}
	rotated.Store(true)
	// A flood of tokens with an unknown kid must not become a flood of requests.
	for range 50 {
		b, err := f.Refresh(t.Context())
		if err != nil || !bytes.Equal(b, jwks(oldKey)) {
			t.Fatalf("Refresh inside the limit = %q, %v; want the cached keys", b, err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("%d requests inside the rate limit, want 1", hits.Load())
	}
	clk.advance(31 * time.Second)
	b, err := f.Refresh(t.Context())
	if err != nil || !bytes.Equal(b, jwks(newK, oldKey)) {
		t.Fatalf("Refresh after the limit = %q, %v; want the rotated keys", b, err)
	}
	if hits.Load() != 2 {
		t.Errorf("%d requests, want 2", hits.Load())
	}
	// The fetcher and the verifier work together: the new key verifies after the refresh.
	i := newIDs()
	tok, _ := newK.Sign(i.wire())
	v := verifier(t, i, f.Keys, intakegrant.WithRefresh(f.Refresh))
	if _, err := v.Verify(t.Context(), tok); err != nil {
		t.Errorf("a token of the rotated key: %v", err)
	}
}

func TestTheFetcherRefusesWhatIsNotAKeySet(t *testing.T) {
	key, clk := newKey(t, "k1"), newClock()
	var hits atomic.Int32
	var mode atomic.Value
	mode.Store("good")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		switch mode.Load() {
		case "good":
			_, _ = w.Write(jwks(key))
		case "status":
			http.Error(w, "boom", http.StatusInternalServerError)
		case "garbage":
			_, _ = w.Write([]byte("<html>"))
		case "big":
			_, _ = w.Write([]byte(`{"keys":[],"pad":"` + strings.Repeat("a", 4096) + `"}`))
		}
	}))
	defer srv.Close()
	f, err := intakegrant.NewFetcher(srv.URL, intakegrant.WithFetchClock(clk.Now), intakegrant.WithCacheTTL(time.Minute), intakegrant.WithMinRefresh(time.Second), intakegrant.WithMaxBody(1024))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Keys(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"status", "garbage", "big"} {
		mode.Store(m)
		clk.advance(2 * time.Minute) // the cache is stale and the limit has passed
		if b, err := f.Keys(t.Context()); err == nil {
			t.Errorf("%s: stale cache served or bad body accepted: %q", m, b)
		}
	}
	// The failed fetch did not replace the keys: when the endpoint is good again they are back.
	mode.Store("good")
	clk.advance(2 * time.Minute)
	if b, err := f.Keys(t.Context()); err != nil || !bytes.Equal(b, jwks(key)) {
		t.Errorf("after recovery: %q, %v", b, err)
	}
}

func TestAFailedFetchIsNotRepeatedInsideTheRateLimit(t *testing.T) {
	clk := newClock()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	f, err := intakegrant.NewFetcher(srv.URL, intakegrant.WithFetchClock(clk.Now), intakegrant.WithMinRefresh(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := f.Keys(t.Context()); err == nil {
			t.Fatal("an outage returned keys")
		}
	}
	if hits.Load() != 1 {
		t.Errorf("%d requests to a down endpoint inside the limit, want 1", hits.Load())
	}
}

func TestTheFetcherGivesUpOnASlowEndpointAndOnACancelledContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	f, err := intakegrant.NewFetcher(srv.URL, intakegrant.WithFetchTimeout(50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := f.Keys(t.Context()); err == nil {
		t.Fatal("a hanging endpoint returned keys")
	}
	if time.Since(start) > 5*time.Second {
		t.Error("the client timeout did not bound the call")
	}
	g, err := intakegrant.NewFetcher(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	cctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := g.Keys(cctx); err == nil {
		t.Error("a cancelled context returned keys")
	}
}

func TestNewFetcherValidatesTheAddress(t *testing.T) {
	for _, u := range []string{"", "ftp://x/jwks", "://bad", "/relative", "http://"} {
		if _, err := intakegrant.NewFetcher(u); err == nil {
			t.Errorf("address %q is accepted", u)
		}
	}
	if _, err := intakegrant.NewFetcher("https://control.example/.well-known/jwks.json"); err != nil {
		t.Errorf("a valid address: %v", err)
	}
}

// toggleServer serves the key set while up is true and a 503 otherwise.
func toggleServer(t *testing.T, body []byte, up *atomic.Bool, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if !up.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTheFetcherDoesNotFollowRedirects(t *testing.T) {
	key := newKey(t, "k1")
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		_, _ = w.Write(jwks(key))
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	for name, opts := range map[string][]intakegrant.FetcherOption{
		"default client":      nil,
		"WithFetchTimeout":    {intakegrant.WithFetchTimeout(2 * time.Second)},
		"timeout then others": {intakegrant.WithFetchTimeout(2 * time.Second), intakegrant.WithCacheTTL(time.Minute)},
	} {
		f, err := intakegrant.NewFetcher(redirect.URL, opts...)
		if err != nil {
			t.Fatal(err)
		}
		if b, err := f.Keys(t.Context()); err == nil {
			t.Errorf("%s: a redirect was followed and keys came back: %q", name, b)
		}
	}
	if targetHits.Load() != 0 {
		t.Errorf("the redirect target was asked %d times, want 0", targetHits.Load())
	}
}

func TestAFailedRefreshServesTheCacheOnlyWhileItIsFresh(t *testing.T) {
	key, clk := newKey(t, "k1"), newClock()
	var hits atomic.Int32
	var up atomic.Bool
	up.Store(true)
	srv := toggleServer(t, jwks(key), &up, &hits)
	f, err := intakegrant.NewFetcher(srv.URL, intakegrant.WithFetchClock(clk.Now), intakegrant.WithCacheTTL(time.Minute), intakegrant.WithMinRefresh(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Keys(t.Context()); err != nil {
		t.Fatal(err)
	}
	up.Store(false)

	clk.advance(11 * time.Second) // past the gap, inside the cache time
	if b, err := f.Refresh(t.Context()); err != nil || !bytes.Equal(b, jwks(key)) {
		t.Fatalf("a failed refresh with a fresh cache = %q, %v; want the cache", b, err)
	}
	if b, err := f.Keys(t.Context()); err != nil || !bytes.Equal(b, jwks(key)) {
		t.Fatalf("Keys after a failed refresh with a fresh cache = %q, %v", b, err)
	}
	clk.advance(time.Second) // inside the gap: no new request, still the fresh cache
	before := hits.Load()
	if b, err := f.Refresh(t.Context()); err != nil || !bytes.Equal(b, jwks(key)) || hits.Load() != before {
		t.Fatalf("Refresh inside the gap after a failure = %q, %v, %d new requests", b, err, hits.Load()-before)
	}

	clk.advance(2 * time.Minute) // the cache is stale now
	if b, err := f.Refresh(t.Context()); !errors.Is(err, intakegrant.ErrKeysUnavailable) || b != nil {
		t.Errorf("a failed refresh with a stale cache = %q, %v; want ErrKeysUnavailable", b, err)
	}
	if b, err := f.Keys(t.Context()); !errors.Is(err, intakegrant.ErrKeysUnavailable) || b != nil {
		t.Errorf("Keys with a stale cache and a down endpoint = %q, %v; want ErrKeysUnavailable", b, err)
	}
}

// Inside the rate limit nothing is asked; a cache that went stale in the meantime is not served.
func TestTheRateLimitBranchFailsClosedOnAStaleCache(t *testing.T) {
	key, clk := newKey(t, "k1"), newClock()
	var hits atomic.Int32
	var up atomic.Bool
	up.Store(true)
	srv := toggleServer(t, jwks(key), &up, &hits)
	f, err := intakegrant.NewFetcher(srv.URL, intakegrant.WithFetchClock(clk.Now), intakegrant.WithCacheTTL(time.Minute), intakegrant.WithMinRefresh(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Keys(t.Context()); err != nil {
		t.Fatal(err)
	}
	up.Store(false)
	clk.advance(61 * time.Second)
	if _, err := f.Keys(t.Context()); !errors.Is(err, intakegrant.ErrKeysUnavailable) { // this attempt fails and starts the gap
		t.Fatalf("Keys = %v, want ErrKeysUnavailable", err)
	}
	clk.advance(time.Second) // inside the gap
	before := hits.Load()
	if b, err := f.Refresh(t.Context()); !errors.Is(err, intakegrant.ErrKeysUnavailable) || b != nil {
		t.Errorf("Refresh inside the gap with a stale cache = %q, %v; want ErrKeysUnavailable", b, err)
	}
	if hits.Load() != before {
		t.Errorf("%d requests inside the gap, want 0", hits.Load()-before)
	}
}

func TestNewFetcherValidatesItsOptions(t *testing.T) {
	const addr = "https://control.example/.well-known/jwks.json"
	bad := map[string][]intakegrant.FetcherOption{
		"ttl zero":          {intakegrant.WithCacheTTL(0)},
		"ttl negative":      {intakegrant.WithCacheTTL(-time.Second)},
		"min gap zero":      {intakegrant.WithMinRefresh(0)},
		"min gap negative":  {intakegrant.WithMinRefresh(-time.Second)},
		"max body zero":     {intakegrant.WithMaxBody(0)},
		"max body negative": {intakegrant.WithMaxBody(-1)},
		"timeout zero":      {intakegrant.WithFetchTimeout(0)},
		"timeout negative":  {intakegrant.WithFetchTimeout(-time.Second)},
		"gap above ttl":     {intakegrant.WithCacheTTL(10 * time.Second), intakegrant.WithMinRefresh(11 * time.Second)},
	}
	for name, opts := range bad {
		if _, err := intakegrant.NewFetcher(addr, opts...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := intakegrant.NewFetcher(addr, intakegrant.WithCacheTTL(10*time.Second), intakegrant.WithMinRefresh(10*time.Second)); err != nil {
		t.Errorf("gap equal to ttl: %v", err)
	}
}

// A caller that leaves during the shared fetch must not poison the cache for the next caller: the fetch is the Fetcher's,
// not the caller's, and a cancelled caller context must not become the answer of the minimum gap.
func TestACancelledCallerDoesNotPoisonTheSharedFetch(t *testing.T) {
	key := newKey(t, "k1")
	started, release := make(chan struct{}), make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			close(started)
			<-release
		}
		_, _ = w.Write(jwks(key))
	}))
	t.Cleanup(srv.Close)
	f, err := intakegrant.NewFetcher(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = f.Keys(ctx) // the leaving caller; its own answer does not matter
	}()
	<-started
	cancel()
	time.Sleep(20 * time.Millisecond)
	close(release)
	<-done
	b, err := f.Keys(t.Context())
	if err != nil || !bytes.Equal(b, jwks(key)) {
		t.Fatalf("the next caller got %q, %v; a cancelled caller poisoned the cache", b, err)
	}
	if hits.Load() != 1 {
		t.Errorf("%d requests, want 1", hits.Load())
	}
}

// A caller whose context is already cancelled gets no answer from a fetch it did not wait for, and records nothing.
func TestAnAlreadyCancelledCallerLeavesNoFailureBehind(t *testing.T) {
	key := newKey(t, "k1")
	var hits atomic.Int32
	srv := jwksServer(t, func() string { return string(jwks(key)) }, &hits)
	f, err := intakegrant.NewFetcher(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _ = f.Keys(ctx)
	if b, err := f.Keys(t.Context()); err != nil || !bytes.Equal(b, jwks(key)) {
		t.Fatalf("the next caller got %q, %v", b, err)
	}
}
