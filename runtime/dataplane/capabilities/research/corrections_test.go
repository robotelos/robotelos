// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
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
		fix("Elternabend", "", "day", "2027-01-19", "Der Elternabend ist am 19. Januar."),
		fix("Elternabend", "", "start", "19:30", "Elternabend um 19:30"),
		// Not used: somebody else's, words that do not write the value, another document, another day, another item.
		{Owner: "p_2", Title: "Pädagogischer Tag", Field: "day", Value: "2027-01-21", Words: "Pädagogischer Tag ist am 21.1."},
		fix("Pädagogischer Tag", "", "day", "2027-01-23", "Der pädagogische Tag ist verschoben."),
		{Owner: "p_1", Document: "Vereinsplan", Title: "Pädagogischer Tag", Field: "day", Value: "2027-01-23", Words: "am 23.1."},
		fix("Abschnitt zurückgeben", "2027-01-07", "day", "2027-01-11", "Abgabe erst am 11.1."),
		fix("Sommerfest", "", "day", "2027-01-20", "Sommerfest am 20.1."),
	}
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
		{"start", "09:00", "erst um 9", thu, false},
		{"end", "17:30", "bis 17:30", thu, true},
		{"end", "5:30", "bis 5:30", thu, false},
		{"concerns", "Mia", "für Mia", thu, false},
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
	p, err := NewCorrections(src, berlin, func() time.Time { return now })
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
		"words that do not say it": `{"title":"Ausflug","day":"2027-01-14","field":"day","value":"2027-01-15","words":"Das stimmt nicht"}`,
		"a weekday without a day":  `{"title":"Ausflug","field":"day","value":"2027-01-15","words":"am Freitag"}`,
		"a field of no kind":       `{"title":"Ausflug","field":"place","value":"Zoo Berlin","words":"im Zoo Berlin"}`,
		"a time that is no time":   `{"title":"Ausflug","field":"start","value":"9 Uhr!","words":"um 9 Uhr"}`,
		"no words":                 `{"title":"Ausflug","field":"start","value":"09:00"}`,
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
	if _, err := NewCorrections(nil, berlin, nil); err == nil {
		t.Error("no source")
	}
}
