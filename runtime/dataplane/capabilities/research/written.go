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
// that a provider of documents states is kept only when one of these readings of its quote gives it.

// plainText is text as it is compared: lower case, typographic quotes and dashes as plain ones, no soft hyphens, single spaces.
func plainText(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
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
		b.WriteRune(r)
	}
	return b.String()
}

// shownIn says whether part occurs in text, compared as plain text and as whole words: "art" is not shown in "party".
func shownIn(part, text string) bool {
	p, t := plainText(part), plainText(text)
	if p == "" {
		return false
	}
	for i := 0; ; {
		j := strings.Index(t[i:], p)
		if j < 0 {
			return false
		}
		at := i + j
		if wordEdge(t, at, true) && wordEdge(t, at+len(p), false) {
			return true
		}
		i = at + 1
	}
}

// wordEdge says whether a word may begin (before) or end at byte i of s: there is no letter or digit on the other side.
func wordEdge(s string, i int, before bool) bool {
	var r rune
	switch {
	case before && i == 0, !before && i >= len(s):
		return true
	case before:
		r = lastRune(s[:i])
	default:
		r, _ = utf8.DecodeRuneInString(s[i:])
	}
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

func lastRune(s string) rune {
	rs := []rune(s)
	return rs[len(rs)-1]
}

// months are the names of the months, written out and short, in the languages letters are most often written in here: English, German,
// French, Spanish, Italian and Dutch.
var months = func() map[string]time.Month {
	names := [12][]string{
		{"january", "jan", "januar", "jänner", "janvier", "janv", "enero", "ene", "gennaio", "januari"},
		{"february", "feb", "februar", "feber", "février", "févr", "fevrier", "febrero", "febbraio", "februari"},
		{"march", "mar", "märz", "mär", "maerz", "mars", "marzo", "maart", "mrt"},
		{"april", "apr", "avril", "avr", "abril", "abr", "aprile"},
		{"may", "mai", "mayo", "maggio", "mei"},
		{"june", "jun", "juni", "juin", "junio", "giugno", "giu"},
		{"july", "jul", "juli", "juillet", "juil", "julio", "luglio", "lug"},
		{"august", "aug", "août", "aout", "agosto", "augustus"},
		{"september", "sep", "sept", "septembre", "septiembre", "settembre"},
		{"october", "oct", "oktober", "okt", "octobre", "octubre", "ottobre", "ott"},
		{"november", "nov", "novembre", "noviembre"},
		{"december", "dec", "dezember", "dez", "décembre", "déc", "diciembre", "dic", "dicembre"},
	}
	m := map[string]time.Month{}
	for i, list := range names {
		for _, n := range list {
			m[n] = time.Month(i + 1)
		}
	}
	return m
}()

// writtenDay is a day as a text writes it; Year is zero when the text gives none.
type writtenDay struct {
	Day   int
	Month time.Month
	Year  int
}

const monthWord = `(\p{L}{3,10})\.?`

var (
	isoDay     = regexp.MustCompile(`\b(\d{4})-(\d{1,2})-(\d{1,2})\b`)
	dottedDay  = regexp.MustCompile(`\b(\d{1,2})\.\s?(\d{1,2})\.(?:\s?(\d{4}|\d{2})\b)?`)
	slashDay   = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})(?:/(\d{4}|\d{2}))?\b`)
	dayMonth   = regexp.MustCompile(`\b(\d{1,2})(?:\.|st|nd|rd|th|er|º)?\s*(?:of\s+|de\s+)?` + monthWord + `(?:,?\s+(?:de\s+)?(\d{4}))?`)
	monthDay   = regexp.MustCompile(monthWord + `\s+(\d{1,2})(?:st|nd|rd|th)?\b(?:,?\s+(\d{4}))?`)
	clockTime  = regexp.MustCompile(`\b(\d{1,2})([:.h])(\d{2})(?:\s*([ap])\.?\s?m\b|\b)`)
	hourTime   = regexp.MustCompile(`\b(\d{1,2})\s*(?:(?:uhr|h|o'clock|heures?|horas?|uur)\b|([ap])\.?\s?m\b)`)
	nonNumeric = regexp.MustCompile(`\D`)
)

// writtenDays reads every day that text writes: 2027-01-14, 14.1.2027, 14.01., 14/1/27 (and, for a slash, 1/14 as well), 14 January,
// 14. Januar 2027, January 14th, 2027. A day of a month that does not exist is none.
func writtenDays(text string) []writtenDay {
	t := plainText(text)
	var out []writtenDay
	add := func(d, m, y int) {
		if y > 0 && y < 100 {
			y += 2000
		}
		if m < 1 || m > 12 || d < 1 || d > 31 {
			return
		}
		probe := y
		if probe == 0 {
			probe = 2000 // a leap year, so that a 29 February without a year is a day
		}
		if time.Date(probe, time.Month(m), d, 0, 0, 0, 0, time.UTC).Day() != d {
			return
		}
		out = append(out, writtenDay{Day: d, Month: time.Month(m), Year: y})
	}
	for _, g := range isoDay.FindAllStringSubmatch(t, -1) {
		add(atoi(g[3]), atoi(g[2]), atoi(g[1]))
	}
	for _, g := range dottedDay.FindAllStringSubmatch(t, -1) {
		add(atoi(g[1]), atoi(g[2]), atoi(g[3]))
	}
	for _, g := range slashDay.FindAllStringSubmatch(t, -1) {
		add(atoi(g[1]), atoi(g[2]), atoi(g[3]))
		add(atoi(g[2]), atoi(g[1]), atoi(g[3]))
	}
	for _, g := range dayMonth.FindAllStringSubmatch(t, -1) {
		if m, ok := months[g[2]]; ok {
			add(atoi(g[1]), int(m), atoi(g[3]))
		}
	}
	for _, g := range monthDay.FindAllStringSubmatch(t, -1) {
		if m, ok := months[g[1]]; ok {
			add(atoi(g[2]), int(m), atoi(g[3]))
		}
	}
	return out
}

// writtenTimes reads every time of day that text writes, as HH:MM: 15:30, 15.30 Uhr, 15h30, 3:30 pm, 15 Uhr, 3 p.m., 9 o'clock. The day
// and month of 14.01.2027 is no time.
func writtenTimes(text string) []string {
	t := plainText(text)
	var out []string
	add := func(h, m int, half string) {
		switch {
		case half == "p" && h >= 1 && h < 12:
			h += 12
		case half == "a" && h == 12:
			h = 0
		case half != "" && (h < 1 || h > 12):
			return
		}
		if h > 23 || m > 59 {
			return
		}
		out = append(out, time.Date(2000, 1, 1, h, m, 0, 0, time.UTC).Format("15:04"))
	}
	for _, i := range clockTime.FindAllStringSubmatchIndex(t, -1) {
		g := func(n int) string {
			if i[2*n] < 0 {
				return ""
			}
			return t[i[2*n]:i[2*n+1]]
		}
		// 14.01. is a day and a month; 15.30. ends a sentence. A time whose minutes could be a month is left out.
		if g(2) == "." && atoi(g(3)) <= 12 && i[1] < len(t) && t[i[1]] == '.' {
			continue
		}
		add(atoi(g(1)), atoi(g(3)), g(4))
	}
	for _, g := range hourTime.FindAllStringSubmatch(t, -1) {
		add(atoi(g[1]), 0, g[2])
	}
	return out
}

// shownDay says whether the quote writes day. A day written without a year is the first such day from a month before the document's
// date on (a letter of December that names 14 January means the January after it); without a date of the document it cannot be told,
// and yearless says so.
func shownDay(quote string, day, documentDate time.Time) (shown, yearless bool) {
	for _, w := range writtenDays(quote) {
		if w.Day != day.Day() || w.Month != day.Month() {
			continue
		}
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

// shownTime says whether the quote writes the time of day hhmm (HH:MM).
func shownTime(quote, hhmm string) bool {
	return slices.Contains(writtenTimes(quote), hhmm)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(nonNumeric.ReplaceAllString(s, ""))
	return n
}
