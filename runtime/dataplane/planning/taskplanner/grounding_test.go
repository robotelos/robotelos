// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import (
	"encoding/json"
	"strings"
	"testing"
)

// A model that is asked to label where each value came from can label a number it made up as the person's own, or as inferred with a
// confidence of its own choosing. Measured against a real model (qwen3:8b, "Reserviere einen Tisch um halb acht"): the party size was
// made up and labelled "inferred" with 0.8. The code cannot read the person's language, and it does not try to: it holds no list of
// words. It asks the model to copy the words of the request that give the number, and checks that those words are in the request. A
// number whose words are not there, or that has none, is a guess, and a guess is asked about with the number offered (AskConfirm).
// Only numbers are held to this: they are where a made-up value does harm.

func planWithQuote(partySize, source, confidence, quote string) json.RawMessage {
	prov := `{"party_size":{"source":"` + source + `","confidence":` + confidence + `,"quote":"` + quote + `"},"time":{"source":"user","confidence":1}}`
	return planWith(`{"party_size":`+partySize+`,"time":"19:30"}`, prov)
}

func decideWith(t *testing.T, request string, raw json.RawMessage) Decision {
	t.Helper()
	return NextPlanningFor([]json.RawMessage{raw}, bookCatalog(t), When{Request: request})
}

func TestANumberWhoseWordsAreInTheRequestIsTheUsersOwn(t *testing.T) {
	for name, tc := range map[string]struct{ request, quote, value string }{
		"digits":              {"Book a table for 2 at 19:30", "for 2", "2"},
		"a word in English":   {"Book a table for two at 19:30", "for two", "2"},
		"a word in German":    {"Wir sind zu dritt und wollen um 19:30 essen", "zu dritt", "3"},
		"a word in Japanese":  {"二人で19:30に予約したい", "二人", "2"},
		"another capital":     {"Book a table for Two at 19:30", "for two", "2"},
		"a quote with spaces": {"Book a table for four at 19:30", "  for four ", "4"},
	} {
		t.Run(name, func(t *testing.T) {
			if d := decideWith(t, tc.request, planWithQuote(tc.value, "user", "1", tc.quote)); d.Kind != DecidePlan {
				t.Fatalf("a number the person wrote was asked about again: %+v", d)
			}
		})
	}
}

func TestANumberWithoutWordsInTheRequestIsAGuess(t *testing.T) {
	for name, tc := range map[string]struct{ source, confidence, quote string }{
		"labelled as the user's, with no quote": {"user", "1", ""},
		"inferred with 0.8, with no quote":      {"inferred", "0.8", ""},
		"a quote that is not in the request":    {"user", "1", "for two"},
	} {
		t.Run(name, func(t *testing.T) {
			d := decideWith(t, "Reserviere einen Tisch um halb acht", planWithQuote("2", tc.source, tc.confidence, tc.quote))
			if d.Kind != DecideClarify || !d.FromSlots || len(d.Asks) != 1 {
				t.Fatalf("a made-up number was taken as the person's: %+v", d)
			}
			a := d.Asks[0]
			if a.Field != "party_size" || a.Reason != AskConfirm || string(a.Assumed) != "2" || a.Step != "b" {
				t.Errorf("the ask = %+v, want a confirmation of party_size with the guess 2, for step b", a)
			}
			if len(d.Proposal.Steps) != 1 {
				t.Errorf("the plan is kept, so that it can be adopted with the open slot")
			}
		})
	}
}

// A number written in digits is in the request whatever the language around it, and needs no quote. A number inside another number is not
// that number: 2 is not in 12:20.
func TestDigitsInTheRequestNeedNoQuote(t *testing.T) {
	if d := decideWith(t, "Tisch für 2 um halb acht", planWithQuote("2", "user", "1", "")); d.Kind != DecidePlan {
		t.Fatalf("the digit 2 is in the request: %+v", d)
	}
	if d := decideWith(t, "Book a table at 12:20", planWithQuote("2", "user", "1", "")); d.Kind != DecideClarify {
		t.Fatalf("the 2 of 12:20 was taken as the party size: %+v", d)
	}
}

