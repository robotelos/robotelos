// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/cldr"
)

// Days and times with words in them are read with the names of the Unicode CLDR (package cldr), one language at a time. No language is
// guessed: a value counts when one language reads it.

// language is a locale of the CLDR, ready to be looked for.
type language struct {
	cldr.Locale
	months   *regexp.Regexp // any name of a month
	monthOf  map[string]time.Month
	dotted   map[string]bool // names that are written with a dot: "set." is September and "set" is not
	weekdays [7][]string
}

var languages = sync.OnceValue(func() []language {
	var out []language
	for _, l := range cldr.Locales() {
		lang := language{Locale: l, monthOf: map[string]time.Month{}, dotted: map[string]bool{}}
		var names []string
		for i, month := range l.Months {
			for _, name := range month {
				name = evenText(name)
				bare := strings.TrimSuffix(name, ".")
				key := strings.ToLower(bare)
				if _, known := lang.monthOf[key]; !known {
					names = append(names, bare)
					lang.dotted[key] = bare != name
				}
				lang.dotted[key] = lang.dotted[key] && bare != name
				lang.monthOf[key] = time.Month(i + 1)
			}
		}
		// The longest first, so that "11月" is not read as "1月", nor "juni" as "jun".
		slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
		for i, n := range names {
			names[i] = regexp.QuoteMeta(n)
		}
		lang.months = regexp.MustCompile(`(?i)(?:` + strings.Join(names, "|") + `)`)
		for d, list := range l.Weekdays {
			for _, name := range list {
				lang.weekdays[d] = append(lang.weekdays[d], plainText(name))
			}
		}
		for _, words := range []*[]string{&lang.AM, &lang.PM, &lang.Clock, &lang.Hour, &lang.At, &lang.Between} {
			plain := make([]string, len(*words))
			for i, w := range *words {
				plain[i] = plainText(w)
			}
			*words = plain
		}
		lang.AM, lang.PM = forms(lang.AM), forms(lang.PM)
		out = append(out, lang)
	}
	return out
})

// hourWords are the words for hours after a number, in every language.
var hourWords = sync.OnceValue(func() []string {
	var out []string
	for _, l := range languages() {
		out = append(out, l.Hour...)
	}
	slices.Sort(out)
	return slices.Compact(out)
})

// writtenDays reads every day that text writes, once in numbers alone and once more for each language that finds the name of a month in it.
func writtenDays(text string) [][]writtenDay {
	t := evenText(text)
	numbers := numericDays(t)
	var out [][]writtenDay
	for _, l := range languages() {
		if named := l.namedDays(t); len(named) > 0 {
			out = append(out, append(slices.Clone(numbers), named...))
		}
	}
	if len(out) == 0 && len(numbers) > 0 {
		out = append(out, numbers)
	}
	return out
}

var (
	// The day before the name of its month: 14 January, 14. Januar, 14th January, 1er février, 14-го января. A word may stand between them
	// where the language has one (de), or after an ordinal ending (14th of January).
	dayBefore = regexp.MustCompile(`(?:^|[^\d.,:/-])(\d{1,2})(?:[.ºª°]|-?(\p{L}{1,2}))?\s*(?:(\p{L}{1,6})\.?\s+)?$`)
	// The day after it: January 14th, 1月14日. A number that goes on is a time or an amount.
	dayAfter = regexp.MustCompile(`^\s*(\d{1,2})(?:[.ºª°]|\p{L}{1,2})?(?:$|[^\p{L}\d:.]|[:.](?:\D|$)|\p{Lo})`)
	yearLast = regexp.MustCompile(`^\D?\p{L}{0,2}[\s.,]*(?:(\p{L}{1,4})\.?\s*)?(\d{4})(?:$|\D)`)
	// The year before the month: 2027年1月14日, 2027. január 14.
	yearFirst = regexp.MustCompile(`(?:^|\D)(\d{4})\s?(?:\p{Lo}|\.)?\s*$`)
)

// namedDays reads the days whose month t names in this language.
func (l language) namedDays(t string) []writtenDay {
	var out []writtenDay
	for _, at := range l.months.FindAllStringIndex(t, -1) {
		name, before, after := t[at[0]:at[1]], t[:at[0]], t[at[1]:]
		key := strings.ToLower(name)
		month, ok := l.monthOf[key]
		if !ok || !wordEdge(t, at[0], true, name) || !wordEdge(t, at[1], false, name) || digitsMeet(before, name, after) || l.otherWord(name, key, after) {
			continue
		}
		after = strings.TrimPrefix(after, ".")
		day, year := 0, 0
		if g := dayBefore.FindStringSubmatch(before); len(g) > 0 && (g[3] == "" || slices.Contains(l.Between, strings.ToLower(g[3])) || len(g[2]) > 1) {
			day, year = atoi(g[1]), l.year(after)
		} else if g := dayAfter.FindStringSubmatchIndex(after); g != nil && l.MonthFirst {
			day, year = atoi(after[g[2]:g[3]]), l.year(after[g[3]:])
			if y := yearFirst.FindStringSubmatch(before); year == 0 && y != nil {
				year = atoi(y[1])
			}
		}
		if w, ok := dayOf(day, int(month), year); ok {
			out = append(out, w)
		}
	}
	return out
}

