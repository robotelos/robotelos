// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"fmt"
	"regexp"
	"slices"
	"unicode"
)

// Days and times are read number by number. No language is guessed: a number may be read by several languages, and as something else in
// each ("4 lis" is a day of November in Polish and of October in Croatian). A value is shown only when every number of the text that any
// language reads as a day, or as a time, may be that value. So a language that knows one of two months hides no second day.

// text is a text to read, letter by letter.
type text struct {
	r, low []rune // as evenText writes it, and in lower case
}

func textOf(s string) text {
	r := []rune(evenText(s))
	return text{r: r, low: lowerRunes(r)}
}

func (t text) rune(i int) rune {
	if i < 0 || i >= len(t.r) {
		return 0
	}
	return t.r[i]
}

func (t text) digit(i int) bool { r := t.rune(i); return r >= '0' && r <= '9' }

func (t text) letter(i int) bool { return unicode.IsLetter(t.rune(i)) }

func (t text) unspaced(i int) bool { return unicode.In(t.rune(i), unspaced...) }

// skip is the next place from i on that is no space, forward or back.
func (t text) skip(i int, forward bool) int {
	for forward && t.rune(i) == ' ' {
		i++
	}
	for !forward && t.rune(i-1) == ' ' {
		i--
	}
	return i
}

func (t text) part(from, to int) string {
	return string(t.r[max(0, min(from, len(t.r))):max(0, min(to, len(t.r)))])
}

// edge says whether a word may start (or end) at i: no letter or digit goes on across it, but in scripts that put no space between words.
// A number never goes on.
func (t text) edge(i int, start bool) bool {
	own, other := i-1, i
	if start {
		own, other = i, i-1
	}
	if t.digit(own) && t.digit(other) {
		return false
	}
	return !isWordRune(t.rune(own)) || !isWordRune(t.rune(other)) || t.unspaced(own) || t.unspaced(other)
}

// ends says whether a word that starts at a number may end at i. A word for hours may have the minutes at once after it (15h30).
func (t text) ends(i int, month bool) bool {
	return t.edge(i, false) || !month && t.digit(i) && !t.digit(i-1)
}

// digits is a run of digits.
type digits struct{ from, to int }

func (t text) numbers() []digits {
	var out []digits
	for i := 0; i < len(t.r); i++ {
		if !t.digit(i) {
			continue
		}
		n := digits{from: i}
		for t.digit(i) {
			i++
		}
		n.to = i
		out = append(out, n)
	}
	return out
}

func (t text) value(n digits) int { return atoi(t.part(n.from, n.to)) }

// dayNumber is a number that is read as a day. Without readings it is a day whose month is not told, or a part of a span of days.
type dayNumber struct {
	digits
	days []writtenDay
}

// writtenDays reads every number of s that is a day in numbers alone (14.1.) or beside the name of a month in any language.
func writtenDays(s string) []dayNumber {
	t := textOf(s)
	days := numericDays(t)
	numeric := slices.Clone(days)
	numbers := t.numbers()
	reads := map[digits]*dayNumber{}
	var named []*dayNumber
	for _, n := range numbers {
		if n.to-n.from > 2 || slices.ContainsFunc(numeric, func(d dayNumber) bool { return n.from >= d.from && n.to <= d.to }) {
			continue
		}
		part := false // of a longer number, or of a span
		if before := t.rune(n.from - 1); t.digit(n.from-2) && slices.Contains([]rune(".,:/-"), before) {
			if before != '/' && before != '-' {
				continue
			}
			part = true
		} else if unicode.IsLetter(before) && !t.unspaced(n.from-1) {
			continue // U14
		}
		d := &dayNumber{digits: n, days: t.namedDays(n)}
		if len(d.days) == 0 {
			continue
		}
		if part {
			d.days = nil
		}
		named, reads[n] = append(named, d), d
	}
	for _, d := range named {
		days = append(days, *d)
	}
	for i := 1; i < len(numbers); i++ {
		a, b := numbers[i-1], numbers[i]
		if (reads[a] == nil) != (reads[b] == nil) && t.sameDays(a, b) {
			days = append(days, dayNumber{digits: a}, dayNumber{digits: b})
		}
	}
	return days
}

