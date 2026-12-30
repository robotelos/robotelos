// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// The owner's corrections of what their documents say (ADR 0056 decision 6). The source keeps each one next to the documents, as the
// owner's own note; the documents stay as they are. A correction names the item as it was told (its title, and its document and day
// when they were told) and holds the owner's words: a value counts only when those words write it.

// Correction is one correction as the source keeps it.
type Correction struct {
	ID    string `json:"id"`
	Owner string `json:"owner"`
	// Document, Title and Day name the item as it was told; Document and Day are empty when they were not told.
	Document string `json:"document"`
	Title    string `json:"title"`
	Day      string `json:"day"` // YYYY-MM-DD
	Field    string `json:"field"`
	Value    string `json:"value"` // YYYY-MM-DD for a day, HH:MM for a time
	Words    string `json:"words"`
}

// CorrectedValue is a correction as it is told with the item.
type CorrectedValue struct {
	Field string `json:"field"`
	Value string `json:"value"`
	Words string `json:"words"`
}

// maxWords bounds the owner's words of a correction; maxCorrections the latest corrections of one answer that are looked at.
const (
	maxWords       = 300
	maxCorrections = 200
)

func (c Correction) told() CorrectedValue {
	return CorrectedValue{Field: c.Field, Value: c.Value, Words: clean(c.Words, maxWords)}
}

// Shown says whether the owner's words write the value, and no other value of its kind: "nicht um 15, sondern um 16 Uhr" grounds
// neither. ref is the day the item was told for. A day written without its month (the 15th, am 15.) is that day of ref's month; a weekday
// (on Thursday) is the day of that weekday nearest to ref, three days before it at most or three after. Without ref, only a day written
// with its month counts.
func (c Correction) Shown(ref time.Time) bool {
	switch c.Field {
	case "start", "end":
		return isClock(c.Value) && onlyTime(c.Words, c.Value)
	case "day":
		day, err := time.Parse(time.DateOnly, c.Value)
		if err != nil {
			return false
		}
		alone := bareDays(c.Words)
		if len(writtenDays(c.Words)) > 0 {
			ok, _ := shownDay(c.Words, day, ref)
			return ok && len(alone) == 0
		}
		if ref.IsZero() {
			return false
		}
		named, right := weekdayShown(c.Words, day, ref)
		if len(alone) > 0 { // "Friday, not the 14th" writes two days
			return bareDayShown(alone, day, ref) && (right || !named)
		}
		return right
	}
	return false
}

// onlyTime says whether words write the time of day hhmm and no other: every number that any language reads as a time must be this one, and
// no other number beside it may be an hour.
func onlyTime(words, hhmm string) bool {
	times := writtenTimes(words)
	return len(times) > 0 && !slices.ContainsFunc(times, func(c clockAt) bool { return !slices.Contains(c.times, hhmm) }) && !otherHour(words, times)
}

// besideTime is what may stand between a time and another hour: at most two words ("von 15 bis 17 Uhr", "15 Uhr, sondern 16").
var besideTime = regexp.MustCompile(`^[^\p{L}\d]*(?:\p{L}+[^\p{L}\d]*){0,2}$`)

// otherHour says whether a number beside one of the times may be another hour: "von 15 bis 17 Uhr", "16 statt 15 Uhr". The word before a time
// tells the two apart ("Klasse 9 um 15 Uhr"); a single letter (à) stands in a span of hours too.
func otherHour(words string, times []clockAt) bool {
	t := textOf(words)
	numbers, days := t.numbers(), writtenDays(words)
	within := func(n digits, from, to int) bool { return n.from >= from && n.to <= to }
	for i, n := range numbers {
		if n.to-n.from > 2 || t.value(n) > 24 || t.letter(n.from-1) && !t.unspaced(n.from-1) ||
			slices.ContainsFunc(days, func(d dayNumber) bool { return within(n, d.from, d.to) }) ||
			slices.ContainsFunc(times, func(c clockAt) bool { return within(n, c.from, c.to) }) {
			continue
		}
		if i+1 < len(numbers) && slices.ContainsFunc(times, func(c clockAt) bool { return c.from == numbers[i+1].from }) {
			gap := t.part(n.to, numbers[i+1].from)
			last := strings.Fields(strings.ToLower(gap))
			if besideTime.MatchString(gap) && (len(last) == 0 || utf8.RuneCountInString(last[len(last)-1]) < 2 || !lexiconOf().at[last[len(last)-1]]) {
				return true
			}
		}
		if i > 0 && slices.ContainsFunc(times, func(c clockAt) bool { return c.to == numbers[i-1].to }) {
			from := numbers[i-1].to
			for _, w := range lexiconOf().find(t, t.skip(from, true), true, clockWord, hourWord, amWord, pmWord) {
				from = max(from, w.to)
			}
			gap := t.part(from, n.from)
			if minutes := from > numbers[i-1].to && strings.TrimSpace(gap) == ""; !minutes && besideTime.MatchString(gap) {
				return true
			}
		}
	}
	return false
}

