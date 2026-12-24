// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Grounding of numbers (see grounding_test.go). The model labels where each value came from, and a model can label a number it made up
// as the person's own, or as inferred with a confidence of its own choosing. The code does not read the person's language: the model is asked to copy the words of the request that give the number (FieldSource.Quote), and the code
// checks that they are in the request. A number written in digits is its own proof. A number that has neither is a guess, and a guess is
// asked about with the number offered, the same as a guess the model labelled as one.
//
// Only numbers are held to this. They are where an invented value does harm (a party size, a quantity); a string is often a paraphrase
// or a translation of the request and is left to its label. The check stops a number nobody wrote. It does not stop a model that quotes
// real words and reads them wrongly: that is the model's reading, and only the person can correct it.
//
// The time of day is the exception (TimeShown). A time is not a number the model can quote: it is written 8 pm, 20:00, half past seven.
// The time check therefore holds a small fixed list of English number words and phrases (one to twelve, noon, midnight, half past,
// quarter to and past) and reads no other word. A time in any other language is shown by the digits of its quote (TimeSaid). A time that
// neither shows is asked back with the time on offer.

var digitRun = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

// ClassifySlotsFor is ClassifySlots for a request that is known: a number labelled as the person's own or as inferred that the request
// does not show is a guess (SlotLowConfidence). A time of day that the words of the request do not show (TimeSaid) is a guess too,
// whatever its label. Without a request nothing is compared.
func ClassifySlotsFor(def CapabilityDef, input json.RawMessage, prov map[string]FieldSource, request string) []Slot {
	slots := ClassifySlots(def, input, prov)
	if strings.TrimSpace(request) == "" {
		return slots
	}
	var values map[string]any
	_ = json.Unmarshal(input, &values)
	days := dayFields(def)
	times := timeFields(def)
	texts := freeTextFields(def)
	for i, s := range slots {
		label, labelled := prov[s.Field]
		if s.Status != SlotFilled {
			continue
		}
		// The schema does not make the model label an askable input (CapabilityDef.Askable): a value it wrote without saying where it came
		// from counts only when the request shows it, and is otherwise a guess the person confirms.
		if !labelled && slices.Contains(def.Askable, s.Field) {
			if !askableShown(values[s.Field], request) {
				slots[i].Status = SlotLowConfidence
			}
			continue
		}
		// A free text that is the whole request took nothing out of it, when another value already leans on words of the request.
		if text, ok := values[s.Field].(string); ok && texts[s.Field] && strings.EqualFold(strings.TrimSpace(text), strings.TrimSpace(request)) && otherQuote(prov, s.Field) {
			slots[i].Status = SlotMissing
			continue
		}
		// A day is computed from words (tomorrow), so it is labelled derived as often as user: all three must show their words.
		if days[s.Field] && labelled && label.Source != SourceDefault && !quoteIsIn(label.Quote, request) {
			slots[i].Status = SlotLowConfidence
			continue
		}
		// A time of day nobody said is a guess, whatever its label (a default is left to its label).
		if times[s.Field] && label.Source != SourceDefault {
			if text, _ := values[s.Field].(string); !TimeSaid(text, label.Quote, request, takenNumbers(s.Field, values, prov)) {
				slots[i].Status = SlotLowConfidence
				continue
			}
		}
		if label.Source != SourceUser && label.Source != SourceInferred {
			continue
		}
		if n, ok := values[s.Field].(float64); ok && !shownInRequest(n, label.Quote, request) {
			slots[i].Status = SlotLowConfidence
		}
	}
	return slots
}

// freeTextFields names the fields of a capability that hold any text: a string with no format and no fixed values.
func freeTextFields(def CapabilityDef) map[string]bool {
	out := map[string]bool{}
	props, _ := def.InputSchema["properties"].(map[string]any)
	for field, raw := range props {
		spec, _ := raw.(map[string]any)
		_, hasFormat := spec["format"]
		_, hasEnum := spec["enum"]
		if spec["type"] == "string" && !hasFormat && !hasEnum {
			out[field] = true
		}
	}
	return out
}

// otherQuote says whether a field other than this one has quoted words of the request.
func otherQuote(prov map[string]FieldSource, field string) bool {
	for f, src := range prov {
		if f != field && strings.TrimSpace(src.Quote) != "" {
			return true
		}
	}
	return false
}

// quoteIsIn says whether the words the model quoted are in the request. A day is written in many ways (tomorrow, morgen, the 5th), so no
// value is compared, only the quote: a day with no quote, or with a quote the request does not have, is one nobody wrote.
func quoteIsIn(quote, request string) bool {
	q := wordsOf(quote)
	return q != "" && strings.Contains(wordsOf(request), q)
}

