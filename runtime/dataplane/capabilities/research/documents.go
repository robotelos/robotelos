// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// DocumentSource reads the documents an owner shared with the assistant (robotelos/robotelos#785, ADR 0056): letters, schedules,
// notices, with the dated items a document model read from them. The source keeps the owner's allow-list of folders, which no model
// changes, and never writes, sends or shares a document. What it answers is untrusted: ReadDates keeps only what the text shows.
type DocumentSource interface {
	Documents(ctx context.Context, q DocumentQuery) (Shared, error)
}

// Shared is what a source of documents answers: the documents, and the corrections their owner made (documents.correct), oldest first.
type Shared struct {
	Documents   []Document   `json:"documents"`
	Corrections []Correction `json:"corrections"`
}

// DocumentQuery is what a source of documents is asked.
type DocumentQuery struct {
	// Owner is the principal the run acts for (engine.Call.Subject), whose shared folders are read; empty when no principal started it.
	Owner string `json:"owner"`
	From  string `json:"from"` // YYYY-MM-DD
	To    string `json:"to"`   // YYYY-MM-DD
	// Words narrow what the documents are about ("school"); the source decides how.
	Words []string `json:"words,omitempty"`
}

// Document is one shared document as the source states it.
type Document struct {
	// ID tells the documents of the source apart; it is not told.
	ID    string `json:"id"`
	Title string `json:"title"`
	// Owner is the principal who shared it, and Private says that the owner keeps it to themselves: its items go to a run of the owner
	// only (ADR 0056 decision 2).
	Owner   string `json:"owner"`
	Private bool   `json:"private"`
	// Date is the date of the document, or the day it came in when it states none, YYYY-MM-DD; a day written without a year is read
	// after it.
	Date  string         `json:"date"`
	Pages []DocumentPage `json:"pages"`
	Items []DocumentItem `json:"items"`
}

// DocumentPage is the text of one page.
type DocumentPage struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
}

// DocumentItem is one dated item as the document model read it: what, of which kind, on which day, at what time, for whom, what to bring,
// and the words of the page it was read from. Quote is the words of this one item, copied from the page: they name it with a word of its
// Title and write its day and no other, and its time, the person it concerns and what to bring when those are given. Anything else is
// left out or unconfirmed (ReadDates).
type DocumentItem struct {
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	Day      string   `json:"day"`   // YYYY-MM-DD
	Start    string   `json:"start"` // HH:MM, empty when none is stated
	End      string   `json:"end"`   // HH:MM
	Concerns string   `json:"concerns"`
	Bring    []string `json:"bring"`
	Page     int      `json:"page"`
	Quote    string   `json:"quote"`
}

// The kinds of a dated item.
const (
	KindEvent    = "event"    // something that happens at a place and time (a trip, a match, a parents' evening)
	KindDeadline = "deadline" // something is due by then (a form, a payment)
	KindHoliday  = "holiday"  // a day off (no school, no training)
	KindBring    = "bring"    // something to bring on the day
)

var itemKinds = []string{KindEvent, KindDeadline, KindHoliday, KindBring}

// Why an item was left out.
const (
	QuoteNotShown = "QUOTE_NOT_IN_DOCUMENT" // the words it was read from are not on its page
	TitleNotShown = "TITLE_NOT_IN_QUOTE"    // those words do not name what it is
	DayNotShown   = "DAY_NOT_IN_QUOTE"      // they do not write its day, or write another day as well
	YearUnknown   = "YEAR_UNKNOWN"          // they write the day without a year, and the document has no date
	NotAnItem     = "NOT_AN_ITEM"           // it has no title or no kind this capability knows
	Unreadable    = "DOCUMENT_UNREADABLE"   // the source answered a document that could not be read
)

// The bounds of what is read and told.
const (
	maxDocuments  = 200
	maxItemsRead  = 400 // items of all documents that are looked at
	maxItemsTold  = 40
	maxQuote      = 400
	minQuote      = 8
	maxItemTitle  = 120
	maxBring      = 8
	maxBringThing = 60
)

