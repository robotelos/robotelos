// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// What a document shows in its own words (ADR 0056 decision 3): the days and times written in a quote, read without the model. A value
// that a provider of documents states is kept only when one of these readings of its quote gives it. The readers prefer to miss a value
// over reading one that is not there: a number that could be a price, a duration, a class or a fraction is no time and no day.

// plainText is text as it is compared: lower case, typographic quotes and dashes as plain ones, no soft hyphens, single spaces.
func plainText(s string) string { return strings.ToLower(evenText(s)) }

// evenText is plainText with its case kept, which tells "am Samstag" from "8 am", and "9 may" from "9 May".
func evenText(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case r == '\u00ad' || r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\ufeff':
			continue
		case unicode.IsSpace(r):
			space = b.Len() > 0
			continue
		case r == '‘' || r == '’' || r == '‚' || r == '′':
			r = '\''
		case r == '“' || r == '”' || r == '„' || r == '«' || r == '»':
			r = '"'
		case r == '–' || r == '—' || r == '‑' || r == '−':
			r = '-'
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		if r >= utf8.RuneSelf && unicode.Is(unicode.Nd, r) { // the digits of any script, plainly
			n := rune(0)
			for n < 9 && unicode.Is(unicode.Nd, r-n-1) {
				n++
			}
			r = '0' + n
		}
		b.WriteRune(r)
	}
	return b.String()
}

// within says whether p occurs in t, both plain text (plainText), as whole words: "art" is not within "party", nor "4.1." within
// "24.1.2027".
func within(p, t string) bool {
	if p == "" {
		return false
	}
	for i := 0; ; {
		j := strings.Index(t[i:], p)
		if j < 0 {
			return false
		}
		at := i + j
		if wordEdge(t, at, true, p) && wordEdge(t, at+len(p), false, p) {
			return true
		}
		i = at + 1
	}
}

// wordEdge says whether part may begin (before) or end at byte i of s: the part itself begins or ends there with no letter or digit, or
// there is none on the other side.
func wordEdge(s string, i int, before bool, part string) bool {
	var r, own rune
	switch {
	case before && i == 0, !before && i >= len(s):
		return true
	case before:
		r, _ = utf8.DecodeLastRuneInString(s[:i])
		own, _ = utf8.DecodeRuneInString(part)
	default:
		r, _ = utf8.DecodeRuneInString(s[i:])
		own, _ = utf8.DecodeLastRuneInString(part)
	}
	return !isWordRune(r) || !isWordRune(own) || unicode.In(r, unspaced...) || unicode.In(own, unspaced...)
}

// unspaced are the scripts that put no space between words, or write the endings of a word with it, so that the edge of one cannot be seen.
var unspaced = []*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// Sizes of the words of a title: shorter ones than minTitleWord are not looked at, and from longTitleWord on a word says what an item is.
const (
	minTitleWord  = 3
	longTitleWord = 5
)

// titleShown says whether the quote writes a word of the title that says what the item is, so that a day or a time of another item does
// not ground it. Short words are mostly the small ones that every title has (the, und, avec): they count together, when they make up half
// of the title, or alone when the title writes one with a capital (Besuch im Zoo), but for a short
// first word, which every title writes so.
func titleShown(title, plainQuote string) bool {
	found, all := 0, 0
	for i, w := range strings.FieldsFunc(evenText(title), func(r rune) bool { return !isWordRune(r) }) {
		first, _ := utf8.DecodeRuneInString(w)
		telling := unicode.In(first, unspaced...) || strings.ContainsFunc(w, unicode.IsDigit) // 遠足, U10
		n := utf8.RuneCountInString(w)
		if n < minTitleWord && !telling {
			continue
		}
		all += n
		if !within(strings.ToLower(w), plainQuote) {
			continue
		}
		if found += n; telling || n >= longTitleWord || (i > 0 || n > minTitleWord) && unicode.IsUpper(first) {
			return true
		}
	}
	return found > 0 && 2*found >= all
}

// writtenDay is a day as a text writes it; Year is zero when the text gives none.
type writtenDay struct {
	Day   int
	Month time.Month
	Year  int
}

