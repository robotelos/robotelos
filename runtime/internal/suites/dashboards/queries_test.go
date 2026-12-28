// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dashboards_test

import (
	"os"
	"slices"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/protocol/loadtest"
	"github.com/robotelos/robotelos/runtime/internal/suites/dashboards"
)

// The queries a run is judged by (docs/architecture/stress-test-plan.md, ST15) ask only for
// metrics the code creates and the telemetry test sees arrive.
func TestEveryJudgingQueryAsksOnlyForMetricsThatExist(t *testing.T) {
	b, err := os.ReadFile(repo.Path(t, "stress", "queries.json"))
	if err != nil {
		t.Fatal(err)
	}
	set, err := loadtest.LoadQueries(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Queries) == 0 {
		t.Fatal("no queries")
	}
	known := catalog(t)
	for _, q := range set.Queries {
		names := metricsOf(q.Expr)
		if len(names) == 0 {
			t.Errorf("%s: no metric in %q", q.Name, q.Expr)
		}
		for _, n := range names {
			if !known[n] {
				t.Errorf("%s: %s is not a metric that the code creates", q.Name, n)
			}
			if !slices.Contains(dashboards.E2EMetrics, n) {
				t.Errorf("%s: %s is not in dashboards.E2EMetrics", q.Name, n)
			}
		}
	}
}