// year is the year that follows a day, 0 for none.
func (l language) year(after string) int {
	g := yearLast.FindStringSubmatch(after)
	if len(g) == 0 || g[1] != "" && !slices.Contains(l.Between, strings.ToLower(g[1])) {
		return 0
	}
	if y := atoi(g[2]); y >= 1900 && y < 2200 {
		return y
	}
	return 0 // the time 1530
}

// otherWord says that a short name is more likely a common word. "set" is no month where the language writes "set.", nor "may" with
// another word behind it: "Year 9 may attend", but "op 14 feb, 15:00".
func (l language) otherWord(name, key, after string) bool {
	first, _ := utf8.DecodeRuneInString(name)
	if utf8.RuneCountInString(name) > 3 || !unicode.IsLower(first) || strings.HasPrefix(after, ".") {
		return false
	}
	next, _ := utf8.DecodeRuneInString(strings.TrimLeft(after, " "))
	return l.dotted[key] || unicode.IsLetter(next)
}

// digitsMeet says that the number of a name goes on outside it: "1月" in "11月", "tháng 1" in "tháng 12".
func digitsMeet(before, name, after string) bool {
	return isDigit(name, 0) && isDigit(before, len(before)-1) || isDigit(name, len(name)-1) && isDigit(after, 0)
}

func isDigit(s string, i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }

// saidTime is a time that one language reads.
type saidTime struct {
	at    int    // where its number stands
	clock string // HH:MM
	half  bool   // with a half of the day (pm)
}

// writtenTimes reads every time of day that text writes, as HH:MM, once for each language that reads one. Where one language reads "8:00 pm",
// those that do not know the pm are not heard on it.
func writtenTimes(text string) [][]string {
	t := evenText(text)
	var read [][]saidTime
	halves := map[int]bool{}
	for _, l := range languages() {
		times := l.times(t)
		for _, s := range times {
			halves[s.at] = halves[s.at] || s.half
		}
		if len(times) > 0 {
			read = append(read, times)
		}
	}
	var out [][]string
	seen := map[string]bool{}
	for _, times := range read {
		var clocks []string
		for _, s := range times {
			if s.half || !halves[s.at] {
				clocks = append(clocks, s.clock)
			}
		}
		if key := strings.Join(clocks, " "); len(clocks) > 0 && !seen[key] {
			seen[key] = true
			out = append(out, clocks)
		}
	}
	return out
}

var (
	clockNumber = regexp.MustCompile(`\d+(?:[:.]\d+)*`)
	clockShape  = regexp.MustCompile(`^(\d{1,2})(?:([:.])(\d{2}))?(?::\d{2})?$`)
	minutes     = regexp.MustCompile(`^\s?(\d{2})(?:$|\D)`)
)

// times reads the times of t in this language. A number is a time with a colon (15:30), with a half of the day (3 pm, 午後3時), with the word
// of the clock (15 Uhr, 15.30 Uhr), and with the word before a time (um 9). With a word that says hours too, it needs its minutes
// (15h30) or, in a language without a word of the clock, the word before a time (à 8 h): 3 h is a duration as often as a time. 12.50 is a price as often as a time: a dot alone says nothing.
func (l language) times(t string) []saidTime {
	var out []saidTime
	for _, at := range clockNumber.FindAllStringIndex(t, -1) {
		before, after := t[:at[0]], t[at[1]:]
		g := clockShape.FindStringSubmatch(t[at[0]:at[1]])
		if g == nil {
			continue
		}
		hour, minute, colon, dot := atoi(g[1]), atoi(g[3]), g[2] == ":", g[2] == "."
		clock, hours := startsWith(after, l.Clock), startsWith(after, l.Hour)
		if clock > 0 && startsWith(after, hourWords()) > clock { // 3時間 is a duration, and 3時 an hour of the clock, also in Chinese
			clock = 0
		}
		if word := max(clock, hours); word > 0 && g[2] == "" {
			if m := minutes.FindStringSubmatch(after[word:]); m != nil { // 15h30, 15時30分
				minute, colon = atoi(m[1]), true
			}
		}
		half := l.half(before, after)
		if half != 0 && (hour < 1 || hour > 12) {
			continue
		}
		if said := endsWith(before, l.At); half == 0 && !colon && clock == 0 {
			switch {
			case hours > 0 && (dot || said && len(l.Clock) == 0), dot && said && l.DotClock:
			case hours == 0 && !dot && said && l.alone(after):
			default:
				continue
			}
		}
		switch {
		case half == 'p' && hour < 12:
			hour += 12
		case half == 'a' && hour == 12:
			hour = 0
		}
		if hour < 24 && minute < 60 {
			out = append(out, saidTime{at: at[0], clock: time.Date(2000, 1, 1, hour, minute, 0, 0, time.UTC).Format("15:04"), half: half != 0})
		}
	}
	return out
}

