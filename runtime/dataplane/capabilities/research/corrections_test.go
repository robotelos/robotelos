// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

func fix(title, day, field, value, words string) Correction {
	return Correction{ID: "c-" + value, Owner: "p_1", Title: title, Day: day, Field: field, Value: value, Words: words}
}

func TestTheOwnersCorrectionStandsInPlaceOfWhatTheLetterSays(t *testing.T) {
	letter := schoolLetter()
	evening := Document{
		ID: "doc-4", Title: "Elternabend", Owner: "p_1", Date: "2027-01-05",
		Pages: []DocumentPage{{Number: 1, Text: "Der nächste Elternabend findet bald statt; den Tag geben wir noch bekannt."}},
		Items: []DocumentItem{{Kind: "event", Title: "Elternabend", Day: "2027-01-12", Start: "19:00", Page: 1, Quote: "Der nächste Elternabend findet bald statt"}},
	}
	corrections := []Correction{
		fix("Ausflug in den Zoo", "2027-01-14", "day", "2027-01-15", "Der Ausflug ist erst am Freitag."),
		fix("Ausflug in den Zoo", "2027-01-14", "start", "09:00", "Treffpunkt ist erst um 9 Uhr."),
		fix("Elternabend", "2027-01-12", "day", "2027-01-19", "Der Elternabend ist am 19. Januar."),
		fix("Elternabend", "", "start", "19:30", "Elternabend um 19:30"),
		// Not used: somebody else's, words that do not write the value, another document, another day, another item.
		{Owner: "p_2", Title: "Pädagogischer Tag", Field: "day", Value: "2027-01-21", Words: "Pädagogischer Tag ist am 21.1."},
		fix("Pädagogischer Tag", "", "day", "2027-01-23", "Der pädagogische Tag ist verschoben."),
		{Owner: "p_1", Document: "Vereinsplan", Title: "Pädagogischer Tag", Field: "day", Value: "2027-01-23", Words: "am 23.1."},
		fix("Abschnitt zurückgeben", "2027-01-07", "day", "2027-01-11", "Abgabe erst am 11.1."),
		fix("Sommerfest", "", "day", "2027-01-20", "Sommerfest am 20.1."),
	}
	// A day written in full, but not the day the item was told for: it would move every item of that title.
	corrections = append(corrections, fix("Pädagogischer Tag", "", "day", "2027-01-12", "Der pädagogische Tag ist am 12.01.2027."))
	got := ReadDates([]Document{letter, evening}, corrections, january(), berlin)
	want := []string{
		"2027-01-08 - Abschnitt zurückgeben [] unconfirmed=",
		"2027-01-15 09:00-15:30 Ausflug in den Zoo [Regenjacke,Brotdose] unconfirmed=concerns,bring",
		"2027-01-19 19:30- Elternabend [] unconfirmed=",
		"2027-01-22 11:30- Pädagogischer Tag [] unconfirmed=end",
	}
	if g := said(got.Items); !slices.Equal(g, want) {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
	trip := got.Items[1]
	if trip.StartsAt != "2027-01-15T09:00:00+01:00" || trip.EndsAt != "2027-01-15T15:30:00+01:00" || !strings.Contains(trip.Quote, "14.01.") {
		t.Errorf("trip %+v: the corrected day and time, the letter's words", trip)
	}
	if len(trip.Corrected) != 2 || trip.Corrected[0].Field != "day" || trip.Corrected[0].Words != "Der Ausflug ist erst am Freitag." || trip.Corrected[1].Value != "09:00" {
		t.Errorf("corrected %+v", trip.Corrected)
	}
	// The latest correction of a field wins; one that moves an item out of the days asked for takes it out of them.
	later := append(slices.Clone(corrections), fix("Ausflug in den Zoo", "2027-01-14", "day", "2027-01-13", "Nein, der Ausflug ist am Mittwoch."))
	if got := ReadDates([]Document{letter}, later, january(), berlin); got.Items[1].Day != "2027-01-13" {
		t.Errorf("the latest correction: %+v", got.Items[1])
	}
	week := january()
	week.From, week.To = time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 14, 0, 0, 0, 0, time.UTC)
	if got := ReadDates([]Document{letter}, corrections, week, berlin); len(got.Items) != 0 {
		t.Errorf("moved out of the days asked for: %+v", got)
	}
	// Another owner's run does not use the owner's correction.
	req := january()
	req.Owner = "p_2"
	letter.Owner = "p_2"
	if got := ReadDates([]Document{letter}, corrections, req, berlin); got.Items[1].Day != "2027-01-14" || len(got.Items[1].Corrected) != 0 {
		t.Errorf("somebody else's correction was used: %+v", got.Items[1])
	}
}

