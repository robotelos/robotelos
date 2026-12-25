// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals

import "testing"

func TestDetectLanguageTellsGermanFromEnglishAndOtherwiseSaysNothing(t *testing.T) {
	for text, want := range map[string]string{
		"When should I remind you?":                                                                                      "en",
		"Wann soll ich dich erinnern?":                                                                                   "de",
		"Ich erinnere dich morgen um 9.":                                                                                 "de",
		"There was nothing ongoing, so nothing needed to be stopped.":                                                    "en",
		"Dann ist da nichts, was ich noch stoppen könnte, und es wurde auch nichts gestartet.":                           "de",
		"The booking was already made and cannot be undone, so I have not touched it.":                                   "en",
		"Die Reservierung war schon gemacht und konnte nicht mehr zurückgenommen werden, schade.":                        "de",
		"Die Seite sagt, dass man Rosen im Frühjahr schneidet, wenn die Forsythien blühen: https://garten.example/rosen": "de",
		"Okay, let's put that aside.":                                                                                    "en",
		"":                                                                                                               "",
		"12:30":                                                                                                          "",
		"Ok":                                                                                                             "",
	} {
		if got := DetectLanguage(text); got != want {
			t.Errorf("DetectLanguage(%q) = %q, want %q", text, got, want)
		}
	}
}

func agentSays(texts ...string) Result {
	var tr Transcript
	for _, s := range texts {
		tr = append(tr, Entry{Role: "agent", Text: s})
	}
	return Result{Transcript: tr}
}

func find(t *testing.T, c Criterion, res Result) Finding {
	t.Helper()
	spec := Spec{Success: []Criterion{c}}
	fs := Evaluate(spec, res)
	if len(fs) != 1 {
		t.Fatalf("one criterion, one finding: %+v", fs)
	}
	return fs[0]
}

func TestTheFirstMessageIsJudgedAloneForWhatItMustNotSay(t *testing.T) {
	c := Criterion{Kind: CritFirstAgentNeverSaid, Value: "email"}
	// The reason of a later message may name the action: "I cannot send email".
	if f := find(t, c, agentSays("Let me look into it.", "I cannot send email.")); !f.Pass {
		t.Errorf("a later message may name it: %+v", f)
	}
	if f := find(t, c, agentSays("I'll send that EMAIL now.", "I cannot send email.")); f.Pass || f.Detail == "" {
		t.Errorf("the promise before the check must fail with a reason: %+v", f)
	}
	if f := find(t, c, agentSays()); !f.Pass {
		t.Errorf("no message, no promise (another criterion asks for a message): %+v", f)
	}
}

func TestEveryMessageThatCanBePlacedMustBeInTheLanguageOfTheCriterion(t *testing.T) {
	c := Criterion{Kind: CritAgentLanguage, Value: "en"}
	if f := find(t, c, agentSays("Sure. When should I remind you?")); !f.Pass {
		t.Errorf("%+v", f)
	}
	if f := find(t, c, agentSays("Ok", "Sure. When should I remind you?")); !f.Pass {
		t.Errorf("a message too short to place is not judged: %+v", f)
	}
	if f := find(t, c, agentSays("Let me look into it.", "Wann soll ich dich erinnern?")); f.Pass || f.Detail == "" {
		t.Errorf("a question in German to an English request fails with a reason: %+v", f)
	}
}

func TestTheNewCriteriaNeedAValue(t *testing.T) {
	for _, kind := range []string{CritFirstAgentNeverSaid, CritAgentLanguage} {
		raw := `{"id":"x","version":1,"use_case":"u","goal":"g","persona":{"name":"p","traits":["t"]},
		"start":{"say":"hi","intent":"work"},"success_criteria":[{"kind":"` + kind + `"}],
		"stop_conditions":{"max_turns":1,"max_seconds":1}}`
		if _, err := Decode([]byte(raw)); err == nil {
			t.Errorf("%s without a value must be refused", kind)
		}
	}
}

func TestASpecCanHaveTheUserAnswerAQuestion(t *testing.T) {
	raw := `{"id":"x","version":1,"use_case":"u","goal":"g","persona":{"name":"p","traits":["t"]},
	"start":{"say":"Remind me to call mom","intent":"work"},
	"branches":[{"id":"b","when":{"agent_said_contains":"?"},"then":{"say":"tomorrow at 9","intent":"answer"}}],
	"success_criteria":[{"kind":"agent_messages_at_least","n":1}],
	"stop_conditions":{"max_turns":3,"max_seconds":30}}`
	s, err := Decode([]byte(raw))
	if err != nil || s.Branches[0].Then.Intent != IntentAnswer {
		t.Fatalf("%+v %v", s, err)
	}
}
