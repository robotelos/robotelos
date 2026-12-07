// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evals_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// What must arrive right is a name, a number, a time or a date, not every word: a recognizer that
// drops "please" has not hurt the request, one that hears 19:30 as 9:30 has.
func TestEntitiesAreFoundInWhatWasHeardWhateverItsSpelling(t *testing.T) {
	for name, tc := range map[string]struct {
		entities []string
		heard    string
		missed   []string
	}{
		"all there":                  {[]string{"Rita Vogel", "19:30"}, "Hallo, hier ist Rita Vogel, ich komme um 19:30", nil},
		"case and punctuation":       {[]string{"Rita Vogel"}, "rita, vogel!", nil},
		"a time spoken with a space": {[]string{"19:30"}, "um 19 30 bitte", nil},
		"a time as one number":       {[]string{"19:30"}, "um 1930", nil},
		// The code reads no words of any language: a spec that wants a number heard as a digit or as a word lists its spellings, with "|".
		"a number the spec gives in words too":   {[]string{"2|two|zwei"}, "einen Tisch für zwei", nil},
		"a number heard as a digit":              {[]string{"two|2"}, "a table for 2", nil},
		"a word is not its digit without a spec": {[]string{"2"}, "a table for two", []string{"2"}},
		"alternatives that are all blank":        {[]string{" | "}, "x", nil},
		"none of the alternatives was heard":     {[]string{"2|two"}, "a table for three", []string{"2|two"}},
		"a wrong time":                           {[]string{"19:30"}, "um 9:30 bitte", []string{"19:30"}},
		"a misheard name":                        {[]string{"Rita Vogel"}, "Rita Fogel", []string{"Rita Vogel"}},
		"only part of a name":                    {[]string{"Rita Vogel"}, "Rita", []string{"Rita Vogel"}},
		"inside a longer word":                   {[]string{"2"}, "a table for 20", []string{"2"}},
		"nothing heard":                          {[]string{"Rita", "5"}, "", []string{"Rita", "5"}},
		"no entities":                            {nil, "anything", nil},
		"a blank entity is ignored":              {[]string{" "}, "x", nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := evals.EntitiesMissed(tc.entities, tc.heard)
			if strings.Join(got, "|") != strings.Join(tc.missed, "|") {
				t.Errorf("missed %q, want %q", got, tc.missed)
			}
		})
	}
}

func TestEntitiesBelongToWhatIsSpokenAndTheCriterionNeedsNoValue(t *testing.T) {
	ok := specJSON(`{"say":"Rita Vogel um 19:30","entities":["Rita Vogel","19:30"],"intent":"work"}`, "")
	s, err := evals.Decode(ok)
	if err != nil || len(s.Start.Entities) != 2 {
		t.Fatalf("entities: %v, %+v", err, s.Start)
	}
	for name, utt := range map[string]string{
		"entities on a tap":     `{"tap":{"option":"a"},"entities":["a"]}`,
		"entities on a hang-up": `{"hangup":true,"entities":["a"]}`,
		"a blank entity":        `{"say":"x","entities":[" "],"intent":"chat"}`,
		"too many entities":     `{"say":"x","entities":["1","2","3","4","5","6","7","8","9","10","11","12","13","14","15","16","17"],"intent":"chat"}`,
	} {
		if _, err := evals.Decode(specJSON(utt, "")); !errors.Is(err, evals.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	raw := strings.Replace(string(ok), `{"kind":"agent_messages_at_least","n":1}`, `{"kind":"entities_heard"}`, 1)
	if _, err := evals.Decode([]byte(raw)); err != nil {
		t.Errorf("entities_heard: %v", err)
	}
}

func spoken(said, heard string, entities ...string) evals.SpokenFact {
	return evals.SpokenFact{Said: said, Heard: heard, Entities: entities}
}

func judgeSpoken(t *testing.T, f *evals.Facts) evals.Finding {
	t.Helper()
	s, err := evals.Decode([]byte(strings.Replace(string(specJSON(`{"say":"x","intent":"chat"}`, "")), `{"kind":"agent_messages_at_least","n":1}`, `{"kind":"entities_heard"}`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	return evals.Evaluate(s, evals.Result{Spec: s, Facts: f})[0]
}

func TestTheCriterionFailsOnTheFirstEntityTheSystemDidNotHear(t *testing.T) {
	good := &evals.Facts{Spoken: []evals.SpokenFact{spoken("Rita um 19:30", "Rita um 19:30", "Rita", "19:30")}}
	if f := judgeSpoken(t, good); !f.Pass {
		t.Errorf("all heard: %+v", f)
	}
	bad := &evals.Facts{Spoken: []evals.SpokenFact{spoken("Rita um 19:30", "Rita um 9:30", "Rita", "19:30")}}
	if f := judgeSpoken(t, bad); f.Pass || !strings.Contains(f.Detail, "19:30") {
		t.Errorf("a wrong time: %+v", f)
	}
	// Nothing was spoken (a text run): the criterion has nothing to judge and does not fail.
	if f := judgeSpoken(t, &evals.Facts{}); !f.Pass || !strings.Contains(f.Detail, "nothing was spoken") {
		t.Errorf("a text run: %+v", f)
	}
	// Spoken without any entity declared: nothing to judge either.
	if f := judgeSpoken(t, &evals.Facts{Spoken: []evals.SpokenFact{spoken("hi", "hi")}}); !f.Pass {
		t.Errorf("no entities declared: %+v", f)
	}
}

func TestAFailureOfAVoiceRunIsAttributedToTheRecognizerOrTheAgent(t *testing.T) {
	for name, tc := range map[string]struct {
		spoken []evals.SpokenFact
		want   string
	}{
		"an entity was misheard":          {[]evals.SpokenFact{spoken("19:30", "9:30", "19:30")}, evals.AttributionRecognizer},
		"all entities heard":              {[]evals.SpokenFact{spoken("Rita 19:30", "rita 19:30 please", "Rita", "19:30")}, evals.AttributionAgent},
		"nothing declared, heard right":   {[]evals.SpokenFact{spoken("hello", "hello")}, evals.AttributionAgent},
		"nothing declared, heard wrongly": {[]evals.SpokenFact{spoken("hello there", "yellow chair")}, evals.AttributionUnknown},
		"one of two misheard":             {[]evals.SpokenFact{spoken("a", "a", "a"), spoken("b", "x", "b")}, evals.AttributionRecognizer},
		"nothing spoken":                  {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := evals.Attribute(tc.spoken); got != tc.want {
				t.Errorf("attribution = %q, want %q", got, tc.want)
			}
		})
	}
}
