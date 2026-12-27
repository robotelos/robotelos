// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"slices"
	"testing"
)

// The digits of the quote show a time in any language, and no word of one is read (issue 129).
func TestTheDigitsOfTheQuoteShowATimeInAnyLanguage(t *testing.T) {
	people := func(n ...int) Taken { return Taken{Numbers: n} }
	on := func(d, m, y int) Taken { return Taken{Days: []TakenDay{{Day: d, Month: m, Year: y}}} }
	for _, tc := range []struct {
		value, quote, words string
		taken               Taken
		want                bool
	}{
		{"19:00", "um 19 Uhr", "Tisch für zwei um 19 Uhr", Taken{}, true},
		{"19:00", "um 7", "Tisch um 7", Taken{}, true},
		{"19:30", "19 Uhr 30", "Tisch, 19 Uhr 30", Taken{}, true},
		{"19:30", "um 19.30 Uhr", "Tisch um 19.30 Uhr", Taken{}, true},
		{"20:15", "à 20h15", "une table à 20h15", Taken{}, true},
		{"21:00", "a las 9", "una mesa a las 9", Taken{}, true},
		{"20:00", "at 8 pm", "Book at 8 pm", Taken{}, true},
		{"19:00", "19時", "19時に予約したい", Taken{}, true},
		{"19:00", "７時", "７時に予約したい", Taken{}, true},
		{"19:00", "الساعة ٧", "احجز طاولة الساعة ٧", Taken{}, true},
		{"09:00", "um 09 Uhr", "um 09 Uhr", Taken{}, true},
		{"00:00", "um 0 Uhr", "um 0 Uhr", Taken{}, true},
		{"00:00", "12 am", "at 12 am", Taken{}, true},
		{"19:00", "19 Uhr 00", "um 19 Uhr 00", Taken{}, true},
		{"19:00", "19 Uhr, ja, 19 Uhr", "19 Uhr, ja, 19 Uhr", Taken{}, true},
		{"19:00", "um 7", "für 7 um 7", people(7), true},
		{"19:00", "um 19 Uhr", "Tisch für 4, höchstens 60 Euro, am 5.12. um 19 Uhr", people(4, 60), true},
		// A colon proves the time without a quote.
		{"19:30", "", "Tisch um 19:30 für 4", people(4), true},
		{"19:30", "für 4", "Tisch um 7:30 für 4", people(4), true},
		{"06:00", "", "at the airport at 06:00: a taxi", Taken{}, true},
		{"19:30", "", "Uhrzeit:19:30", Taken{}, true},
		{"19:00", "", "Tisch um 19:30", Taken{}, false},
		{"02:30", "", "im Verhältnis 1:2:30", Taken{}, false},
		// What proves nothing.
		{"19:00", "", "um 19 Uhr", Taken{}, false},
		{"19:00", "um 19 Uhr", "Tisch für zwei", Taken{}, false},
		{"19:00", "für zwei", "für zwei um 19 Uhr", Taken{}, false},
		{"20:00", "um 19 Uhr", "um 19 Uhr", Taken{}, false},
		{"19:54", "um 19 Uhr", "um 19 Uhr", Taken{}, false},
		{"19:00", "19.30 Uhr", "19.30 Uhr", Taken{}, false},
		{"20:00", "8 Uhr 20", "um 8 Uhr 20", Taken{}, false},
		{"20:00", "8.20 Uhr", "um 8.20 Uhr", Taken{}, false},
		{"15:00", "7 Uhr 15", "7 Uhr 15", Taken{}, false},
		{"17:00", "15 bis 17 Uhr", "15 bis 17 Uhr", Taken{}, false},
		{"20:00", "8 bis 20 Uhr", "8 bis 20 Uhr", Taken{}, false},
		{"19:30", "um halb acht", "um halb acht", Taken{}, false},
		{"12:00", "at noon", "at noon", Taken{}, false},
		{"13:00", "um 1", "Tisch um 19 Uhr", Taken{}, false},
		{"20:00", "um 8", "um 80 Euro", Taken{}, false},
		{"20:26", "2026", "im Jahr 2026", Taken{}, false},
		{"19:00", "99999999999999999999 19", "99999999999999999999 19", Taken{}, false},
		{"2026-11-18", "am 18", "am 18", Taken{}, false},
		// The numbers of other values.
		{"19:00", "für 7 Personen", "Tisch für 7 Personen", people(7), false},
		{"17:00", "am 5.", "am 5.", on(5, 12, 2026), false},
		{"12:00", "am 5.12.", "am 5.12.", on(5, 12, 2026), false},
		{"12:00", "am 5. 12.", "am 5. 12.", on(5, 12, 2026), false},
		{"20:00", "8月5日", "8月5日", on(5, 8, 2026), false},
		{"17:00", "12/5/2026", "12/5/2026", on(5, 12, 2026), false},
		{"17:00", "am 5.12.26", "am 5.12.26", on(5, 12, 2026), false},
		{"12:00", "am 5. Dezember um 12 Uhr", "am 5. Dezember um 12 Uhr", on(5, 12, 2026), true},
		{"19:00", "am 5.12.2026 um 19 Uhr", "am 5.12.2026 um 19 Uhr", on(5, 12, 2026), true},
		{"19:00", "8月5日19時", "8月5日19時", on(5, 8, 2026), true},
		{"19:00", "am 5.12.26 um 19 Uhr", "am 5.12.26 um 19 Uhr", on(5, 12, 2026), true},
		{"10:00", "October 5, 10 am", "October 5, 10 am", on(5, 10, 2026), true},
		{"13:00", "tomorrow at 1 pm", "tomorrow at 1 pm", Taken{Counts: []int{1}}, true},
		{"14:00", "übermorgen um 2 Uhr", "übermorgen um 2 Uhr", Taken{Counts: []int{2}}, true},
		{"19:00", "in 2 Tagen um 19 Uhr", "in 2 Tagen um 19 Uhr", Taken{Counts: []int{2}}, true},
		{"19:00", "in 2 Wochen um 19 Uhr", "in 2 Wochen um 19 Uhr", Taken{Numbers: []int{14}, Counts: []int{2}}, true},
		{"15:00", "in 3 Tagen", "in 3 Tagen", people(3), false},
		{"10:00", "10.000 yen", "10.000 yen", Taken{}, false},
		{"22:00", "10,000 steps", "10,000 steps", Taken{}, false},
		{"12:05", "12.5 km", "12.5 km", Taken{}, false},
		{"12:50", "12,50 Euro", "12,50 Euro", Taken{}, false},
		// Measured with qwen3:8b: the hour is the number of the day, and one quote for the start and the end.
		{"20:00", "am Samstag um 20 Uhr", "am Samstag um 20 Uhr", Taken{Named: []TakenDay{{20, 11, 2026}}}, true},
		{"19:00", "Freitag, den 20.11. um 19 Uhr", "Freitag, den 20.11. um 19 Uhr", Taken{Named: []TakenDay{{20, 11, 2026}}}, true},
		{"10:00", "von 10 bis 11 Uhr", "von 10 bis 11 Uhr", Taken{Times: []string{"2026-11-20T11:00:00"}}, true},
		{"11:00", "von 10 bis 11 Uhr", "von 10 bis 11 Uhr", Taken{Times: []string{"2026-11-20T10:00:00"}}, true},
		{"14:00", "from 2 to 4.30 pm", "from 2 to 4.30 pm", Taken{Times: []string{"16:30"}}, true},
		{"16:30", "from 2 to 4.30 pm", "from 2 to 4.30 pm", Taken{Times: []string{"14:00"}}, true},
		{"12:00", "von 10 bis 11 Uhr", "von 10 bis 11 Uhr", Taken{Times: []string{"11:00"}}, false},
		{"08:00", "von 8 bis 20 Uhr", "von 8 bis 20 Uhr", Taken{Times: []string{"20:00"}}, true},
		{"20:00", "um 8 Uhr am 8.12.", "um 8 Uhr am 8.12.", on(8, 12, 2026), true},
	} {
		if got := TimeSaid(tc.value, tc.quote, tc.words, tc.taken); got != tc.want {
			t.Errorf("TimeSaid(%q, %q, %q, %v) = %v, want %v", tc.value, tc.quote, tc.words, tc.taken, got, tc.want)
		}
	}
}