// A model that quotes the right words for a different number is caught by the digits only when the number is written in digits; for a
// word it is not, and that is the limit of the check: it stops a number nobody wrote, not a misreading of what was written.
func TestAQuoteDoesNotProveThatTheNumberIsTheOneItGives(t *testing.T) {
	if d := decideWith(t, "Book a table for four at 19:30", planWithQuote("2", "user", "1", "for four")); d.Kind != DecidePlan {
		t.Skip("known limit: the words are in the request, and the code does not read what number they say")
	}
}

// A derived number is the model's computation from what the person wrote, and the labels have their own rules.
func TestADerivedNumberIsNotHeldToTheWordsOfTheRequest(t *testing.T) {
	if d := decideWith(t, "a table for the whole family at 19:30", planWithQuote("4", "derived", "0.9", "")); d.Kind != DecidePlan {
		t.Fatalf("a derived number was asked about: %+v", d)
	}
}

func TestATextIsNotHeldToTheWordsOfTheRequest(t *testing.T) {
	// The time is a string and is labelled "user" although the request says "halb acht": free values may be a paraphrase.
	if d := decideWith(t, "Tisch für zwei um halb acht", planWithQuote("2", "user", "1", "für zwei")); d.Kind != DecidePlan {
		t.Fatalf("a string was held to the words of the request: %+v", d)
	}
}

func TestWithoutARequestNothingIsChecked(t *testing.T) {
	if d := NextPlanningFor([]json.RawMessage{planWithQuote("2", "user", "1", "")}, bookCatalog(t), When{}); d.Kind != DecidePlan {
		t.Fatalf("no request was given, so there is nothing to compare with: %+v", d)
	}
}

// The words of the person's answer are part of the request the planner reads (RequestWithAnswers), so a number given in an answer is
// the person's own.
func TestANumberFromAnAnswerIsTheUsersOwn(t *testing.T) {
	request := RequestWithAnswers("Reserviere einen Tisch um halb acht", []string{"wir sind vier Personen"})
	if d := decideWith(t, request, planWithQuote("4", "user", "1", "vier Personen")); d.Kind != DecidePlan {
		t.Fatalf("a number the person gave in an answer was asked about again: %+v", d)
	}
}

// A label of the earlier form has no quote. It is the same as an empty quote: a number nobody can show in the request is a guess.
func TestALabelWithoutAQuoteIsReadAsEmpty(t *testing.T) {
	a, err := DecodeAnswer(planWith(`{"party_size":2,"time":"19:30"}`, allUser))
	if err != nil || a.Plan == nil || a.Plan.Steps[0].Provenance["party_size"].Quote != "" {
		t.Fatalf("%v %+v", err, a)
	}
	if _, err := DecodeAnswer(planWithQuote("2", "user", "1", "for two")); err != nil {
		t.Fatalf("a quote is part of a label: %v", err)
	}
}

// Measured against a real model (qwen3:8b), "Please book a table for tonight at 19:00 and a taxi.": it gave the taxi the time 19:00 and
// quoted "at 19:00" for it, the words that give the time of the table. The quote is in the request, so the check of a quote passed, and
// the taxi had no open value and was booked at the hour of the table before the person was asked. A stretch of the request that is there
// once cannot give the value of two steps: the second is a guess, and is asked about. The code reads no word for this; it counts.

func twoQuotedSteps(quote1, quote2 string) json.RawMessage {
	// The two steps differ in their time: two equal bookings are a fault of their own (DuplicateEffects) and not what these tests are about.
	step := func(key, quote, time string) string {
		return `{"key":"` + key + `","capability":"x.book","input":{"party_size":2,"time":"` + time + `"},"provenance":{` +
			`"party_size":{"source":"user","confidence":1,"quote":"` + quote + `"},"time":{"source":"user","confidence":1,"quote":"` + quote + `"}}}`
	}
	return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book"},"steps":[` + step("first", quote1, "19:00") + `,` + step("second", quote2, "20:00") + `]}`)
}

