// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sampleExposition = `# HELP robotelos_stream_frames_total Frames pushed
# TYPE robotelos_stream_frames_total counter
robotelos_stream_frames_total{transport="ws"} 30
robotelos_stream_frames_total{transport="grpc"} 12
# TYPE robotelos_stream_delivery_lag_seconds histogram
robotelos_stream_delivery_lag_seconds_bucket{transport="ws",le="0.005"} 3
robotelos_stream_delivery_lag_seconds_bucket{transport="ws",le="+Inf"} 5
robotelos_stream_delivery_lag_seconds_sum{transport="ws"} 1.5
robotelos_stream_delivery_lag_seconds_count{transport="ws"} 5
robotelos_open_connections 7
tricky_label{a="x y, z",b="}\"{"} 4 1700000000000
not_a_number{a="b"} NaN
infinite{a="b"} +Inf

   robotelos_with_timestamp 2.5 1700000000000
`

// The parser sums every series of a name over its label sets, skips the buckets (a histogram's
// count and sum say enough), and survives label values with spaces, commas, quotes and braces.
func TestParsePrometheus(t *testing.T) {
	got, err := ParsePrometheus(strings.NewReader(sampleExposition))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{
		"robotelos_stream_frames_total":               42,
		"robotelos_stream_delivery_lag_seconds_sum":   1.5,
		"robotelos_stream_delivery_lag_seconds_count": 5,
		"robotelos_open_connections":                  7,
		"tricky_label":                                4,
		"robotelos_with_timestamp":                    2.5,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	for k := range got {
		if strings.HasSuffix(k, "_bucket") || k == "not_a_number" || k == "infinite" {
			t.Errorf("%s must be skipped (buckets, NaN and Inf carry no usable number)", k)
		}
	}
}

func TestParsePrometheusRejectsAMalformedLine(t *testing.T) {
	for _, bad := range []string{"just_a_name", `name{a="b" 5`, "name notanumber"} {
		if _, err := ParsePrometheus(strings.NewReader(bad + "\n")); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// A scraper reads the exposition from a URL and gives the same snapshot interface as the
// in-process reader, so a run does not care where the server is.
func TestScraperSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(sampleExposition))
	}))
	t.Cleanup(srv.Close)
	s := NewScraper(srv.URL + "/metrics")
	snap, err := s.Snapshot(t.Context())
	if err != nil || snap["robotelos_stream_frames_total"] != 42 {
		t.Fatalf("%v %v", snap, err)
	}
}

func TestScraperReportsAnUnreachableOrFailingServer(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(bad.Close)
	if _, err := NewScraper(bad.URL).Snapshot(t.Context()); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("a failing endpoint: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := NewScraper("http://127.0.0.1:1/metrics").Snapshot(ctx); err == nil {
		t.Fatal("an unreachable endpoint was not reported")
	}
}