var (
	// What may stand between the first day and the second of "14.-15. Januar", "14th and 15th", "1月14日から15日", with the sign of the first.
	daySign   = regexp.MustCompile(`^(?:[.ºª°]|\p{Lo}|\p{L}{2}(?:$|\P{L}))`)
	daySpan   = regexp.MustCompile(`^\s*[-/+&]\s*$`)
	afterDay  = regexp.MustCompile(`^(?:[.ºª°]|\p{L}{1,2})?(?:$|[^\p{L}\d:.]|[:.](?:\D|$)|\p{Lo})`)
	yearLast  = regexp.MustCompile(`^\D?\p{L}{0,2}[\s.,(]*(?:(\p{L}{1,4})\.?\s*)?(\d{4})(?:$|\D)`)
	yearFirst = regexp.MustCompile(`(?:^|\D)(\d{4})\s?(?:\p{Lo}|\.)?\s*$`) // 2027年1月14日, 2027. január 14.
)

// maxDaySpan is the most that stands between two days of one span, with the sign of the first.
const maxDaySpan = 8

// sameDays says whether a and b, neighbours in t, are written as two days of one span: with a dash, or with the same sign (th, ., 日).
func (t text) sameDays(a, b digits) bool {
	if a.to-a.from > 2 || b.to-b.from > 2 || b.from-a.to > maxDaySpan || t.rune(b.to) == ':' || t.rune(a.from-1) == ':' {
		return false
	}
	gap := t.part(a.to, b.from)
	if daySpan.MatchString(gap) {
		return len(lexiconOf().find(t, t.skip(b.to, true), true, clockWord, hourWord, amWord, pmWord)) == 0
	}
	first, second := daySign.FindString(gap), daySign.FindString(t.part(b.to, b.to+3))
	if first == "" || second == "" || gap == "." {
		return false
	}
	return first == second || !t.unspaced(a.to) && !t.unspaced(b.to) && t.letter(a.to) && t.letter(b.to) // 日 and 日, 1st and 2nd
}

// monthAt is a name of a month beside a number.
type monthAt struct {
	found
	year int
}

