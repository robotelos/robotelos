// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package research

import (
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research/cldr"
)

func TestTheNamesAreRead(t *testing.T) {
	if n := len(cldr.Locales()); n < 50 {
		t.Fatalf("%d languages", n)
	}
	for _, l := range languages() {
		for m, names := range l.Months {
			if len(names) == 0 {
				t.Errorf("%v has no name for month %d", l.Tags, m+1)
			}
		}
	}
}

// Every name of a month in every language is read as its month, with the day written the way the language writes it.
func TestEveryMonthOfEveryLanguageIsRead(t *testing.T) {
	date := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, l := range languages() {
		for m, names := range l.Months {
			want := time.Date(2027, time.Month(m+1), 14, 0, 0, 0, 0, time.UTC)
			for _, name := range names {
				quote := "14 " + name + " 2027"
				if l.MonthFirst {
					quote = name + " 14, 2027"
				}
				if ok, _ := shownDay(quote, want, date); !ok {
					t.Errorf("%s: %q does not show %s", l.Tags[0], quote, want.Format(time.DateOnly))
				}
			}
		}
	}
}

func TestDaysAndTimesAreReadInLanguagesNobodyListed(t *testing.T) {
	date := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		quote, day, clock string
	}{
		{"14 stycznia 2027, godz. 15:30", "2027-01-14", "15:30"},
		{"Szkoła: 14 stycznia o 8:00", "2027-01-14", "08:00"},
		{"14 января 2027 г. в 9", "2027-01-14", "09:00"},
		{"2027年1月14日 午後3時30分", "2027-01-14", "15:30"},
		{"1月14日15時から", "2027-01-14", "15:00"},
		{"2027年1月14日 下午3:30", "2027-01-14", "15:30"},
		{"1월 14일 오후 3시에", "2027-01-14", "15:00"},
		{"14 Ocak 2027, 15.30-17.00", "2027-01-14", ""},
		{"14. tammikuuta klo 15.30", "2027-01-14", "15:30"},
		{"14 tháng 1 năm 2027 lúc 15 giờ", "2027-01-14", "15:00"},
		{"2027. január 14. 15:30", "2027-01-14", "15:30"},
		{"١٤ يناير ٢٠٢٧، ٣:٣٠ م", "2027-01-14", "15:30"},
		{"14 de janeiro de 2027 às 15h30", "2027-01-14", "15:30"},
		{"14 ม.ค. 15:30 น.", "2027-01-14", "15:30"},
		{"14th of January at 9 o'clock", "2027-01-14", "09:00"},
		{"op 14 feb, om 15 uur", "2027-02-14", "15:00"},
		{"1η Μαΐου", "2027-05-01", ""},
	} {
		day, _ := time.Parse(time.DateOnly, c.day)
		if ok, _ := shownDay(c.quote, day, date); !ok {
			t.Errorf("%q does not show %s: %v", c.quote, c.day, writtenDays(c.quote))
		}
		if c.clock != "" && !shownTime(c.quote, c.clock) {
			t.Errorf("%q does not show %s: %v", c.quote, c.clock, writtenTimes(c.quote))
		}
	}
	for _, c := range []struct{ quote, day, clock string }{
		{"15 stycznia 2027", "2027-01-14", ""},
		{"14 lutego 2027", "2027-01-14", ""},
		{"11月4日", "2027-01-04", ""},
		{"11月14日", "2027-01-14", ""},
		{"14 tháng 12", "2027-01-14", ""},
		{"Klasse 9 im Mai", "2027-05-09", ""},
		{"3 set menus", "2027-09-03", ""},
		{"10 out of 12", "2027-10-10", ""},
		{"Mayor 5 visits", "2027-05-05", ""},
		{"8:00 pm", "", "08:00"},
		{"午後3時", "", "03:00"},
		{"trwa 3 godz.", "", "03:00"},
		{"3時間", "", "03:00"},
		{"um 9 Kinder", "", "09:00"},
		{"um 3 Stunden verschoben", "", "03:00"},
		{"à 8 €", "", "08:00"},
		{"at 8% off", "", "08:00"},
		{"om 14 januari", "", "14:00"},
	} {
		if c.day != "" {
			day, _ := time.Parse(time.DateOnly, c.day)
			if ok, _ := shownDay(c.quote, day, date); ok {
				t.Errorf("%q shows %s: %v", c.quote, c.day, writtenDays(c.quote))
			}
		}
		if c.clock != "" && shownTime(c.quote, c.clock) {
			t.Errorf("%q shows %s: %v", c.quote, c.clock, writtenTimes(c.quote))
		}
	}
}