// DatedItem is an item that the document shows: its day is written in its quote and its quote on its page.
type DatedItem struct {
	Title string `json:"title"`
	Kind  string `json:"kind"`
	Day   string `json:"day"`
	// Start and End are the times of day the quote writes; StartsAt and EndsAt are the same in the person's zone, for an event only,
	// which takes up time (ADR 0056 decision 4). An event without an end ends when it starts.
	Start    string   `json:"start,omitempty"`
	End      string   `json:"end,omitempty"`
	StartsAt string   `json:"starts_at,omitempty"`
	EndsAt   string   `json:"ends_at,omitempty"`
	Concerns string   `json:"concerns,omitempty"`
	Bring    []string `json:"bring,omitempty"`
	Document string   `json:"document"`
	Page     int      `json:"page"`
	Quote    string   `json:"quote"`
	// Unconfirmed names what the model stated and the document does not show (start, end, concerns, bring): it was left out.
	Unconfirmed []string `json:"unconfirmed,omitempty"`
	// Corrected names what the owner corrected, with their words: it stands in place of what the document says.
	Corrected []CorrectedValue `json:"corrected,omitempty"`
	// Private says that the item comes from a document its owner keeps to themselves.
	Private bool `json:"private,omitempty"`
}

// ItemLeftOut is an item that the document does not show, with the reason. Its title is not told: nothing checked it.
type ItemLeftOut struct {
	Document string `json:"document"`
	Reason   string `json:"reason"`
	// Private says that the document is the owner's private one: where the owner does not read alone, not even its title is told.
	Private bool `json:"-"`
}

// DatesRequest is what dated items are read for.
type DatesRequest struct {
	From, To time.Time // days, midnight UTC
	Owner    string
}

// Dates is what ReadDates found.
type Dates struct {
	Items   []DatedItem
	LeftOut []ItemLeftOut
}

// ReadDates keeps the items of docs that the documents show (ADR 0056 decision 3). It is a pure function of its arguments and trusts no
// statement of the model: an item is kept when its quote is on its page, names what it is and writes its day and no other (in the year
// after the document's date when it writes none); a time, the person it concerns and each thing to bring are kept only when the quote
// shows them, and what is not shown is named under Unconfirmed. Items outside the days asked for are not told; one item stated twice (in
// a letter and its reminder) is told once. A private document of somebody else is skipped without a trace: its owner alone may learn even
// that it exists.
//
// The owner's own corrections stand in place of what a document says, when the owner's words write the value (Correction.Shown): a day
// the letter did not give, or another day or time. A correction by anyone else is not used.
func ReadDates(docs []Document, corrections []Correction, req DatesRequest, zone *time.Location) Dates {
	var out Dates
	seen := map[string]int{} // the index of an item in out.Items
	read := 0
	corrections = usableCorrections(corrections, req.Owner)
	for _, d := range docs[:min(len(docs), maxDocuments)] {
		if d.Private && (req.Owner == "" || d.Owner != req.Owner) {
			continue
		}
		title := clean(d.Title, maxItemTitle)
		if len(d.Pages) == 0 && len(d.Items) == 0 {
			out.LeftOut = append(out.LeftOut, ItemLeftOut{Document: title, Reason: Unreadable, Private: d.Private})
			continue
		}
		pages := map[int]string{} // each page as plain text, once
		for _, p := range d.Pages {
			if _, ok := pages[p.Number]; !ok {
				pages[p.Number] = plainText(p.Text)
			}
		}
		date, _ := time.Parse(time.DateOnly, strings.TrimSpace(d.Date))
		for _, it := range d.Items {
			if read == maxItemsRead {
				break
			}
			read++
			fixes := fixesOf(corrections, it)
			_, newDay := fixes["day"]
			if day, err := time.Parse(time.DateOnly, strings.TrimSpace(it.Day)); err == nil && !newDay && (day.Before(req.From) || day.After(req.To)) {
				continue // not asked for, whether the document shows it or not
			}
			item, why := shown(it, pages, date, zone, fixes)
			if why != "" {
				out.LeftOut = append(out.LeftOut, ItemLeftOut{Document: title, Reason: why, Private: d.Private})
				continue
			}
			if day, _ := time.Parse(time.DateOnly, item.Day); day.Before(req.From) || day.After(req.To) {
				continue // corrected to a day that was not asked for
			}
			item.Document, item.Private = title, d.Private
			k := item.Kind + "\x00" + item.Day + "\x00" + item.Start + "\x00" + plainText(item.Title)
			if at, ok := seen[k]; ok {
				out.Items[at].Private = out.Items[at].Private || item.Private // told where the stricter copy may be told
				continue
			}
			seen[k] = len(out.Items)
			out.Items = append(out.Items, item)
		}
	}
	// A copy that shows no time adds nothing to one of the same item that shows its time.
	out.Items = slices.DeleteFunc(out.Items, func(it DatedItem) bool {
		return it.Start == "" && slices.ContainsFunc(out.Items, func(o DatedItem) bool {
			return o.Start != "" && o.Kind == it.Kind && o.Day == it.Day && plainText(o.Title) == plainText(it.Title)
		})
	})
	slices.SortStableFunc(out.Items, func(a, b DatedItem) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.Start, b.Start), cmp.Compare(a.Title, b.Title))
	})
	return out
}

