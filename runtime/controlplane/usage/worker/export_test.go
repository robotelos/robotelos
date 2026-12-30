// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package worker

import (
	"testing"

	"go.opentelemetry.io/otel/metric"
)

// BindInstruments binds the package's instruments to mp for the test and restores them when it ends. The instruments bind to
// the global provider at init, and the global provider delegates only once per process, so a test that reads a metric binds
// them itself; such a test must not run in parallel.
func BindInstruments(tb testing.TB, mp metric.MeterProvider) {
	tb.Helper()
	f, ff, pf, s, q, d, l := forwardedCount, forwardFailures, provisionFailures, sweptCount, quarantinedCount, driftCount, claimsLost
	forwardedCount, forwardFailures, provisionFailures, sweptCount, quarantinedCount, driftCount, claimsLost = instruments(mp)
	tb.Cleanup(func() {
		forwardedCount, forwardFailures, provisionFailures, sweptCount, quarantinedCount, driftCount, claimsLost = f, ff, pf, s, q, d, l
	})
}
