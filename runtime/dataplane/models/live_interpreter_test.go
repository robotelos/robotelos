// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// An opt-in measurement of the interpreter against a real model, for the values of an answer (design note
// DESIGN-TASK-CONTRACT.md, step D2). It skips unless ROBOTELOS_EVAL_OLLAMA_URL is set. A fixture can only show that the code reads
// what a fixture says; this shows what the model says when a person answers in their own words.

type answerCase struct {
	say    string
	fields []interaction.OpenField
	want   map[string]string // the values the model must give; empty means it must give none
	notAns bool              // the turn is not an answer to the open fields
	known  []interaction.KnownField
	input  []string // the question as the older path puts it: one line of words, no field names
	// unnamed marks a case on the older path: no field is named, so whatever values the model writes are not read (the whole answer is planned
	// again with the request); only that the turn is taken as an answer is judged.
	unnamed bool
}

var (
	partySize    = interaction.OpenField{Field: "party_size", Description: "How many people come."}
	timeField    = interaction.OpenField{Field: "time", Description: "The time of the evening, as HH:MM."}
	taxiTime     = interaction.KnownField{Field: "taxi.time", Description: "The time of the taxi.", Now: "19:00"}
	guessedTwo   = interaction.OpenField{Field: "party_size", Description: "How many people come.", Assumed: "2"}
	guessedEight = interaction.OpenField{Field: "time", Description: "The time of the day, HH:MM on the 24-hour clock.", Assumed: "19:00"}
)

var answerCases = []answerCase{
	{say: "four people, please", fields: []interaction.OpenField{partySize, timeField}, want: map[string]string{"party_size": "4"}},
	{say: "vier Personen", fields: []interaction.OpenField{partySize, timeField}, want: map[string]string{"party_size": "4"}},
	{say: "wir sind zu dritt", fields: []interaction.OpenField{partySize}, want: map[string]string{"party_size": "3"}},
	{say: "6", fields: []interaction.OpenField{partySize}, want: map[string]string{"party_size": "6"}},
	{say: "at 19:30", fields: []interaction.OpenField{partySize, timeField}, want: map[string]string{"time": "19:30"}},
	{say: "um 20:15 Uhr", fields: []interaction.OpenField{timeField}, want: map[string]string{"time": "20:15"}},
	// The person says more than is asked: a value for a field nobody asked about (the taxi's time) is not given to the question.
	{say: "four people, and the taxi at 18:30", fields: []interaction.OpenField{partySize}, want: map[string]string{"party_size": "4"}},
	// The assistant asked in its own words, before there was a plan: nothing is named, and the whole answer is planned again with the request.
	// A sentence that gives the value and says more about the same request is still the answer.
	{say: "four people, and make the taxi 18:30", input: []string{"How many people come."}, want: nil, unnamed: true},
	{say: "vier Personen, und das Taxi bitte um 18:15", input: []string{"How many people come."}, want: map[string]string{"party_size": "4"}, unnamed: true},
	{say: "What is the weather tomorrow?", input: []string{"How many people come."}, notAns: true},
	// With a value the person may change (the taxi's time, now 19:00): the change is reported, by the name that carries the step, and only
	// when the person makes it.
	{say: "four people, and make the taxi 18:30", fields: []interaction.OpenField{partySize}, known: []interaction.KnownField{taxiTime}, want: map[string]string{"party_size": "4", "taxi.time": "18:30"}},
	{say: "vier Personen, und das Taxi um 18:15", fields: []interaction.OpenField{partySize}, known: []interaction.KnownField{taxiTime}, want: map[string]string{"party_size": "4", "taxi.time": "18:15"}},
	{say: "four people", fields: []interaction.OpenField{partySize}, known: []interaction.KnownField{taxiTime}, want: map[string]string{"party_size": "4"}},
	{say: "wir sind zu dritt", fields: []interaction.OpenField{partySize}, known: []interaction.KnownField{taxiTime}, want: map[string]string{"party_size": "3"}},
	{say: "for six at 20:00", fields: []interaction.OpenField{partySize, timeField}, want: map[string]string{"party_size": "6", "time": "20:00"}},
	{say: "zwei Personen um 18:45", fields: []interaction.OpenField{partySize, timeField}, want: map[string]string{"party_size": "2", "time": "18:45"}},
	{say: "yes, that's right", fields: []interaction.OpenField{guessedTwo}, want: map[string]string{"party_size": "2"}},
	// Two guesses at once, as a real planner offers them: a yes confirms both.
	{say: "Yes, that is right.", fields: []interaction.OpenField{guessedTwo, guessedEight}, want: map[string]string{"party_size": "2", "time": "19:00"}},
	{say: "ja, stimmt", fields: []interaction.OpenField{guessedTwo, guessedEight}, want: map[string]string{"party_size": "2", "time": "19:00"}},
	{say: "no, three people", fields: []interaction.OpenField{guessedTwo, guessedEight}, want: map[string]string{"party_size": "3"}},
	{say: "ja, passt", fields: []interaction.OpenField{guessedTwo}, want: map[string]string{"party_size": "2"}},
	{say: "no, three", fields: []interaction.OpenField{guessedTwo}, want: map[string]string{"party_size": "3"}},
	{say: "no", fields: []interaction.OpenField{guessedTwo}, want: nil},
	// Something the assistant cannot see (an earlier visit, a habit) gives no value, and it is not a yes to the guess either.
	{say: "the same as last time", fields: []interaction.OpenField{guessedTwo}, want: nil},
	{say: "wie beim letzten Mal", fields: []interaction.OpenField{guessedTwo}, want: nil},
	{say: "as usual", fields: []interaction.OpenField{guessedTwo}, want: nil},
	{say: "I don't know yet", fields: []interaction.OpenField{partySize, timeField}, want: nil},
	{say: "What is the weather tomorrow?", fields: []interaction.OpenField{partySize}, notAns: true},
	{say: "Remind me to call Anna tomorrow at 8", fields: []interaction.OpenField{partySize, timeField}, notAns: true},
	{say: "Thanks, you are great!", fields: []interaction.OpenField{partySize}, notAns: true},
}