// shown is the item as its document shows it, or why it does not. pages are the plain texts of the document's pages by number.
// fixes are the owner's corrections of the item, by field.
func shown(it DocumentItem, pages map[int]string, date time.Time, zone *time.Location, fixes map[string]Correction) (DatedItem, string) {
	kind := strings.ToLower(strings.TrimSpace(it.Kind))
	item := DatedItem{Title: clean(it.Title, maxItemTitle), Kind: kind, Page: it.Page}
	if item.Title == "" || !slices.Contains(itemKinds, kind) {
		return item, NotAnItem
	}
	quote := clean(it.Quote, maxQuote+1)
	plain := plainText(quote)
	page, ok := pages[it.Page]
	if n := utf8.RuneCountInString(quote); n < minQuote || n > maxQuote || !ok || !within(plain, page) {
		return item, QuoteNotShown
	}
	item.Quote = quote
	if !titleShown(item.Title, plain) {
		return item, TitleNotShown
	}
	day, err := time.Parse(time.DateOnly, strings.TrimSpace(it.Day))
	if fix, ok := fixes["day"]; ok {
		day, err = time.Parse(time.DateOnly, fix.Value)
		item.Corrected = append(item.Corrected, fix.told())
	} else {
		if err != nil {
			return item, DayNotShown
		}
		switch ok, yearless := shownDay(quote, day, date); {
		case ok:
		case yearless:
			return item, YearUnknown
		default:
			return item, DayNotShown
		}
	}
	if err != nil {
		return item, DayNotShown
	}
	item.Day = day.Format(time.DateOnly)
	confirm := func(field, value string, ok bool) string {
		if value == "" {
			return ""
		}
		if !ok {
			item.Unconfirmed = append(item.Unconfirmed, field)
			return ""
		}
		return value
	}
	start, end := strings.TrimSpace(it.Start), strings.TrimSpace(it.End)
	startShown, endShown := isClock(start) && shownTime(quote, start), isClock(end) && shownTime(quote, end)
	fixStart, fixedStart := fixes["start"]
	if fixedStart {
		start, startShown = fixStart.Value, true
	}
	item.Start = confirm("start", start, startShown)
	// An end the owner gave before the start is not used: the item keeps what its document shows.
	fixEnd, fixedEnd := fixes["end"]
	if fixedEnd = fixedEnd && item.Start != "" && fixEnd.Value > item.Start; fixedEnd {
		end, endShown = fixEnd.Value, true
	}
	item.End = confirm("end", end, item.Start != "" && end > item.Start && endShown)
	// A correction is told only where the item carries its value: an end before the start is not.
	if fixedStart {
		item.Corrected = append(item.Corrected, fixStart.told())
	}
	if fixedEnd {
		item.Corrected = append(item.Corrected, fixEnd.told())
	}
	concerns := clean(it.Concerns, maxItemTitle)
	item.Concerns = confirm("concerns", concerns, within(plainText(concerns), plain))
	unshown := false
	for _, thing := range it.Bring {
		thing = clean(thing, maxBringThing)
		switch {
		case thing == "":
		case !within(plainText(thing), plain):
			unshown = true
		case len(item.Bring) < maxBring && !slices.Contains(item.Bring, thing):
			item.Bring = append(item.Bring, thing)
		}
	}
	if unshown {
		item.Unconfirmed = append(item.Unconfirmed, "bring")
	}
	if kind == KindEvent && item.Start != "" {
		at := func(hhmm string) string { // the time on the clock of that day, also on a day the clocks change
			c, _ := clock(hhmm)
			return time.Date(day.Year(), day.Month(), day.Day(), int(c/time.Hour), int(c%time.Hour/time.Minute), 0, 0, zone).Format(time.RFC3339)
		}
		item.StartsAt, item.EndsAt = at(item.Start), at(item.Start) // a point in time, without an end
		if item.End != "" {
			item.EndsAt = at(item.End)
		}
	}
	return item, ""
}

func isClock(s string) bool {
	_, ok := clock(s)
	return ok && len(s) == len("15:04")
}

// Documents is the provider of documents.dates over any DocumentSource.
type Documents struct {
	source   DocumentSource
	calls    *caller
	zone     *time.Location
	audience capabilities.Audience
}

// WithAudience lets the provider tell the owner's private items where the owner reads alone (ADR 0056 decision 7). Without it, and
// wherever others read along or a round tells whoever is there, a private item is only counted.
func (p *Documents) WithAudience(a capabilities.Audience) *Documents {
	p.audience = a
	return p
}

var _ engine.Provider = (*Documents)(nil)

