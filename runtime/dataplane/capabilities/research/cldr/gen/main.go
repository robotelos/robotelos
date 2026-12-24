// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command gen writes names.json from the Unicode CLDR, for package cldr. It reads the unpacked npm packages cldr-dates-full,
// cldr-units-full and cldr-core of one version and reaches no network itself:
//
//	npm pack cldr-dates-full@49.1.0 cldr-units-full@49.1.0 cldr-core@49.1.0   # unpack each into its own directory
//	go run ./runtime/dataplane/capabilities/research/cldr/gen <dates>/package <units>/package <core>/package runtime/dataplane/capabilities/research/cldr/names.json
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/cldr"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "usage: gen <cldr-dates-full> <cldr-units-full> <cldr-core> <out>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3], os.Args[4]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(dates, units, core, out string) error {
	var pkg struct{ Version string }
	if err := load(filepath.Join(dates, "package.json"), &pkg); err != nil {
		return err
	}
	var coverage struct {
		Levels map[string]string `json:"effectiveCoverageLevels"`
	}
	if err := load(filepath.Join(core, "coverageLevels.json"), &coverage); err != nil {
		return err
	}
	result := cldr.File{Version: pkg.Version}
	seen := map[string]int{}
	tags := make([]string, 0, len(coverage.Levels))
	for tag, level := range coverage.Levels {
		if level == "modern" { // the languages whose data the CLDR calls complete
			tags = append(tags, tag)
		}
	}
	slices.Sort(tags)
	for _, tag := range tags {
		names, err := namesOf(dates, units, tag)
		if errors.Is(err, fs.ErrNotExist) {
			continue // an alias, or a region without data of its own
		}
		if err != nil {
			return fmt.Errorf("%s: %w", tag, err)
		}
		key, err := json.Marshal(names)
		if err != nil {
			return fmt.Errorf("%s: %w", tag, err)
		}
		if i, ok := seen[string(key)]; ok { // most regions say it as their language does
			result.Locales[i].Tags = append(result.Locales[i].Tags, tag)
			continue
		}
		seen[string(key)] = len(result.Locales)
		names.Tags = []string{tag}
		result.Locales = append(result.Locales, names)
	}
	if len(result.Locales) < 50 {
		return fmt.Errorf("only %d languages were read", len(result.Locales))
	}
	lines := make([]string, len(result.Locales))
	for i, l := range result.Locales {
		b, err := json.Marshal(l)
		if err != nil {
			return fmt.Errorf("%v: %w", l.Tags, err)
		}
		lines[i] = string(b)
	}
	text := fmt.Sprintf("{\"version\":%q,\"locales\":[\n%s\n]}\n", result.Version, strings.Join(lines, ",\n"))
	if err := os.WriteFile(out, []byte(text), 0o644); err != nil { //nolint:gosec // a source file of the repository
		return fmt.Errorf("write the names: %w", err)
	}
	return nil
}

