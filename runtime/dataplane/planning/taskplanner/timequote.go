// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Grounding of a time of day (docs/architecture/design-time-nobody-said.md, section 3). The model reads the time in whatever language the
// person writes, and copies the words that give it; code reads no word of any language. It checks that the words are in the message and
// that their digits are the time. A number that another value holds (the 7 of seven people, the 5th of a day) belongs to that value and
// shows no hour. What digits do not show is asked back with the time on offer: a time in words only, a span of hours, a number that
// nothing explains.

// clockValue is a time of day as a value writes it: HH:MM, with or without seconds.
var clockValue = regexp.MustCompile(`^(\d{2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?$`)

// colonTime is a time of day that proves itself without a quote: two numbers with a colon between them, and no part of a longer row of
// numbers.
var colonTime = regexp.MustCompile(`(?:^|[^\d:.,/-]|(?:^|\D)[:.,/-])(\d{1,2}):(\d{2})(?::\d{2})?(?:$|[^\d:]|:(?:\D|$))`)

// Taken are the numbers in a message that belong to values other than the time in question.
type Taken struct {
	Numbers []int
	Days    []TakenDay
	// Counts are the days or weeks from now a day was given as. They are taken only when another number is left for the time: "in 2 days"
	// writes its 2, and "the day after tomorrow at 2" does not.
	Counts []int
	// Named are the dates that the name of a weekday stands for, and are taken under the same condition: "Saturday at 20" does not write
	// that this Saturday is the 20th, and "Saturday the 20th at 19" does.
	Named []TakenDay
	// Times are other times of day given together with this one (HH:MM), again under that condition: "from 10 to 11" writes both.
	Times []string
}

// TakenDay is a day the message names. Its month and its year are taken only where they are written beside it: 12 is noon in December too.
type TakenDay struct {
	Day, Month, Year int
}

// writtenNumber is a number as a text writes it. joined says that it is written as one with the number before it, as the parts of a date
// are: 5.12.2026, 5. 12. and 8月5日. pair says that it has the two digits that minutes have.
type writtenNumber struct {
	n            int
	joined, pair bool
}

// numbersIn reads the numbers of a text, each run of digits as one: 19:30 is two. What stands after a comma (12,50) is no part of a time,
// and a number too long is no part of any value: both are -1, a number that nothing explains.
func numbersIn(text string) []writtenNumber {
	var out []writtenNumber
	end := -1
	for _, at := range numberRun.FindAllStringIndex(text, -1) {
		n := -1
		if at[1]-at[0] <= 9 {
			n, _ = strconv.Atoi(text[at[0]:at[1]])
		}
		joined := false
		if end >= 0 {
			gap := text[end:at[0]]
			if gap == "," {
				n = -1
			}
			joined = strings.TrimSpace(gap) != "," && utf8.RuneCountInString(strings.TrimSpace(gap)) == 1
		}
		out, end = append(out, writtenNumber{n, joined, at[1]-at[0] == 2}), at[1]
	}
	return out
}

var numberRun = regexp.MustCompile(`\d+`)

// plainDigits writes the digits of every script as 0 to 9, and leaves the rest of the text as it is.
func plainDigits(text string) string {
	return strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf || !unicode.IsDigit(r) {
			return r
		}
		// Unicode keeps the decimal digits of a script in one run that starts at its zero.
		for _, t := range unicode.Nd.R16 {
			if lo, hi := rune(t.Lo), rune(t.Hi); lo <= r && r <= hi {
				return '0' + (r-lo)%10
			}
		}
		for _, t := range unicode.Nd.R32 {
			if lo, hi := rune(t.Lo), rune(t.Hi); lo <= r && r <= hi {
				return '0' + (r-lo)%10
			}
		}
		return r
	}, text)
}

// TimeSaid says whether the time of day of the value (HH:MM, or a local date-time) is one the person said. A time written with a colon in
// the words is its own proof. Any other needs the quote, the words the model says it read the time from: they are in the message, and
// what taken leaves of their numbers is one hour, in 24-hour or 12-hour form, with the minutes when there are any, and nothing else. An
// answer has no quote and gives its words as one. Which half of the day an hour up to 12 means, and what a word beside it does to it (half,
// quarter, in two hours), is the model's reading, which code cannot check.
func TimeSaid(value, quote, words string, taken Taken) bool {
	hour, minute, ok := clockPart(value)
	if !ok {
		return false
	}
	quote, words = plainDigits(quote), plainDigits(words)
	for rest := words; ; {
		m := colonTime.FindStringSubmatchIndex(rest)
		if m == nil {
			break
		}
		h, _ := strconv.Atoi(rest[m[2]:m[3]])
		mm, _ := strconv.Atoi(rest[m[4]:m[5]])
		if isHour(h, hour) && mm == minute {
			return true
		}
		rest = rest[m[5]:]
	}
	if !quoteIsIn(quote, words) || splitsANumber(quote, words) {
		return false
	}
	left := taken.leave(numbersIn(quote), numbersIn(words))
	for _, drop := range taken.whenMoreIsLeft() {
		if isTime(left, hour, minute) {
			return true
		}
		if rest := drop(left); len(rest) > 0 {
			left = rest
		}
	}
	return isTime(left, hour, minute)
}

