// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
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

// maxWords bounds the owner's words of a correction; maxCorrections the corrections of one answer that are looked at.
const (
	maxWords       = 300
	maxCorrections = 200
)

func (c Correction) told() CorrectedValue {
	return CorrectedValue{Field: c.Field, Value: c.Value, Words: clean(c.Words, maxWords)}
}

// Shown says whether the owner's words write the value. ref is the day the item was told for, or the date of its document: a day written
// without its month (the 15th, am 15.) or as a weekday (on Thursday) is the one nearest to it within the week before or after, in the
// same month for a day of the month.
func (c Correction) Shown(ref time.Time) bool {
	switch c.Field {
	case "start", "end":
		return isClock(c.Value) && shownTime(c.Words, c.Value)
	case "day":
		day, err := time.Parse(time.DateOnly, c.Value)
		if err != nil {
			return false
		}
		if ok, _ := shownDay(c.Words, day, ref); ok {
			return true
		}
		if ref.IsZero() || day.Sub(ref) > 7*24*time.Hour || ref.Sub(day) > 7*24*time.Hour {
			return false
		}
		return bareDayShown(c.Words, day, ref) || weekdayShown(c.Words, day)
	}
	return false
}

var bareDay = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th|er|\.)(?:\s|$|[,;!?)])`)

// bareDayShown says whether words write the day of the month of day alone ("the 15th", "am 15."), in the month of ref.
func bareDayShown(words string, day, ref time.Time) bool {
	if day.Month() != ref.Month() || day.Year() != ref.Year() {
		return false
	}
	t := evenText(words) + " "
	for _, g := range bareDay.FindAllStringSubmatch(t, -1) {
		if atoi(g[1]) == day.Day() && len(writtenDays(words)) == 0 {
			return true
		}
	}
	return false
}

// weekdays are the names of the days of the week in the languages of the months, Sunday first.
var weekdays = [7][]string{
	{"sunday", "sonntag", "dimanche", "domingo", "domenica", "zondag"},
	{"monday", "montag", "lundi", "lunes", "lunedì", "lunedi", "maandag"},
	{"tuesday", "dienstag", "mardi", "martes", "martedì", "martedi", "dinsdag"},
	{"wednesday", "mittwoch", "mercredi", "miércoles", "miercoles", "mercoledì", "mercoledi", "woensdag"},
	{"thursday", "donnerstag", "jeudi", "jueves", "giovedì", "giovedi", "donderdag"},
	{"friday", "freitag", "vendredi", "viernes", "venerdì", "venerdi", "vrijdag"},
	{"saturday", "samstag", "sonnabend", "samedi", "sábado", "sabado", "sabato", "zaterdag"},
}

// weekdayShown says whether words name the weekday of day, and no other weekday.
func weekdayShown(words string, day time.Time) bool {
	t := plainText(words)
	found := false
	for wd, names := range weekdays {
		for _, n := range names {
			if within(n, t) {
				if time.Weekday(wd) != day.Weekday() {
					return false
				}
				found = true
			}
		}
	}
	return found
}

// fixesOf is the owner's corrections of the item it of document d, by field: the latest one for each whose words write its value. A
// correction names the item by its title, and by its document and day when it names them.
func fixesOf(all []Correction, owner string, d Document, it DocumentItem, documentDate time.Time) map[string]Correction {
	var out map[string]Correction
	title, docTitle := plainText(clean(it.Title, maxItemTitle)), plainText(clean(d.Title, maxItemTitle))
	day := strings.TrimSpace(it.Day)
	for _, c := range all {
		switch {
		case owner == "" || c.Owner != owner,
			plainText(clean(c.Title, maxItemTitle)) != title,
			c.Document != "" && plainText(clean(c.Document, maxItemTitle)) != docTitle,
			c.Day != "" && c.Day != day:
			continue
		}
		ref := documentDate
		if told, err := time.Parse(time.DateOnly, c.Day); err == nil {
			ref = told
		}
		if !c.Shown(ref) {
			continue
		}
		if out == nil {
			out = map[string]Correction{}
		}
		out[c.Field] = c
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
	now    func() time.Time
}

var _ engine.Provider = (*Corrections)(nil)

// NewCorrections builds the provider. zone is the person's; now may be nil.
func NewCorrections(s DocumentCorrector, zone *time.Location, now func() time.Time) (*Corrections, error) {
	if s == nil || zone == nil {
		return nil, errors.New("research: documents.correct needs a source of documents and a time zone")
	}
	if now == nil {
		now = time.Now
	}
	return &Corrections{source: s, zone: zone, now: now}, nil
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
	if c.Subject == "" {
		return nil, refuse(errors.New("research: only the person who shared the documents corrects them"))
	}
	corr := Correction{
		Owner: c.Subject, Document: clean(in.Document, maxItemTitle), Title: clean(in.Title, maxItemTitle), Day: in.Day, Field: in.Field,
		Value: strings.TrimSpace(in.Value), Words: clean(in.Words, maxWords),
	}
	ref := p.now().In(p.zone)
	ref = time.Date(ref.Year(), ref.Month(), ref.Day(), 0, 0, 0, 0, time.UTC)
	if told, err := time.Parse(time.DateOnly, corr.Day); err == nil {
		ref = told
	}
	if corr.Title == "" || utf8.RuneCountInString(corr.Words) < 3 || !corr.Shown(ref) {
		return nil, refuse(fmt.Errorf("research: the person's words do not say that the %s is %s", corr.Field, corr.Value))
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
	id, found, err := p.source.Corrected(ctx, c.Subject, c.IdempotencyKey)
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