// wordsOf is the text in lower case with every run of characters that are neither letters nor digits (spaces, punctuation) as one space. It
// reads no word: it only puts two writings of the same words side by side.
func wordsOf(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// shownInRequest says whether the request shows the number: it is written in digits as a whole number of its own (2 is not in 12:20),
// or the words the model quoted for it are in the request.
func shownInRequest(n float64, quote, request string) bool {
	text := strings.ToLower(request)
	for _, run := range digitRun.FindAllString(text, -1) {
		if f, err := strconv.ParseFloat(strings.Replace(run, ",", ".", 1), 64); err == nil && f == n {
			return true
		}
	}
	quote = strings.ToLower(strings.TrimSpace(quote))
	return quote != "" && strings.Contains(text, quote)
}

// quoteLedger counts the words of the request that the values of the steps lean on. A stretch of the request that is there once can give
// the value of one step: when the second step quotes the same words, one of them has taken words that are not its own, and the later
// one is a guess. The model quoted "at 19:00", the time of the table, for the time of the taxi; the quote is in the request, and without
// this the taxi was booked at the hour of the table. It counts and compares; it reads no word of any language.
type quoteLedger struct {
	request string
	owner   map[string]string // the words, and the first step that used them
	valued  map[string]string // the words and the field, and the value they gave first
	uses    map[string]int    // the words, and how many steps used them
}

func newQuoteLedger(request string) *quoteLedger {
	return &quoteLedger{request: strings.ToLower(request), owner: map[string]string{}, valued: map[string]string{}, uses: map[string]int{}}
}

// check turns into a guess (SlotLowConfidence) every value of the step that leans on words another step used already, once the request
// has not got those words as often as they are used. The first step to use words keeps them. A step may use its words for any number of its
// own values.
func (l *quoteLedger) check(stepKey, capability string, prov map[string]FieldSource, slots []Slot, values map[string]json.RawMessage, days map[string]bool) []Slot {
	if strings.TrimSpace(l.request) == "" {
		return slots
	}
	counted := map[string]bool{} // the words this step has counted, once
	for i, s := range slots {
		label := prov[s.Field]
		quote := strings.ToLower(strings.TrimSpace(label.Quote))
		if s.Status != SlotFilled || quote == "" || label.Source == SourceDefault {
			continue
		}
		first, seen := l.owner[quote]
		// The same words, the same field and the same value in another step are one fact said twice (the party of the table and of its second
		// choice), not one set of words taken for two values.
		// A day is the day of every step of the request. Any other value is shared only inside one capability: a taxi that quotes the hour of
		// the table and holds the same time has not been told when to come.
		vk := quote + "|" + s.Field
		if !days[s.Field] {
			vk = capability + "|" + vk
		}
		value := string(values[s.Field])
		if prior, ok := l.valued[vk]; ok && seen && first != stepKey && value != "" && prior == value {
			continue
		}
		if _, ok := l.valued[vk]; !ok && value != "" {
			l.valued[vk] = value
		}
		switch {
		case !seen:
			l.owner[quote], l.uses[quote] = stepKey, 1
			counted[quote] = true
		case first == stepKey:
			// the same step again: its own words
		default:
			if !counted[quote] {
				l.uses[quote]++
				counted[quote] = true
			}
			if strings.Count(l.request, quote) < l.uses[quote] {
				slots[i].Status = SlotLowConfidence
			}
		}
	}
	return slots
}

// dayFields names the fields of a capability that hold a day (format date). The steps of one request share its day, so the words that name
// it are not held against the second step.
func dayFields(def CapabilityDef) map[string]bool {
	out := map[string]bool{}
	props, _ := def.InputSchema["properties"].(map[string]any)
	for field, spec := range props {
		if f, _ := spec.(map[string]any)["format"].(string); f == "date" {
			out[field] = true
		}
	}
	return out
}

// timeFields names the fields of a capability that hold a time of day: local-time, and local-date-time with its time part.
func timeFields(def CapabilityDef) map[string]bool {
	out := map[string]bool{}
	props, _ := def.InputSchema["properties"].(map[string]any)
	for field, spec := range props {
		if f, _ := spec.(map[string]any)["format"].(string); f == "local-time" || f == "local-date-time" {
			out[field] = true
		}
	}
	return out
}

const clockMarker = `a\.m\.|p\.m\.|am|pm|o'clock|oclock`

var (
	clockValue  = regexp.MustCompile(`^(\d{2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?$`)
	clockDigit  = regexp.MustCompile(`(\d{1,2})(?:([:.])(\d{2})(?::\d{2})?)?(?:\s*(` + clockMarker + `))?`)
	clockWord   = regexp.MustCompile(`\b(one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve)(?:[\s-]+(twenty[\s-]five|thirty[\s-]five|forty[\s-]five|fifty[\s-]five|fifteen|twenty|thirty|forty|fifty|five|ten))?(?:\s*(` + clockMarker + `))?`)
	clockPhrase = regexp.MustCompile(`\b(?:(noon)|(midnight)|(half past|quarter past|quarter to)\s+(\d{1,2}|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve))\b(?:\s*(a\.m\.|p\.m\.|am|pm))?`)
	afterAt     = regexp.MustCompile(`(?:^|[^a-z])at\s+$`)
)

var hourWords = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12}

