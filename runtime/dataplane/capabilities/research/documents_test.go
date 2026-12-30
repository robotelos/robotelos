// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// schoolLetter is a letter of a primary school, in German, dated 4 January 2027: a trip with its times and things to bring, a form that
// is due, and a day off from a time. The model read each item; some of what it says is not in the letter.
func schoolLetter() Document {
	trip := "am Donnerstag, 14.01., fahren wir in den Zoo. Treffpunkt ist um 8:15 Uhr am Schultor, Rückkehr gegen 15:30 Uhr. Bitte gebt euren Kindern Regenjacke und Brotdose mit."
	form := "Den Abschnitt zur Einverständniserklärung gebt bitte bis Freitag, 8. Januar 2027, zurück."
	off := "Am 22.1. ist pädagogischer Tag, die Schule bleibt ab 11:30 Uhr geschlossen."
	return Document{
		ID: "doc-1", Title: "Elternbrief Klasse 3b", Owner: "p_1", Date: "2027-01-04",
		Pages: []DocumentPage{{Number: 1, Text: "Liebe Eltern der Klasse 3b,\n\n" + trip + "\n\n" + form + "\n\n" + off + "\n\nMia Schulz, Klassenlehrerin"}},
		Items: []DocumentItem{
			{
				Kind: "event", Title: "Ausflug in den Zoo", Day: "2027-01-14", Start: "08:15", End: "15:30", Concerns: "Klasse 3b",
				Bring: []string{"Regenjacke", "Brotdose", "Taschengeld"}, Page: 1, Quote: trip,
			},
			{Kind: "deadline", Title: "Abschnitt zurückgeben", Day: "2027-01-08", Page: 1, Quote: form},
			{Kind: "holiday", Title: "Pädagogischer Tag", Day: "2027-01-22", Start: "11:30", End: "18:00", Page: 1, Quote: off},
			// Words of another item, a day the letter does not write, words that are not in it or not on that page, and a kind that is none.
			{Kind: "event", Title: "Elternabend", Day: "2027-01-14", Start: "19:00", Page: 1, Quote: "fahren wir in den Zoo"},
			{Kind: "event", Title: "Zoo", Day: "2027-01-15", Page: 1, Quote: "fahren wir in den Zoo"},
			{Kind: "event", Title: "Schulfest", Day: "2027-01-29", Page: 1, Quote: "Das Schulfest ist am 29. Januar."},
			{Kind: "event", Title: "Zoo", Day: "2027-01-14", Page: 2, Quote: "am Donnerstag, 14.01., fahren wir in den Zoo."},
			{Kind: "memo", Title: "Gruß", Day: "2027-01-04", Page: 1, Quote: "Liebe Eltern der Klasse 3b"},
		},
	}
}

// clubSchedule is the schedule of a youth football club, in English: a match stated on two pages, a line of two teams, and a tournament
// on the last day of the month.
func clubSchedule() Document {
	return Document{
		ID: "doc-2", Title: "U10 spring schedule", Owner: "p_2", Date: "2026-12-28",
		Pages: []DocumentPage{
			{Number: 1, Text: "FC Nordend U10 - spring fixtures\nSat 16 Jan: away at SV Bockenheim, kick-off 10:30 am, meet at the clubhouse at 9:15.\n" +
				"Saturday, January 23rd: home against Eintracht Youth, kick-off 11 a.m.\nNo training on 25/01 (pitch closed).\n" +
				"U10: Sat 16 Jan 10:00. U12: Sat 23 Jan 14:00.\nSun 31 Jan: indoor tournament at 9:00."},
			{Number: 2, Text: "Reminder: kit and shin guards for every match.\nSat 16 Jan: away at SV Bockenheim, kick-off 10:30 am."},
		},
		Items: []DocumentItem{
			{
				Kind: "event", Title: "Away match at SV Bockenheim", Day: "2027-01-16", Start: "09:15", End: "12:30", Concerns: "U10", Page: 1,
				Quote: "Sat 16 Jan: away at SV Bockenheim, kick-off 10:30 am, meet at the clubhouse at 9:15.",
			},
			{Kind: "event", Title: "Away match at SV Bockenheim", Day: "2027-01-16", Start: "09:15", Page: 2, Quote: "Sat 16 Jan: away at SV Bockenheim, kick-off 10:30 am."},
			{Kind: "event", Title: "Home match against Eintracht Youth", Day: "2027-01-23", Start: "11:00", Page: 1, Quote: "Saturday, January 23rd: home against Eintracht Youth, kick-off 11 a.m."},
			{Kind: "holiday", Title: "No training", Day: "2027-01-25", Start: "18:00", Page: 1, Quote: "No training on 25/01 (pitch closed)."},
			// A day and a time of the other team's line do not ground a training of this one.
			{Kind: "event", Title: "U10 Training", Day: "2027-01-23", Start: "14:00", Page: 1, Quote: "U10: Sat 16 Jan 10:00. U12: Sat 23 Jan 14:00."},
			{Kind: "event", Title: "Indoor tournament", Day: "2027-01-31", Start: "09:00", Page: 1, Quote: "Sun 31 Jan: indoor tournament at 9:00."},
			{Kind: "bring", Title: "Kit and shin guards", Day: "2027-02-20", Page: 2, Bring: []string{"kit", "shin guards"}, Quote: "kit and shin guards for every match"},
		},
	}
}

