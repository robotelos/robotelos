// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

var berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return l
}()

// schoolLetter is a letter of a primary school, in German, dated 4 January 2027: a trip with a time and things to bring, a form that is
// due, and a day off. The model read each item; some of what it says is not in the letter.
func schoolLetter() Document {
	return Document{
		ID: "doc-1", Title: "Elternbrief Klasse 3b", Owner: "p_1", Date: "2027-01-04",
		Pages: []DocumentPage{{Number: 1, Text: "Liebe Eltern der Klasse 3b,\n\nam Donnerstag, 14.01., fahren wir in den Zoo. Treffpunkt ist um 8:15 Uhr am Schultor, " +
			"Rückkehr gegen 15:30 Uhr. Bitte gebt euren Kindern Regenjacke und Brotdose mit.\n\nDen Abschnitt zur Einverständniserklärung gebt bitte bis " +
			"Freitag, 8. Januar 2027, zurück.\n\nAm 22.1. ist pädagogischer Tag, die Schule bleibt geschlossen.\n\nMia Schulz, Klassenlehrerin"}},
		Items: []DocumentItem{
			{
				Kind: "event", Title: "Ausflug in den Zoo", Day: "2027-01-14", Start: "08:15", End: "15:30", Concerns: "Klasse 3b",
				Bring: []string{"Regenjacke", "Brotdose", "Taschengeld"}, Page: 1, Quote: "am Donnerstag, 14.01., fahren wir in den Zoo. Treffpunkt ist um 8:15 Uhr am Schultor, Rückkehr gegen 15:30 Uhr. Bitte gebt euren Kindern Regenjacke und Brotdose mit.",
			},
			{Kind: "deadline", Title: "Einverständniserklärung zurückgeben", Day: "2027-01-08", Page: 1, Quote: "bis Freitag, 8. Januar 2027, zurück"},
			{Kind: "holiday", Title: "Pädagogischer Tag", Day: "2027-01-22", Start: "08:00", Page: 1, Quote: "Am 22.1. ist pädagogischer Tag, die Schule bleibt geschlossen."},
			// The model guessed a day the letter does not write, quoted words that are not in it, and gave a person who is not named.
			{Kind: "event", Title: "Elternabend", Day: "2027-01-19", Start: "19:00", Page: 1, Quote: "fahren wir in den Zoo"},
			{Kind: "event", Title: "Schulfest", Day: "2027-01-29", Page: 1, Quote: "Das Schulfest ist am 29. Januar."},
			{Kind: "event", Title: "Zoo", Day: "2027-01-14", Concerns: "Paul", Page: 2, Quote: "fahren wir in den Zoo"},
			{Kind: "memo", Title: "Gruß", Day: "2027-01-04", Page: 1, Quote: "Liebe Eltern der Klasse 3b"},
		},
	}
}

// clubSchedule is the schedule of a youth football club, in English, with a match each Saturday; one of them is stated twice.
func clubSchedule() Document {
	return Document{
		ID: "doc-2", Title: "U10 spring schedule", Owner: "p_2", Date: "2026-12-28",
		Pages: []DocumentPage{
			{Number: 1, Text: "FC Nordend U10 - spring fixtures\nSat 16 Jan: away at SV Bockenheim, kick-off 10:30 am, meet at the clubhouse at 9:15.\n" +
				"Saturday, January 23rd: home against Eintracht Youth, kick-off 11 a.m.\nNo training on 25/01 (pitch closed)."},
			{Number: 2, Text: "Reminder: kit and shin guards for every match.\nSat 16 Jan: away at SV Bockenheim, kick-off 10:30 am."},
		},
		Items: []DocumentItem{
			{
				Kind: "event", Title: "Away match at SV Bockenheim", Day: "2027-01-16", Start: "09:15", End: "12:30", Concerns: "U10", Page: 1,
				Quote: "Sat 16 Jan: away at SV Bockenheim, kick-off 10:30 am, meet at the clubhouse at 9:15.",
			},
			{Kind: "event", Title: "Away match at SV Bockenheim", Day: "2027-01-16", Start: "09:15", Page: 2, Quote: "Sat 16 Jan: away at SV Bockenheim, kick-off 10:30 am."},
			{Kind: "event", Title: "Home match against Eintracht Youth", Day: "2027-01-23", Start: "11:00", Page: 1, Quote: "Saturday, January 23rd: home against Eintracht Youth, kick-off 11 a.m."},
			{Kind: "holiday", Title: "No training", Day: "2027-01-25", Page: 1, Quote: "No training on 25/01 (pitch closed)."},
			{Kind: "bring", Title: "Kit and shin guards", Day: "2027-02-20", Page: 2, Bring: []string{"kit", "shin guards"}, Quote: "kit and shin guards for every match"},
		},
	}
}