func TestAStretchOfTheRequestThatIsThereOnceDoesNotGiveTheValuesOfTwoSteps(t *testing.T) {
	d := NextPlanningFor([]json.RawMessage{twoQuotedSteps("for 2 at 19:00", "for 2 at 19:00")}, bookCatalog(t), When{Request: "Book a table for 2 at 19:00 and a taxi"})
	if d.Kind != DecideClarify || !d.FromSlots {
		t.Fatalf("the second step took the words of the first: %+v", d)
	}
	for _, a := range d.Asks {
		if a.Step != "second" || a.Reason != AskConfirm {
			t.Errorf("only the second step is asked, with its guess to confirm: %+v", d.Asks)
		}
	}
	if len(d.Asks) == 0 {
		t.Fatalf("nothing was asked: %+v", d)
	}
}

// Two steps may have the same words when the request has them twice, and one step may use its words for two of its own values.
func TestTheSameWordsAreAllowedWhereTheRequestHasThemAsOftenAsTheyAreUsed(t *testing.T) {
	if d := NextPlanningFor([]json.RawMessage{twoQuotedSteps("at 19:00", "at 19:00")}, bookCatalog(t), When{Request: "A table at 19:00 for 2, and a taxi at 19:00 for 2"}); d.Kind != DecidePlan {
		t.Errorf("the words are in the request twice, and used twice: %+v", d)
	}
	if d := NextPlanningFor([]json.RawMessage{twoQuotedSteps("for 2 at 19:00", "taxi at 19:00")}, bookCatalog(t), When{Request: "Book a table for 2 at 19:00 and a taxi at 19:00"}); d.Kind != DecidePlan {
		t.Errorf("different words for each step: %+v", d)
	}
	// One step quotes the same words for its two values.
	one := planWith(`{"party_size":2,"time":"19:00"}`, `{"party_size":{"source":"user","confidence":1,"quote":"for 2 at 19:00"},"time":{"source":"user","confidence":1,"quote":"for 2 at 19:00"}}`)
	if d := NextPlanningFor([]json.RawMessage{one}, bookCatalog(t), When{Request: "Book a table for 2 at 19:00"}); d.Kind != DecidePlan {
		t.Errorf("one step may use its words for two of its own values: %+v", d)
	}
}

// A day is shared by the steps of one request ("on Friday" is the day of the table and of the taxi), so the words that name it are not
// taken from the first step by the second. The time of a step is not shared that way and stays checked.
func TestTheWordsThatNameTheDayCanBeUsedByEveryStep(t *testing.T) {
	l := newQuoteLedger("A table and a taxi on Friday at 19:00")
	prov := map[string]FieldSource{"date": {Source: SourceDerived, Quote: "Friday"}, "time": {Source: SourceUser, Quote: "at 19:00"}}
	filled := func() []Slot {
		return []Slot{{Field: "date", Status: SlotFilled}, {Field: "time", Status: SlotFilled}}
	}
	day := map[string]json.RawMessage{"date": json.RawMessage(`"2030-06-14"`)}
	if got := statuses(l.check("table", "x.book", prov, filled(), day, dayOnly)); got["date"] != SlotFilled || got["time"] != SlotFilled {
		t.Fatalf("the first step: %v", got)
	}
	got := statuses(l.check("taxi", "x.taxi", prov, filled(), day, dayOnly))
	if got["date"] != SlotFilled {
		t.Errorf("the day is shared and was taken as a guess: %v", got)
	}
	if got["time"] != SlotLowConfidence {
		t.Errorf("the time is not shared and its words are in the request once: %v", got)
	}
}