func TestACorrectionIsReadInAnyLanguage(t *testing.T) {
	thu := time.Date(2027, 1, 14, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		field, value, words string
		shown               bool
	}{
		{"day", "2027-01-15", "w piątek", true},
		{"day", "2027-01-15", "金曜日です", true},
		{"day", "2027-01-15", "15日です", true},
		{"day", "2027-01-15", "cuma günü", true},
		{"day", "2027-01-15", "w czwartek", false},
		{"start", "16:00", "16時です", true},
		{"start", "16:00", "15 Uhr statt 16:00", false},
		{"start", "17:00", "od 15 do 17:00", false},
		{"start", "15:00", "Klasse 9 um 15 Uhr", true},
		{"start", "08:00", "8:00 pm", false},
	} {
		if got := (Correction{Field: c.field, Value: c.value, Words: c.words}).Shown(thu); got != c.shown {
			t.Errorf("%s %s in %q: %v, want %v", c.field, c.value, c.words, got, c.shown)
		}
	}
}

// The longest quote is read in a few milliseconds: 400 of them come in one answer.
func TestALongQuoteIsReadQuickly(t *testing.T) {
	lexiconOf()
	for _, part := range []string{"14 ", "1月", "14. Januar ", "at 9 ", "am ", "15h30 "} {
		quote := strings.Repeat(part, maxQuote/len(part))
		start := time.Now()
		writtenDays(quote)
		writtenTimes(quote)
		if took := time.Since(start); took > 500*time.Millisecond {
			t.Errorf("%q repeated took %s", part, took)
		}
	}
}

func TestATitleIsShownByAWordThatSaysWhatItIs(t *testing.T) {
	for _, c := range []struct {
		title, quote string
		shown        bool
	}{
		{"Ausflug in den Zoo", "Der Zoo ist am 14.1. dran.", true},
		{"Ausflug in den Zoo", "Abgabe in den Ferien bis 14.1.", false},
		{"Une visite avec la classe", "Goûter avec les parents le 14/1", false},
		{"Fest", "Fest am 14.1.", true},
		{"U10 Training", "U10: 14.1.", true},
		{"遠足", "1月14日は遠足です", true},
		{"遠足", "1月14日は運動会です", false},
		{"Home match", "14 Jan: home against Eintracht", true},
	} {
		if got := titleShown(c.title, plainText(c.quote)); got != c.shown {
			t.Errorf("%q in %q: %v, want %v", c.title, c.quote, got, c.shown)
		}
	}
}

// A quote that writes two days shows neither, whatever language knows only one of the two months (robotelos/robotelos#928).
func TestTwoDaysOfAnyLanguageShowNeither(t *testing.T) {
	date := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, l := range languages() {
		for a, first := range l.Months {
			for _, sep := range []string{" - ", "-", ", "} {
				b := (a + 5) % 12
				one, two := "14 "+first[0], "15 "+l.Months[b][0]
				if l.MonthFirst {
					one, two = first[0]+" 14", l.Months[b][0]+" 15"
				}
				for _, day := range []time.Time{time.Date(2027, time.Month(a+1), 14, 0, 0, 0, 0, time.UTC), time.Date(2027, time.Month(b+1), 15, 0, 0, 0, 0, time.UTC)} {
					if ok, _ := shownDay(one+sep+two, day, date); ok {
						t.Fatalf("%s: %q shows %s: %v", l.Tags[0], one+sep+two, day.Format(time.DateOnly), writtenDays(one+sep+two))
					}
				}
			}
		}
	}
}

