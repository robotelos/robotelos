// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Snapshotter reads the numbers a server counted. MetricsReader does it for a server in this
// process, Scraper for one in another process; a run does not care which.
type Snapshotter interface {
	Snapshot(ctx context.Context) (map[string]float64, error)
}

// ParsePrometheus reads the Prometheus text exposition format into one number per metric name,
// summed over its label sets. Histogram buckets are skipped: the count and the sum of a
// histogram say what a comparison needs. A value that is NaN or infinite is skipped too.
// A malformed line is an error, so a changed format is noticed and not read as zero.
func ParsePrometheus(r io.Reader) (map[string]float64, error) {
	out := map[string]float64{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, err := splitSeries(line)
		if err != nil {
			return nil, fmt.Errorf("metrics line %d: %w", n, err)
		}
		v, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, fmt.Errorf("metrics line %d: value %q: %w", n, value, err)
		}
		if strings.HasSuffix(name, "_bucket") || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		out[name] += v
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read metrics: %w", err)
	}
	return out, nil
}

// splitSeries returns the metric name and the value text of a series line, "name{labels} value
// [timestamp]" or "name value [timestamp]". Label values may hold spaces, commas, braces and
// escaped quotes, so the closing brace is the first one outside a quoted value.
func splitSeries(line string) (name, value string, err error) {
	var rest string
	if i := strings.IndexAny(line, "{ \t"); i < 0 {
		return "", "", fmt.Errorf("no value in %q", line)
	} else if line[i] == '{' {
		name = line[:i]
		end, ok := closingBrace(line, i)
		if !ok {
			return "", "", fmt.Errorf("unterminated labels in %q", line)
		}
		rest = line[end+1:]
	} else {
		name, rest = line[:i], line[i:]
	}
	fields := strings.Fields(rest)
	if name == "" || len(fields) == 0 {
		return "", "", fmt.Errorf("no value in %q", line)
	}
	return name, fields[0], nil
}

// closingBrace finds the } that ends the label set opened at open, skipping quoted values.
func closingBrace(s string, open int) (int, bool) {
	inQuote, escaped := false, false
	for i := open + 1; i < len(s); i++ {
		c := s[i]
		switch {
		case escaped:
			escaped = false
		case inQuote && c == '\\':
			escaped = true
		case c == '"':
			inQuote = !inQuote
		case c == '}' && !inQuote:
			return i, true
		}
	}
	return 0, false
}

// Scraper reads the metrics of a server in another process from its Prometheus endpoint, which
// the server exposes when OTEL_METRICS_EXPORTER=prometheus is set.
type Scraper struct {
	url    string
	client *http.Client
}

// NewScraper returns a Scraper for the metrics endpoint at url.
func NewScraper(url string) *Scraper {
	return &Scraper{url: url, client: &http.Client{Timeout: 10 * time.Second}}
}

// Snapshot reads the endpoint once.
func (s *Scraper) Snapshot(ctx context.Context) (map[string]float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build metrics request: %w", err)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("read metrics from %s: %w", s.url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("read metrics from %s: %s", s.url, resp.Status)
	}
	return ParsePrometheus(resp.Body)
}