// A required day the request does not show is a guess. Measured with qwen3:8b: "Book a table for two at 19:00" came back with the
// date of tomorrow, labelled "derived" with the quote "tomorrow", words the request does not have. The quote is the model's proof, so
// a day whose quote is not in the request, or has none, is asked about with the day offered. The code reads no word of any language.
func TestADayTheRequestDoesNotShowIsAGuess(t *testing.T) {
	cat := dateCatalog(t)
	day := func(source, quote string) json.RawMessage {
		return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Do"},"steps":[{"key":"a","capability":"x.do","input":{"d":"2026-11-18"},"provenance":{"d":{"source":"` + source + `","confidence":0.95,"quote":"` + quote + `"}}}]}`)
	}
	for name, tc := range map[string]struct {
		request, source, quote string
		guess                  bool
	}{
		"words that are not in the request": {"Do it at 19:00", "derived", "tomorrow", true},
		"no words at all":                   {"Do it at 19:00", "derived", "", true},
		"words in the request":              {"Do it tomorrow at 19:00", "derived", "tomorrow", false},
		"words in another language":         {"Mach es morgen um 19:00", "derived", "morgen", false},
		"a date written out":                {"Do it on 2026-11-18", "user", "2026-11-18", false},
	} {
		t.Run(name, func(t *testing.T) {
			d := NextPlanningFor([]json.RawMessage{day(tc.source, tc.quote)}, cat, When{Request: tc.request})
			if tc.guess {
				if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Field != "d" || d.Asks[0].Reason != AskConfirm {
					t.Fatalf("a day nobody wrote was taken as the person's: %+v", d)
				}
				return
			}
			if d.Kind != DecidePlan {
				t.Fatalf("a day the person named was asked about: %+v", d)
			}
		})
	}
}

// A free text that is the whole request has taken nothing out of it. Measured with qwen3:8b: "Remind me tomorrow at 9" came back with the
// text "Remind me tomorrow at 9", its quote the same words, which are in the request, so the quote check passes. When another value of the
// step already leans on words of the request, a text that is the request as a whole is not what the person wants remembered: it is missing.
// Nothing here reads a word: the text is compared with the request, not with a list.
func TestATextThatIsTheWholeRequestIsMissing(t *testing.T) {
	def := CapabilityDef{
		ID: "n.remind", Version: "1", Description: "Reminds.", Kind: KindAction, Approval: AskUnattended,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"at", "text"},
			"properties": map[string]any{
				"at":   map[string]any{"type": "string", "format": "local-date-time"},
				"text": map[string]any{"type": "string", "maxLength": 200.0},
			},
		},
		Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"},
	}
	cat, err := NewRegistry(def)
	if err != nil {
		t.Fatal(err)
	}
	plan := func(text, textQuote string) json.RawMessage {
		return json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"r","capability":"n.remind","input":{"at":"2026-11-18T09:00:00","text":"` + text + `"},"provenance":{"at":{"source":"derived","confidence":1,"quote":"tomorrow at 9"},"text":{"source":"user","confidence":1,"quote":"` + textQuote + `"}}}]}`)
	}
	for name, tc := range map[string]struct {
		request, text, quote string
		missing              bool
	}{
		"the text is the request":        {"Remind me tomorrow at 9", "Remind me tomorrow at 9", "Remind me tomorrow at 9", true},
		"the same in other capitals":     {"Remind me tomorrow at 9", "remind me tomorrow at 9", "remind me tomorrow at 9", true},
		"the text is what is to be done": {"Remind me tomorrow at 9 to call mom", "call mom", "call mom", false},
		// 9:00 is in the request: the check asks back a time nobody said.
		"a text of its own, in German": {"Erinnere mich morgen um 9:00 an die Miete", "die Miete", "die Miete", false},
	} {
		t.Run(name, func(t *testing.T) {
			d := NextPlanningFor([]json.RawMessage{plan(tc.text, tc.quote)}, cat, When{Request: tc.request})
			if tc.missing {
				if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Field != "text" || d.Asks[0].Reason != AskMissing {
					t.Fatalf("a text that took nothing from the request was accepted: %+v", d)
				}
				return
			}
			if d.Kind != DecidePlan {
				t.Fatalf("a text the person gave was asked about: %+v", d)
			}
		})
	}
}

// "um 9" carries no marker the check knows, and the quote with its digit shows the time (issue 129). A quote without the hour is asked back,
// and the text the person gave ("die Miete") stays as it is.
func TestAGermanTimeIsShownByTheDigitsOfItsQuote(t *testing.T) {
	def := CapabilityDef{
		ID: "n.remind", Version: "1", Description: "Reminds.", Kind: KindAction, Approval: AskUnattended,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"at", "text"},
			"properties": map[string]any{
				"at":   map[string]any{"type": "string", "format": "local-date-time"},
				"text": map[string]any{"type": "string", "maxLength": 200.0},
			},
		},
		Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"},
	}
	cat, err := NewRegistry(def)
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Remind"},"steps":[{"key":"r","capability":"n.remind","input":{"at":"2026-11-18T09:00:00","text":"die Miete"},"provenance":{"at":{"source":"derived","confidence":1,"quote":"morgen um 9"},"text":{"source":"user","confidence":1,"quote":"die Miete"}}}]}`)
	d := NextPlanningFor([]json.RawMessage{raw}, cat, When{Request: "Erinnere mich morgen um 9 an die Miete"})
	if d.Kind != DecidePlan {
		t.Fatalf("the quote shows the time: %+v", d)
	}
	raw = json.RawMessage(strings.Replace(string(raw), "morgen um 9", "morgen", 1))
	d = NextPlanningFor([]json.RawMessage{raw}, cat, When{Request: "Erinnere mich morgen an die Miete"})
	if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Field != "at" || d.Asks[0].Reason != AskConfirm {
		t.Fatalf("a time nobody said is asked back, and only the time: %+v", d)
	}
}

