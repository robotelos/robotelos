// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A time of day in a language TimeShown does not read (um 19 Uhr, a las 19, 19時) is shown by its digits: the words that are quoted for it
// are in what the person wrote, and the numbers in them are the hour and the minutes of the value and nothing else
// (docs/architecture/design-time-nobody-said.md, section 3). No word of any language is read. A number that another value holds (the 7 of
// seven people, the 5th of a day) belongs to that value and shows no hour. What cannot be told apart is asked back: a time in words only,
// a span of hours, a number nothing explains.

// numberRun is a run of digits; unlike digitRun it takes 19:30 and 7.30 apart.
var numberRun = regexp.MustCompile(`\d+`)

func numbersIn(text string) []int {
	var out []int
	for _, run := range numberRun.FindAllString(text, -1) {
		n, err := strconv.Atoi(run)
		if err != nil {
			n = -1 // too long for any value: it stays a number nothing explains
		}
		out = append(out, n)
	}
	return out
}

func countOf(numbers []int, n int) int {
	count := 0
	for _, m := range numbers {
		if m == n {
			count++
		}
	}
	return count
}

// joinedNumbers gives every number of text (numbersIn) the group it is written in: numbers that only a dot, a slash or a dash joins are
// one group, as the day, the month and the year of 5.12.2026 are.
func joinedNumbers(text string) []int {
	var out []int
	group, end := 0, -1
	for _, at := range numberRun.FindAllStringIndex(text, -1) {
		if end < 0 || at[0]-end != 1 || !strings.ContainsRune("./-", rune(text[end])) {
			group++
		}
		out, end = append(out, group), at[1]
	}
	return out
}

// without drops the first n of numbers with all that is written in one group with it: a day takes its month along.
func without(numbers, groups []int, n int) (left, leftGroups []int) {
	i := slices.Index(numbers, n)
	if i < 0 {
		return numbers, groups
	}
	for j, m := range numbers {
		if groups[j] != groups[i] {
			left, leftGroups = append(left, m), append(leftGroups, groups[j])
		}
	}
	return left, leftGroups
}

// TimeSaid says whether the time of day of the value is one the person said: the words show it (TimeShown), or the digits of the quote do.
// taken are the numbers that the other values given with it hold (NumbersOf, NumbersOfDay); a number the words hold more often than it is
// taken still counts. A quote that writes a time TimeShown can read is judged by that reading alone: "7 am" is not 19:00. An empty
// quote shows nothing; an answer, which has none, gives its words as the quote.
func TimeSaid(value, quote, words string, taken []int) bool {
	if TimeShown(value, words) {
		return true
	}
	if !quoteIsIn(quote, words) || len(clockMentions(strings.ReplaceAll(strings.ToLower(quote), "’", "'"))) > 0 {
		return false
	}
	hour, minute, ok := clockPart(value)
	if !ok {
		return false
	}
	left, all, joined := numbersIn(quote), numbersIn(words), joinedNumbers(quote)
	outside := map[int]int{} // how often the words hold a number that is not in the quote
	for _, n := range left {
		outside[n] = countOf(all, n) - countOf(left, n)
	}
	for _, n := range taken {
		if outside[n] > 0 {
			outside[n]--
			continue
		}
		left, joined = without(left, joined, n)
	}
	if len(left) == 0 {
		return false
	}
	for i := 0; i < len(left); i++ {
		if left[i] < 0 || left[i] > 23 || !(clockMention{hour: left[i], minute: minute}).matches(hour, minute) {
			return false
		}
		if i+1 < len(left) && left[i+1] == minute {
			i++
		} else if minute != 0 {
			return false
		}
	}
	return true
}

// NumbersOf are the numbers a value of a plan or of an answer holds, in a number or in a text.
func NumbersOf(value json.RawMessage) []int { return numbersIn(string(value)) }

// NumbersOfDay are the numbers words may name the day with: the days from today, the day of the month and the year of the spec, or the day
// of the month of date (YYYY-MM-DD, empty when it is not known) that the name of a weekday stands for ("Friday the 8th"). The month is not
// among them: written in digits it is joined to its day and goes with it (without), and 12 is noon in December too.
func NumbersOfDay(day *DaySpec, date string) []int {
	switch {
	case day != nil && day.InDays != nil:
		return []int{max(*day.InDays, -*day.InDays)}
	case day != nil && day.Day != 0:
		if day.Year != 0 {
			return []int{day.Day, day.Year}
		}
		return []int{day.Day}
	case len(date) < len(time.DateOnly):
		return nil
	}
	t, err := time.Parse(time.DateOnly, date[:len(time.DateOnly)])
	if err != nil {
		return nil
	}
	return []int{t.Day(), t.Year()}
}

// takenNumbers are the numbers in the request that the values of a step other than the time of field hold: its numbers and its days, as
// far as the words quoted for them hold the number. A number without a quote is proven by its digits alone, so it takes them.
func takenNumbers(field string, values map[string]any, prov map[string]FieldSource) []int {
	var out []int
	take := func(quote string, numbers []int) {
		in := numbersIn(quote)
		for _, n := range numbers {
			if strings.TrimSpace(quote) == "" || countOf(in, n) > 0 {
				out = append(out, n)
			}
		}
	}
	for f, value := range values {
		label := prov[f]
		if label.Source == SourceDefault {
			continue
		}
		switch v := value.(type) {
		case float64:
			if f != field {
				take(label.Quote, numbersIn(strconv.FormatFloat(v, 'f', -1, 64)))
			}
		case string:
			if label.Day != nil || (f == field && len(v) > len(time.DateOnly)) {
				take(label.Quote, NumbersOfDay(label.Day, v))
			}
		}
	}
	return out
}