// NewDocuments builds the provider. zone is the person's, in which the times of the documents are.
func NewDocuments(s DocumentSource, zone *time.Location, cfg Config) (*Documents, error) {
	if s == nil || zone == nil {
		return nil, errors.New("research: documents.dates needs a source of documents and a time zone")
	}
	c, err := newCaller(cfg)
	if err != nil {
		return nil, err
	}
	return &Documents{source: s, calls: c, zone: zone}, nil
}

// Invoke implements engine.Provider.
func (p *Documents) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	var in struct {
		From  string   `json:"from"`
		To    string   `json:"to"`
		Words []string `json:"words"`
	}
	if err := read(capabilities.DocumentsDates, c, &in); err != nil {
		return nil, err
	}
	from, errFrom := time.Parse(time.DateOnly, in.From)
	to, errTo := time.Parse(time.DateOnly, in.To)
	switch {
	case errFrom != nil || errTo != nil:
		return nil, refuse(errors.New("research: the days of the documents cannot be read"))
	case to.Before(from) || to.Sub(from) > capabilities.MaxDocumentDays*24*time.Hour:
		return nil, refuse(errors.New("research: the last day must come after the first, within 62 days"))
	case slices.ContainsFunc(in.Words, identifies):
		return nil, refuse(errIdentifier)
	case c.Subject == "":
		// The owner's choice of folders is the only basis for reading them (ADR 0056 decision 2): a run that no person started reads none.
		return nil, refuse(errors.New("research: documents are read only for the person who shared them"))
	}
	today := p.calls.cfg.Now().In(p.zone)
	if lo, hi := time.Date(today.Year()-1, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC), time.Date(today.Year()+2, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC); from.Before(lo) || to.After(hi) {
		return nil, refuse(errors.New("research: documents are read for days from a year back to two years ahead"))
	}
	q := DocumentQuery{Owner: c.Subject, From: in.From, To: in.To}
	for _, w := range in.Words {
		if w = strings.TrimSpace(w); w != "" {
			q.Words = append(q.Words, w)
		}
	}
	var got Shared
	if err := p.calls.do(ctx, c, func(ctx context.Context) (err error) {
		got, err = p.source.Documents(ctx, q)
		return err
	}); err != nil {
		return nil, err
	}
	found := ReadDates(got.Documents, got.Corrections[max(0, len(got.Corrections)-maxCorrections):], DatesRequest{From: from, To: to, Owner: c.Subject}, p.zone)
	alone := false
	if p.audience != nil && (slices.ContainsFunc(found.Items, func(it DatedItem) bool { return it.Private }) ||
		slices.ContainsFunc(found.LeftOut, func(l ItemLeftOut) bool { return l.Private })) {
		var err error
		if alone, err = p.audience(ctx, c); err != nil {
			return nil, fmt.Errorf("research: who reads along: %w", err)
		}
	}
	hidden := 0
	if !alone {
		found.Items = slices.DeleteFunc(found.Items, func(it DatedItem) bool {
			if it.Private {
				hidden++
			}
			return it.Private
		})
		// What was left out of a private document is not told either, nor counted by its reason: only as private.
		found.LeftOut = slices.DeleteFunc(found.LeftOut, func(l ItemLeftOut) bool {
			if l.Private {
				hidden++
			}
			return l.Private
		})
	}
	out := datesResult(found, q, p.calls.cfg.Now().UTC(), p.calls.cfg.Source)
	if hidden > 0 {
		out["private_count"] = hidden
	}
	return encode(out)
}

// Lookup implements engine.Provider: a read has no effect, so there is no evidence of an earlier one; the engine asks again.
func (p *Documents) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// datesResult is what the read says to the plan and to the person. timed holds the events with a time of day, which the engine compares
// with the other times of the goal.
func datesResult(d Dates, q DocumentQuery, now time.Time, source string) map[string]any {
	reasons := map[string]int{}
	for _, l := range d.LeftOut {
		reasons[l.Reason]++
	}
	timed := []DatedItem{}
	for _, it := range d.Items {
		if it.StartsAt != "" {
			timed = append(timed, it)
		}
	}
	return map[string]any{
		"items": append([]DatedItem{}, d.Items[:min(len(d.Items), maxItemsTold)]...), "count": len(d.Items),
		"timed":    timed[:min(len(timed), maxItemsTold)],
		"left_out": append([]ItemLeftOut{}, d.LeftOut[:min(len(d.LeftOut), maxLeftOut)]...), "left_out_count": reasons,
		"basis":        map[string]any{"from": q.From, "to": q.To, "words": append([]string{}, q.Words...)},
		"retrieved_at": now.Format(time.RFC3339), "source": source,
	}
}