// Words that two steps share are not a conflict when both steps hold the same value: "for two" gives the party of the table at 19:00
// and of the second choice at 20:00. Measured with qwen3:8b: a correct plan with a second choice was asked about, six cases in a row.
// The ledger is there for different values that lean on one set of words (the taxi at the hour of the table).
func TestTwoStepsThatHoldTheSameValueMayShareTheWordsThatGiveIt(t *testing.T) {
	step := func(key, at string) string {
		return `{"key":"` + key + `","capability":"x.book","input":{"party_size":2,"time":"` + at + `"},"provenance":{"party_size":{"source":"user","confidence":1,"quote":"for two"},"time":{"source":"user","confidence":1,"quote":"at ` + at + `"}}}`
	}
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book"},"steps":[` + step("a", "19:00") + `,` + step("b", "20:00") + `]}`)
	if d := decideWith(t, "Book a table for two at 19:00, or at 20:00 if that is full", raw); d.Kind != DecidePlan {
		t.Fatalf("the same party in both steps was asked about: %+v", d)
	}
	// The same words for a different value are still a guess: the second step has taken the party of the first.
	other := strings.Replace(step("b", "20:00"), `"party_size":2`, `"party_size":4`, 1)
	raw = json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book"},"steps":[` + step("a", "19:00") + `,` + other + `]}`)
	if d := decideWith(t, "Book a table for two at 19:00, or at 20:00 if that is full", raw); d.Kind != DecideClarify {
		t.Fatalf("another party that leans on the same words was accepted: %+v", d)
	}
}

// The words of a day are shared only by steps that carry the same day. A taxi that quotes "Friday" and carries Saturday has taken the words
// of the table: it is a guess, however the request is worded (found by the review of d3ea87a).
func TestADayThatDiffersFromTheOneTheWordsGaveToAnotherStepIsAGuess(t *testing.T) {
	l := newQuoteLedger("A table on Friday and a taxi on Saturday")
	prov := map[string]FieldSource{"date": {Source: SourceDerived, Quote: "Friday"}}
	filled := func() []Slot { return []Slot{{Field: "date", Status: SlotFilled}} }
	l.check("table", "x.book", prov, filled(), map[string]json.RawMessage{"date": json.RawMessage(`"2030-06-14"`)}, dayOnly)
	if got := statuses(l.check("taxi", "x.taxi", prov, filled(), map[string]json.RawMessage{"date": json.RawMessage(`"2030-06-15"`)}, dayOnly)); got["date"] != SlotLowConfidence {
		t.Errorf("the taxi carries another day than the words it quotes gave the table: %v", got)
	}
}

