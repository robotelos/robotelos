// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Grafana writes annotations through Grafana's HTTP API, so that the window of a run is on the
// time axis of the dashboards (docs/architecture/observability.md).
type Grafana struct {
	URL   string // for example http://127.0.0.1:3330
	Token string // a service account token; empty sends no login
}

// RunMark is what an annotation says about a run.
type RunMark struct {
	RunID, Suite, Commit, Target string
}

// isLoopback reports whether a host name or address means this machine.
func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// base is the address to add an API path to. It refuses an address a token must not go to. The
// address is not quoted in an error: it may hold a password.
func (g Grafana) base() (string, error) {
	u, err := url.Parse(g.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", errors.New("the address must be an http or https URL without a user")
	}
	if g.Token != "" && u.Scheme == "http" && !isLoopback(u.Hostname()) {
		return "", errors.New("a token to another host needs https")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}

// Annotate writes one annotation for the phase ("start" or "end") of a run at the time at. The
// annotation has the tag robotelos-run, which the dashboards show. A redirect is not followed and
// the answer is not repeated in an error, so the token goes to the given server only.
func (g Grafana) Annotate(ctx context.Context, phase string, m RunMark, at time.Time) error {
	base, err := g.base()
	if err != nil {
		return fmt.Errorf("grafana annotation: %w", err)
	}
	if m.Commit == "" {
		m.Commit = "unknown"
	}
	body, err := json.Marshal(map[string]any{
		"time": at.UnixMilli(),
		"tags": []string{"robotelos-run", "phase:" + phase, "run:" + m.RunID, "suite:" + m.Suite},
		"text": fmt.Sprintf("run %s %s: suite %s, commit %s, target %s", m.RunID, phase, m.Suite, m.Commit, m.Target),
	})
	if err != nil {
		return fmt.Errorf("grafana annotation: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/annotations", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("grafana annotation: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("grafana annotation: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("grafana annotation: the server answered %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return nil
}