func january() DatesRequest {
	return DatesRequest{From: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), Owner: "p_1"}
}

func TestOnlyWhatALetterShowsInItsOwnWordsIsKept(t *testing.T) {
	got := ReadDates([]Document{schoolLetter()}, january(), berlin)
	var said []string
	for _, it := range got.Items {
		said = append(said, it.Day+" "+it.Start+"-"+it.End+" "+it.Title+" ["+strings.Join(it.Bring, ",")+"] unconfirmed="+strings.Join(it.Unconfirmed, ","))
	}
	want := []string{
		"2027-01-08 - Einverständniserklärung zurückgeben [] unconfirmed=",
		"2027-01-14 08:15-15:30 Ausflug in den Zoo [Regenjacke,Brotdose] unconfirmed=bring",
		"2027-01-22 - Pädagogischer Tag [] unconfirmed=start",
	}
	if !slices.Equal(said, want) {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
	trip := got.Items[1]
	if trip.StartsAt != "2027-01-14T08:15:00+01:00" || trip.EndsAt != "2027-01-14T15:30:00+01:00" || trip.Concerns != "Klasse 3b" || trip.Document != "Elternbrief Klasse 3b" || trip.Page != 1 {
		t.Errorf("trip %+v", trip)
	}
	if got.Items[0].StartsAt != "" || got.Items[2].StartsAt != "" {
		t.Error("a deadline and a day off take up no time")
	}
	var left []string
	for _, l := range got.LeftOut {
		left = append(left, l.Title+" "+l.Reason)
	}
	if want := []string{"Elternabend " + DayNotShown, "Schulfest " + QuoteNotShown, "Zoo " + QuoteNotShown, "Gruß " + NotAnItem}; !slices.Equal(left, want) {
		t.Errorf("left out %v, want %v", left, want)
	}
}

func TestASecondUnrelatedSourceIsReadTheSameWay(t *testing.T) {
	req := january()
	req.Owner = "p_2"
	got := ReadDates([]Document{clubSchedule()}, req, berlin)
	var said []string
	for _, it := range got.Items {
		said = append(said, it.Day+" "+it.Start+"-"+it.End+" "+it.Title+" unconfirmed="+strings.Join(it.Unconfirmed, ","))
	}
	want := []string{
		"2027-01-16 09:15- Away match at SV Bockenheim unconfirmed=end",
		"2027-01-23 11:00- Home match against Eintracht Youth unconfirmed=",
		"2027-01-25 - No training unconfirmed=",
	}
	if !slices.Equal(said, want) {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(said, "\n"), strings.Join(want, "\n"))
	}
	if got.Items[0].StartsAt != got.Items[0].EndsAt || got.Items[0].StartsAt != "2027-01-16T09:15:00+01:00" {
		t.Errorf("an event without an end is a point in time: %+v", got.Items[0])
	}
	if len(got.LeftOut) != 0 {
		t.Errorf("left out %+v: the item of February is outside the days asked for, not left out", got.LeftOut)
	}
}