// The same words and the same value are one fact only inside one capability (the party of a table and of its second choice). The taxi that
// quotes the "at 19:00" of the table and carries the same 19:00 in a field of the same name is the case the ledger was built for: the
// person has not said when the taxi comes. Found by the review of the ledger change.
func TestAnotherCapabilityMayNotTakeTheWordsOfAStepEvenWithTheSameValue(t *testing.T) {
	taxi := bookingDef()
	taxi.ID = "x.taxi"
	taxi.InputSchema = map[string]any{
		"type": "object", "additionalProperties": false, "required": []any{"time"},
		"properties": map[string]any{"time": map[string]any{"type": "string", "minLength": 5.0, "maxLength": 5.0}},
	}
	cat, err := NewRegistry(bookingDef(), taxi)
	if err != nil {
		t.Fatal(err)
	}
	raw := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book"},"steps":[
	  {"key":"table","capability":"x.book","input":{"party_size":2,"time":"19:00"},"provenance":{"party_size":{"source":"user","confidence":1,"quote":"for 2"},"time":{"source":"user","confidence":1,"quote":"at 19:00"}}},
	  {"key":"ride","capability":"x.taxi","input":{"time":"19:00"},"provenance":{"time":{"source":"user","confidence":1,"quote":"at 19:00"}}}]}`)
	d := NextPlanningFor([]json.RawMessage{raw}, cat, When{Request: "Book a table for 2 at 19:00 and a taxi"})
	if d.Kind != DecideClarify || len(d.Asks) != 1 || d.Asks[0].Step != "ride" || d.Asks[0].Field != "time" {
		t.Fatalf("the taxi took the hour of the table: %+v", d)
	}
}

var dayOnly = map[string]bool{"date": true}

// In a revision the request is only the words of the change ("make it 19:00 instead"). The day of a step that is planned again was
// quoted from the original request, so the quote has to be looked for there too, or every revised booking asks about its day again.
func TestARevisionChecksTheQuotesAgainstTheOriginalRequestAndTheChange(t *testing.T) {
	cat := dateCatalog(t)
	old := Plan{Goal: PlanGoal{Statement: "Do it on Friday"}, Steps: []Step{{Key: "old", Capability: "x.do", Input: json.RawMessage(`{"d":"2026-11-20"}`)}}}
	answer := json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Do it on Friday"},"steps":[
	  {"key":"new","capability":"x.do","input":{"d":"2026-11-20"},"provenance":{"d":{"source":"derived","confidence":1,"quote":"Friday"}}}]}`)
	d := NextRevisionStale([]json.RawMessage{answer}, cat, When{Request: "make it later", Now: tuesday(t), Zone: "Europe/Berlin"}, old, []string{"old"}, nil)
	if d.Kind != DecidePlan {
		t.Fatalf("a day quoted from the original request was asked about again: %+v", d)
	}
}

// A quote that differs from the request only in punctuation or spacing is still the person's words ("June 15 2030" for "June 15, 2030").
func TestAQuoteDiffersFromTheRequestOnlyInPunctuationAndSpacing(t *testing.T) {
	for quote, want := range map[string]bool{
		"June 15 2030":    true,
		"june  15,  2030": true,
		"15. Juni 2030":   false,
		"":                false,
	} {
		if got := quoteIsIn(quote, "Please book for June 15, 2030, at 7 p.m."); got != want {
			t.Errorf("%q: %v, want %v", quote, got, want)
		}
	}
	if !quoteIsIn("um 19 Uhr", "Reserviere einen Tisch um 19 Uhr.") || !quoteIsIn("二人で", "二人で予約したい") {
		t.Error("letters of any script must still match")
	}
}

// A time the planner wrote into a step but that the person never said is asked back, with the time on offer, and is not booked. The
// check reads digits and no word of any language (timequote.go).