func load(path string, into any) error {
	b, err := os.ReadFile(path) //nolint:gosec // the caller names the directory
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	if err := json.Unmarshal(b, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

type widths map[string]map[string]string // wide, abbreviated, narrow

type gregorian struct {
	Months     map[string]widths `json:"months"` // format, stand-alone
	Days       map[string]widths `json:"days"`
	DayPeriods map[string]widths `json:"dayPeriods"`
	Dates      map[string]any    `json:"dateFormats"`
	DateTimes  struct {
		Available map[string]string `json:"availableFormats"`
	} `json:"dateTimeFormats"`
	AtTime struct {
		Standard map[string]any `json:"standard"`
	} `json:"dateTimeFormats-atTime"`
}

func namesOf(dates, units, tag string) (cldr.Locale, error) {
	var file struct {
		Main map[string]struct {
			Dates struct {
				Calendars struct{ Gregorian gregorian }
			}
		}
	}
	dir := filepath.Join(dates, "main", tag)
	if err := load(filepath.Join(dir, "ca-gregorian.json"), &file); err != nil {
		return cldr.Locale{}, err
	}
	g := file.Main[tag].Dates.Calendars.Gregorian
	var l cldr.Locale
	for _, form := range []string{"format", "stand-alone"} {
		for m := range l.Months {
			for _, width := range []string{"wide", "abbreviated"} {
				l.Months[m] = add(l.Months[m], g.Months[form][width][strconv.Itoa(m+1)])
			}
		}
		for d, key := range []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"} {
			l.Weekdays[d] = add(l.Weekdays[d], g.Days[form]["wide"][key])
			l.ShortWeekdays = add(l.ShortWeekdays, g.Days[form]["abbreviated"][key])
		}
		for _, width := range []string{"wide", "abbreviated", "narrow"} {
			for key, name := range g.DayPeriods[form][width] {
				if len(name) < 2 {
					continue // "a" is a word in too many languages
				}
				switch strings.TrimSuffix(key, "-alt-variant") {
				case "am":
					l.AM = add(l.AM, name)
				case "pm":
					l.PM = add(l.PM, name)
				}
			}
		}
	}
	for _, list := range []*[]string{&l.AM, &l.PM} {
		slices.Sort(*list) // the keys of a map come in any order
	}
	available := g.DateTimes.Available
	l.Clock = words(available["H"])
	half, hour := strings.Index(available["hm"], "a"), strings.IndexAny(available["hm"], "hK")
	l.HalfFirst = half >= 0 && half < hour
	l.DotClock = strings.Contains(available["Hm"], ".")
	month, day := strings.Index(available["MMMMd"], "M"), strings.Index(available["MMMMd"], "d")
	l.MonthFirst = month >= 0 && month < day
	l.DayDot = strings.Contains(available["MMMMd"], "d.")
	long, _ := g.Dates["long"].(string)
	for _, pattern := range []string{available["MMMMd"], available["yMMMM"], long} {
		for _, w := range words(pattern) {
			l.Between = add(l.Between, w)
		}
	}
	if pattern, ok := g.AtTime.Standard["long"].(string); ok {
		pattern = strings.NewReplacer("{0}", "", "{1}", "").Replace(pattern)
		l.At = words(pattern)
	}
	var err error
	l.Hour, l.Minute, err = unitWords(units, tag)
	return l, err
}

var (
	quoted  = regexp.MustCompile(`'([^']+)'`)
	symbols = regexp.MustCompile(`[a-zA-Z]+`)
)

// words are the words of a pattern that stand for themselves: "um" in "{1} 'um' {0}", and the sign of the hour in "H時".
func words(pattern string) []string {
	var out []string
	for _, m := range quoted.FindAllStringSubmatch(pattern, -1) {
		for w := range strings.FieldsSeq(m[1]) {
			out = add(out, w)
		}
	}
	rest := symbols.ReplaceAllString(quoted.ReplaceAllString(pattern, " "), " ")
	for w := range strings.FieldsFuncSeq(rest, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) }) {
		out = add(out, w)
	}
	return out
}

// unitWords are the words for hours and for minutes after a number: "h", "heure", "heures".
func unitWords(units, tag string) (hours, minutes []string, err error) {
	var file struct {
		Main map[string]struct {
			Units map[string]map[string]any
		}
	}
	if err := load(filepath.Join(units, "main", tag, "units.json"), &file); err != nil {
		return nil, nil, err
	}
	for unit, out := range map[string]*[]string{"duration-hour": &hours, "duration-minute": &minutes} {
		for _, width := range []string{"long", "short", "narrow"} {
			names, _ := file.Main[tag].Units[width][unit].(map[string]any)
			for key, v := range names {
				said, _ := v.(string)
				if _, after, ok := strings.Cut(said, "{0}"); ok && strings.HasPrefix(key, "unitPattern") && strings.ContainsFunc(after, unicode.IsLetter) {
					*out = add(*out, after)
				}
			}
		}
		slices.Sort(*out)
	}
	return hours, minutes, nil
}

func add(list []string, name string) []string {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || slices.Contains(list, name) {
		return list
	}
	return append(list, name)
}
