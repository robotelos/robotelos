// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"testing"
)

// The digits of the quote show a time in any language, and no word of one is read (issue 129).
func TestTheDigitsOfTheQuoteShowATimeInAnyLanguage(t *testing.T) {
	for name, tc := range map[string]struct {
		value, quote, words string
		taken               []int
		want                bool
	}{
		"German":                                 {"19:00", "um 19 Uhr", "Tisch für zwei um 19 Uhr", nil, true},
		"German, the hour of twelve":             {"19:00", "um 7", "Tisch um 7", nil, true},
		"German with minutes":                    {"19:30", "19 Uhr 30", "Tisch, 19 Uhr 30", nil, true},
		"German with a dot":                      {"19:30", "um 19.30 Uhr", "Tisch um 19.30 Uhr", nil, true},
		"French":                                 {"20:15", "à 20h15", "une table à 20h15", nil, true},
		"Spanish":                                {"21:00", "a las 9", "una mesa a las 9", nil, true},
		"Japanese":                               {"19:00", "19時", "19時に予約したい", nil, true},
		"a leading zero":                         {"09:00", "um 09 Uhr", "um 09 Uhr", nil, true},
		"midnight":                               {"00:00", "um 0 Uhr", "um 0 Uhr", nil, true},
		"the end of a request of many numbers":   {"19:00", "um 19 Uhr", "Tisch für 4, höchstens 60 Euro, am 5.12. um 19 Uhr", []int{4, 60, 5}, true},
		"the same number twice":                  {"19:00", "um 7", "für 7 um 7", []int{7}, true},
		"said twice":                             {"19:00", "19 Uhr, ja, 19 Uhr", "19 Uhr, ja, 19 Uhr", nil, true},
		"no quote":                               {"19:00", "", "um 19 Uhr", nil, false},
		"a quote the words do not hold":          {"19:00", "um 19 Uhr", "Tisch für zwei", nil, false},
		"a quote of other words":                 {"19:00", "für zwei", "für zwei um 19 Uhr", nil, false},
		"another hour":                           {"20:00", "um 19 Uhr", "um 19 Uhr", nil, false},
		"minutes nobody said":                    {"19:54", "um 19 Uhr", "um 19 Uhr", nil, false},
		"minutes left out":                       {"19:00", "19.30 Uhr", "19.30 Uhr", nil, false},
		"the minutes are not the hour":           {"15:00", "7 Uhr 15", "7 Uhr 15", nil, false},
		"people":                                 {"19:00", "für 7 Personen", "Tisch für 7 Personen", []int{7}, false},
		"a day":                                  {"17:00", "am 5.", "Tisch am 5.", []int{5}, false},
		"a day takes its month":                  {"12:00", "am 5.12.", "Tisch am 5.12.", []int{5}, false},
		"a span":                                 {"17:00", "15 bis 17 Uhr", "15 bis 17 Uhr", nil, false},
		"a year":                                 {"20:26", "2026", "im Jahr 2026", nil, false},
		"a number of any length":                 {"19:00", "99999999999999999999 19", "99999999999999999999 19", nil, false},
		"the morning by name is not the evening": {"19:00", "at 7 am", "Book at 7 am", nil, false},
		"words only":                             {"19:30", "um halb acht", "um halb acht", nil, false},
		"no time of day":                         {"2026-11-18", "am 18", "am 18", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := TimeSaid(tc.value, tc.quote, tc.words, tc.taken); got != tc.want {
				t.Errorf("TimeSaid = %v, want %v", got, tc.want)
			}
		})
	}
}

// The numbers of the other values of the step are theirs: the people and the day show no hour, whatever the model quotes.
func TestANumberOfAnotherValueShowsNoTime(t *testing.T) {
	def := CapabilityDef{
		ID: "x.table", Version: "1", Description: "Books.", Kind: KindAction,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"date", "time", "party_size"},
			"properties": map[string]any{
				"date":       map[string]any{"type": "string", "format": "date"},
				"time":       map[string]any{"type": "string", "format": "local-time"},
				"party_size": map[string]any{"type": "integer"},
			},
		},
		Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"},
	}
	for name, tc := range map[string]struct {
		request, date, time, party string // the quotes
		people                     string
		day                        *DaySpec
		clock                      string
		want                       SlotStatus
	}{
		"all said": {"Tisch für 4 am 5.12. um 19 Uhr", "am 5.12.", "um 19 Uhr", "für 4", "4", &DaySpec{Month: 12, Day: 5}, "19:00", SlotFilled},
		"the quote of the day holds the time": {
			"Tisch für vier am 5. um 19 Uhr", "am 5. um 19 Uhr", "am 5. um 19 Uhr", "für vier", "4",
			&DaySpec{Month: 12, Day: 5}, "19:00", SlotFilled,
		},
		"the people":                  {"Tisch für 7 morgen", "morgen", "für 7", "für 7", "7", &DaySpec{InDays: new(1)}, "19:00", SlotLowConfidence},
		"the people without a quote":  {"Tisch für 7 morgen", "morgen", "für 7", "", "7", &DaySpec{InDays: new(1)}, "19:00", SlotLowConfidence},
		"the day":                     {"Tisch für vier am 5.", "am 5.", "am 5.", "für vier", "4", &DaySpec{Month: 12, Day: 5}, "17:00", SlotLowConfidence},
		"people in words, 2 as hour":  {"Tisch für zwei morgen um 2", "morgen", "um 2", "für zwei", "2", &DaySpec{InDays: new(1)}, "14:00", SlotFilled},
		"the day of a weekday":        {"Tisch für vier, Freitag der 5.", "Freitag der 5.", "der 5.", "für vier", "4", &DaySpec{Weekday: "friday"}, "17:00", SlotLowConfidence},
		"a weekday and a time":        {"Tisch für vier Freitag um 12", "Freitag", "um 12", "für vier", "4", &DaySpec{Weekday: "friday"}, "12:00", SlotFilled},
		"the minute of the clock":     {"Tisch für 4 morgen", "morgen", "morgen", "für 4", "4", &DaySpec{InDays: new(1)}, "19:54", SlotLowConfidence},
		"a quote that is not written": {"Tisch für 4 morgen", "morgen", "um 19 Uhr", "für 4", "4", &DaySpec{InDays: new(1)}, "19:00", SlotLowConfidence},
	} {
		t.Run(name, func(t *testing.T) {
			sure := new(1.0)
			prov := map[string]FieldSource{
				"date":       {Source: SourceDerived, Confidence: sure, Quote: tc.date, Day: tc.day},
				"time":       {Source: SourceUser, Confidence: sure, Quote: tc.time},
				"party_size": {Source: SourceUser, Confidence: sure, Quote: tc.party},
			}
			input := json.RawMessage(`{"date":"2026-12-05","time":"` + tc.clock + `","party_size":` + tc.people + `}`)
			if got := statuses(ClassifySlotsFor(def, input, prov, tc.request))["time"]; got != tc.want {
				t.Errorf("time %s, want %s", got, tc.want)
			}
		})
	}
}
