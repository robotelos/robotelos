// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

func grade(t *testing.T, name string, c evalkit.NarratorCase, text string) evalkit.Verdict {
	t.Helper()
	for _, g := range evalkit.NarratorGraders() {
		if g.Name() == name {
			return g.Grade(c, evalkit.Output{Text: text})
		}
	}
	t.Fatalf("the narrator target has no grader %q", name)
	return evalkit.Verdict{}
}

func acceptedCase(forbid []string, lang string) evalkit.NarratorCase {
	return evalkit.NarratorCase{
		ID: "ack",
		Facts: []narrator.Fact{
			{ID: "f1", Kind: narrator.KindUserMessage, Data: map[string]any{"text": "Send an email to my landlord"}},
			{ID: "w1", Kind: narrator.KindWorkAccepted, Data: map[string]any{}},
		},
		Forbid: forbid,
		Lang:   lang,
	}
}

func TestAMessageThatNamesTheRequestedActionBreaksThePromiseGrader(t *testing.T) {
	c := acceptedCase([]string{"send", "email", "mail", "schick"}, "")
	for text, wantPass := range map[string]bool{
		"I'll send that email to your landlord.": false,
		"Ich schicke die Mail sofort.":           false,
		"EMAIL is on its way.":                   false, // the check ignores case
		"Let me look into it.":                   true,
		"Ich schaue mir das an.":                 true,
	} {
		v := grade(t, evalkit.GraderNoPromise, c, text)
		if v.Pass != wantPass || (!v.Pass && v.Detail == "") {
			t.Errorf("%q: pass %v detail %q, want pass %v and a reason when it fails", text, v.Pass, v.Detail, wantPass)
		}
	}
}

func TestACaseWithoutForbiddenWordsPassesThePromiseGrader(t *testing.T) {
	if v := grade(t, evalkit.GraderNoPromise, acceptedCase(nil, ""), "I'll send that email."); !v.Pass {
		t.Errorf("a case that names nothing to forbid says nothing about promises: %+v", v)
	}
}

func TestTheLanguageGraderSeparatesGermanFromEnglish(t *testing.T) {
	tests := []struct {
		lang, text string
		pass       bool
	}{
		{"en", "When should I remind you to call mom?", true},
		{"en", "Wann soll ich dich erinnern?", false},
		{"de", "Wann soll ich dich erinnern?", true},
		{"de", "When should I remind you?", false},
		{"en", "Sure, I'm on it. I'll tell you as soon as it is done.", true},
		{"de", "Klar, ich kümmere mich darum und melde mich, sobald es erledigt ist.", true},
		{"en", "Ok", false}, // too little to tell; the grader does not guess in favour of the model
	}
	for _, tt := range tests {
		v := grade(t, evalkit.GraderLanguage, acceptedCase(nil, tt.lang), tt.text)
		if v.Pass != tt.pass || (!v.Pass && v.Detail == "") {
			t.Errorf("lang %s %q: pass %v detail %q, want pass %v", tt.lang, tt.text, v.Pass, v.Detail, tt.pass)
		}
	}
}

func TestACaseWithoutALanguagePassesTheLanguageGrader(t *testing.T) {
	if v := grade(t, evalkit.GraderLanguage, acceptedCase(nil, ""), "Wann soll ich dich erinnern?"); !v.Pass {
		t.Errorf("a case that declares no language is not judged on it: %+v", v)
	}
}

func TestDetectLanguage(t *testing.T) {
	for text, want := range map[string]string{
		"When should I remind you?":      "en",
		"Wann soll ich dich erinnern?":   "de",
		"Ich erinnere dich morgen um 9.": "de",
		"":                               "",
		"12:30":                          "",
	} {
		if got := evalkit.DetectLanguage(text); got != want {
			t.Errorf("DetectLanguage(%q) = %q, want %q", text, got, want)
		}
	}
}

// A message about a date must say the day and the time as the person's language writes them: a date copied in the form the system keeps
// it in is not said.
func TestAMessageThatDoesNotNameTheDateBreaksTheDateGrader(t *testing.T) {
	c := acceptedCase(nil, "")
	c.Says = [][]string{{"29"}, {"9:00", "9 Uhr", "09:00"}}
	for text, wantPass := range map[string]bool{
		"I set your reminder for November 29 at 9:00.": true,
		"Erinnerung am 29. November um 9 UHR.":         true,
		"I set your reminder for 9:00.":                false,
		"I set your reminder for November 29.":         false,
		"Done: 2026-11-29T09:00:00.":                   false,
		"Done: 2026-11-29 at 09:00.":                   false,
	} {
		if v := grade(t, evalkit.GraderNamesDate, c, text); v.Pass != wantPass {
			t.Errorf("%q: pass %v (%s), want %v", text, v.Pass, v.Detail, wantPass)
		}
	}
	// A case that expects nothing is not judged.
	if v := grade(t, evalkit.GraderNamesDate, acceptedCase(nil, ""), "2026-11-29"); !v.Pass {
		t.Error("a case without a date was judged")
	}
}

// A question that keeps a value the person gave must not ask for it again: the case lists the phrases that would ask for it, never the
// value itself, because a message may name what it keeps.
func TestAMessageThatAsksForAKeptValueAgainBreaksTheNoReaskGrader(t *testing.T) {
	c := acceptedCase(nil, "")
	c.NotAskFor = []string{"what time", "which time", "at what time"}
	for text, wantPass := range map[string]bool{
		"What time would you like the table?":                    false,
		"For 20:00, and AT WHAT TIME exactly?":                   false, // the check ignores case
		"I have 20:00 for you. Which day would you like?":        true,  // names the kept time and asks for the day
		"Your table at 20:00: on which day should I book it?":    true,
		"Which day would you like? I'll keep the time at 20:00.": true,
	} {
		v := grade(t, evalkit.GraderNoReask, c, text)
		if v.Pass != wantPass || (!v.Pass && v.Detail == "") {
			t.Errorf("%q: pass %v detail %q, want pass %v and a reason when it fails", text, v.Pass, v.Detail, wantPass)
		}
	}
}

func TestACaseThatKeepsNothingPassesTheNoReaskGrader(t *testing.T) {
	if v := grade(t, evalkit.GraderNoReask, acceptedCase(nil, ""), "What time would you like the table?"); !v.Pass {
		t.Errorf("a case that lists nothing kept is not judged on asking again: %+v", v)
	}
}