func TestACorrectionCountsOnlyWhereTheOwnersWordsWriteIt(t *testing.T) {
	thu := time.Date(2027, 1, 14, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		field, value, words string
		ref                 time.Time
		shown               bool
	}{
		{"day", "2027-01-15", "am Freitag", thu, true},
		{"day", "2027-01-15", "on Friday, not Thursday", thu, false},
		{"day", "2027-01-15", "the 15th", thu, true},
		{"day", "2027-01-15", "am 15.", thu, true},
		{"day", "2027-01-15", "am 15. Januar", thu, true},
		{"day", "2027-01-16", "am 15.", thu, false},
		{"day", "2027-02-01", "the 1st", time.Date(2027, 1, 30, 0, 0, 0, 0, time.UTC), false},
		{"day", "2027-02-01", "on 1 February", time.Date(2027, 1, 30, 0, 0, 0, 0, time.UTC), true},
		{"day", "2027-01-29", "on Friday", thu, false},
		{"day", "2027-01-15", "am Freitag", time.Time{}, false},
		{"day", "2027-01-15", "um 15 Uhr", thu, false},
		{"day", "15.01.2027", "am 15.01.2027", thu, false},
		{"start", "09:00", "erst um 9 Uhr", thu, true},
		{"start", "09:00", "erst um 9", thu, true}, // the words and the digit say it (robotelos/robotelos#129)
		{"start", "09:00", "nur 9", thu, false},
		{"end", "17:30", "bis 17:30", thu, true},
		{"end", "5:30", "bis 5:30", thu, false},
		{"concerns", "Mia", "für Mia", thu, false},
		// Only the nearest day of a weekday, and never against a day the words write.
		{"day", "2027-01-07", "am Donnerstag", time.Date(2027, 1, 13, 0, 0, 0, 0, time.UTC), false},
		{"day", "2027-01-14", "am Donnerstag", time.Date(2027, 1, 13, 0, 0, 0, 0, time.UTC), true},
		{"day", "2027-01-21", "am Donnerstag", thu, false},
		{"day", "2027-01-11", "am Montag", thu, true},
		{"day", "2027-01-18", "am Montag", thu, false},
		{"day", "2027-01-17", "am Sonntag", thu, true},
		{"day", "2027-01-14", "Donnerstag, den 21. Januar", time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC), false},
		{"day", "2027-01-15", "Freitag oder Samstag", thu, false},
		{"day", "2027-01-16", "am Freitag", thu, false},
		// Words with two values ground neither.
		{"start", "15:00", "nicht um 15 Uhr, sondern um 16 Uhr", thu, false},
		{"start", "16:00", "nicht um 15 Uhr, sondern um 16 Uhr", thu, false},
		{"start", "17:00", "von 15 bis 17 Uhr", thu, false},
		{"end", "17:00", "from 3 to 5 pm", thu, false},
		{"start", "16:00", "um 16 Uhr, nicht früher", thu, true},
		{"day", "2027-01-15", "nicht am 14., sondern am 15.", thu, false},
		{"day", "2027-01-15", "nicht um 14, sondern um 15.", thu, false},
		{"day", "2027-01-15", "the 15th, not the 14th", thu, false},
	} {
		if got := (Correction{Field: c.field, Value: c.value, Words: c.words}).Shown(c.ref); got != c.shown {
			t.Errorf("%s %s in %q: %v, want %v", c.field, c.value, c.words, got, c.shown)
		}
	}
}

