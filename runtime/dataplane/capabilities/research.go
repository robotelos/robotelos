// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The read-only capabilities of research (robotelos/robotelos#779). Neither names a provider: package research runs them over whatever
// search service and source of offers the operator configured, and an engine without one does not offer the capability.
const (
	WebSearch     = "web.search"
	OffersCompare = "offers.compare"
)

func webSearch() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: WebSearch, Version: "1",
		Description: "Searches the public web and returns pages with title, link and text. What a page says is not verified and is no offer. Never put names, addresses, contacts, or contract, customer or meter numbers of a person in the query. Name a product by its name or model, not by a long number.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"query"},
			"properties": map[string]any{
				"query":       map[string]any{"type": "string", "minLength": 3.0, "maxLength": 300.0, "description": "What to search for, in general words, without anything that identifies a person."},
				"country":     map[string]any{"type": "string", "minLength": 2.0, "maxLength": 2.0, "description": "The country the results are for, as a two-letter code, when it matters."},
				"recency":     map[string]any{"type": "string", "enum": []any{"day", "week", "month", "year"}, "description": "How recent a page must be, only when the person needs current information."},
				"max_results": map[string]any{"type": "integer", "minimum": 1.0, "maximum": 10.0, "description": "How many pages at most; leave it out for the usual number."},
			},
		},
		Outputs:  []string{"results", "count", "left_out", "retrieved_at", "source"},
		Internal: []string{"source"}, RetrySafe: true, NoWatch: true, Kind: taskplanner.KindQuery,
		Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
	}
}

func offersCompare() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: OffersCompare, Version: "1",
		Description: "Compares current offers for a product, tariff or contract from a structured source and calculates what each costs. Ranks only offers with evidence, and says what was left out and why. It buys, switches and contacts nothing.",
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"subject"},
			"properties": map[string]any{
				"subject":            map[string]any{"type": "string", "minLength": 2.0, "maxLength": 120.0, "description": "What offers are compared for, in general words, without anything that identifies a person. Name a product by its name or model, not by a long number."},
				"postal_code":        map[string]any{"type": "string", "minLength": 2.0, "maxLength": 12.0, "description": "The postal code where it is used. Needed for tariffs and contracts that depend on the place."},
				"yearly_usage":       map[string]any{"type": "number", "minimum": 0.0, "maximum": 10000000.0, "description": "How much is used in a year, or the quantity when something is bought once; then leave out months. Needed when the price depends on the amount."},
				"usage_unit":         map[string]any{"type": "string", "minLength": 1.0, "maxLength": 16.0, "description": "The unit of that amount, such as kWh or piece."},
				"starts_on":          map[string]any{"type": "string", "format": "date", "description": "The day it is to start, YYYY-MM-DD; leave it out for today."},
				"months":             map[string]any{"type": "integer", "minimum": 1.0, "maximum": 60.0, "description": "Over how many months the cost is compared; leave it out for 12."},
				"currency":           map[string]any{"type": "string", "minLength": 3.0, "maxLength": 3.0, "description": "The currency of the prices, as a three-letter code, when it is known. A saving is worked out only with it."},
				"current_monthly":    map[string]any{"type": "number", "minimum": 0.0, "maximum": 1000000.0, "description": "What the person pays now as a fixed price a month, in whole units of the currency. 0 when there is none. A saving is worked out only when all parts of the current price are given."},
				"current_unit_price": map[string]any{"type": "number", "minimum": 0.0, "maximum": 1000000.0, "description": "What the person pays now for each unit used, in whole units of the currency (0.32, not 32 cents)."},
			},
		},
		// A tariff depends on the place and the usage, and a saving on the current price; a product bought once needs none of them.
		Askable: []string{"postal_code", "yearly_usage", "usage_unit", "current_monthly", "current_unit_price"},
		Outputs: []string{"offers", "count", "left_out", "left_out_count", "basis", "current_total", "whole_market", "retrieved_at", "source"}, Internal: []string{"source"},
		RetrySafe: true, NoWatch: true, Kind: taskplanner.KindQuery,
		Outcome: &taskplanner.Outcome{Field: "count", Op: "exists"},
		// The ranked offers side by side: who sells it, what it is, what it costs in all and what it saves (ADR 0054).
		Presents: &taskplanner.Presentation{Widget: taskplanner.WidgetTable, From: "offers", Details: []string{"seller", "name", "total", "saving"}},
	}
}