func january() DatesRequest {
	return DatesRequest{From: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), Owner: "p_1"}
}

func said(items []DatedItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Day+" "+it.Start+"-"+it.End+" "+it.Title+" ["+strings.Join(it.Bring, ",")+"] unconfirmed="+strings.Join(it.Unconfirmed, ","))
	}
	return out
}

func reasonsOf(left []ItemLeftOut) []string {
	var out []string
	for _, l := range left {
		out = append(out, l.Reason)
	}
	return out
}

func TestOnlyWhatALetterShowsInItsOwnWordsIsKept(t *testing.T) {
	got := ReadDates([]Document{schoolLetter()}, nil, january(), berlin)
	want := []string{
		"2027-01-08 - Abschnitt zurückgeben [] unconfirmed=",
		"2027-01-14 08:15-15:30 Ausflug in den Zoo [Regenjacke,Brotdose] unconfirmed=concerns,bring",
		"2027-01-22 11:30- Pädagogischer Tag [] unconfirmed=end",
	}
	if g := said(got.Items); !slices.Equal(g, want) {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
	trip, off := got.Items[1], got.Items[2]
	if trip.StartsAt != "2027-01-14T08:15:00+01:00" || trip.EndsAt != "2027-01-14T15:30:00+01:00" || trip.Concerns != "" || trip.Document != "Elternbrief Klasse 3b" || trip.Page != 1 {
		t.Errorf("trip %+v", trip)
	}
	if got.Items[0].StartsAt != "" || off.StartsAt != "" || off.EndsAt != "" {
		t.Errorf("a deadline and a day off take up no time, even from a time: %+v", off)
	}
	if want := []string{TitleNotShown, DayNotShown, QuoteNotShown, QuoteNotShown, NotAnItem}; !slices.Equal(reasonsOf(got.LeftOut), want) {
		t.Errorf("left out %v, want %v", reasonsOf(got.LeftOut), want)
	}
	raw, _ := json.Marshal(got.LeftOut)
	if strings.Contains(string(raw), "Elternabend") || strings.Contains(string(raw), "Gruß") {
		t.Errorf("a title nothing checked is told: %s", raw)
	}
}

func TestASecondUnrelatedSourceIsReadTheSameWay(t *testing.T) {
	req := january()
	req.Owner = "p_2"
	got := ReadDates([]Document{clubSchedule()}, nil, req, berlin)
	want := []string{
		"2027-01-16 09:15- Away match at SV Bockenheim [] unconfirmed=end,concerns",
		"2027-01-23 11:00- Home match against Eintracht Youth [] unconfirmed=",
		"2027-01-25 - No training [] unconfirmed=start",
		"2027-01-31 09:00- Indoor tournament [] unconfirmed=",
	}
	if g := said(got.Items); !slices.Equal(g, want) {
		t.Errorf("kept\n%s\nwant\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
	if got.Items[0].StartsAt != got.Items[0].EndsAt || got.Items[0].StartsAt != "2027-01-16T09:15:00+01:00" {
		t.Errorf("an event without an end is a point in time: %+v", got.Items[0])
	}
	if want := []string{DayNotShown}; !slices.Equal(reasonsOf(got.LeftOut), want) {
		t.Errorf("left out %v, want %v: the item of February is not asked for", reasonsOf(got.LeftOut), want)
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
		{"two days in one quote", "2027-01-04", "2027-01-14", "Trip on 14 January, back on 15 January.", DayNotShown},
	} {
		got := ReadDates(letter(c.date, c.day, c.quote), nil, all, time.UTC)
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
		"am 14.01.27":                          day(2027, 1, 14),
		"am 14. 1. 2027":                       day(2027, 1, 14),
		"Do., 14.1.":                           day(2027, 1, 14),
		"Zoo am 14.01. 10 Uhr":                 day(2027, 1, 14),
		"Freitag, 14.01. 11:30":                day(2027, 1, 14),
		"Sa 23.1. 14:00":                       day(2027, 1, 23),
		"14. Januar":                           day(2027, 1, 14),
		"le 1er février":                       day(2027, 2, 1),
		"el 14 de enero de 2027":               day(2027, 1, 14),
		"January 14th, 2027":                   day(2027, 1, 14),
		"Thu, Jan 14":                          day(2027, 1, 14),
		"14 Sept.":                             day(2027, 9, 14),
		"on 9 May":                             day(2027, 5, 9),
		"25/01":                                day(2027, 1, 25),
		"14/1":                                 day(2027, 1, 14),
		"3/4/2027":                             day(2027, 4, 3),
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
		"Year 9 may attend":   day(2027, 5, 9),
		"1 set of pencils":    day(2027, 9, 1),
		"Version 1.2":         day(2027, 2, 1),
		"um 15.30 Uhr":        day(2027, 3, 15),
		"room 14, January":    day(2027, 1, 14),
		"2 weeks ago":         day(2027, 8, 2),
		"am 14.01.2027":       day(2027, 1, 15),
		"am 14.01. 10 Uhr":    day(2010, 1, 14),
		"15:30, Raum 14.01":   day(2027, 1, 14),
		"29 February":         day(2027, 2, 29),
		"Klasse 3b, Raum 112": day(2027, 3, 1),
		"Klasse 3/4":          day(2027, 4, 3),
		"Klasse 3/4 ":         day(2027, 3, 4),
		"1/2 Tag":             day(2027, 2, 1),
		"1/3":                 day(2027, 3, 1),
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
		"10:30 am, back":    "10:30",
		"um 15 Uhr":         "15:00",
		"at 3 p.m.":         "15:00",
		"at 3 pm on Friday": "15:00",
		"at 9 o'clock":      "09:00",
		"at 12 am":          "00:00",
		"12:15 pm":          "12:15",
		"at 11 pm":          "23:00",
		"à 8 h":             "08:00",
		"om 8 uur":          "08:00",
		"Treffen 7:05 Uhr.": "07:05",
		"12:30 am Samstag":  "12:30",
	} {
		if !shownTime(quote, want) {
			t.Errorf("%q does not show %s; read %v", quote, want, writtenTimes(quote))
		}
	}
	for quote, not := range map[string]string{
		"am 14.01.2027":       "14:01",
		"am 14.01.":           "14:01",
		"am 14.12 und":        "14:12",
		"Eintritt 12.50 €":    "12:50",
		"Klasse 3b":           "03:00",
		"Klasse 5 am Montag":  "05:00",
		"12:30 am Samstag":    "00:30",
		"Dauer 3 h":           "03:00",
		"2 horas":             "02:00",
		"um 8:15 Uhr":         "15:00",
		"13 pm":               "13:00",
		"um 25:00":            "01:00",
		"room 1530":           "15:30",
		"3 months":            "03:00",
		"Version 1.2.3":       "01:02",
		"kick-off 10:30":      "10:00",
		"Raum 7 am Dienstag.": "07:00",
	} {
		if shownTime(quote, not) {
			t.Errorf("%q shows %s; read %v", quote, not, writtenTimes(quote))
		}
	}
}

func TestATimeIsOnTheClockOfItsDayWhenTheClocksChange(t *testing.T) {
	for day, want := range map[string]string{"2027-03-28": "2027-03-28T15:30:00+02:00", "2027-10-31": "2027-10-31T15:30:00+01:00"} {
		d, _ := time.Parse(time.DateOnly, day)
		quote := fmt.Sprintf("Spiel am %02d.%02d.%d um 15:30 Uhr.", d.Day(), d.Month(), d.Year())
		doc := Document{
			Title: "Plan", Owner: "p_1", Date: "2027-01-01", Pages: []DocumentPage{{Number: 1, Text: quote}},
			Items: []DocumentItem{{Kind: "event", Title: "Spiel", Day: day, Start: "15:30", Page: 1, Quote: quote}},
		}
		got := ReadDates([]Document{doc}, nil, DatesRequest{From: d, To: d, Owner: "p_1"}, berlin)
		if len(got.Items) != 1 || got.Items[0].StartsAt != want {
			t.Errorf("%s: %+v, want %s", day, got, want)
		}
	}
}

func TestAPrivateDocumentGoesToItsOwnerOnlyAndOthersLearnNothingOfIt(t *testing.T) {
	private := Document{
		Title: "Arzttermin", Owner: "p_1", Private: true, Date: "2027-01-04",
		Pages: []DocumentPage{{Number: 1, Text: "Ihr Termin beim Zahnarzt am 14.01.2027 um 15:15 Uhr."}},
		Items: []DocumentItem{{Kind: "event", Title: "Zahnarzt", Day: "2027-01-14", Start: "15:15", Page: 1, Quote: "Ihr Termin beim Zahnarzt am 14.01.2027 um 15:15 Uhr."}},
	}
	broken := private
	broken.Pages, broken.Items = nil, nil
	docs := []Document{private, schoolLetter(), broken}
	mine := ReadDates(docs, nil, january(), berlin)
	if len(mine.Items) != 4 || !mine.Items[2].Private || mine.Items[2].Title != "Zahnarzt" || !slices.Contains(reasonsOf(mine.LeftOut), Unreadable) {
		t.Errorf("the owner's run: %+v", mine)
	}
	for _, owner := range []string{"p_2", ""} {
		req := january()
		req.Owner = owner
		other := ReadDates(docs, nil, req, berlin)
		raw, _ := json.Marshal(other)
		if strings.Contains(string(raw), "Arzttermin") || strings.Contains(string(raw), "Zahnarzt") || strings.Contains(string(raw), `"private":true`) {
			t.Errorf("owner %q learns of a private document: %s", owner, raw)
		}
		if len(other.Items) != 3 || len(other.LeftOut) != len(mine.LeftOut)-1 {
			t.Errorf("owner %q: %d items, %d left out", owner, len(other.Items), len(other.LeftOut))
		}
	}
	// One item in a document of everyone and in a private one of the owner is told as private: where the private one may be told.
	public := private
	public.Private = false
	both := ReadDates([]Document{public, private}, nil, january(), berlin)
	if len(both.Items) != 1 || !both.Items[0].Private {
		t.Errorf("both: %+v", both.Items)
	}
}

func TestReadingDatesAsksTheOwnersSourceAndAnswersWhatItDeclares(t *testing.T) {
	var asked DocumentQuery
	src := documentsFunc(func(_ context.Context, q DocumentQuery) (Shared, error) {
		asked = q
		return Shared{Documents: []Document{schoolLetter(), clubSchedule()}}, nil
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
	raw = told(t, capabilities.DocumentsDates, raw, false)
	var out struct {
		Items   []DatedItem    `json:"items"`
		Count   int            `json:"count"`
		Timed   []DatedItem    `json:"timed"`
		LeftOut map[string]int `json:"left_out_count"`
		Basis   map[string]any `json:"basis"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || len(out.Timed) != 2 || out.Timed[0].Title != "Ausflug in den Zoo" || out.Timed[1].Title != "Away match at SV Bockenheim" {
		t.Errorf("result %s", raw)
	}
	if len(out.LeftOut) != 3 || out.LeftOut[QuoteNotShown] != 1 || out.LeftOut[TitleNotShown] != 1 || out.LeftOut[DayNotShown] != 1 || out.Basis["from"] != "2027-01-11" {
		t.Errorf("result %s", raw)
	}
	declared(t, capabilities.DocumentsDates, raw)
	if len(b.reserved) != 1 {
		t.Errorf("reserved %v", b.reserved)
	}

	for name, in := range map[string]string{
		"the last day first":     `{"from":"2027-01-17","to":"2027-01-11"}`,
		"more than 62 days":      `{"from":"2027-01-01","to":"2027-03-05"}`,
		"years back":             `{"from":"2020-01-01","to":"2020-01-31"}`,
		"years ahead":            `{"from":"2030-01-01","to":"2030-01-31"}`,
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
	nobody := call(capabilities.DocumentsDates, `{"from":"2027-01-11","to":"2027-01-17"}`, 1)
	nobody.Principal = ""
	asked = DocumentQuery{}
	if _, err := p.Invoke(context.Background(), nobody); !errors.Is(err, engine.ErrRefused) || asked.From != "" {
		t.Errorf("a run no person started: %v, asked %+v", err, asked)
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
	got := ReadDates([]Document{letter, reminder}, nil, january(), berlin)
	if len(got.Items) != 3 {
		t.Errorf("%d items: the reminder states the same three again", len(got.Items))
	}
	if timed, _ := datesResult(got, DocumentQuery{}, now, "fake")["timed"].([]DatedItem); len(timed) != 1 || timed[0].Title != "Ausflug in den Zoo" {
		t.Errorf("timed %+v: only the event with a time takes up time", timed)
	}
	many := Document{Title: "Long", Owner: "p_1", Date: "2027-01-04", Pages: []DocumentPage{{Number: 1, Text: strings.Repeat("x", 10) + " Trip on 14 January."}}}
	for range maxItemsRead + 10 {
		many.Items = append(many.Items, DocumentItem{Kind: "event", Title: "Trip " + strings.Repeat("i", len(many.Items)%50), Day: "2027-01-14", Page: 1, Quote: "Trip on 14 January."})
	}
	got = ReadDates([]Document{many}, nil, january(), berlin)
	if len(got.Items) != 50 {
		t.Errorf("%d items", len(got.Items))
	}
	raw, _ := json.Marshal(datesResult(got, DocumentQuery{From: "2027-01-01", To: "2027-01-31"}, now, "fake"))
	var result struct {
		Items []DatedItem `json:"items"`
		Count int         `json:"count"`
	}
	if err := json.Unmarshal(told(t, capabilities.DocumentsDates, raw, false), &result); err != nil || len(result.Items) != 40 || result.Count != 50 {
		t.Errorf("told %d of %d (%v)", len(result.Items), result.Count, err)
	}
	long := Document{
		Title: "Long quote", Owner: "p_1", Date: "2027-01-04", Pages: []DocumentPage{{Number: 1, Text: strings.Repeat("Trip on 14 January. ", 30)}},
		Items: []DocumentItem{{Kind: "event", Title: "Trip", Day: "2027-01-14", Page: 1, Quote: strings.Repeat("Trip on 14 January. ", 30)}},
	}
	if got := ReadDates([]Document{long}, nil, january(), berlin); len(got.LeftOut) != 1 || got.LeftOut[0].Reason != QuoteNotShown {
		t.Errorf("a quote longer than %d characters shows nothing: %+v", maxQuote, got)
	}
	part := Document{
		Title: "Part", Owner: "p_1", Date: "2027-01-04", Pages: []DocumentPage{{Number: 1, Text: "Großes Fest am 24.1.2027."}},
		Items: []DocumentItem{{Kind: "event", Title: "Fest", Day: "2027-01-04", Page: 1, Quote: "Fest am 4.1.2027."}},
	}
	if got := ReadDates([]Document{part}, nil, january(), berlin); len(got.Items) != 0 {
		t.Errorf("a quote that is part of a word grounds a day: %+v", got)
	}
	tricky := Document{
		Title: "Party", Owner: "p_1", Date: "2027-01-04", Pages: []DocumentPage{{Number: 1, Text: "Party on 14 January at 18:00 (doors 17:00), bring cake."}},
		Items: []DocumentItem{{Kind: "event", Title: "Party", Day: "2027-01-14", Start: "18:00", End: "17:00", Bring: []string{"art", "cake", "cake"}, Page: 1, Quote: "Party on 14 January at 18:00 (doors 17:00), bring cake."}},
	}
	got = ReadDates([]Document{tricky}, nil, january(), berlin)
	if it := got.Items[0]; it.End != "" || !slices.Equal(it.Bring, []string{"cake"}) || !slices.Equal(it.Unconfirmed, []string{"end", "bring"}) {
		t.Errorf("party %+v: an end before the start and a part of a word are not shown", it)
	}
	small := Document{
		Title: "Small", Owner: "p_1", Date: "2027-01-04", Pages: []DocumentPage{{Number: 1, Text: "On 14 January the school is open."}},
		Items: []DocumentItem{{Kind: "event", Title: "The concert", Day: "2027-01-14", Page: 1, Quote: "On 14 January the school is open."}},
	}
	if got := ReadDates([]Document{small}, nil, january(), berlin); len(got.LeftOut) != 1 || got.LeftOut[0].Reason != TitleNotShown {
		t.Errorf("a title shown only by a small word: %+v", got)
	}
}

type documentsFunc func(context.Context, DocumentQuery) (Shared, error)

func (f documentsFunc) Documents(ctx context.Context, q DocumentQuery) (Shared, error) {
	return f(ctx, q)
}
