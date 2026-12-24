// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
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
	var candidates []dayNumber // before their days are read
	part := map[digits]bool{}  // of a span: 14-15 January
	after := map[digits][]monthAt{}
	taken := map[int]bool{} // where the names of the months stand that have their day before them
	for _, n := range numbers {
		if n.to-n.from > 2 || slices.ContainsFunc(numeric, func(d dayNumber) bool { return n.from >= d.from && n.to <= d.to }) {
			continue
		}
		if before := t.rune(n.from - 1); t.digit(n.from-2) && slices.Contains([]rune(".,:/-"), before) {
			if before != '/' && before != '-' {
				continue // of a longer number
			}
			part[n] = true
		} else if unicode.IsLetter(before) && !t.unspaced(n.from-1) {
			continue // U14
		}
		candidates = append(candidates, dayNumber{digits: n})
		after[n] = t.monthsAfter(n)
		for _, m := range after[n] {
			taken[m.from] = true
		}
	}
	read := map[digits]bool{}
	for _, d := range candidates {
		d.days = t.daysOf(d.digits, after[d.digits], t.monthsBefore(d.digits, taken))
		if len(d.days) == 0 {
			continue
		}
		if part[d.digits] {
			d.days = nil
		}
		days, read[d.digits] = append(days, d), true
	}
	for i := 1; i < len(numbers); i++ {
		a, b := numbers[i-1], numbers[i]
		first := read[b] || slices.ContainsFunc(numeric, func(d dayNumber) bool { return d.from == b.from }) // 14.-15.1.
		in := slices.ContainsFunc(numeric, func(d dayNumber) bool { return a.from >= d.from && a.to <= d.to })
		if !in && read[a] != first && t.sameDays(a, b, read[a]) {
			days = append(days, dayNumber{digits: a}, dayNumber{digits: b})
		}
	}
	return days
}

var (
	// What may stand between the first day and the second of "14.-15. Januar", "14th and 15th", "1月14日から15日", with the sign of the first.
	daySign   = regexp.MustCompile(`^(?:[.ºª°]|\p{Lo}|\p{L}{2}(?:$|\P{L}))`)
	daySpan   = regexp.MustCompile(`^\s*[-/+&~～〜・、]\s*$`)
	afterDay  = regexp.MustCompile(`^(?:[.ºª°]|\p{L}{1,2})?(?:$|[^\p{L}\d:.]|[:.](?:\D|$)|\p{Lo})`)
	yearLast  = regexp.MustCompile(`^\D?\p{L}{0,2}[\s.,(]*(?:(\p{L}{1,4})\.?\s*)?(\d{4})(?:$|\D)`)
	yearFirst = regexp.MustCompile(`(?:^|\D)(\d{4})\s?(?:\p{Lo}|\.)?\s*$`) // 2027年1月14日, 2027. január 14.
)

// maxDaySpan is the most that stands between two days of one span, with the sign of the first.
const maxDaySpan = 8

// sameDays says whether a and b, neighbours in t, are written as two days of one span: with a dash, or with the same sign (th, ., 日). Only
// one of them is read as a day; firstRead says that it is a.
func (t text) sameDays(a, b digits, firstRead bool) bool {
	if a.to-a.from > 2 || b.to-b.from > 2 || b.from-a.to > maxDaySpan || t.isHour(b) || t.goesOn(a, b, firstRead) {
		return false
	}
	gap := t.part(a.to, b.from)
	if daySpan.MatchString(gap) {
		if b.from-a.to == 1 || t.unspaced(b.to) {
			return true
		}
		if firstRead { // January 14 - 5 euros
			return !t.letter(t.skip(b.to, true))
		}
		return !t.letter(t.skip(a.from, false) - 1) // Class 3 - 14 January
	}
	first, second := daySign.FindString(gap), daySign.FindString(t.part(b.to, b.to+3))
	if first == "" || second == "" || first == "." && strings.TrimSpace(gap) == "." {
		return false
	}
	return first == second || !t.unspaced(a.to) && !t.unspaced(b.to) && t.letter(a.to) && t.letter(b.to) // 日 and 日, 1st and 2nd
}

// goesOn says whether the one of two numbers that is not read as a day is a part of a longer one: 15:30, 9.30.
func (t text) goesOn(a, b digits, firstRead bool) bool {
	if firstRead {
		return slices.Contains([]rune(".:"), t.rune(b.to)) && t.digit(b.to+1)
	}
	return slices.Contains([]rune(".:"), t.rune(a.from-1)) && t.digit(a.from-2)
}

// monthAt is a name of a month beside a number.
type monthAt struct {
	found
	year int
}

// monthsAfter are the names of months after the day n, in every language: 14 January, 14. Januar, 14th of January, 1er février, 14-го января.
func (t text) monthsAfter(n digits) []monthAt {
	x := lexiconOf()
	var out []monthAt
	for _, start := range t.monthsMayStart(n) {
		for _, m := range x.find(t, start.at, true, monthName) {
			l := x.languages[m.lang]
			if t.digit(m.from) || !t.isMonth(m) || start.word != "" && !start.ordinal && !l.between[start.word] {
				continue // 5年1月: a month with a number and a sign has its day after it
			}
			out = append(out, monthAt{m, t.yearAfter(m.to, l)})
		}
	}
	return out
}

