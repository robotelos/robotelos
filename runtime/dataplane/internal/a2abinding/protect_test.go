// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package a2abinding_test

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func TestTheCacheAnswersRepeatsWithoutAskingTheDirectoryAgain(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/x": {Name: "x"}}}
	c := &clock{now: time.Unix(1000, 0)}
	cached := a2abinding.NewCachedDirectory(dir, time.Minute, c.Now)
	for range 3 {
		if a, err := cached.PublicAgent(context.Background(), "acct-a", "x"); err != nil || a.Name != "x" {
			t.Fatalf("got %+v %v", a, err)
		}
	}
	if len(dir.calls) != 1 {
		t.Fatalf("the directory was asked %d times, want 1", len(dir.calls))
	}
	c.now = c.now.Add(time.Minute + time.Second)
	if _, err := cached.PublicAgent(context.Background(), "acct-a", "x"); err != nil {
		t.Fatal(err)
	}
	if len(dir.calls) != 2 {
		t.Fatalf("after the lifetime the directory was asked %d times, want 2", len(dir.calls))
	}
}

func TestTheCacheKeepsAccountsApartAndRemembersNotFoundButNotFailures(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/x": {Name: "x"}}}
	cached := a2abinding.NewCachedDirectory(dir, time.Minute, time.Now)
	if _, err := cached.PublicAgent(context.Background(), "acct-a", "x"); err != nil {
		t.Fatal(err)
	}
	// Another account must never be answered from the entry of the first.
	for range 2 {
		if _, err := cached.PublicAgent(context.Background(), "acct-b", "x"); !errors.Is(err, a2abinding.ErrAgentNotFound) {
			t.Fatalf("the other account got %v", err)
		}
	}
	if len(dir.calls) != 2 { // acct-a once, acct-b once: the second not-found came from the cache
		t.Fatalf("directory calls %v", dir.calls)
	}
	dir.err = errors.New("database down")
	for range 2 {
		if _, err := cached.PublicAgent(context.Background(), "acct-c", "x"); err == nil || errors.Is(err, a2abinding.ErrAgentNotFound) {
			t.Fatalf("a failure must come through as it is: %v", err)
		}
	}
	if len(dir.calls) != 4 {
		t.Fatalf("a failure must not be cached: %v", dir.calls)
	}
}

func TestTheCacheIsBounded(t *testing.T) {
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{}}
	cached := a2abinding.NewCachedDirectory(dir, time.Minute, time.Now)
	for i := range 20000 {
		_, _ = cached.PublicAgent(context.Background(), "acct", "agent-"+strconv.Itoa(i))
	}
	if n := cached.Len(); n > 10000 {
		t.Fatalf("the cache holds %d entries", n)
	}
}

func rated(t *testing.T, perSecond float64, burst int, now func() time.Time) http.Handler {
	t.Helper()
	dir := &fakeDirectory{agents: map[string]a2abinding.Agent{"acct-a/invoice-extractor": structured(), "acct-b/invoice-extractor": structured()}}
	who := auth.HTTP(auth.Static(map[string]server.Principal{
		"tok-a": {ID: "alice", Account: "acct-a"},
		"tok-b": {ID: "bob", Account: "acct-b"},
	}))
	b, err := a2abinding.New(a2abinding.Config{
		Directory: dir, Authenticate: who, PublicURL: publicURL,
		RatePerSecond: perSecond, Burst: burst, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.Middleware()(http.NotFoundHandler())
}

func TestAnAccountThatAsksTooOftenIsSlowedDownAndOthersAreNot(t *testing.T) {
	c := &clock{now: time.Unix(1000, 0)}
	h := rated(t, 1, 3, c.Now)
	for i := range 3 {
		if w := do(h, http.MethodGet, cardPath, "tok-a", ""); w.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i, w.Code)
		}
	}
	w := do(h, http.MethodGet, cardPath, "tok-a", "")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("over the limit: %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
	if w := do(h, http.MethodGet, cardPath, "tok-b", ""); w.Code != http.StatusOK {
		t.Fatalf("another account was slowed down by the first: %d", w.Code)
	}
	c.now = c.now.Add(2 * time.Second)
	if w := do(h, http.MethodGet, cardPath, "tok-a", ""); w.Code != http.StatusOK {
		t.Fatalf("after waiting: %d", w.Code)
	}
}

func TestACallWithoutAValidTokenDoesNotUseUpTheLimitOfAnAccount(t *testing.T) {
	c := &clock{now: time.Unix(1000, 0)}
	h := rated(t, 1, 1, c.Now)
	for range 5 {
		if w := do(h, http.MethodGet, cardPath, "wrong", ""); w.Code != http.StatusUnauthorized {
			t.Fatalf("got %d", w.Code)
		}
	}
	if w := do(h, http.MethodGet, cardPath, "tok-a", ""); w.Code != http.StatusOK {
		t.Fatalf("the account was limited by anonymous calls: %d", w.Code)
	}
}

func TestTheLimitCanBeSwitchedOff(t *testing.T) {
	h := rated(t, -1, 0, time.Now)
	for i := range 200 {
		if w := do(h, http.MethodGet, cardPath, "tok-a", ""); w.Code != http.StatusOK {
			t.Fatalf("request %d: %d", i, w.Code)
		}
	}
}

func TestADefaultLimitIsOnWhenNothingIsConfigured(t *testing.T) {
	h := rated(t, 0, 0, time.Now)
	limited := false
	for range 500 {
		if w := do(h, http.MethodGet, cardPath, "tok-a", ""); w.Code == http.StatusTooManyRequests {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("with no configuration an account can still ask without limit")
	}
}