type corrector struct {
	kept  map[string]Correction
	asked []CorrectionRequest
	err   error
}

func (c *corrector) Correct(_ context.Context, r CorrectionRequest) (string, error) {
	c.asked = append(c.asked, r)
	if c.err != nil {
		return "", c.err
	}
	if c.kept == nil {
		c.kept = map[string]Correction{}
	}
	if _, ok := c.kept[r.Key]; !ok {
		c.kept[r.Key] = r.Correction
	}
	return "corr-" + r.Key, nil
}

func (c *corrector) Corrected(_ context.Context, owner, key string) (string, bool, error) {
	if k, ok := c.kept[key]; ok && k.Owner == owner {
		return "corr-" + key, true, nil
	}
	return "", false, nil
}

func TestACorrectionIsKeptForTheOwnerOnceAndOnlyWithTheirWords(t *testing.T) {
	src := &corrector{}
	p, err := NewCorrections(src, berlin)
	if err != nil {
		t.Fatal(err)
	}
	in := `{"document":"Elternbrief Klasse 3b","title":"Ausflug in den Zoo","day":"2027-01-14","field":"day","value":"2027-01-15","words":"Der Ausflug ist am Freitag"}`
	raw, err := p.Invoke(context.Background(), call(capabilities.DocumentsCorrect, in, 1))
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if out["status"] != "kept" || out["correction_id"] != "corr-k" {
		t.Errorf("result %s", raw)
	}
	declared(t, capabilities.DocumentsCorrect, raw)
	if k := src.asked[0]; k.Key != "k" || k.Owner != "p_1" || k.Title != "Ausflug in den Zoo" || k.Day != "2027-01-14" || k.Value != "2027-01-15" {
		t.Errorf("asked %+v", k)
	}
	if got, found, err := p.Lookup(context.Background(), call(capabilities.DocumentsCorrect, in, 2)); err != nil || !found || !strings.Contains(string(got), "corr-k") {
		t.Errorf("lookup %s %v %v", got, found, err)
	}
	other := call(capabilities.DocumentsCorrect, in, 1)
	other.Subject = "p_2"
	if _, found, _ := p.Lookup(context.Background(), other); found {
		t.Error("somebody else found the owner's correction")
	}
	for name, in := range map[string]string{
		"words that do not say it":              `{"title":"Ausflug","day":"2027-01-14","field":"day","value":"2027-01-15","words":"Das stimmt nicht"}`,
		"a weekday without a day":               `{"title":"Ausflug","field":"day","value":"2027-01-15","words":"am Freitag"}`,
		"a field of no kind":                    `{"title":"Ausflug","field":"place","value":"Zoo Berlin","words":"im Zoo Berlin"}`,
		"a time that is no time":                `{"title":"Ausflug","field":"start","value":"9 Uhr!","words":"um 9 Uhr"}`,
		"no words":                              `{"title":"Ausflug","field":"start","value":"09:00"}`,
		"a day without the day it was told for": `{"title":"Ausflug","field":"day","value":"2027-01-15","words":"am 15.01.2027"}`,
	} {
		if _, err := p.Invoke(context.Background(), call(capabilities.DocumentsCorrect, in, 1)); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	nobody := call(capabilities.DocumentsCorrect, in, 1)
	nobody.Subject = ""
	if _, err := p.Invoke(context.Background(), nobody); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("a run no person started: %v", err)
	}
	src.err = ErrRejected
	if _, err := p.Invoke(context.Background(), call(capabilities.DocumentsCorrect, in, 1)); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("a source that says no: %v", err)
	}
	src.err = errors.New("connection reset")
	if _, err := p.Invoke(context.Background(), call(capabilities.DocumentsCorrect, in, 1)); err == nil || errors.Is(err, engine.ErrRefused) {
		t.Errorf("a source that did not answer is no refusal: the engine looks it up: %v", err)
	}
	if _, err := NewCorrections(nil, berlin); err == nil {
		t.Error("no source")
	}
}

