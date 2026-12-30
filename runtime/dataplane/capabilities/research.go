// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"encoding/json"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// The read-only capabilities of research (robotelos/robotelos#779). Neither names a provider: package research runs them over whatever
// search service and source of offers the operator configured, and an engine without one does not offer the capability.
const (
	WebSearch     = "web.search"
	OffersCompare = "offers.compare"
)

// somethingFound is what a search promises: at least one thing that fits. One that found nothing did not reach what the person asked for
// (robotelos/robotelos#1053). What only reads what is there, such as the free days of a calendar, promises an answer, which may be empty.
func somethingFound() *taskplanner.Outcome {
	return &taskplanner.Outcome{Field: "count", Op: "at_least", Value: json.RawMessage(`1`)}
}

func webSearch() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: WebSearch, Version: "1",
		Description: "Searches the public web and returns pages with title, link and text. What a page says is not verified and is no offer. Never put names, addresses, contacts, or contract, customer or meter numbers of a person in the query. Name a product by its name or model, not by a long number.",
		Kind:        taskplanner.KindQuery,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"query"},
				"properties": map[string]any{
					"query":       map[string]any{"type": "string", "minLength": 3.0, "maxLength": 300.0, "description": "What to search for, in general words, without anything that identifies a person."},
					"country":     map[string]any{"type": "string", "minLength": 2.0, "maxLength": 2.0, "description": "The country the results are for, as a two-letter code, when it matters."},
					"recency":     map[string]any{"type": "string", "enum": []any{"day", "week", "month", "year"}, "description": "How recent a page must be, only when the person needs current information."},
					"max_results": map[string]any{"type": "integer", "minimum": 1.0, "maximum": 10.0, "description": "How many pages at most; leave it out for the usual number."},
				},
			},
		},
		Result: taskplanner.Result{
			Telling:  webTelling,
			Outputs:  []string{"results", "count", "left_out", "retrieved_at", "source"},
			Internal: []string{"source"},
			Outcome:  somethingFound(),
		},
		Rules:      taskplanner.Rules{RetrySafe: true},
		Repetition: taskplanner.Repetition{NoWatch: true},
	}
}

func offersCompare() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: OffersCompare, Version: "1",
		Description: "Compares current offers for a product, tariff or contract from a structured source and calculates what each costs, against what the person needs of it. Ranks only offers with evidence, and says what was left out and why. It buys, switches and contacts nothing.",
		Kind:        taskplanner.KindQuery,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"subject"},
				"properties": map[string]any{
					"subject":            map[string]any{"type": "string", "minLength": 2.0, "maxLength": 120.0, "description": "What offers are compared for, in general words, without anything that identifies a person. Name a product by its name or model, not by a long number."},
					"postal_code":        map[string]any{"type": "string", "minLength": 2.0, "maxLength": 12.0, "description": "The postal code where it is used. Needed for tariffs and contracts that depend on the place."},
					"yearly_usage":       map[string]any{"type": "number", "minimum": 0.0, "maximum": 10000000.0, "description": "How much is used in a year, or the quantity when something is bought once; then leave out months. Needed when the price depends on the amount. Leave it out for a service whose sellers state the hours it takes."},
					"usage_unit":         map[string]any{"type": "string", "minLength": 1.0, "maxLength": 16.0, "description": "The unit of that amount, such as kWh or piece."},
					"starts_on":          map[string]any{"type": "string", "format": "date", "description": "The day it is to start, YYYY-MM-DD; leave it out for today."},
					"months":             map[string]any{"type": "integer", "minimum": 1.0, "maximum": 60.0, "description": "Over how many months the cost is compared; leave it out for 12."},
					"currency":           map[string]any{"type": "string", "minLength": 3.0, "maxLength": 3.0, "description": "The currency of the prices, as a three-letter code, when it is known. A saving is worked out only with it."},
					"current_monthly":    map[string]any{"type": "number", "minimum": 0.0, "maximum": 1000000.0, "description": "What the person pays now as a fixed price a month, in whole units of the currency. 0 when there is none. A saving is worked out only when all parts of the current price are given."},
					"current_unit_price": map[string]any{"type": "number", "minimum": 0.0, "maximum": 1000000.0, "description": "What the person pays now for each unit used, in whole units of the currency (0.32, not 32 cents)."},
					"needs": map[string]any{
						"type": "array", "maxItems": 4.0, "items": map[string]any{"type": "string", "minLength": 5.0, "maxLength": 80.0},
						"description": "What the person needs of a property that offers state as a number, only when the person said it, one each as \"property >= number unit\" or \"property <= number unit\", such as \"download speed >= 250 Mbit/s\" or \"contract months <= 12 months\", with the number in digits and a decimal point; a property an offer has or has not as \"has property\", such as \"has mopping function\". Never the price: the comparison works out the cost. Units are not converted, so use the unit offers of this kind are stated in. An offer that misses one or does not state it is left out.",
					},
					"wishes": map[string]any{
						"type": "array", "maxItems": 4.0, "items": map[string]any{"type": "string", "minLength": 5.0, "maxLength": 80.0},
						"description": "What the person only prefers (\"if possible\"), written like needs. Offers that miss fewer wishes come first, then those that state more of them, then the cheaper; none is left out for a wish.",
					},
				},
			},
			// A tariff depends on the place and the usage, and a saving on the current price; a product bought once needs none of them.
			Askable: []string{"postal_code", "yearly_usage", "usage_unit", "current_monthly", "current_unit_price"},
		},
		Result: taskplanner.Result{
			Telling:  offersTelling,
			Outputs:  []string{"offers", "count", "lowest_total", "best_saving", "left_out", "left_out_count", "basis", "current_total", "whole_market", "retrieved_at", "source"},
			Internal: []string{"source"},
			Outcome:  somethingFound(),
		},
		Rules: taskplanner.Rules{RetrySafe: true},
		Repetition: taskplanner.Repetition{
			// Offers may be watched for a price ("tell me when one costs less than 600"), but every reading is a paid request at the source and
			// counts against the research budget: not more often than every six hours, and a price counts once two readings in a row agree, so
			// that a price that drops for an hour tells nothing (robotelos/robotelos#786).
			Watchable: &taskplanner.Watchable{
				MinEverySeconds: 6 * 3600, Fields: []string{"lowest_total", "best_saving"}, Confirm: 2,
				About: "both are over the months compared: lowest_total is the lowest total of the offers that fit, best_saving the largest lasting saving " +
					"against what is paid now, without bonuses that have a condition; for a line per year compare 12 months",
			},
		},
		// The ranked offers side by side: who sells it, what it is, what it costs in all and what it saves (ADR 0054).
		Presents: &taskplanner.Presentation{Widget: taskplanner.WidgetTable, From: "offers", Details: []string{"seller", "name", "total", "saving"}},
	}
}