func TestADayIsReadAsTheTextWritesIt(t *testing.T) {
	date := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct{ quote, day, not string }{
		{"14 April to 15 May", "", "2027-04-14 2027-05-15 2027-04-15"},
		{"14. September und 15. Dezember", "", "2027-09-14 2027-12-15"},
		{"14 mars et 15 avril", "", "2027-03-14 2027-04-15"},
		{"14 marca i 15 kwietnia", "", "2027-03-14 2027-04-15"},
		{"14 January-15 January", "", "2027-01-14 2027-01-15"},
		{"14. Januar/15. Januar", "", "2027-01-14 2027-01-15"},
		{"14 stycznia–15 stycznia", "", "2027-01-14 2027-01-15"},
		{"14.-15. Januar", "", "2027-01-14 2027-01-15"},
		{"14-15 January", "", "2027-01-14 2027-01-15"},
		{"January 14-15", "", "2027-01-14 2027-01-15"},
		{"January 14th and 15th", "", "2027-01-14"},
		{"1月14日-15日", "", "2027-01-14"},
		{"1月14日と15日", "", "2027-01-14"},
		{"1月14日(木)から15日まで", "", "2027-01-14"},
		{"1월 14일-15일", "", "2027-01-14"},
		{"令和9年1月14日 遠足", "2027-01-14", "2027-01-09"},
		{"27年1月14日", "2027-01-14", "2027-01-27"},
		{"3年 1月14日 遠足", "2027-01-14", "2027-01-03"},
		{"5학년 1월 14일", "2027-01-14", "2027-01-05"},
		{"Sat 9 Feb", "2027-02-09", "2027-09-09"},
		{"Sat 14 Nov", "2027-11-14", "2027-09-14"},
		{"mar 9 feb", "2027-02-09", "2027-03-09"},
		{"Sept 9", "2027-09-09", ""},
		{"Sept 3, 2027", "2027-09-03", ""},
		{"9 de ene de 2027", "2027-01-09", ""},
		{"14 de jun de 2027", "2027-06-14", ""},
		{"14 Januar (2028)", "", "2027-01-14"},
		{"14 Jan 10 Uhr", "2027-01-14", "2027-01-10"},
		{"Januar 14 - 15 Uhr", "", "2027-01-15"},
		{"14. Januar - 15 Uhr", "2027-01-14", ""},
		{"U14 January", "", "2027-01-14"},
		{"January 14, 15:30", "2027-01-14", "2027-01-15"},
	} {
		if c.day != "" {
			day, _ := time.Parse(time.DateOnly, c.day)
			if ok, _ := shownDay(c.quote, day, date); !ok {
				t.Errorf("%q does not show %s: %v", c.quote, c.day, writtenDays(c.quote))
			}
		}
		for not := range strings.FieldsSeq(c.not) {
			day, _ := time.Parse(time.DateOnly, not)
			if ok, _ := shownDay(c.quote, day, date); ok {
				t.Errorf("%q shows %s: %v", c.quote, not, writtenDays(c.quote))
			}
		}
	}
}

func TestATimeIsReadAsTheTextWritesIt(t *testing.T) {
	for quote, want := range map[string]string{
		"Ausflug am 3. Mai":                    "",
		"Ausflug am 9. Januar in den Zoo":      "",
		"Sa 9. Januar":                         "",
		"Ausflug am 9. Dezember, 15.30 Uhr":    "15:30",
		"15h 14 mai":                           "",
		"à 10 euros":                           "",
		"at 9 euros":                           "",
		"at 5 Main Street":                     "",
		"at 3 km":                              "",
		"o 5 zł taniej":                        "",
		"в 5 классе":                           "",
		"alle 9 Kinder":                        "",
		"غرفة 3 م":                             "",
		"Bus 5 Sa":                             "",
		"上午9点30分":                              "09:30",
		"上午9点":                                 "09:00",
		"上午9人":                                 "",
		"14 January, 5 pm":                     "17:00",
		"14 enero, 5 p. m.":                    "17:00",
		"Es beginnt um 9.":                     "09:00",
		"Thursday 14 January at 9, in the gym": "09:00",
	} {
		var got []string
		for _, c := range writtenTimes(quote) {
			got = append(got, c.times...)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q is read as %v, want %q", quote, got, want)
		}
	}
}

func TestACorrectionThatNamesTwoValuesGroundsNeither(t *testing.T) {
	ref := time.Date(2027, 1, 14, 0, 0, 0, 0, time.UTC)
	for _, c := range []Correction{
		{Field: "day", Value: "2027-01-15", Words: "15日ではなく16日"},
		{Field: "day", Value: "2027-01-16", Words: "15日ではなく16日"},
		{Field: "day", Value: "2027-01-15", Words: "15時ではなく16時"},
		{Field: "start", Value: "16:00", Words: "15時ではなく16時"},
		{Field: "start", Value: "09:00", Words: "am 9. Januar"},
		{Field: "start", Value: "09:00", Words: "am 9."},
		{Field: "start", Value: "15:00", Words: "14 na 15"},
	} {
		if c.Shown(ref) {
			t.Errorf("%q grounds %s %s", c.Words, c.Field, c.Value)
		}
	}
}