// bareDays are the days of the month that words write alone, without a month: "the 15th", "am 15.", "15日".
func bareDays(words string) []int {
	t, x, days := textOf(words), lexiconOf(), writtenDays(words)
	var out []int
	for _, n := range t.numbers() {
		before, sign := t.rune(n.from-1), daySign.FindString(t.part(n.to, n.to+3))
		switch {
		case n.to-n.from > 2, sign == "", t.digit(n.to + 1),
			slices.Contains([]rune(".:/-"), before) && t.digit(n.from-2), unicode.IsLetter(before) && !t.unspaced(n.from-1),
			len(x.find(t, n.to, true, clockWord, hourWord, amWord, pmWord)) > 0, t.rune(n.to) == '°': // 15時, 3pm
			continue
		}
		if slices.ContainsFunc(days, func(d dayNumber) bool { return n.from >= d.from && n.to <= d.to }) {
			continue
		}
		// After the word before a time, a number with a dot is an hour (um 15.), in the languages that write a day with one.
		if slices.ContainsFunc(x.find(t, t.skip(n.from, false), false, atWord), func(w found) bool { return x.languages[w.lang].DayDot }) {
			continue
		}
		out = append(out, t.value(n))
	}
	return out
}

// bareDayShown says whether days, written alone, are the one day, in the month of ref.
func bareDayShown(days []int, day, ref time.Time) bool {
	return day.Month() == ref.Month() && day.Year() == ref.Year() && len(days) == 1 && days[0] == day.Day()
}

// weekdayShown says whether words name a weekday in any language, and whether one language names only one there and day is the day of that
// weekday nearest to ref.
func weekdayShown(words string, day, ref time.Time) (named, right bool) {
	off := int(day.Sub(ref).Hours() / 24)
	t := plainText(words)
	for _, l := range languages() {
		var days []time.Weekday
		for wd, names := range l.weekdays {
			if slices.ContainsFunc(names, func(n string) bool { return within(n, t) }) {
				days = append(days, time.Weekday(wd))
			}
		}
		named = named || len(days) > 0
		right = right || len(days) == 1 && days[0] == day.Weekday() && off >= -3 && off <= 3
	}
	return named, right
}

// usableCorrections are the owner's own whose words write their value. They are read once, not again for every item.
func usableCorrections(all []Correction, owner string) []Correction {
	var out []Correction
	for _, c := range all {
		ref, _ := time.Parse(time.DateOnly, c.Day)
		if owner != "" && c.Owner == owner && c.Shown(ref) {
			out = append(out, c)
		}
	}
	return out
}

// fixesOf is the owner's corrections of the item it, by field: the latest one for each whose words write its value. A correction names
// the item by its title and the day it was told for, in whichever document it is: a reminder that repeats a letter says the same item,
// and the owner corrected the item, not one copy of it. The document it names is kept as where it was told. The day told for may be one
// an earlier correction gave it: after a move to Friday, "it starts at 9" names the item on Friday. A correction of the day without the
// day it was told for is not used: it would move every item of that title.
//
// usable is all but those whose words do not write their value (usableCorrections).
func fixesOf(usable []Correction, it DocumentItem) map[string]Correction {
	var out map[string]Correction
	title := plainText(clean(it.Title, maxItemTitle))
	toldFor := []string{strings.TrimSpace(it.Day)}
	for _, c := range usable { // oldest first
		switch {
		case plainText(clean(c.Title, maxItemTitle)) != title,
			c.Day != "" && !slices.Contains(toldFor, c.Day),
			c.Day == "" && c.Field == "day":
			continue
		}
		if out == nil {
			out = map[string]Correction{}
		}
		out[c.Field] = c
		if c.Field == "day" {
			toldFor = append(toldFor, c.Value)
		}
	}
	return out
}