// whenMoreIsLeft are the steps that drop what is taken only when another number is left for the time, in one order.
func (t Taken) whenMoreIsLeft() []func([]writtenNumber) []writtenNumber {
	var out []func([]writtenNumber) []writtenNumber
	for _, d := range inOrder(t.Named) {
		out = append(out, d.cut)
	}
	for _, n := range slices.Sorted(slices.Values(t.Counts)) {
		out = append(out, func(left []writtenNumber) []writtenNumber {
			if i := indexOf(left, n); i >= 0 {
				return cut(left, i, i+1)
			}
			return left
		})
	}
	for _, other := range slices.Sorted(slices.Values(t.Times)) {
		out = append(out, func(left []writtenNumber) []writtenNumber { return cutTime(left, other) })
	}
	return out
}

// cutTime drops another time of day with its minutes: the hour as the value has it, or else in 12-hour form.
func cutTime(left []writtenNumber, value string) []writtenNumber {
	hour, minute, ok := clockPart(value)
	if !ok {
		return left
	}
	i := indexOf(left, hour)
	if i < 0 {
		i = slices.IndexFunc(left, func(w writtenNumber) bool { return isHour(w.n, hour) })
	}
	if i < 0 {
		return left
	}
	to := i + 1
	if to < len(left) && left[to].pair && left[to].n == minute {
		to++
	} else if minute != 0 {
		return left
	}
	return cut(left, i, to)
}

// isTime says whether the numbers are the time and nothing else.
func isTime(left []writtenNumber, hour, minute int) bool {
	if len(left) == 0 || !isHour(left[0].n, hour) {
		return false
	}
	// The time may be said twice, the same way: "at 7, yes, 7".
	said := []int{left[0].n}
	if minute != 0 || len(left) > 1 && left[1].n == 0 && left[1].pair {
		said = append(said, minute)
	}
	if len(left)%len(said) != 0 {
		return false
	}
	for i, w := range left {
		if w.n != said[i%len(said)] || i%len(said) == 1 && !w.pair {
			return false
		}
	}
	return true
}

// isHour says whether a written number is the hour, on the clock of 24 hours or of 12.
func isHour(written, hour int) bool {
	return written == hour || written >= 1 && written <= 12 && written%12 == hour%12
}

// splitsANumber says that the quote is in the words only as a part of a longer number: "um 1" is not in "um 19 Uhr".
func splitsANumber(quote, words string) bool {
	in := numbersIn(words)
	for _, w := range numbersIn(quote) {
		if !slices.ContainsFunc(in, func(v writtenNumber) bool { return v.n == w.n }) {
			return true
		}
	}
	return false
}

// leave gives the numbers of the quote that no other value holds. A number the message holds outside the quote too is taken from there.
func (t Taken) leave(quote, words []writtenNumber) []writtenNumber {
	outside := map[int]int{}
	for _, w := range words {
		outside[w.n]++
	}
	for _, w := range quote {
		outside[w.n]--
	}
	left := slices.Clone(quote)
	for _, d := range inOrder(t.Days) {
		if outside[d.Day] > 0 {
			outside[d.Day]--
			continue
		}
		left = d.cut(left)
	}
	for _, n := range t.Numbers {
		if outside[n] > 0 {
			outside[n]--
			continue
		}
		if i := indexOf(left, n); i >= 0 {
			left = cut(left, i, i+1)
		}
	}
	return left
}

// inOrder gives the days in one order, whatever order the values came in.
func inOrder(days []TakenDay) []TakenDay {
	return slices.SortedFunc(slices.Values(days), func(a, b TakenDay) int {
		return cmp.Or(a.Day-b.Day, a.Month-b.Month, a.Year-b.Year)
	})
}

func indexOf(numbers []writtenNumber, n int) int {
	return slices.IndexFunc(numbers, func(w writtenNumber) bool { return w.n == n })
}