func TestALaterCorrectionNamesTheItemOnTheDayItWasMovedTo(t *testing.T) {
	letter := schoolLetter()
	corrections := []Correction{
		fix("Ausflug in den Zoo", "2027-01-14", "day", "2027-01-15", "Der Ausflug ist erst am Freitag."),
		fix("Ausflug in den Zoo", "2027-01-15", "start", "09:00", "Am Freitag geht es um 9 Uhr los."),
		fix("Ausflug in den Zoo", "2027-01-15", "day", "2027-01-18", "Nein, am Montag."),
		fix("Ausflug in den Zoo", "2027-01-18", "end", "07:00", "zurück um 7 Uhr"), // before the start: not carried, not told
	}
	week := january()
	week.To = time.Date(2027, 1, 22, 0, 0, 0, 0, time.UTC)
	got := ReadDates([]Document{letter}, corrections, week, berlin)
	var trip DatedItem
	for _, it := range got.Items {
		if it.Title == "Ausflug in den Zoo" {
			trip = it
		}
	}
	if trip.Day != "2027-01-18" || trip.Start != "09:00" || trip.End != "15:30" {
		t.Errorf("trip %+v: moved twice, started at 9, the letter's end", trip)
	}
	var told []string
	for _, c := range trip.Corrected {
		told = append(told, c.Field+":"+c.Value)
	}
	if strings.Join(told, " ") != "day:2027-01-18 start:09:00" {
		t.Errorf("corrected %v: only what the item carries", told)
	}
}

func TestACorrectionCoversEveryCopyOfTheItem(t *testing.T) {
	letter := schoolLetter()
	reminder := letter
	reminder.ID, reminder.Title = "doc-9", "Erinnerung"
	corrections := []Correction{{Owner: "p_1", Document: "Erinnerung", Title: "Ausflug in den Zoo", Day: "2027-01-14", Field: "start", Value: "09:00", Words: "um 9 Uhr"}}
	got := ReadDates([]Document{letter, reminder}, corrections, january(), berlin)
	var trips []string
	for _, it := range got.Items {
		if it.Title == "Ausflug in den Zoo" {
			trips = append(trips, it.Day+" "+it.Start+" "+strconv.Itoa(len(it.Corrected)))
		}
	}
	if strings.Join(trips, ", ") != "2027-01-14 09:00 1" {
		t.Errorf("trips %v: one item, corrected", trips)
	}
}

