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

// evenText is plainText with its case kept, which tells "am Samstag" from "8 am".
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
	return !isWordRune(r) || !isWordRune(own)
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// minTitleWord is the shortest word of a title that counts as written in a quote.
const minTitleWord = 3

// smallWords are words of the languages below that say nothing about what an item is: a title is not shown by them alone.
var smallWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true, "der": true, "die": true, "das": true, "den": true, "dem": true,
	"des": true, "und": true, "ein": true, "eine": true, "mit": true, "von": true, "für": true, "zum": true, "zur": true, "les": true,
	"une": true, "pour": true, "avec": true, "por": true, "con": true, "del": true, "las": true, "los": true, "per": true, "het": true,
	"een": true, "van": true, "voor": true, "met": true,
}

// titleShown says whether the quote writes a word of the title that says what the item is, so that a day or a time of another item does
// not ground it.
func titleShown(title, plainQuote string) bool {
	for _, w := range strings.FieldsFunc(plainText(title), func(r rune) bool { return !isWordRune(r) }) {
		if utf8.RuneCountInString(w) >= minTitleWord && !smallWords[w] && within(w, plainQuote) {
			return true
		}
	}
	return false
}

// months are the names of the months, written out and short, in the languages letters are most often written in here: English, German,
// French, Spanish, Italian and Dutch. A month in another language is not read, so its days are left out.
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

// commonWords are names of months that are also common words of these languages ("Year 9 may attend", "mar" is the sea): they count
// only when written with a capital.
var commonWords = map[string]bool{"may": true, "mar": true}

// writtenDay is a day as a text writes it; Year is zero when the text gives none.
type writtenDay struct {
	Day   int
	Month time.Month
	Year  int
}

const monthWord = `(\p{L}{3,10})\.?`

