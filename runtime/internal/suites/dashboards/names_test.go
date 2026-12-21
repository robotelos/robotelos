// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dashboards_test

import (
	"slices"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/suites/dashboards"
)

func TestSeriesNamesFollowThePrometheusTranslation(t *testing.T) {
	for _, c := range []struct {
		name, unit string
		kind       dashboards.Kind
		want       []string
	}{
		{"robotelos.commands", "{command}", dashboards.Counter, []string{"robotelos_commands_total"}},
		{"robotelos.engine.operations.unknown", "{operation}", dashboards.Counter, []string{"robotelos_engine_operations_unknown_total"}},
		{"robotelos.promotions", "", dashboards.Counter, []string{"robotelos_promotions_total"}},
		{"robotelos.transport.bytes", "By", dashboards.Counter, []string{"robotelos_transport_bytes_total"}},
		{"db.client.connection.wait_time", "s", dashboards.Counter, []string{"db_client_connection_wait_time_seconds_total"}},
		{"robotelos.connections.active", "{connection}", dashboards.UpDownCounter, []string{"robotelos_connections_active"}},
		{"robotelos.turn.queue.oldest_age", "s", dashboards.Gauge, []string{"robotelos_turn_queue_oldest_age_seconds"}},
		{"robotelos.request.size", "By", dashboards.Histogram, []string{"robotelos_request_size_bytes_bucket", "robotelos_request_size_bytes_sum", "robotelos_request_size_bytes_count"}},
		{"robotelos.model.duration", "s", dashboards.Histogram, []string{"robotelos_model_duration_seconds_bucket", "robotelos_model_duration_seconds_sum", "robotelos_model_duration_seconds_count"}},
	} {
		if got := dashboards.SeriesNames(c.name, c.unit, c.kind); !slices.Equal(got, c.want) {
			t.Errorf("%s (%s): got %v, want %v", c.name, c.unit, got, c.want)
		}
	}
}