var minuteWords = map[string]int{"five": 5, "ten": 10, "fifteen": 15, "twenty": 20, "twenty five": 25, "thirty": 30, "thirty five": 35, "forty": 40, "forty five": 45, "fifty": 50, "fifty five": 55}

// clockMention is a time of day the words write: the hour as written (1 to 12 with a named half of the day, or 0 to 23), the minute, and
// the half of the day ("am" or "pm"), empty when none is named.
type clockMention struct {
	hour, minute int
	half         string
}

// matches says whether the written time is the time of the value. Without a named half of the day, an hour from 1 to 12 is either half
// ("at 8" is 08:00 and 20:00): the owner accepted that ambiguity.
func (m clockMention) matches(hour, minute int) bool {
	if m.minute != minute {
		return false
	}
	switch {
	case m.half == "am":
		return hour == m.hour%12
	case m.half == "pm":
		return hour == m.hour%12+12
	case m.hour >= 13 || m.hour == 0:
		return hour == m.hour
	default:
		return hour%12 == m.hour%12
	}
}

func halfOf(marker string) string {
	switch marker {
	case "am", "a.m.":
		return "am"
	case "pm", "p.m.":
		return "pm"
	}
	return ""
}

// TimeShown says whether the words of the request show the time of day of the value (HH:MM, HH:MM:SS, or a local date-time). Seconds never
// need to be said. A value that is not a time of day is not shown. What makes a number a time is a marker beside it: a colon, am or pm,
// o'clock, "at" before it, or one of the fixed phrases. Any other number (a party of 8, the 5th, 5.12) is no time.
func TimeShown(value, words string) bool {
	hour, minute, ok := clockPart(value)
	if !ok {
		return false
	}
	for _, c := range clockMentions(strings.ReplaceAll(strings.ToLower(words), "’", "'")) {
		if c.matches(hour, minute) {
			return true
		}
	}
	return false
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

// clockMentions lists the times of day the text writes.
func clockMentions(text string) []clockMention {
	var out []clockMention
	letterAt := func(i int) bool { return i < len(text) && unicode.IsLetter(rune(text[i])) }
	digitAt := func(i int) bool { return i < len(text) && text[i] >= '0' && text[i] <= '9' }
	group := func(ix []int, n int) string {
		if ix[2*n] < 0 {
			return ""
		}
		return text[ix[2*n]:ix[2*n+1]]
	}
	for _, ix := range clockDigit.FindAllStringSubmatchIndex(text, -1) {
		start, end := ix[0], ix[1]
		if start > 0 && strings.ContainsRune("0123456789.:", rune(text[start-1])) || digitAt(end) {
			continue
		}
		marker, sep := group(ix, 4), group(ix, 2)
		if marker != "" && letterAt(end) {
			continue // "8 amsterdam": the letters are a word of their own
		}
		if marker == "" && sep != ":" && !afterAt.MatchString(text[:start]) {
			continue
		}
		hour, _ := strconv.Atoi(group(ix, 1))
		minute := 0
		if sep != "" {
			minute, _ = strconv.Atoi(group(ix, 3))
		}
		half := halfOf(marker)
		if minute > 59 || hour > 23 || (half != "" && (hour < 1 || hour > 12)) {
			continue
		}
		out = append(out, clockMention{hour: hour, minute: minute, half: half})
	}
	for _, ix := range clockWord.FindAllStringSubmatchIndex(text, -1) {
		marker := group(ix, 3)
		if letterAt(ix[1]) || (marker == "" && !afterAt.MatchString(text[:ix[0]])) {
			continue
		}
		minute := minuteWords[strings.Join(strings.FieldsFunc(group(ix, 2), func(r rune) bool { return r == ' ' || r == '-' }), " ")]
		out = append(out, clockMention{hour: hourWords[group(ix, 1)], minute: minute, half: halfOf(marker)})
	}
	for _, ix := range clockPhrase.FindAllStringSubmatchIndex(text, -1) {
		switch {
		case group(ix, 1) != "":
			out = append(out, clockMention{hour: 12, half: "pm"})
		case group(ix, 2) != "":
			out = append(out, clockMention{hour: 12, half: "am"})
		default:
			n, err := strconv.Atoi(group(ix, 4))
			if err != nil {
				n = hourWords[group(ix, 4)]
			}
			if n < 1 || n > 12 {
				continue
			}
			c := clockMention{hour: n, half: halfOf(group(ix, 5))}
			switch group(ix, 3) {
			case "half past":
				c.minute = 30
			case "quarter past":
				c.minute = 15
			default:
				c.minute = 45
				if c.hour = n - 1; c.hour == 0 {
					c.hour = 12
				}
			}
			out = append(out, c)
		}
	}
	return out
}

// askableShown says whether the request shows a value the model wrote without a label: a number as shownInRequest finds one, any other
// value by its words.
func askableShown(value any, request string) bool {
	if n, ok := value.(float64); ok {
		return shownInRequest(n, "", request)
	}
	text, _ := value.(string)
	return quoteIsIn(text, request)
}