func restaurantSearch() taskplanner.CapabilityDef {
	return taskplanner.CapabilityDef{
		ID: RestaurantSearch, Version: "1",
		Description: "Finds restaurants with a free table for a party on a day within an hour of a time, from a structured source, with what one person pays there. The preferred kind of food comes first; it says what was left out and why. It books, invites and contacts nothing.",
		Kind:        taskplanner.KindQuery,
		Input: taskplanner.Input{
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{"date", "party_size", "time"},
				"properties": map[string]any{
					"date":                 map[string]any{"type": "string", "format": "date", "description": "The day, YYYY-MM-DD."},
					"time":                 map[string]any{"type": "string", "format": "local-time", "description": "The time of the day the table is wanted, HH:MM on the 24-hour clock."},
					"party_size":           map[string]any{"type": "integer", "minimum": 1.0, "maximum": 12.0, "description": "How many people come, the person included."},
					"cuisine":              map[string]any{"type": "string", "minLength": 2.0, "maxLength": 40.0, "description": "The kind of food the person prefers, in one or two words, such as Italian. A preference: other places are listed after."},
					"max_price_per_person": map[string]any{"type": "number", "minimum": 1.0, "maximum": 100000.0, "description": "The most one person should pay, in whole units of the currency. Places above it, or whose price is not known, are left out."},
					"currency":             map[string]any{"type": "string", "minLength": 3.0, "maxLength": 3.0, "description": "The currency of that price, as a three-letter code. Needed with the limit."},
					"area":                 map[string]any{"type": "string", "minLength": 2.0, "maxLength": 80.0, "description": "The town or part of town, or its postal code, in general words. Never a street address, a name or a contact of a person."},
					"diets": map[string]any{
						"type": "array", "maxItems": 4.0, "items": map[string]any{"type": "string", "minLength": 2.0, "maxLength": 30.0},
						"description": "What the people who come must be able to eat, such as vegetarian or gluten-free, one need each. A place that does not state each one is left out.",
					},
				},
			},
		},
		Result: taskplanner.Result{
			Telling: venuesTelling,
			Outputs: []string{"options", "count", "left_out", "left_out_count", "basis", "whole_market", "retrieved_at", "source"}, Internal: []string{"source"},
			Outcome: somethingFound(),
		},
		Rules:      taskplanner.Rules{RetrySafe: true},
		Repetition: taskplanner.Repetition{NoWatch: true},
		// The places side by side, the preferred ones starred, each with a button that books its table: the booking is a goal of its own,
		// with the yes the booking asks for (ADR 0054).
		Presents: &taskplanner.Presentation{
			Widget: taskplanner.WidgetList, From: "options", Title: "name", Details: []string{"time", "price_per_person", "currency", "cuisine"},
			Status: "match", Icons: map[string]string{"preferred": "star"},
			Actions: []taskplanner.WidgetAction{{
				ID: "reserve", Icon: "event", Capability: RestaurantReserve,
				Input: map[string]string{"restaurant_name": "name", "date": "date", "time": "time", "party_size": "party_size"},
			}},
		},
	}
}