// monthsBefore are the names of months before the day n, in the languages that write the month first: January 14th, 1月14日. taken are the
// names that have another day before them: there, a number with a word of the clock is an hour (14 Jan 10 Uhr).
func (t text) monthsBefore(n digits, taken map[int]bool) []monthAt {
	end := t.skip(n.from, false)
	if t.rune(end-1) == '.' {
		end--
	}
	if !t.edge(end, false) || !afterDay.MatchString(t.part(n.to, n.to+4)) {
		return nil
	}
	x := lexiconOf()
	var out []monthAt
	for _, m := range x.find(t, end, false, monthName) {
		l := x.languages[m.lang]
		if !l.MonthFirst || !t.isMonth(m) || taken[m.from] && (t.isHour(n) || t.spanToHour(n)) {
			continue
		}
		year := t.yearAfter(n.to, l)
		if g := yearFirst.FindStringSubmatch(t.part(m.from-8, m.from)); year == 0 && g != nil {
			year = atoi(g[1])
		}
		out = append(out, monthAt{m, year})
	}
	return out
}

// daysOf are the days that n is with the months beside it.
func (t text) daysOf(n digits, after, before []monthAt) []writtenDay {
	if len(after) > 0 { // Sat 9 Feb: a weekday in English and a month in Hausa
		before = slices.DeleteFunc(before, func(m monthAt) bool { return lexiconOf().weekday[string(t.low[m.from:m.to])] })
	}
	var out []writtenDay
	for _, m := range append(slices.Clone(after), before...) {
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

// spanToHour says whether n is the first hour of a span: 2-4 pm.
func (t text) spanToHour(n digits) bool {
	b := digits{from: n.to + 1, to: n.to + 1}
	for t.rune(n.to) == '-' && t.digit(b.to) {
		b.to++
	}
	return b.to > b.from && t.isHour(b)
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
	minutes    = regexp.MustCompile(`^(\s?)(\d{2})(?:$|\D)`)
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
	clock, hour, half int  // how long the word after it is, 0 for none
	sign              bool // the word for hours is one letter: 15 h
	dotAt             bool // the word before it is one before times like 15.30
	am, pm, at        bool
}

// timesOf reads the number c. It is a time with a colon (15:30), with a half of the day (3 pm, 午後3時) and with the word of the clock (15 Uhr,
// 15.30 Uhr). With a word that says hours too, it needs its minutes (15h30) or the word before a time (à 8 h): 3 h is a duration as often as
// a time. 12.50 is a price as often as a time: a dot needs the word before a time, where every language with that word writes times so (klo 15.30). A
// number alone is no time, whatever stands before it (at 9). The number of a day is a time only where it says so itself.
func (t text) timesOf(c clockAt, days []dayNumber) []string {
	g := clockShape.FindStringSubmatch(t.part(c.from, c.to))
	if g == nil {
		return nil
	}
	hour, minute, colon, dot := atoi(g[1]), atoi(g[3]), g[2] == ":", g[2] == "."
	isDay := slices.ContainsFunc(days, func(d dayNumber) bool { return c.from >= d.from && c.to <= d.to })
	var halves, whole []string
	for _, b := range t.wordsBeside(c, colon) {
		h, m, timed := hour, minute, colon
		half := b.am || b.pm
		if word := max(b.clock, b.hour); word > 0 && g[2] == "" {
			said, sure := t.minutesAt(c.to+word, days)
			switch {
			case !sure:
				continue // 15 Uhr 30 Kinder
			case said >= 0:
				m, timed = said, true
			case t.goesOnInWords(c.to + word):
				continue // 午後3時半
			}
		}
		if half && (h < 1 || h > 12) || isDay && !timed && b.clock == 0 && b.half == 0 {
			continue
		}
		hours, dotted, short := b.hour > 0 && (dot || b.at), dot && b.dotAt && !t.priced(c.to), b.at && !dot && t.shortened(c.to)
		if !half && !timed && b.clock == 0 && !hours && !dotted && !short {
			continue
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

// wordsBeside are the words around the number c, by language, and once no words at all.
func (t text) wordsBeside(c clockAt, colon bool) []beside {
	x := lexiconOf()
	langs, longestHour := map[int]*beside{-1: {}}, 0
	of := func(lang int) *beside {
		if langs[lang] == nil {
			langs[lang] = &beside{}
		}
		return langs[lang]
	}
	half := func(w found) {
		if b, size := of(w.lang), w.to-c.to; t.isHalf(w, colon) && size > b.half {
			b.half, b.am, b.pm = size, w.kind == amWord, w.kind == pmWord
		}
	}
	for _, w := range x.find(t, t.skip(c.to, true), true, clockWord, hourWord, amWord, pmWord) {
		switch b, size := of(w.lang), w.to-c.to; w.kind {
		case clockWord:
			b.clock = size
			for _, h := range x.find(t, t.skip(w.to, true), true, amWord, pmWord) {
				if h.lang == w.lang {
					half(h) // 3 giờ CH
				}
			}
		case hourWord:
			b.hour, b.sign, longestHour = size, w.to-w.from == 1, max(longestHour, size)
		default:
			half(w)
		}
	}
	before := t.skip(c.from, false)
	near := x.find(t, before, false, amWord, pmWord, atWord)
	if t.rune(before-1) == '.' { // kl. 9 h
		near = append(near, x.find(t, before-1, false, atWord)...)
	}
	for _, w := range near {
		switch b, l := of(w.lang), x.languages[w.lang]; {
		case w.kind == atWord:
			b.at = len(l.Clock) == 0 || b.sign // um 3 Stunden, but um 15 h
			b.dotAt = w.to-w.from > 1 && x.dotAt[string(t.low[w.from:w.to])]
		case l.HalfFirst && (colon || w.to-w.from > 1):
			b.am, b.pm = w.kind == amWord, w.kind == pmWord
		}
	}
	sign := t.clockSign(c.to)
	var out []beside
	for _, b := range langs {
		first := b.half == 0 && (b.am || b.pm)
		if first { // 上午9点: one language of a script knows the sign, another the morning
			b.clock = max(b.clock, sign)
		}
		if b.clock < longestHour { // 3時間 is a duration, and 3時 an hour of the clock, also in Chinese
			b.clock = 0
		}
		if first && b.clock == 0 && !colon && (longestHour > 0 || b.hour == 0) {
			continue // 午後3時間, 上午9人, am 9.
		}
		out = append(out, *b)
	}
	return out
}

// minutesAt reads the minutes that stand at a place after the word for an hour: 15h30, 15 h 30, 15時30分; -1 for none. It is not sure when the
// number may count something else: 15 Uhr 30 Kinder.
func (t text) minutesAt(at int, days []dayNumber) (said int, sure bool) {
	g := minutes.FindStringSubmatch(t.part(at, at+4))
	from := t.skip(at, true)
	if g == nil || slices.ContainsFunc(days, func(d dayNumber) bool { return d.from == from }) { // 15h 14 mai
		return -1, true
	}
	next := t.skip(from+2, true)
	switch {
	case slices.Contains([]rune(".:"), t.rune(from+2)) && t.digit(from+3): // 10 Uhr 15.30
		return -1, true
	case t.moreFollow(next): // 15 Uhr 10-12 Kinder
		return 0, false
	case slices.ContainsFunc(lexiconOf().find(t, next, true, minuteWord), func(w found) bool {
		return t.unspaced(next) || !t.letter(t.skip(w.to, true)) // 14 Uhr 30 Minuten Pause
	}),
		g[1] == "" && !t.unspaced(from-1) && !t.unspaced(from+2),
		!t.letter(next) && !unicode.Is(unicode.Sc, t.rune(next)) && !t.digit(next) && t.rune(next) != '%':
		return atoi(g[2]), true
	}
	return 0, false
}

// moreFollow says whether another number follows with a dash or a comma that is no hour: the numbers count something else.
func (t text) moreFollow(at int) bool {
	from := t.skip(at+1, true)
	if r := t.rune(at); r != '-' && r != ',' || !t.digit(from) {
		return false
	}
	n := digits{from: from, to: from}
	for t.digit(n.to) {
		n.to++
	}
	return !t.isHour(n) && t.rune(n.to) != ':' && t.rune(n.to) != '.'
}

// goesOnInWords says whether an hour in a script without spaces may go on in words: 3時半 and 3시 반 are half past three. What Japanese adds to
// an hour (3時から) is written in another script.
func (t text) goesOnInWords(at int) bool {
	next := t.skip(at, true)
	return t.unspaced(at-1) && t.unspaced(next) && !unicode.Is(unicode.Hiragana, t.rune(next)) && !unicode.Is(unicode.Thai, t.rune(next))
}

// shortened says whether a word with an apostrophe after its first letter follows, short for "of the clock".
func (t text) shortened(to int) bool {
	next := t.skip(to, true)
	return next > to && t.letter(next) && t.rune(next+1) == '\''
}

// priced says whether a sign of an amount follows.
func (t text) priced(to int) bool {
	r := t.rune(t.skip(to, true))
	return unicode.Is(unicode.Sc, r) || r == '%'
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
// another word ("8 am Samstag"), as is one that the language writes in capitals only ("5 Sa", "12:00 to 14:00"); one letter needs a time with
// minutes.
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
	if letters < 2 && !colon || lower > 0 && !slices.Equal(said, w.as) {
		return false
	}
	return w.kind == pmWord || dots > 0 || lower == 0 || !unicode.IsUpper(t.rune(t.skip(w.to, true)))
}