// cut drops the day with the month and the year that are written beside it, in any order. Where the number of the day is there more than
// once, the one with its month beside it is the day.
func (d TakenDay) cut(numbers []writtenNumber) []writtenNumber {
	from, to := -1, -1
	for i, w := range numbers {
		if w.n != d.Day {
			continue
		}
		lo, hi := i, i+1
		month, year := false, false
		beside := func(n int) bool {
			switch {
			case n == d.Month && !month:
				month = true
			case !year && (n > 31 && n == d.Year || month && n == d.Year%100):
				year = true
			default:
				return false
			}
			return true
		}
		for hi < len(numbers) && numbers[hi].joined && beside(numbers[hi].n) {
			hi++
		}
		for lo > 0 && numbers[lo].joined && beside(numbers[lo-1].n) {
			lo--
		}
		if hi-lo > to-from || from < 0 {
			from, to = lo, hi
		}
	}
	if from < 0 {
		return numbers
	}
	return cut(numbers, from, to)
}

func cut(numbers []writtenNumber, from, to int) []writtenNumber {
	return append(slices.Clone(numbers[:from]), numbers[to:]...)
}

// AddNumbers takes the numbers a value holds, in a number or in a text.
func (t *Taken) AddNumbers(value string) {
	for _, w := range numbersIn(plainDigits(value)) {
		t.Numbers = append(t.Numbers, w.n)
	}
}

// AddDay takes the numbers that may name a day: those of the spec, or the date (YYYY-MM-DD, empty when it is not known) a weekday stands
// for ("Friday the 8th"). Days from today that are whole weeks may be said as weeks.
func (t *Taken) AddDay(day *DaySpec, date string) {
	resolved, err := time.Parse(time.DateOnly, date[:min(len(date), len(time.DateOnly))])
	switch {
	case day != nil && day.InDays != nil:
		n := max(*day.InDays, -*day.InDays)
		if n%7 == 0 && n > 0 {
			t.Counts = append(t.Counts, n/7)
		}
		if n > 2 { // in most languages the days up to the one after tomorrow have a name
			t.Numbers = append(t.Numbers, n)
		} else {
			t.Counts = append(t.Counts, n)
		}
	case day != nil && day.Day != 0:
		d := TakenDay{Day: day.Day, Month: day.Month, Year: day.Year}
		if d.Year == 0 && err == nil {
			d.Year = resolved.Year()
		}
		t.Days = append(t.Days, d)
	case err == nil:
		t.Named = append(t.Named, TakenDay{Day: resolved.Day(), Month: int(resolved.Month()), Year: resolved.Year()})
	}
}

// takenBeside are the numbers in the request that belong to the values of a step other than the time of field: its numbers and its days,
// as far as the words quoted for them hold the number. A number without a quote is proven by its digits alone, so it takes them.
func takenBeside(field string, values map[string]any, prov map[string]FieldSource) Taken {
	var out Taken
	for f, value := range values {
		label := prov[f]
		if label.Source == SourceDefault {
			continue
		}
		in := numbersIn(plainDigits(label.Quote))
		holds := func(n int) bool {
			return len(in) == 0 && strings.TrimSpace(label.Quote) == "" || slices.ContainsFunc(in, func(w writtenNumber) bool { return w.n == n })
		}
		var own Taken
		switch v := value.(type) {
		case float64:
			if f != field {
				own.AddNumbers(strconv.FormatFloat(v, 'f', -1, 64))
			}
		case string:
			if label.Day != nil || f == field && len(v) > len(time.DateOnly) {
				own.AddDay(label.Day, v)
			}
			if _, _, clock := clockPart(v); clock && f != field {
				out.Times = append(out.Times, v)
			}
		}
		for _, n := range own.Numbers {
			if holds(n) {
				out.Numbers = append(out.Numbers, n)
			}
		}
		out.Counts = append(out.Counts, own.Counts...)
		out.Named = append(out.Named, own.Named...)
		for _, d := range own.Days {
			if holds(d.Day) {
				out.Days = append(out.Days, d)
			}
		}
	}
	return out
}

// clockPart reads the hour and the minute of a value that is a time of day, alone or after its date.
func clockPart(value string) (hour, minute int, ok bool) {
	clock := value
	if i := strings.IndexAny(value, "T "); i >= 0 {
		clock = value[i+1:]
	}
	m := clockValue.FindStringSubmatch(clock)
	if m == nil {
		return 0, 0, false
	}
	hour, _ = strconv.Atoi(m[1])
	minute, _ = strconv.Atoi(m[2])
	return hour, minute, hour <= 23 && minute <= 59
}
