// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package intakegrant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
)

const (
	defaultCacheTTL     = 5 * time.Minute
	defaultMinRefresh   = 30 * time.Second
	defaultFetchTimeout = 5 * time.Second
	defaultMaxBody      = 64 << 10
)

// FetcherOption configures a Fetcher.
type FetcherOption func(*Fetcher)

// WithFetchClock replaces the wall clock, for tests.
func WithFetchClock(now func() time.Time) FetcherOption { return func(f *Fetcher) { f.now = now } }

// WithCacheTTL sets how long fetched keys are served before they are fetched again.
func WithCacheTTL(d time.Duration) FetcherOption { return func(f *Fetcher) { f.ttl = d } }

// WithMinRefresh sets the least time between two requests to the endpoint, whether the earlier one worked or not.
func WithMinRefresh(d time.Duration) FetcherOption { return func(f *Fetcher) { f.minGap = d } }

// WithFetchTimeout sets the timeout of the HTTP client.
func WithFetchTimeout(d time.Duration) FetcherOption { return func(f *Fetcher) { f.timeout = d } }

// WithMaxBody sets the most bytes read from the response.
func WithMaxBody(n int64) FetcherOption { return func(f *Fetcher) { f.maxBody = n } }

// Fetcher reads the control plane's JWKS from a URL and caches it. It holds no key material but the public keys. Keys is a
// KeySource for a Verifier and Refresh is its WithRefresh.
type Fetcher struct {
	url     string
	client  *http.Client
	now     func() time.Time
	ttl     time.Duration
	minGap  time.Duration
	maxBody int64
	timeout time.Duration

	// mu is held during the HTTP fetch, so a second caller waits for the first one's answer instead of asking again. That is
	// acceptable only because the fetch timeout is short (five seconds by default) and bounds every wait.
	mu      sync.Mutex
	body    []byte
	fetched time.Time // when body was fetched; zero when there is none
	tried   time.Time // when the endpoint was last asked, with or without success
	lastErr error
}

// NewFetcher validates the address (an absolute http or https URL) and builds the Fetcher.
func NewFetcher(rawURL string, opts ...FetcherOption) (*Fetcher, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("intakegrant: the JWKS address must be an absolute http or https URL")
	}
	f := &Fetcher{url: u.String(), now: time.Now, ttl: defaultCacheTTL, minGap: defaultMinRefresh, maxBody: defaultMaxBody, timeout: defaultFetchTimeout}
	for _, o := range opts {
		o(f)
	}
	if f.ttl <= 0 || f.minGap <= 0 || f.maxBody <= 0 || f.timeout <= 0 {
		return nil, errors.New("intakegrant: the cache time, the minimum refresh gap, the body limit and the timeout must be above zero")
	}
	if f.minGap > f.ttl {
		return nil, errors.New("intakegrant: the minimum refresh gap must not exceed the cache time")
	}
	// A redirect is not followed: the address is the control plane's published keys, and a redirect would send the fetcher
	// (and trust in what it returns) somewhere the operator did not configure.
	f.client = &http.Client{Timeout: f.timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return f, nil
}

// fresh returns the cached keys while they are younger than the cache time, and nil otherwise. A body that is older is
// never served, whatever else happened since it was fetched.
func (f *Fetcher) fresh() []byte {
	if f.body != nil && f.now().Sub(f.fetched) < f.ttl {
		return f.body
	}
	return nil
}

// Keys returns the cached key set while it is fresh, and fetches it when it is not. When the fetch fails it fails closed:
// stale keys are not served (ErrKeysUnavailable).
func (f *Fetcher) Keys(ctx context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b := f.fresh(); b != nil {
		return b, nil
	}
	return f.fetchLocked(ctx)
}

// Refresh fetches the key set again, at most once per minimum gap. Inside the gap it returns the cached keys while they are
// fresh (or ErrKeysUnavailable when they are not) without a request. A refresh that fails keeps serving the cache only
// while the cache is within its cache time.
func (f *Fetcher) Refresh(ctx context.Context) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b := f.fresh(); b != nil && f.now().Sub(f.tried) < f.minGap {
		return b, nil
	}
	return f.fetchLocked(ctx)
}

// fetchLocked asks the endpoint unless it was asked inside the minimum gap. A failure serves the cached keys only while they
// are fresh; otherwise it is ErrKeysUnavailable. The mutex is held during the request: see Fetcher.mu.
func (f *Fetcher) fetchLocked(ctx context.Context) ([]byte, error) {
	if !f.tried.IsZero() && f.now().Sub(f.tried) < f.minGap {
		if b := f.fresh(); b != nil {
			return b, nil
		}
		if f.lastErr != nil {
			return nil, unavailable(f.lastErr)
		}
		return nil, unavailable(errors.New("no keys"))
	}
	f.tried = f.now()
	// The fetch is shared state: it is not tied to the caller. A caller that leaves must not turn its cancellation into the
	// answer every later caller gets for the length of the minimum gap.
	fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), f.timeout)
	defer cancel()
	body, err := f.get(fctx)
	if err != nil {
		f.lastErr = err
		if b := f.fresh(); b != nil {
			return b, nil
		}
		return nil, unavailable(err)
	}
	f.lastErr, f.body, f.fetched = nil, body, f.now()
	return body, nil
}

func (f *Fetcher) get(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("intakegrant: build the JWKS request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("intakegrant: fetch the JWKS: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("intakegrant: fetch the JWKS: status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, f.maxBody+1))
	if err != nil {
		return nil, fmt.Errorf("intakegrant: read the JWKS: %w", err)
	}
	if int64(len(body)) > f.maxBody {
		return nil, fmt.Errorf("intakegrant: the JWKS is larger than %d bytes", f.maxBody)
	}
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(body, &set); err != nil || len(set.Keys) == 0 {
		return nil, errors.New("intakegrant: the response is not a key set")
	}
	return body, nil
}