func TestADayWithoutAYearIsReadAfterTheDocumentsDate(t *testing.T) {
	letter := func(date, day, quote string) []Document {
		return []Document{{
			Title: "Letter", Owner: "p_1", Date: date, Pages: []DocumentPage{{Number: 1, Text: quote}},
			Items: []DocumentItem{{Kind: "event", Title: "Trip", Day: day, Page: 1, Quote: quote}},
		}}
	}
	all := DatesRequest{From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2028, 12, 31, 0, 0, 0, 0, time.UTC), Owner: "p_1"}
	for _, c := range []struct {
		name, date, day, quote, reason string
	}{
		{"a letter of December names January", "2026-12-18", "2027-01-14", "Trip on 14 January.", ""},
		{"the January of the letter's year is a year late", "2026-12-18", "2026-01-14", "Trip on 14 January.", DayNotShown},
		{"a day a few weeks back is of the same year", "2027-02-10", "2027-01-14", "The trip of 14.1. is moved.", ""},
		{"no date of the document", "", "2027-01-14", "Trip on 14 January.", YearUnknown},
		{"a written year wins", "", "2027-01-14", "Trip on 14 January 2027.", ""},
		{"another written year", "2026-12-18", "2027-01-14", "Trip on 14.01.2026.", DayNotShown},
		{"a weekday is no day", "2027-01-04", "2027-01-14", "Trip next Thursday.", DayNotShown},
		{"a day that does not exist", "2027-01-04", "2027-02-30", "Trip on 30 February.", DayNotShown},
	} {
		got := ReadDates(letter(c.date, c.day, c.quote), all, time.UTC)
		reason := ""
		if len(got.LeftOut) == 1 {
			reason = got.LeftOut[0].Reason
		}
		if reason != c.reason || len(got.Items)+len(got.LeftOut) != 1 {
			t.Errorf("%s: kept %d, left out %+v, want %q", c.name, len(got.Items), got.LeftOut, c.reason)
		}
	}
}

func TestDaysAndTimesAreReadAsTextsWriteThem(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	jan := day(2027, 1, 4)
	for quote, want := range map[string]time.Time{
		"2027-01-14":                           day(2027, 1, 14),
		"am 14.01.2027":                        day(2027, 1, 14),
		"am 14. 1. 27":                         day(2027, 1, 14),
		"Do., 14.1.":                           day(2027, 1, 14),
		"14. Januar":                           day(2027, 1, 14),
		"le 1er février":                       day(2027, 2, 1),
		"el 14 de enero de 2027":               day(2027, 1, 14),
		"January 14th, 2027":                   day(2027, 1, 14),
		"Thu, Jan 14":                          day(2027, 1, 14),
		"14 Sept.":                             day(2027, 9, 14),
		"14/1":                                 day(2027, 1, 14),
		"1/14/2027":                            day(2027, 1, 14),
		"op 14 januari":                        day(2027, 1, 14),
		"il 14 gennaio":                        day(2027, 1, 14),
		"am 3.\u00a0März":                      day(2027, 3, 3),
		"29 February 2028":                     day(2028, 2, 29),
		"Abgabe bis 15.30 Uhr am Montag 18.1.": day(2027, 1, 18),
	} {
		if ok, _ := shownDay(quote, want, jan); !ok {
			t.Errorf("%q does not show %s; read %+v", quote, want.Format(time.DateOnly), writtenDays(quote))
		}
	}
	for quote, not := range map[string]time.Time{
		"14 days later":       day(2027, 1, 14),
		"1 set of pencils":    day(2027, 9, 1),
		"Version 1.2":         day(2027, 2, 1),
		"um 15.30 Uhr":        day(2027, 3, 15),
		"room 14, January":    day(2027, 1, 14),
		"2 weeks ago":         day(2027, 8, 2),
		"am 14.01.2027":       day(2027, 1, 15),
		"15:30, Raum 14.01":   day(2027, 1, 14),
		"29 February":         day(2027, 2, 29),
		"Klasse 3b, Raum 112": day(2027, 3, 1),
	} {
		if ok, _ := shownDay(quote, not, jan); ok {
			t.Errorf("%q shows %s; read %+v", quote, not.Format(time.DateOnly), writtenDays(quote))
		}
	}
	for quote, want := range map[string]string{
		"um 15:30":          "15:30",
		"um 15.30 Uhr.":     "15:30",
		"ab 15h30":          "15:30",
		"at 3:30 pm":        "15:30",
		"at 3.30p.m.":       "15:30",
		"um 15 Uhr":         "15:00",
		"at 3 p.m.":         "15:00",
		"at 9 o'clock":      "09:00",
		"12 am":             "00:00",
		"12:15 pm":          "12:15",
		"à 8 h":             "08:00",
		"om 8 uur":          "08:00",
		"Treffen 7:05 Uhr.": "07:05",
	} {
		if !shownTime(quote, want) {
			t.Errorf("%q does not show %s; read %v", quote, want, writtenTimes(quote))
		}
	}
	for quote, not := range map[string]string{
		"am 14.01.2027":  "14:01",
		"am 14.01.":      "14:01",
		"Klasse 3b":      "03:00",
		"13 pm":          "13:00",
		"um 25:00":       "01:00",
		"room 1530":      "15:30",
		"3 months":       "03:00",
		"Version 1.2.3":  "01:02",
		"kick-off 10:30": "10:00",
	} {
		if shownTime(quote, not) {
			t.Errorf("%q shows %s; read %v", quote, not, writtenTimes(quote))
		}
	}
}

