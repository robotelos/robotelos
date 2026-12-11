//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// A kept value can be corrected (design-vague-and-not-that-part.md, V1, issue 44): engine.KeepPart with Replace.

// replace corrects kept values of the question, at the version given.
func (r *partialRun) replace(event string, version int, at time.Time, values, replace map[string]string) (engine.PartialAnswerResult, error) {
	r.t.Helper()
	req := r.request(event, version, at, values)
	req.Replace = rawValues(replace)
	req.Words = "no, at 21:00 on Saturday"
	return engine.KeepPart(r.ctx, r.appDB(), req)
}

func TestACorrectionReplacesTheKeptValueAndRaisesTheVersion(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"time": `"20:00"`}, "time")
	res, err := r.replace("evt_2", 2, answeredAt.Add(time.Hour), map[string]string{"party_size": `"2"`}, map[string]string{"time": `"21:00"`})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Replaced, []string{"time"}) || !slices.Equal(res.Kept, []string{"party_size"}) || len(res.Refused) != 0 || res.Version != 3 {
		t.Errorf("result %+v", res)
	}
	r.wantQuestion(3, "date")
	if got := r.payload(); !strings.Contains(got, `"time":{"value":"21:00"`) || strings.Contains(got, `"trigger":"evt_1"`) {
		t.Errorf("stored %s", got)
	}
}

// A correction alone replaces the value and asks only the rest.
func TestACorrectionAloneAsksOnlyTheRest(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday}, "date")
	res, err := r.replace("evt_2", 2, answeredAt, nil, map[string]string{"date": `{"day":{"weekday":"saturday"}}`})
	if err != nil || !slices.Equal(res.Replaced, []string{"date"}) || res.Version != 3 {
		t.Fatalf("result %+v, %v", res, err)
	}
	r.wantQuestion(3, "party_size", "time")
	if len(res.All) != 1 || res.All[0].Value != "2026-11-28" {
		t.Errorf("the question keeps %+v", res.All)
	}
}

func TestAnInvalidCorrectionKeepsTheOldValueAndTellsWhy(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"time": `"20:00"`}, "time")
	stored := r.payload()
	res, err := r.replace("evt_2", 2, answeredAt, nil, map[string]string{"time": `"late"`})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Replaced) != 0 || len(res.Refused) != 1 || res.Refused[0].Path != "/time" || res.Refused[0].Constraint == "" || res.Version != 2 {
		t.Errorf("result %+v", res)
	}
	if got := r.payload(); got != stored {
		t.Errorf("the question changed:\n%s\n%s", stored, got)
	}
}

// The correction delivered again is applied once; the first message delivered again does not undo it.
func TestARedeliveredCorrectionIsAppliedOnceAndTheFirstMessageDoesNotUndoIt(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"time": `"20:00"`}, "time")
	if _, err := r.replace("evt_2", 2, answeredAt, nil, map[string]string{"time": `"21:00"`}); err != nil {
		t.Fatal(err)
	}
	after := r.payload()
	again, err := r.replace("evt_2", 2, answeredAt.Add(time.Hour), nil, map[string]string{"time": `"21:00"`})
	if err != nil || again.Version != 3 || !slices.Equal(again.Kept, []string{"time"}) {
		t.Errorf("the correction again: %+v, %v", again, err)
	}
	// The first message, read again, names a field that is kept now: the agent hands it over as a correction.
	first, err := r.replace("evt_1", 3, answeredAt.Add(time.Hour), nil, map[string]string{"time": `"20:00"`})
	if err != nil || len(first.Replaced) != 0 {
		t.Errorf("the first message again: %+v, %v", first, err)
	}
	if got := r.payload(); got != after {
		t.Errorf("a redelivery changed the question:\n%s\n%s", after, got)
	}
	r.wantQuestion(3, "date", "party_size")
}

func TestACorrectionThatCannotBeTakenChangesNothing(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"time": `"20:00"`}, "time")
	stored := r.payload()
	for _, tc := range []struct {
		name    string
		version int
		by      string
		replace map[string]string
		want    error
	}{
		{"a stale version", 1, "", map[string]string{"time": `"21:00"`}, engine.ErrObligationStale},
		{"another person", 2, "par_mallory", map[string]string{"time": `"21:00"`}, engine.ErrWrongResponder},
		{"a field that is not kept", 2, "", map[string]string{"date": friday}, engine.ErrAnswerIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := r.request("evt_"+tc.name, tc.version, answeredAt, nil)
			req.Replace = rawValues(tc.replace)
			if tc.by != "" {
				req.By = tc.by
			}
			if _, err := engine.KeepPart(r.ctx, r.appDB(), req); !errors.Is(err, tc.want) {
				t.Errorf("%v, want %v", err, tc.want)
			}
			if got := r.payload(); got != stored {
				t.Errorf("the question changed: %s", got)
			}
		})
	}
}

func TestACorrectionIsNotAppliedWhileAnAnswerWaits(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"time": `"20:00"`}, "time")
	r.complete("evt_all", answeredAt, map[string]string{"date": friday, "party_size": `"2"`}, nil)
	stored := r.payload()
	res, err := r.replace("evt_2", 2, answeredAt, nil, map[string]string{"time": `"21:00"`})
	if err != nil || !res.Pending || len(res.Replaced) != 0 {
		t.Errorf("result %+v, %v", res, err)
	}
	if got := r.payload(); got != stored {
		t.Errorf("the question changed: %s", got)
	}
}

// The person corrects a kept time and gives the missing day in one message: the booking is made with the correction (issue 44).
func TestACorrectionWithTheMissingValueBooksTheCorrection(t *testing.T) {
	w, c := bookingTalk(t)
	w.interp.On("no, 9 pm, on Friday", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[`+
		`{"field":"time","value":"21:00"},{"field":"date","value":"","day":{"weekday":"friday"}}]}]}`)
	c.say("at 8 pm", "Quick question")
	if err := c.conv.Send(w.ctx, "no, 9 pm, on Friday"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the day to be asked back", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 1
	})
	if err := w.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	w.achieved()
	if got := w.opInput("reserve"); !strings.Contains(got, `"date":"2026-11-27"`) || !strings.Contains(got, `"time":"21:00"`) {
		t.Errorf("sent %s, want Friday at 21:00", got)
	}
}

// An invalid correction beside the missing value answers nothing: the answer would book the old value. The old value stays kept, the
// person is told the correction was refused and why, and what is missing is asked again.
func TestAnInvalidCorrectionWithTheMissingValueAnswersNothing(t *testing.T) {
	w, c := bookingTalk(t)
	w.interp.On("no, late, on Friday", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[`+
		`{"field":"time","value":"late"},{"field":"date","value":"","day":{"weekday":"friday"}}]}]}`)
	c.say("at 8 pm", "Quick question")
	c.say("no, late, on Friday", "Quick question")
	if n := w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'ANSWER'`); n != 0 {
		t.Errorf("%d answers recorded", n)
	}
	asked := w.askedFacts()
	last := asked[len(asked)-1]
	if got := fieldsOf(last); !slices.Equal(got, []string{"date"}) {
		t.Errorf("asked for %v, want the day", got)
	}
	refused, _ := last["refused"].([]map[string]any)
	if len(refused) != 1 || refused[0]["field"] != "time" || refused[0]["constraint"] == "" {
		t.Errorf("told of the refusal %v", last["refused"])
	}
	w.wantKeptNow(map[string]string{"time": "20:00"})
}
