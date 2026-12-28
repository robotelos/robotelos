// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/cldr"
)

type object = map[string]any

// packages writes the three packages of a CLDR with made-up languages, each with its own names of the months, and returns their directories.
func packages(t *testing.T, tags []string, name func(tag string) string) (dates, units, core string) {
	t.Helper()
	root := t.TempDir()
	write := func(v any, path ...string) {
		file := filepath.Join(append([]string{root}, path...)...)
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	levels := map[string]string{"alias": "modern", "small": "basic"} // alias has no data of its own
	for _, tag := range tags {
		levels[tag] = "modern"
		months, days := object{}, object{}
		for m := range 12 {
			months[strconv.Itoa(m+1)] = name(tag) + strconv.Itoa(m+1)
		}
		for _, d := range []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"} {
			days[d] = d
		}
		write(object{"main": object{tag: object{"dates": object{"calendars": object{"gregorian": object{
			"months":     object{"format": object{"wide": months}},
			"days":       object{"format": object{"wide": days, "abbreviated": days}},
			"dayPeriods": object{"format": object{"wide": object{"am": "morning", "pm": "evening", "noon": "noon"}, "narrow": object{"am": "a"}}},
			"dateFormats": object{
				"long": "d 'of' MMMM y",
			},
			"dateTimeFormats":        object{"availableFormats": object{"H": "HH 'clock'", "Hm": "HH.mm", "hm": "a h.mm", "MMMMd": "d. MMMM", "yMMMM": "MMMM y"}},
			"dateTimeFormats-atTime": object{"standard": object{"long": "{1} 'by' {0}"}},
		}}}}}}, "dates", "main", tag, "ca-gregorian.json")
		write(object{"main": object{tag: object{"units": object{"long": object{
			"duration-hour":   object{"displayName": "time", "unitPattern-count-one": "{0} hour", "unitPattern-count-other": "{0} hours"},
			"duration-minute": object{"unitPattern-count-other": "{0} minutes"},
		}}}}}, "units", "main", tag, "units.json")
	}
	write(object{"version": "1.2.3"}, "dates", "package.json")
	write(object{"effectiveCoverageLevels": levels}, "core", "coverageLevels.json")
	return filepath.Join(root, "dates"), filepath.Join(root, "units"), filepath.Join(root, "core")
}

func manyTags(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("l%02d", i)
	}
	return out
}

func TestTheNamesOfEveryLanguageAreWritten(t *testing.T) {
	tags := append(manyTags(50), "l00-XX") // a region that says it as its language does
	dates, units, core := packages(t, tags, func(tag string) string { return strings.TrimSuffix(tag, "-XX") + "m" })
	out := filepath.Join(t.TempDir(), "names.json")
	if err := run(dates, units, core, out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out) //nolint:gosec // a file of this test
	if err != nil {
		t.Fatal(err)
	}
	var f cldr.File
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if f.Version != "1.2.3" || len(f.Locales) != 50 {
		t.Fatalf("version %q, %d languages", f.Version, len(f.Locales))
	}
	l := f.Locales[0]
	for what, ok := range map[string]bool{
		"tags":           slices.Equal(l.Tags, []string{"l00", "l00-XX"}),
		"months":         slices.Equal(l.Months[11], []string{"l00m12"}),
		"weekdays":       slices.Equal(l.Weekdays[6], []string{"sat"}) && len(l.ShortWeekdays) == 7,
		"between":        slices.Equal(l.Between, []string{"of"}),
		"day dot":        l.DayDot && !l.MonthFirst,
		"halves":         l.HalfFirst && slices.Equal(l.AM, []string{"morning"}) && slices.Equal(l.PM, []string{"evening"}),
		"words of hours": slices.Equal(l.Clock, []string{"clock"}) && slices.Equal(l.Hour, []string{"hour", "hours"}) && slices.Equal(l.Minute, []string{"minutes"}),
		"time":           slices.Equal(l.At, []string{"by"}) && l.DotClock,
	} {
		if !ok {
			t.Errorf("%s: %+v", what, l)
		}
	}
}

func TestTooFewLanguagesOrABrokenPackageWriteNothing(t *testing.T) {
	dates, units, core := packages(t, manyTags(3), func(tag string) string { return tag })
	out := filepath.Join(t.TempDir(), "names.json")
	if err := run(dates, units, core, out); err == nil {
		t.Error("three languages are taken for the CLDR")
	}
	if err := os.WriteFile(filepath.Join(dates, "main", "l01", "ca-gregorian.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := run(dates, units, core, out); err == nil || !strings.Contains(err.Error(), "l01") {
		t.Errorf("a broken file: %v", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a file was written")
	}
}