func TestAPrivateDocumentGoesToItsOwnerOnly(t *testing.T) {
	private := Document{
		Title: "Arzttermin", Owner: "p_1", Private: true, Date: "2027-01-04",
		Pages: []DocumentPage{{Number: 1, Text: "Ihr Termin am 14.01.2027 um 15:15 Uhr."}},
		Items: []DocumentItem{{Kind: "event", Title: "Zahnarzt", Day: "2027-01-14", Start: "15:15", Page: 1, Quote: "Ihr Termin am 14.01.2027 um 15:15 Uhr."}},
	}
	docs := []Document{private, schoolLetter()}
	mine := ReadDates(docs, january(), berlin)
	if len(mine.Items) != 4 || mine.Withheld != 0 || !mine.Items[2].Private || mine.Items[2].Title != "Zahnarzt" {
		t.Errorf("the owner's run: %+v", mine)
	}
	for _, owner := range []string{"p_2", ""} {
		req := january()
		req.Owner = owner
		other := ReadDates(docs, req, berlin)
		for _, it := range other.Items {
			if it.Private || it.Document == "Arzttermin" {
				t.Errorf("owner %q was told a private item: %+v", owner, it)
			}
		}
		for _, l := range other.LeftOut {
			if l.Document == "Arzttermin" {
				t.Errorf("owner %q was told a private item left out: %+v", owner, l)
			}
		}
		if other.Withheld != 1 {
			t.Errorf("owner %q: withheld %d", owner, other.Withheld)
		}
	}
}