func timeDefs() (CapabilityDef, CapabilityDef) {
	mk := func(id, field, format string) CapabilityDef {
		return CapabilityDef{
			ID: id, Version: "1", Description: "Does it.", Kind: KindAction, Approval: AskUnattended,
			InputSchema: map[string]any{
				"type": "object", "additionalProperties": false, "required": []any{field},
				"properties": map[string]any{field: map[string]any{"type": "string", "format": format}},
			},
			Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"},
		}
	}
	return mk("x.at", "t", "local-time"), mk("x.remind", "l", "local-date-time")
}

func timeStatus(t *testing.T, request, value string, prov map[string]FieldSource) SlotStatus {
	t.Helper()
	atDef, remindDef := timeDefs()
	def, field := atDef, "t"
	if strings.Contains(value, "T") {
		def, field = remindDef, "l"
	}
	in, _ := json.Marshal(map[string]string{field: value})
	slots := ClassifySlotsFor(def, in, prov, request)
	if len(slots) != 1 {
		t.Fatalf("slots = %+v", slots)
	}
	return slots[0].Status
}

func TestATimeTheRequestShowsIsTheUsersOwn(t *testing.T) {
	for _, tc := range []struct{ request, value, quote string }{
		{"Book a table at 8 pm", "20:00", "at 8 pm"},
		{"Book a table at 20:00", "20:00", ""}, // a colon is its own proof
		{"Book a table tonight 19:30", "19:30", "tonight"},
		{"Book a table at 7.30 pm", "19:30", "7.30 pm"},
		{"Book a table at 12:30 am", "00:30", "at 12:30 am"},
		{"Book a table 8pm", "20:00", "8pm"},
		{"Book a table at 8 o'clock", "08:00", "at 8 o'clock"},
		{"Book a table at 9", "09:00", "at 9"},
		{"Tisch um 19 Uhr", "19:00", "um 19 Uhr"},
	} {
		prov := map[string]FieldSource{"t": {Source: SourceUser, Confidence: new(1.0), Quote: tc.quote}}
		if got := timeStatus(t, tc.request, tc.value, prov); got != SlotFilled {
			t.Errorf("%q shows %s but it was asked: %s", tc.request, tc.value, got)
		}
	}
}

// A time in words only is asked back in every language alike: no list of the words of one language makes it better understood than another.
func TestATimeInWordsOnlyIsAskedBackInEveryLanguage(t *testing.T) {
	for _, tc := range []struct{ request, value, quote string }{
		{"Book a table at half past seven", "19:30", "at half past seven"},
		{"Book a table at noon", "12:00", "at noon"},
		{"Tisch um halb acht", "19:30", "um halb acht"},
		{"Une table à midi", "12:00", "à midi"},
	} {
		prov := map[string]FieldSource{"t": {Source: SourceUser, Confidence: new(1.0), Quote: tc.quote}}
		if got := timeStatus(t, tc.request, tc.value, prov); got != SlotLowConfidence {
			t.Errorf("%q: %s", tc.request, got)
		}
	}
}

func TestATimeNobodySaidIsAskedBackWhateverItsLabel(t *testing.T) {
	user := map[string]FieldSource{"t": {Source: SourceUser, Confidence: new(1.0)}}
	derived := map[string]FieldSource{"t": {Source: SourceDerived, Confidence: new(1.0)}}
	sure := map[string]FieldSource{"t": {Source: SourceInferred, Confidence: new(0.9)}}
	for name, tc := range map[string]struct {
		request, value string
		prov           map[string]FieldSource
	}{
		"no words, no label":                  {"Book a table for two", "19:54", nil},
		"no words, labelled user":             {"Book a table for two", "19:54", user},
		"no words, labelled derived":          {"Book a table for two", "19:54", derived},
		"no words, inferred above threshold":  {"Book a table for two", "19:54", sure},
		"12 am is midnight":                   {"Book a table at 12 am", "00:30", nil},
		"7 am is not 19:00":                   {"Book a table at 7 am", "19:00", nil},
		"minutes need their own words":        {"Book a table at 8 pm", "20:30", nil},
		"a party size is not an hour":         {"Book a table for 8 people", "20:00", nil},
		"a table for 8 at a name":             {"a table for 8 at Luigi's", "20:00", nil},
		"a day of the month is not an hour":   {"Book on the 5th at 7", "05:00", nil},
		"a date is not a time":                {"Book on 5.12", "05:12", nil},
		"a word that is not a number":         {"Book at amsterdam", "00:00", nil},
		"the wrong hour in another half":      {"Book at 8 pm", "08:00", nil},
		"a quote does not show the time":      {"Book a table for two", "19:54", map[string]FieldSource{"t": {Source: SourceUser, Confidence: new(1.0), Quote: "for two"}}},
		"a time that is nothing like a clock": {"Book at noon", "banana", nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := timeStatus(t, tc.request, tc.value, tc.prov); got != SlotLowConfidence && got != SlotInvalid {
				t.Fatalf("a time nobody said was taken: %s", got)
			}
		})
	}
}