// namedDays reads the day n beside the name of a month, in every language: after it (14 January, 14. Januar, 14th of January, 1er février,
// 14-го января) and, where the language writes the month first, before it (January 14th, 1月14日).
func (t text) namedDays(n digits) []writtenDay {
	x := lexiconOf()
	var after, before []monthAt
	for _, from := range t.monthsMayStart(n) {
		for _, m := range x.find(t, from.at, true, monthName) {
			l := x.languages[m.lang]
			if t.digit(m.from) || !t.isMonth(m) || from.word != "" && !from.ordinal && !l.between[from.word] {
				continue // 5年1月: a month with a number and a sign has its day after it
			}
			after = append(after, monthAt{m, t.yearAfter(m.to, l)})
		}
	}
	end := t.skip(n.from, false)
	if t.rune(end-1) == '.' {
		end--
	}
	if t.edge(end, false) && afterDay.MatchString(t.part(n.to, n.to+4)) {
		for _, m := range x.find(t, end, false, monthName) {
			l := x.languages[m.lang]
			if !l.MonthFirst || !t.isMonth(m) {
				continue
			}
			year := t.yearAfter(n.to, l)
			if g := yearFirst.FindStringSubmatch(t.part(m.from-8, m.from)); year == 0 && g != nil {
				year = atoi(g[1])
			}
			before = append(before, monthAt{m, year})
		}
	}
	if len(before) > 0 && t.hasDayBefore(before[0].from) && t.isHour(n) {
		before = nil // 14 Jan 10 Uhr
	}
	if len(after) > 0 { // Sat 9 Feb: a weekday in English and a month in Hausa
		before = slices.DeleteFunc(before, func(m monthAt) bool { return x.weekday[string(t.low[m.from:m.to])] })
	}
	var out []writtenDay
	for _, m := range append(after, before...) {
		if d, ok := dayOf(t.value(n), int(m.month), m.year); ok && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out
}

// monthStart is a place after a day where the name of its month may start; word is the word between them.
type monthStart struct {
	at      int
	word    string
	ordinal bool // the number is written with an ending: 14th
}

// monthsMayStart are the places after the day n where its month may start: at once, after a dot or an ending of the number, and after one
// short word more.
func (t text) monthsMayStart(n digits) []monthStart {
	type end struct {
		at      int
		ordinal bool
	}
	ends := []end{{n.to, false}}
	if slices.Contains([]rune(".ºª°"), t.rune(n.to)) {
		ends = append(ends, end{n.to + 1, false})
	}
	from := n.to
	if t.rune(from) == '-' {
		from++
	}
	for size := 1; size <= 2 && t.letter(from+size-1); size++ {
		if !t.letter(from+size) || t.unspaced(from+size-1) {
			ends = append(ends, end{from + size, size == 2})
		}
	}
	var out []monthStart
	for _, e := range ends {
		at := t.skip(e.at, true)
		out = append(out, monthStart{at: at})
		to := at
		for to-at < 6 && t.letter(to) {
			to++
		}
		if to == at || at == n.to {
			continue
		}
		word := string(t.low[at:to])
		if t.rune(to) == '.' {
			to++
		}
		if next := t.skip(to, true); next > to {
			out = append(out, monthStart{at: next, word: word, ordinal: e.ordinal && len(word) <= 3})
		}
	}
	return out
}

// hasDayBefore says whether a number stands before the name that starts at from, as its day may.
func (t text) hasDayBefore(from int) bool {
	i := t.skip(from, false)
	if t.rune(i-1) == '.' {
		i--
	}
	return t.digit(i - 1)
}

// isHour says whether a word of the clock stands after n.
func (t text) isHour(n digits) bool {
	return len(lexiconOf().find(t, t.skip(n.to, true), true, clockWord, hourWord, amWord, pmWord)) > 0
}

// isMonth says that a name is not more likely a common word: "set" is no month where the language writes "set.", nor "may" with another
// word behind it: "Year 9 may attend", but "op 14 feb, 15:00", "9 de ene de 2027" and "le 1 mai à 8 h".
func (t text) isMonth(m found) bool {
	if m.to-m.from > 3 || !unicode.IsLower(t.r[m.from]) || t.rune(m.to) == '.' {
		return true
	}
	next := t.skip(m.to, true)
	if m.dotted {
		return false
	}
	to := next
	for t.letter(to) {
		to++
	}
	if to == next || lexiconOf().languages[m.lang].between[string(t.low[next:to])] {
		return true
	}
	return slices.ContainsFunc(lexiconOf().find(t, next, true, atWord), func(w found) bool { return w.lang == m.lang })
}

// yearAfter is the year that follows the place at, 0 for none.
func (t text) yearAfter(at int, l language) int {
	g := yearLast.FindStringSubmatch(string(t.low[min(at, len(t.low)):min(at+16, len(t.low))]))
	if len(g) == 0 || g[1] != "" && !l.between[g[1]] {
		return 0
	}
	if y := atoi(g[2]); y >= 1900 && y < 2200 {
		return y
	}
	return 0 // the time 1530
}

// clockAt is a number that is read as a time, and what it may be, as HH:MM.
type clockAt struct {
	from, to int
	times    []string
}

var (
	clockShape = regexp.MustCompile(`^(\d{1,2})(?:([:.])(\d{2}))?(?::\d{2})?$`)
	minutes    = regexp.MustCompile(`^\s?(\d{2})(?:$|\D)`)
)

// writtenTimes reads every number of s that is a time of day in any language.
func writtenTimes(s string) []clockAt {
	t := textOf(s)
	if !slices.ContainsFunc(t.r, unicode.IsDigit) {
		return nil
	}
	days := writtenDays(s)
	var out []clockAt
	for i := 0; i < len(t.r); i++ {
		if !t.digit(i) {
			continue
		}
		c := clockAt{from: i}
		for t.digit(i) || (t.rune(i) == ':' || t.rune(i) == '.') && t.digit(i+1) {
			i++
		}
		c.to = i
		if c.times = t.timesOf(c, days); len(c.times) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// beside are the words around a number in one language.
type beside struct {
	clock, hour, half int // how long the word after it is, 0 for none
	am, pm, at        bool
	joins             bool // the word before a time stands after another number: 14 na 15
}

// timesOf reads the number c. It is a time with a colon (15:30), with a half of the day (3 pm, 午後3時), with the word of the clock (15 Uhr,
// 15.30 Uhr), and with the word before a time when no other word follows (um 9). With a word that says hours too, it needs its minutes
// (15h30) or, in a language without a word of the clock, the word before a time (à 8 h): 3 h is a duration as often as a time. 12.50 is a
// price as often as a time: a dot alone says nothing. The number of a day is a time only where it says so itself.
func (t text) timesOf(c clockAt, days []dayNumber) []string {
	g := clockShape.FindStringSubmatch(t.part(c.from, c.to))
	if g == nil {
		return nil
	}
	x := lexiconOf()
	hour, minute, colon, dot := atoi(g[1]), atoi(g[3]), g[2] == ":", g[2] == "."
	langs, longestHour := map[int]*beside{-1: {}}, 0
	of := func(lang int) *beside {
		if langs[lang] == nil {
			langs[lang] = &beside{}
		}
		return langs[lang]
	}
	next := t.skip(c.to, true)
	for _, w := range x.find(t, next, true, clockWord, hourWord, amWord, pmWord) {
		b, size := of(w.lang), w.to-c.to
		switch w.kind {
		case clockWord:
			b.clock = size
		case hourWord:
			b.hour, longestHour = size, max(longestHour, size)
		default:
			if t.isHalf(w, colon) && size > b.half {
				b.half, b.am, b.pm = size, w.kind == amWord, w.kind == pmWord
			}
		}
	}
	prev := t.skip(c.from, false)
	for _, w := range x.find(t, prev, false, amWord, pmWord, atWord) {
		switch b := of(w.lang); {
		case w.kind == atWord:
			b.at, b.joins = true, t.digit(t.skip(w.from, false)-1)
		case x.languages[w.lang].HalfFirst && (colon || w.to-w.from > 1):
			b.am, b.pm = w.kind == amWord, w.kind == pmWord
		}
	}
	sign := t.clockSign(c.to)
	for lang, b := range langs {
		if b.half > 0 || !b.am && !b.pm {
			continue
		}
		// 上午9点: one language of a script knows the sign, another the morning. 上午9人 are nine people.
		if b.clock = max(b.clock, sign); b.clock == 0 && b.hour == 0 && !colon && !t.alone(c.to, false) {
			delete(langs, lang)
		}
	}
	isDay := slices.ContainsFunc(days, func(d dayNumber) bool { return c.from >= d.from && c.to <= d.to })
	var halves, whole []string
	for lang, b := range langs {
		h, m, timed := hour, minute, colon
		if b.clock < longestHour {
			b.clock = 0 // 3時間 is a duration, and 3時 an hour of the clock, also in Chinese
		}
		if word := max(b.clock, b.hour); word > 0 && g[2] == "" {
			at := c.to + word
			if f := minutes.FindStringSubmatch(t.part(at, at+4)); f != nil && !slices.ContainsFunc(days, func(d dayNumber) bool {
				return d.from == t.skip(at, true)
			}) { // 15h30, 15時30分, but not 15h 14 mai
				m, timed = atoi(f[1]), true
			}
		}
		half := b.am || b.pm
		if half && (h < 1 || h > 12) || isDay && !timed && b.clock == 0 && b.half == 0 {
			continue
		}
		if !half && !timed && b.clock == 0 {
			l := language{}
			if lang >= 0 {
				l = x.languages[lang]
			}
			switch {
			case b.hour > 0 && (dot || b.at && len(l.Clock) == 0), dot && b.at && l.DotClock:
			case b.hour == 0 && !dot && b.at && !b.joins && t.alone(c.to, l.DayDot):
			default:
				continue
			}
		}
		if b.pm && h < 12 {
			h += 12
		} else if b.am && h == 12 {
			h = 0
		}
		if h > 23 || m > 59 {
			continue
		}
		if said := fmt.Sprintf("%02d:%02d", h, m); half {
			halves = append(halves, said)
		} else {
			whole = append(whole, said)
		}
	}
	if len(halves) > 0 { // where one language reads "8:00 pm", those that do not know the pm are not heard
		whole = halves
	}
	slices.Sort(whole)
	return slices.Compact(whole)
}

// clockSign is how long the word of the clock at a place is, in any script that writes no spaces.
func (t text) clockSign(at int) int {
	size := 0
	for _, w := range lexiconOf().find(t, at, true, clockWord) {
		if t.unspaced(at) {
			size = max(size, w.to-at)
		}
	}
	return size
}

// isHalf says whether a word after a number is its half of the day. A morning without dots or capitals before a word with a capital may be
// another word ("8 am Samstag"), as is one that the language does not write with one capital ("5 Sa"); one letter needs a time with minutes.
func (t text) isHalf(w found, colon bool) bool {
	said, letters := t.r[w.from:w.to], 0
	lower, upper, dots := 0, 0, 0
	for _, r := range said {
		switch {
		case r == '.':
			dots++
		case unicode.IsUpper(r):
			upper++
		case unicode.IsLower(r):
			lower++
		}
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 2 && !colon || upper > 0 && lower > 0 && !slices.Equal(said, w.as) {
		return false
	}
	return w.kind == pmWord || dots > 0 || lower == 0 || !unicode.IsUpper(t.rune(t.skip(w.to, true)))
}

// alone says that nothing after a number makes it something else than an hour: no ordinal, amount, range or other word (at 9 euros). A dot
// ends the sentence only in a language that writes days with one, where the word before the number tells them apart (um 9., am 9.). A word
// with an apostrophe after its first letter is short for "of the clock".
func (t text) alone(to int, dayDot bool) bool {
	next := t.skip(to, true)
	r := t.rune(next)
	if t.rune(to) == '.' {
		return dayDot && next+1 >= len(t.r)
	}
	if next > to && t.letter(next) && t.rune(next+1) == '\'' {
		return true
	}
	return !isWordRune(r) && !unicode.Is(unicode.Sc, r) && !slices.Contains([]rune("-/%ºª°+#*"), r)
}