func TestTheNumbersOfADayAreTheDaysOwn(t *testing.T) {
	for _, tc := range []struct {
		day         *DaySpec
		date, words string
		want        Taken
	}{
		{&DaySpec{InDays: new(3)}, "2026-12-08", "in 3 Tagen", Taken{Numbers: []int{3}}},
		{&DaySpec{InDays: new(-3)}, "", "vor 3 Tagen", Taken{Numbers: []int{3}}},
		{&DaySpec{InDays: new(14)}, "", "in 2 Wochen", Taken{Numbers: []int{14}, Counts: []int{2}}},
		{&DaySpec{InDays: new(2)}, "", "übermorgen", Taken{Counts: []int{2}}},
		{&DaySpec{Month: 12, Day: 5}, "2026-12-05", "am 5.12.", Taken{Days: []TakenDay{{5, 12, 2026}}}},
		{&DaySpec{Month: 12, Day: 5, Year: 2027}, "", "am 5.12.27", Taken{Days: []TakenDay{{5, 12, 2027}}}},
		{&DaySpec{Weekday: "friday"}, "2026-12-04", "Freitag", Taken{Named: []TakenDay{{4, 12, 2026}}}},
		{nil, "2026-12-04T19:00:00", "Freitag", Taken{Named: []TakenDay{{4, 12, 2026}}}},
		{&DaySpec{Weekday: "friday"}, "", "Freitag", Taken{}},
		{nil, "19:00", "", Taken{}},
	} {
		var got Taken
		got.AddDay(tc.day, tc.date)
		if !slices.Equal(got.Numbers, tc.want.Numbers) || !slices.Equal(got.Counts, tc.want.Counts) || !slices.Equal(got.Named, tc.want.Named) || !slices.Equal(got.Days, tc.want.Days) {
			t.Errorf("AddDay(%+v, %q, %q) = %+v, want %+v", tc.day, tc.date, tc.words, got, tc.want)
		}
	}
}

// The numbers of the other values of the step are theirs: the people and the day show no hour, whatever the model quotes.
func TestANumberOfAnotherValueShowsNoTime(t *testing.T) {
	def := CapabilityDef{
		ID: "x.table", Version: "1", Description: "Books.", Kind: KindAction, Approval: AskUnattended,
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
		"the day of a weekday":        {"Tisch für vier, Freitag der 5. um 19 Uhr", "Freitag der 5. um 19 Uhr", "Freitag der 5. um 19 Uhr", "für vier", "4", &DaySpec{Weekday: "friday"}, "17:00", SlotLowConfidence},
		"the hour is the day":         {"Tisch für vier am Samstag um 5", "am Samstag um 5", "um 5", "für vier", "4", &DaySpec{Weekday: "saturday"}, "17:00", SlotFilled},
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