// half is the half of the day that stands beside a number: 'a', 'p' or 0. A morning without dots or capitals before a word with a capital
// may be another word ("8 am Samstag"), and says nothing.
func (l language) half(before, after string) byte {
	if endsWith(before, l.AM) {
		return 'a'
	}
	if endsWith(before, l.PM) || startsWith(after, l.PM) > 0 {
		return 'p'
	}
	n := startsWith(after, l.AM)
	if n == 0 {
		return 0
	}
	word := strings.TrimSpace(after[:n])
	next, _ := utf8.DecodeRuneInString(strings.TrimLeft(after[n:], " "))
	if !strings.Contains(word, ".") && word == strings.ToLower(word) && word != strings.ToUpper(word) && unicode.IsUpper(next) {
		return 0
	}
	return 'a'
}

// alone says that nothing after a number makes it something else than an hour: no ordinal, amount, range or month, and no other word where
// the language has one for the clock (um 9 Kinder).
func (l language) alone(after string) bool {
	if after == "" {
		return true
	}
	attached, _ := utf8.DecodeRuneInString(after)
	rest := strings.TrimLeft(after, " ")
	next, _ := utf8.DecodeRuneInString(rest)
	switch {
	case strings.ContainsRune("-/%ºª°+", next), unicode.Is(unicode.Sc, next), isWordRune(attached), after[0] == '.' && rest != ".":
		return false
	case !unicode.IsLetter(next):
		return true
	}
	month := l.months.FindStringIndex(rest)
	return len(l.Clock) == 0 && (len(month) == 0 || month[0] > 0)
}

// startsWith is how much of t the longest of the words takes that stands at its start, with the spaces before it; 0 for none.
func startsWith(t string, words []string) int {
	longest := 0
	rest := strings.TrimLeft(t, " ")
	for _, w := range words {
		if n, ok := cutFold(rest, w); ok {
			next, _ := utf8.DecodeRuneInString(rest[n:])
			last, _ := utf8.DecodeLastRuneInString(w)
			if n == len(rest) || !unicode.IsLetter(next) || !unicode.IsLetter(last) || unicode.In(last, unspaced...) {
				longest = max(longest, len(t)-len(rest)+n)
			}
		}
	}
	return longest
}

// cutFold is the length of the start of t that is w in any case.
func cutFold(t, w string) (int, bool) {
	n := 0
	for range w {
		if n >= len(t) {
			return 0, false
		}
		_, size := utf8.DecodeRuneInString(t[n:])
		n += size
	}
	return n, strings.EqualFold(t[:n], w)
}

// endsWith says whether one of the words stands at the end of t.
func endsWith(t string, words []string) bool {
	rest := []rune(strings.TrimRight(t, " "))
	for _, w := range words {
		word := []rune(w)
		from := len(rest) - len(word)
		if from < 0 || !strings.EqualFold(string(rest[from:]), w) {
			continue
		}
		if from == 0 || !isWordRune(rest[from-1]) || unicode.In(word[0], unspaced...) {
			return true
		}
	}
	return false
}

// forms are the ways a half of the day is written: "am" also as "a.m." and "a. m.", "a. m." also as "a.m.". A name with one dot keeps it,
// and one letter of the Latin script is no name.
func forms(names []string) []string {
	var out []string
	for _, name := range names {
		letters := strings.NewReplacer(".", "", " ", "").Replace(name)
		if utf8.RuneCountInString(letters) == 1 {
			if r, _ := utf8.DecodeRuneInString(letters); unicode.Is(unicode.Latin, r) {
				continue
			}
		}
		out = append(out, name, strings.ReplaceAll(name, " ", ""))
		if letters == name && len(name) == 2 {
			out = append(out, name[:1]+"."+name[1:]+".", name[:1]+". "+name[1:]+".")
		}
	}
	return out
}