var (
	isoDay = regexp.MustCompile(`\b(\d{4})-(\d{1,2})-(\d{1,2})\b`)
	// A two-digit year follows the dot at once (14.01.27); after a space, two digits are an hour (14.01. 10 Uhr).
	dottedDay  = regexp.MustCompile(`\b(\d{1,2})\.\s?(\d{1,2})\.(?:(\d{2})\b|\s?(\d{4})\b)?`)
	slashDay   = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})(?:/(\d{4}|\d{2}))?\b`)
	nonNumeric = regexp.MustCompile(`\D`)
)

// submatches calls each with the start, the end and the groups of every match of re in t; a group that took part in no match is empty.
func submatches(re *regexp.Regexp, t string, each func(start, end int, g []string)) {
	for _, i := range re.FindAllStringSubmatchIndex(t, -1) {
		g := make([]string, len(i)/2)
		for n := range g {
			if i[2*n] >= 0 {
				g[n] = t[i[2*n]:i[2*n+1]]
			}
		}
		each(i[0], i[1], g)
	}
}

// numericDays reads the days that text writes in numbers: 2027-01-14, 14.1.2027, 14.01., 14.01.27, 25/01 (a slash day without a year only
// where one order is no day).
func numericDays(t string) []writtenDay {
	var out []writtenDay
	add := func(d, m, y int) {
		if w, ok := dayOf(d, m, y); ok {
			out = append(out, w)
		}
	}
	submatches(isoDay, t, func(_, _ int, g []string) { add(atoi(g[3]), atoi(g[2]), atoi(g[1])) })
	submatches(dottedDay, t, func(_, _ int, g []string) { add(atoi(g[1]), atoi(g[2]), atoi(g[3]+g[4])) })
	submatches(slashDay, t, func(_, _ int, g []string) {
		a, b, y := atoi(g[1]), atoi(g[2]), atoi(g[3])
		switch {
		case a > 12 || y != 0 && b <= 12:
			add(a, b, y) // day first, as most languages write it
		case b > 12:
			add(b, a, y) // month first, where the other order is no day
		}
	})
	return out
}

// dayOf is a day as it is written; a year of two digits is of this century. A day of a month that does not exist is none.
func dayOf(d, m, y int) (writtenDay, bool) {
	if y > 0 && y < 100 {
		y += 2000
	}
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return writtenDay{}, false
	}
	probe := y
	if probe == 0 {
		probe = 2000 // a leap year, so that a 29 February without a year is a day
	}
	return writtenDay{Day: d, Month: time.Month(m), Year: y}, time.Date(probe, time.Month(m), d, 0, 0, 0, 0, time.UTC).Day() == d
}

// shownDay says whether the quote writes day, and no other day: a quote that writes two days is a part of a schedule, and a day or a time
// in it may belong to the other item. A day written without a year is the first such day from a month before the document's date on (a
// letter of December that names 14 January means the January after it); without a date of the document it cannot be told, and yearless
// says so. The names of the months are read as one language at a time has them: a word is a month in one and something else in another.
func shownDay(quote string, day, documentDate time.Time) (shown, yearless bool) {
	for _, written := range writtenDays(quote) {
		ok, without := oneDay(written, day, documentDate)
		if ok {
			return true, false
		}
		yearless = yearless || without
	}
	return false, yearless
}

// oneDay is shownDay for the days that one language reads.
func oneDay(written []writtenDay, day, documentDate time.Time) (shown, yearless bool) {
	for _, w := range written {
		if w.Day != day.Day() || w.Month != day.Month() {
			return false, false
		}
	}
	for _, w := range written {
		if w.Year != 0 {
			if w.Year == day.Year() {
				return true, false
			}
			continue
		}
		if documentDate.IsZero() {
			yearless = true
			continue
		}
		if yearOf(w, documentDate) == day.Year() {
			return true, false
		}
	}
	return false, yearless
}

// yearOf is the year of a day written without one, after the date of its document.
func yearOf(w writtenDay, documentDate time.Time) int {
	y := documentDate.Year()
	from := documentDate.AddDate(0, -1, 0)
	if time.Date(y, w.Month, w.Day, 0, 0, 0, 0, time.UTC).Before(time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)) {
		return y + 1
	}
	return y
}

// shownTime says whether the quote writes the time of day hhmm (HH:MM), as one language reads it.
func shownTime(quote, hhmm string) bool {
	return slices.ContainsFunc(writtenTimes(quote), func(times []string) bool { return slices.Contains(times, hhmm) })
}

func atoi(s string) int {
	n, _ := strconv.Atoi(nonNumeric.ReplaceAllString(s, ""))
	return n
}
