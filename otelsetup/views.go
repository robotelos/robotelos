// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package otelsetup

import (
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/instrumentation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/exemplar"
)

// Views returns the metric views that Setup installs. A process that builds its own MeterProvider
// passes them to sdkmetric.WithView.
//
// Genkit puts the whole text of an error into the attribute errorMessage of its metrics, and that
// text can hold what a person said (docs/architecture/observability.md). An exemplar keeps the
// attributes that a view dropped, so these metrics have none.
func Views() []sdkmetric.View {
	return []sdkmetric.View{sdkmetric.NewView(
		sdkmetric.Instrument{Name: "*", Scope: instrumentation.Scope{Name: "genkit"}},
		sdkmetric.Stream{
			AttributeFilter: attribute.NewDenyKeysFilter("errorMessage"),
			ExemplarReservoirProviderSelector: func(sdkmetric.Aggregation) exemplar.ReservoirProvider {
				return exemplar.FixedSizeReservoirProvider(0)
			},
		},
	)}
}