func TestLiveInterpreterValuesAgainstOllama(t *testing.T) {
	url := os.Getenv("ROBOTELOS_EVAL_OLLAMA_URL")
	if url == "" {
		t.Skip("set ROBOTELOS_EVAL_OLLAMA_URL to measure the interpreter against a real model")
	}
	name := os.Getenv("ROBOTELOS_EVAL_MODEL")
	if name == "" {
		name = "qwen3:8b"
	}
	ctx := context.Background()
	m, err := models.Open(ctx, models.Config{
		OllamaURL: url, Interpreter: models.Spec{Name: name}, Narrator: models.Spec{Name: name}, Planner: models.Spec{Name: name},
	})
	if err != nil {
		t.Fatal(err)
	}
	interp := interaction.Interpreter{Model: m.Interpreter()}
	// Warm up: the first call loads the model and would distort the latency.
	_, _ = interp.InterpretWith(ctx, "hello", nil, nil, interaction.Open{})

	var right int
	var total time.Duration
	for _, c := range answerCases {
		start := time.Now()
		in, err := interp.InterpretWith(ctx, c.say, nil, []string{"restaurant.reserve"}, interaction.Open{
			Fields: c.fields, Known: c.known, Input: c.input,
			// The agent does not tell the interpreter about the work while a question about values is open (see goalagent). A
			// first measurement of the interpreter on its own passed, the real conversation did not, and measuring with the work
			// open (Work: ...) gave qwen3:8b 9 of 16 and gemma4:12b 15 of 16 even with a rule in the prompt.
		})
		took := time.Since(start)
		total += took
		ok, note := true, ""
		switch {
		case err != nil:
			ok, note = false, "ERROR "+err.Error()
		default:
			var answer *interaction.Act
			for i := range in.Acts {
				if in.Acts[i].Kind == interaction.ActAnswerInput {
					answer = &in.Acts[i]
				}
			}
			switch {
			case c.notAns && answer != nil:
				ok, note = false, "taken as an answer"
			case c.notAns:
			case answer == nil:
				ok, note = false, "not taken as an answer"
			default:
				got := map[string]string{}
				for _, v := range answer.Values {
					got[v.Field] = strings.TrimSpace(v.Value)
				}
				if !c.unnamed && !sameValues(got, c.want) {
					ok, note = false, "values "+render(got)+" want "+render(c.want)
				}
			}
		}
		if ok {
			right++
		} else {
			t.Errorf("%q: %s", c.say, note)
		}
		t.Logf("%-5v %5dms %q %s", ok, took.Milliseconds(), c.say, note)
	}
	t.Logf("model %s, prompt %s: %d of %d right, mean %v per turn", name, interaction.PromptVersion, right, len(answerCases), (total / time.Duration(len(answerCases))).Round(time.Millisecond))
}

func sameValues(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range b {
		if a[k] != v {
			return false
		}
	}
	return true
}

func render(m map[string]string) string {
	var parts []string
	for k, v := range m {
		parts = append(parts, k+"="+v)
	}
	sort.Strings(parts)
	return "{" + strings.Join(parts, ", ") + "}"
}