func TestAnInventedTimeIsAConfirmationWithTheTimeOnOffer(t *testing.T) {
	atDef, _ := timeDefs()
	slots := ClassifySlotsFor(atDef, json.RawMessage(`{"t":"19:54"}`), nil, "Book a table for two")
	if len(slots) != 1 || slots[0].Status != SlotLowConfidence {
		t.Fatalf("%+v", slots)
	}
	asks := Asks("x.at", slots, json.RawMessage(`{"t":"19:54"}`))
	if len(asks) != 1 || asks[0].Reason != AskConfirm || string(asks[0].Assumed) != `"19:54"` {
		t.Errorf("asks = %+v", asks)
	}
}

func TestADefaultTimeIsLeftToItsLabelAndANumberIsNotATime(t *testing.T) {
	def := CapabilityDef{
		ID: "x.mix", Version: "1", Description: "Does it.", Kind: KindAction, Approval: AskUnattended,
		InputSchema: map[string]any{
			"type": "object", "additionalProperties": false, "required": []any{"t", "n"},
			"properties": map[string]any{
				"t": map[string]any{"type": "string", "format": "local-time"},
				"n": map[string]any{"type": "string", "maxLength": 20.0},
			},
		},
		Outputs: []string{"status"}, Outcome: &Outcome{Field: "status", Op: "exists"},
	}
	prov := map[string]FieldSource{"t": {Source: SourceDefault}}
	st := statuses(ClassifySlotsFor(def, json.RawMessage(`{"t":"19:54","n":"19:54 x"}`), prov, "hello"))
	if st["t"] != SlotMissing {
		t.Errorf("a default stays what its label makes it: %v", st)
	}
	st = statuses(ClassifySlotsFor(def, json.RawMessage(`{"t":"19:54","n":"19:54 x"}`), nil, "hello"))
	if st["n"] != SlotFilled {
		t.Errorf("a text with no time format is not held to the words: %v", st)
	}
}

func TestADateTimeNeedsItsTimeOfDayShown(t *testing.T) {
	if got := timeStatus(t, "Remind me on Friday at 9 am", "2026-11-18T09:00:00", map[string]FieldSource{"l": {Source: SourceDerived, Confidence: new(1.0), Quote: "Friday at 9 am"}}); got != SlotFilled {
		t.Errorf("the time of the value is shown: %s", got)
	}
	if got := timeStatus(t, "Remind me on Friday", "2026-11-18T09:00:00", nil); got != SlotLowConfidence {
		t.Errorf("no time of day was said: %s", got)
	}
	if !TimeSaid("2026-11-18T09:00:45", "Remind me at 9 am", "Remind me at 9 am", Taken{}) || !TimeSaid("2026-11-18 09:00", "Remind me at 9 am", "Remind me at 9 am", Taken{}) {
		t.Error("seconds never need to be said")
	}
	if got := timeStatus(t, "Remind me at 9 am", "2026-11-18", nil); got == SlotFilled {
		t.Errorf("a value with no time of day cannot be shown: %s", got)
	}
}
