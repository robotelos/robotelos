// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package dashboards holds what the Grafana files in deploy/dev/grafana and the tests of them
// agree on: the pinned image, how an OpenTelemetry instrument is named in Prometheus, and the
// series that the telemetry test proves against a real stack
// (docs/architecture/observability.md).
package dashboards

import "strings"

// Image is the local Grafana stack, pinned by tag and digest. deploy/dev/docker-compose.yaml
// names the same one and a test requires that.
const Image = "grafana/otel-lgtm:0.41.0@sha256:2e3290657f2f2a256c7a9175f097424a3ac5b54840741ace433e108e109348b6"

// Kind is what an instrument is, as far as its name in Prometheus depends on it. An observable
// instrument has the kind of its synchronous form.
type Kind int

// The kinds of instruments.
const (
	Counter Kind = iota
	UpDownCounter
	Histogram
	Gauge
)

// SeriesNames returns the series that Prometheus stores for an instrument it receives over OTLP
// with its default translation: dots become underscores, the unit is a suffix (s is _seconds,
// By is _bytes, an annotation such as {turn} is none), a counter ends in _total and a histogram
// is three series. It knows the units Robotelos uses.
func SeriesNames(name, unit string, kind Kind) []string {
	n := strings.ReplaceAll(name, ".", "_")
	if suffix := map[string]string{"s": "_seconds", "By": "_bytes"}[unit]; suffix != "" && !strings.HasSuffix(n, suffix) {
		n += suffix
	}
	switch kind {
	case Counter:
		return []string{n + "_total"}
	case Histogram:
		return []string{n + "_bucket", n + "_sum", n + "_count"}
	}
	return []string{n}
}

// E2EMetrics are the series that TestTelemetryReachesGrafana requires in the Prometheus of the
// stack. Every series a dashboard or an alert rule asks for is one of them.
var E2EMetrics = []string{
	// Delivery.
	"robotelos_connections_total", "robotelos_connections_active", "robotelos_auth_requests_total",
	"robotelos_subscriptions_active", "robotelos_feeds_active", "robotelos_feed_fallbacks_total", "robotelos_transport_bytes_total",
	"robotelos_request_duration_seconds_bucket", "robotelos_request_duration_seconds_count", "robotelos_commands_total",
	"robotelos_journal_events_total", "robotelos_stream_frames_total", "robotelos_stream_delivery_lag_seconds_bucket",
	"robotelos_stream_resnapshots_total",
	// Turns and approvals.
	"robotelos_turn_queue_depth", "robotelos_turn_queue_oldest_age_seconds", "robotelos_workers_active",
	"robotelos_turn_wait_seconds_bucket", "robotelos_turn_duration_seconds_bucket", "robotelos_turn_claims_total",
	"robotelos_turn_dead_lettered_total", "robotelos_turn_lease_lost_total", "robotelos_turn_faults_total",
	"robotelos_approvals_answered_total", "robotelos_client_request_duration_seconds_bucket",
	// Store and database.
	"robotelos_store_operation_duration_seconds_bucket", "robotelos_store_operation_duration_seconds_count",
	"robotelos_store_lock_wait_seconds_bucket", "robotelos_store_errors_total", "robotelos_listen_wakeups_total",
	"db_client_connection_count", "db_client_connection_wait_time_seconds_total",
	// Model calls.
	"robotelos_model_calls_total", "robotelos_model_duration_seconds_bucket",
	// Usage metering.
	"robotelos_usage_write_failures_total", "robotelos_usage_unattributed_total", "robotelos_usage_report_failures_total",
	"robotelos_usage_report_gaps_total", "robotelos_usage_report_refused_total", "robotelos_usage_forward_failures_total",
	"robotelos_usage_provision_failures_total", "robotelos_usage_quarantined_total", "robotelos_usage_gate_state_age_seconds",
	"robotelos_usage_forward_claims_lost_total",
}