func TestReadingDatesAsksTheOwnersSourceAndAnswersWhatItDeclares(t *testing.T) {
	var asked DocumentQuery
	src := documentsFunc(func(_ context.Context, q DocumentQuery) ([]Document, error) {
		asked = q
		return []Document{schoolLetter(), clubSchedule()}, nil
	})
	b := &fakeBudget{}
	p, err := NewDocuments(src, berlin, config(b))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := p.Invoke(context.Background(), call(capabilities.DocumentsDates, `{"from":"2027-01-11","to":"2027-01-17","words":["school"," football "]}`, 1))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(asked, DocumentQuery{Owner: "p_1", From: "2027-01-11", To: "2027-01-17", Words: []string{"school", "football"}}) {
		t.Errorf("asked %+v", asked)
	}
	var out struct {
		Items    []DatedItem    `json:"items"`
		Count    int            `json:"count"`
		Timed    []DatedItem    `json:"timed"`
		LeftOut  map[string]int `json:"left_out_count"`
		Withheld int            `json:"private_withheld"`
		Basis    map[string]any `json:"basis"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || len(out.Timed) != 2 || out.Timed[0].Title != "Ausflug in den Zoo" || out.Timed[1].Title != "Away match at SV Bockenheim" {
		t.Errorf("result %s", raw)
	}
	if len(out.LeftOut) != 1 || out.LeftOut[QuoteNotShown] != 1 || out.Basis["from"] != "2027-01-11" {
		t.Errorf("result %s", raw)
	}
	declared(t, capabilities.DocumentsDates, raw)
	if len(b.reserved) != 1 {
		t.Errorf("reserved %v", b.reserved)
	}

	for name, in := range map[string]string{
		"the last day first":     `{"from":"2027-01-17","to":"2027-01-11"}`,
		"more than 62 days":      `{"from":"2027-01-01","to":"2027-03-05"}`,
		"a telephone number":     `{"from":"2027-01-11","to":"2027-01-17","words":["call +49 170 1234567"]}`,
		"no last day":            `{"from":"2027-01-11"}`,
		"what is not in it":      `{"from":"2027-01-11","to":"2027-01-17","folder":"/home"}`,
		"a day that is no day":   `{"from":"2027-02-30","to":"2027-03-01"}`,
		"too many words":         `{"from":"2027-01-11","to":"2027-01-17","words":["a1","b1","c1","d1","e1"]}`,
		"a capability of others": `{}`,
	} {
		if _, err := p.Invoke(context.Background(), call(capabilities.DocumentsDates, in, 1)); !errors.Is(err, engine.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := p.Invoke(context.Background(), call(capabilities.DocumentsDates, `{"from":"2027-01-01","to":"2027-03-04"}`, 1)); err != nil {
		t.Errorf("62 days are read: %v", err)
	}
	if _, err := NewDocuments(nil, berlin, config(&fakeBudget{})); err == nil {
		t.Error("no source of documents")
	}
	if _, err := NewDocuments(src, nil, config(&fakeBudget{})); err == nil {
		t.Error("no zone")
	}
}

func TestAnItemStatedTwiceIsToldOnceAndTheBoundsHold(t *testing.T) {
	letter := schoolLetter()
	reminder := schoolLetter()
	reminder.ID, reminder.Title = "doc-3", "Erinnerung Zoo"
	got := ReadDates([]Document{letter, reminder}, january(), berlin)
	if len(got.Items) != 3 {
		t.Errorf("%d items: the reminder states the same three again", len(got.Items))
	}
	many := Document{Title: "Long", Owner: "p_1", Date: "2027-01-04", Pages: []DocumentPage{{Number: 1, Text: strings.Repeat("x", 10) + " Trip on 14 January."}}}
	for range maxItemsRead + 10 {
		many.Items = append(many.Items, DocumentItem{Kind: "event", Title: "Trip " + strings.Repeat("i", len(many.Items)%50), Day: "2027-01-14", Page: 1, Quote: "Trip on 14 January."})
	}
	got = ReadDates([]Document{many}, january(), berlin)
	if len(got.Items) != 50 {
		t.Errorf("%d items", len(got.Items))
	}
	long := Document{
		Title: "Long quote", Owner: "p_1", Date: "2027-01-04", Pages: []DocumentPage{{Number: 1, Text: strings.Repeat("Trip on 14 January. ", 30)}},
		Items: []DocumentItem{{Kind: "event", Title: "Trip", Day: "2027-01-14", Page: 1, Quote: strings.Repeat("Trip on 14 January. ", 30)}},
	}
	if got := ReadDates([]Document{long}, january(), berlin); len(got.LeftOut) != 1 || got.LeftOut[0].Reason != QuoteNotShown {
		t.Errorf("a quote longer than %d characters shows nothing: %+v", maxQuote, got)
	}
	tricky := Document{
		Title: "Party", Owner: "p_1", Date: "2027-01-04", Pages: []DocumentPage{{Number: 1, Text: "Party on 14 January at 18:00, bring cake."}},
		Items: []DocumentItem{{Kind: "event", Title: "Party", Day: "2027-01-14", Start: "18:00", End: "17:00", Bring: []string{"art", "cake", "cake"}, Page: 1, Quote: "Party on 14 January at 18:00, bring cake."}},
	}
	got = ReadDates([]Document{tricky}, january(), berlin)
	if it := got.Items[0]; it.End != "" || !slices.Equal(it.Bring, []string{"cake"}) || !slices.Equal(it.Unconfirmed, []string{"end", "bring"}) {
		t.Errorf("party %+v: an end before the start and a part of a word are not shown", it)
	}
}

type documentsFunc func(context.Context, DocumentQuery) ([]Document, error)

func (f documentsFunc) Documents(ctx context.Context, q DocumentQuery) ([]Document, error) {
	return f(ctx, q)
}
