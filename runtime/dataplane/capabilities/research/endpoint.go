// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/internal/netaddr"
)

// maxAnswer bounds what is read of one answer of a source.
const maxAnswer = 2 << 20

// Secret is the key of a source. It goes into the Authorization header and is hidden wherever it could be printed.
type Secret string

func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return "<redacted>"
}

// GoString implements fmt.GoStringer and hides the key.
func (s Secret) GoString() string { return s.String() }

// MarshalText implements encoding.TextMarshaler, which a JSON log handler uses, and hides the key.
func (s Secret) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Endpoint is one address of a source that answers JSON to JSON: what the HTTP adapters share.
type Endpoint struct {
	url    string
	key    Secret
	client *http.Client
}

// NewEndpoint checks the address of a source: https, or http on this machine, because the key goes with every request. client may be nil.
// Redirects are never followed: the address is the operator's, and an answer does not choose another.
func NewEndpoint(base, path string, key Secret, client *http.Client) (*Endpoint, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("research: the address of a source must be an absolute URL without credentials, query or fragment")
	}
	if u.Scheme != "https" {
		port := u.Port()
		if port == "" {
			port = "80"
		}
		if local, err := netaddr.IsLoopback(net.JoinHostPort(u.Hostname(), port)); u.Scheme != "http" || err != nil || !local {
			return nil, errors.New("research: the address of a source must be https, or http on a loopback address")
		}
	}
	c := http.Client{}
	if client != nil {
		c = *client
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Endpoint{url: strings.TrimRight(base, "/") + path, key: key, client: &c}, nil
}

// Post sends in and reads the answer into out. An error never holds the request or the answer.
func (e *Endpoint) Post(ctx context.Context, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("%w: write the request: %w", ErrRejected, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: build the request: %w", ErrRejected, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if e.key != "" {
		req.Header.Set("Authorization", "Bearer "+string(e.key))
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return transport(ctx, "ask the source", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := statusError(resp); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	switch {
	case err != nil:
		return transport(ctx, "read the answer", err)
	case len(data) > maxAnswer:
		return fmt.Errorf("%w: %w: it is larger than %d bytes", ErrRejected, ErrUnusable, maxAnswer)
	}
	if json.Unmarshal(data, out) != nil { // its error can quote the answer
		return fmt.Errorf("%w: it cannot be read", ErrUnusable)
	}
	return nil
}

// transport says what kind of failure a request met. The words of the error are not kept: the answer can be quoted in them.
func transport(ctx context.Context, doing string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("research: %s: %w", doing, ctx.Err())
	}
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return fmt.Errorf("research: %s: the connection failed", doing)
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return fmt.Errorf("research: %s: the certificate is not trusted", doing)
	}
	return fmt.Errorf("research: %s: no usable HTTP answer", doing)
}

func statusError(resp *http.Response) error {
	switch code := resp.StatusCode; {
	case code == http.StatusOK:
		return nil
	case code == http.StatusTooManyRequests:
		return &RateLimitedError{RetryAfter: retryAfter(resp.Header.Get("Retry-After"), time.Now())}
	case code == http.StatusRequestTimeout || code >= http.StatusInternalServerError:
		return fmt.Errorf("research: the source answered HTTP %d", code)
	default:
		return fmt.Errorf("%w: HTTP %d", ErrRejected, code)
	}
}

// retryAfter reads the header in its two forms, seconds or a date; zero when it says nothing usable.
func retryAfter(v string, now time.Time) time.Duration {
	const most = 24 * time.Hour
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		return min(time.Duration(min(max(n, 0), int(most/time.Second)))*time.Second, most)
	}
	if t, err := http.ParseTime(v); err == nil {
		return min(max(t.Sub(now), 0), most)
	}
	return 0
}