// DocumentCorrector keeps the owner's corrections next to their documents. Correct keeps one under its key, once: asked again with the
// same key, it answers the same id and keeps nothing more. Corrected says whether one was kept under the key.
type DocumentCorrector interface {
	Correct(ctx context.Context, c CorrectionRequest) (id string, err error)
	Corrected(ctx context.Context, owner, key string) (id string, found bool, err error)
}

// CorrectionRequest is what a source is asked to keep.
type CorrectionRequest struct {
	Key string `json:"key"`
	Correction
}

// Corrections is the provider of documents.correct over any DocumentCorrector.
type Corrections struct {
	source DocumentCorrector
	zone   *time.Location
}

var _ engine.Provider = (*Corrections)(nil)

// NewCorrections builds the provider. zone is the person's: a time the clocks skip there is not kept.
func NewCorrections(s DocumentCorrector, zone *time.Location) (*Corrections, error) {
	if s == nil || zone == nil {
		return nil, errors.New("research: documents.correct needs a source of documents and a time zone")
	}
	return &Corrections{source: s, zone: zone}, nil
}

// Invoke implements engine.Provider. It keeps the correction only when the person's words write the value: a correction the words do
// not show would be told as kept and never used.
func (p *Corrections) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		Document, Title, Day, Field, Value, Words string
	}
	if err := read(capabilities.DocumentsCorrect, c, &in); err != nil {
		return nil, err
	}
	if c.Principal == "" {
		return nil, refuse(errors.New("research: only the person who shared the documents corrects them"))
	}
	corr := Correction{
		Owner: c.Principal, Document: clean(in.Document, maxItemTitle), Title: clean(in.Title, maxItemTitle), Day: in.Day, Field: in.Field,
		Value: strings.TrimSpace(in.Value), Words: clean(in.Words, maxWords),
	}
	// The same day as at every read: the day the item was told for.
	ref, _ := time.Parse(time.DateOnly, corr.Day)
	if corr.Field == "day" && ref.IsZero() {
		return nil, refuse(errors.New("research: a correction of the day names the day the item was told for"))
	}
	if corr.Title == "" || utf8.RuneCountInString(corr.Words) < 3 || !corr.Shown(ref) {
		return nil, refuse(fmt.Errorf("research: the person's words do not say that the %s is %s", corr.Field, corr.Value))
	}
	if corr.Field != "day" && !ref.IsZero() {
		h, m := atoi(corr.Value[:2]), atoi(corr.Value[3:])
		if at := time.Date(ref.Year(), ref.Month(), ref.Day(), h, m, 0, 0, p.zone); at.Hour() != h || at.Minute() != m {
			return nil, refuse(fmt.Errorf("research: %s does not exist on %s, when the clocks change", corr.Value, corr.Day))
		}
	}
	id, err := p.source.Correct(ctx, CorrectionRequest{Key: c.IdempotencyKey, Correction: corr})
	if err != nil {
		if errors.Is(err, ErrRejected) {
			return nil, refuse(err)
		}
		return nil, fmt.Errorf("research: keep the correction: %w", err)
	}
	return correctionResult(id)
}

// Lookup implements engine.Provider: the source says whether it kept a correction under the call's key.
func (p *Corrections) Lookup(ctx context.Context, c engine.Call) (json.RawMessage, bool, error) {
	id, found, err := p.source.Corrected(ctx, c.Principal, c.IdempotencyKey)
	if err != nil || !found {
		return nil, false, err
	}
	out, err := correctionResult(id)
	return out, err == nil, err
}

func correctionResult(id string) (json.RawMessage, error) {
	if id = clean(id, 80); id == "" {
		return nil, fmt.Errorf("research: %w: the source kept a correction without an id", ErrUnusable)
	}
	return encode(map[string]any{"status": "kept", "correction_id": id})
}
