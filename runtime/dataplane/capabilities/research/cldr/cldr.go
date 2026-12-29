// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package cldr holds how languages write days and times, from the Unicode Common Locale Data Repository: the names of the months and the
// weekdays, the two halves of the day, and the few words that stand around an hour. No name of any language is written in code; a new
// version of the data is a new names.json (see gen).
package cldr

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

// File is names.json.
type File struct {
	Version string   `json:"version"` // of the CLDR
	Locales []Locale `json:"locales"`
}

// Locale is how one language writes days and times. Regions that write them alike share an entry.
type Locale struct {
	Tags     []string     `json:"tags"`
	Months   [12][]string `json:"months"`   // written out and short, January first
	Weekdays [7][]string  `json:"weekdays"` // written out, Sunday first
	// ShortWeekdays are the short names, of all days together: "Sat" is a weekday in one language and a month in another.
	ShortWeekdays []string `json:"shortWeekdays,omitempty"`
	// Between are the words within a date ("14 de enero de 2027").
	Between    []string `json:"between,omitempty"`
	MonthFirst bool     `json:"monthFirst,omitempty"`
	DayDot     bool     `json:"dayDot,omitempty"` // a day is written with a dot: 14. Januar
	AM         []string `json:"am,omitempty"`
	PM         []string `json:"pm,omitempty"`
	HalfFirst  bool     `json:"halfFirst,omitempty"` // AM and PM stand before the hour: 午後3時
	// Clock are the words that make a number before them an hour of the clock ("15 Uhr"), Hour those that may be a duration too ("3 h"),
	// Minute those after its minutes (30分), and At those before a time ("à 8 h").
	Clock  []string `json:"clock,omitempty"`
	Hour   []string `json:"hour,omitempty"`
	Minute []string `json:"minute,omitempty"`
	At     []string `json:"at,omitempty"`
	// DotClock says that the minutes of a time follow a dot.
	DotClock bool `json:"dotClock,omitempty"`
}

//go:embed names.json
var raw []byte

// Locales are the languages of the CLDR with complete data. The caller changes nothing in them.
var Locales = sync.OnceValue(func() []Locale {
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		panic(fmt.Sprintf("cldr: names.json: %v", err)) // a file of the build: TestTheNamesAreRead
	}
	return f.Locales
})