var (
	isoDay = regexp.MustCompile(`\b(\d{4})-(\d{1,2})-(\d{1,2})\b`)
	// A two-digit year follows the dot at once (14.01.27); after a space, two digits are an hour (14.01. 10 Uhr).
	dottedDay = regexp.MustCompile(`\b(\d{1,2})\.\s?(\d{1,2})\.(?:(\d{2})\b|\s?(\d{4})\b)?`)
	slashDay  = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})(?:/(\d{4}|\d{2}))?\b`)
	dayMonth  = regexp.MustCompile(`(?i)\b(\d{1,2})(?:\.|st|nd|rd|th|er|º)?\s*(?:of\s+|de\s+)?` + monthWord + `(?:,?\s+(?:de\s+)?(\d{4}))?`)
	monthDay  = regexp.MustCompile(`(?i)` + monthWord + `\s+(\d{1,2})(?:st|nd|rd|th)?\b(?:,?\s+(\d{4}))?`)
	// A time with a colon or an h stands alone (15:30, 15h30); with a dot it needs a word of the clock after it (15.30 Uhr), since 12.50
	// is a price as often as a time.
	clockTime = regexp.MustCompile(`(?i)\b(\d{1,2})([:.h])(\d{2})(?:\s*(uhr|heures?|h|horas?|uur)\b|\s*([ap])\.m\.|\s*([ap])m\b|\b)`)
	// A full hour with Uhr or o'clock stands alone; with h, heures, horas or uur it needs a word that says "at" before it (à 8 h), since
	// 3 h is a duration as often as a time; with am or pm it is a time.
	hourTime   = regexp.MustCompile(`(?i)(?:(?:^|[\s(,;])(um|à|a|om|at|ab|bis|gegen|vers|alle|ore|las)\s+)?\b(\d{1,2})\s*(?:(uhr|o'clock)\b|(h|heures?|horas?|uur)\b|([ap])\.m\.|([ap])m\b)`)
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

// writtenDays reads every day that text writes: 2027-01-14, 14.1.2027, 14.01., 14.01.27, 25/01 (a slash day without a year only where
// one order is no day), 14 January, 14. Januar 2027, January 14th, 2027. A day of a month that does not exist is none.
func writtenDays(text string) []writtenDay {
	t := evenText(text)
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
	submatches(isoDay, t, func(_, _ int, g []string) { add(atoi(g[3]), atoi(g[2]), atoi(g[1])) })
	submatches(dottedDay, t, func(_, _ int, g []string) { add(atoi(g[1]), atoi(g[2]), atoi(g[3]+g[4])) })
	submatches(slashDay, t, func(_, _ int, g []string) {
		a, b, y := atoi(g[1]), atoi(g[2]), atoi(g[3])
		switch {
		case a > 12 || y != 0 && b <= 12:
			add(a, b, y) // day first, as most of the languages above write it
		case b > 12:
			add(b, a, y) // month first, where the other order is no day
		}
	})
	month := func(word string) (time.Month, bool) {
		lower := strings.ToLower(word)
		m, ok := months[lower]
		if ok && commonWords[lower] {
			r, _ := utf8.DecodeRuneInString(word)
			ok = unicode.IsUpper(r)
		}
		return m, ok
	}
	submatches(dayMonth, t, func(_, _ int, g []string) {
		if m, ok := month(g[2]); ok {
			add(atoi(g[1]), int(m), atoi(g[3]))
		}
	})
	submatches(monthDay, t, func(_, _ int, g []string) {
		if m, ok := month(g[1]); ok {
			add(atoi(g[2]), int(m), atoi(g[3]))
		}
	})
	return out
}

// writtenTimes reads every time of day that text writes, as HH:MM: 15:30, 15.30 Uhr, 15h30, 3:30 pm, 15 Uhr, 3 p.m., 9 o'clock, à 8 h.
// A bare "am" before a word with a capital is the German "on" (12:30 am Samstag), not the morning.
func writtenTimes(text string) []string {
	t := evenText(text)
	var out []string
	add := func(h, m int, half string) {
		half = strings.ToLower(half)
		switch {
		case half != "" && (h < 1 || h > 12):
			return
		case half == "p" && h < 12:
			h += 12
		case half == "a" && h == 12:
			h = 0
		}
		if h > 23 || m > 59 {
			return
		}
		out = append(out, time.Date(2000, 1, 1, h, m, 0, 0, time.UTC).Format("15:04"))
	}
	german := func(half string, end int) bool {
		if !strings.EqualFold(half, "a") {
			return false
		}
		rest := strings.TrimLeft(t[end:], " ")
		r, _ := utf8.DecodeRuneInString(rest)
		return len(rest) < len(t[end:]) && unicode.IsUpper(r)
	}
	submatches(clockTime, t, func(_, end int, g []string) {
		sep, word, dotted, bare := g[2], g[4], g[5], g[6]
		if bare != "" && german(bare, end) {
			bare = ""
		}
		if sep == "." && word == "" && dotted == "" && bare == "" {
			return
		}
		add(atoi(g[1]), atoi(g[3]), dotted+bare)
	})
	submatches(hourTime, t, func(start, end int, g []string) {
		at, clock, short, dotted, bare := g[1], g[3], g[4], g[5], g[6]
		if before, _ := utf8.DecodeLastRuneInString(t[:start]); at == "" && strings.ContainsRune(":.h", before) {
			return // the minutes of 8:15 Uhr are no hour
		}
		if bare != "" && german(bare, end) {
			bare = ""
		}
		switch {
		case short != "" && at == "":
		case clock != "" || short != "" || dotted != "" || bare != "":
			add(atoi(g[2]), 0, dotted+bare)
		}
	})
	return out
}

// shownDay says whether the quote writes day, and no other day: a quote that writes two days is a part of a schedule, and a day or a time
// in it may belong to the other item. A day written without a year is the first such day from a month before the document's date on (a
// letter of December that names 14 January means the January after it); without a date of the document it cannot be told, and yearless
// says so.
func shownDay(quote string, day, documentDate time.Time) (shown, yearless bool) {
	written := writtenDays(quote)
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

// shownTime says whether the quote writes the time of day hhmm (HH:MM).
func shownTime(quote, hhmm string) bool {
	return slices.Contains(writtenTimes(quote), hhmm)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(nonNumeric.ReplaceAllString(s, ""))
	return n
}