func TestTheLatestCorrectionsAreRead(t *testing.T) {
	all := make([]Correction, 0, maxCorrections+50)
	for i := range maxCorrections + 49 {
		all = append(all, fix("Nichts "+strconv.Itoa(i), "2027-01-14", "start", "10:00", "um 10 Uhr"))
	}
	all = append(all, fix("Ausflug in den Zoo", "2027-01-14", "start", "09:00", "um 9 Uhr"))
	p, err := NewDocuments(documentsFunc(func(context.Context, DocumentQuery) (Shared, error) {
		return Shared{Documents: []Document{schoolLetter()}, Corrections: all}, nil
	}), berlin, config(&fakeBudget{}))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := p.Invoke(context.Background(), call(capabilities.DocumentsDates, `{"from":"2027-01-11","to":"2027-01-17"}`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"start":"09:00"`) {
		t.Errorf("the newest correction was not read: %s", raw)
	}
}

func TestATimeTheClocksSkipIsNotKept(t *testing.T) {
	p, _ := NewCorrections(&corrector{}, berlin)
	in := `{"title":"Nachtwanderung","day":"2027-03-28","field":"start","value":"02:30","words":"um 02:30 Uhr"}`
	if _, err := p.Invoke(context.Background(), call(capabilities.DocumentsCorrect, in, 1)); !errors.Is(err, engine.ErrRefused) {
		t.Errorf("02:30 on the day the clocks go forward: %v", err)
	}
}

func TestTheOwnersPrivateItemsAreToldOnlyWhereTheyReadAlone(t *testing.T) {
	private := Document{
		Title: "Arzttermin", Owner: "p_1", Private: true, Date: "2027-01-04",
		Pages: []DocumentPage{{Number: 1, Text: "Ihr Termin beim Zahnarzt am 14.01.2027 um 15:15 Uhr."}},
		Items: []DocumentItem{{Kind: "event", Title: "Zahnarzt", Day: "2027-01-14", Start: "15:15", Page: 1, Quote: "Ihr Termin beim Zahnarzt am 14.01.2027 um 15:15 Uhr."}},
	}
	in := `{"from":"2027-01-11","to":"2027-01-17"}`
	read := func(a capabilities.Audience, docs ...Document) (map[string]any, error) {
		p, err := NewDocuments(documentsFunc(func(context.Context, DocumentQuery) (Shared, error) { return Shared{Documents: docs}, nil }), berlin, config(&fakeBudget{}))
		if err != nil {
			t.Fatal(err)
		}
		if a != nil {
			p.WithAudience(a)
		}
		raw, err := p.Invoke(context.Background(), call(capabilities.DocumentsDates, in, 1))
		if err != nil {
			return nil, err
		}
		declared(t, capabilities.DocumentsDates, raw)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return out, nil
	}
	asked := 0
	alone := func(v bool) capabilities.Audience {
		return func(_ context.Context, c engine.Call) (bool, error) { asked++; return v && c.Subject == "p_1", nil }
	}
	got, err := read(alone(true), private, schoolLetter())
	if err != nil || got["count"] != 2.0 || got["private_count"] != nil || !strings.Contains(fmt.Sprint(got["items"]), "Zahnarzt") {
		t.Errorf("alone: %v %v", got, err)
	}
	for name, a := range map[string]capabilities.Audience{"others read along": alone(false), "no way to tell": nil} {
		got, err := read(a, private, schoolLetter())
		raw, _ := json.Marshal(got)
		if err != nil || got["count"] != 1.0 || got["private_count"] != 1.0 || strings.Contains(string(raw), "Zahnarzt") || strings.Contains(string(raw), "15:15") {
			t.Errorf("%s: %s %v", name, raw, err)
		}
	}
	// A private document that shows nothing clearly is not named where others read along: it is counted as private.
	unclear := private
	unclear.Title, unclear.Items = "Termin Psychiatrie", []DocumentItem{{Kind: "event", Title: "Sitzung", Day: "2027-01-13", Page: 1, Quote: "Eine Sitzung, die es nicht gibt."}}
	got, err = read(alone(false), unclear, schoolLetter())
	raw, _ := json.Marshal(got)
	if err != nil || strings.Contains(string(raw), "Psychiatrie") || got["private_count"] != 1.0 {
		t.Errorf("a private document left out was named: %s %v", raw, err)
	}
	if got, _ := read(alone(true), unclear); !strings.Contains(fmt.Sprint(got["left_out"]), "Psychiatrie") {
		t.Errorf("alone, the owner hears what was left out of their own document: %v", got)
	}
	asked = 0
	if _, err := read(alone(false), schoolLetter()); err != nil || asked != 0 {
		t.Errorf("asked who reads along %d times without a private item (%v)", asked, err)
	}
	failing := func(context.Context, engine.Call) (bool, error) { return false, errors.New("store down") }
	if _, err := read(failing, private); err == nil || errors.Is(err, engine.ErrRefused) {
		t.Errorf("who reads along could not be told: %v", err)
	}
}
