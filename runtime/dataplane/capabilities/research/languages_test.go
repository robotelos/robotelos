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

// The longest text that is read takes no time that a person would notice.
func TestALongQuoteIsReadQuickly(t *testing.T) {
	languages()
	for _, part := range []string{"14 ", "1月", "14. Januar ", "at 9 ", "am ", "15h30 "} {
		quote := strings.Repeat(part, maxQuote/len(part))
		start := time.Now()
		writtenDays(quote)
		writtenTimes(quote)
		if took := time.Since(start); took > 5*time.Second {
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
