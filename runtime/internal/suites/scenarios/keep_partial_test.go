//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// engine.KeepPartial: what the person gave of a question that asks more is kept on the question.

// ThreeOpen is a table of which the day, the time and the number of people are not the person's.
const ThreeOpen = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Reserve a table"},"steps":[` +
	`{"key":"reserve","capability":"restaurant.reserve","input":{"date":"2030-06-15","time":"19:00","party_size":1},` +
	`"provenance":{"date":{"source":"default","confidence":0,"quote":""},"time":{"source":"default","confidence":0,"quote":""},"party_size":{"source":"default","confidence":0,"quote":""}}}]}`

type partialRun struct {
	*world
	account, conversation, starter string
	o                              engine.Obligation
}

// planBooking plans the booking, stops the planning process and leaves its question open: nothing runs but what the test runs.
func planBooking(t *testing.T) *partialRun {
	t.Helper()
	w := plannerWorld(t, ThreeOpen)
	w.interp.On("a table", InterpretWork)
	w.zone, w.now = "Europe/Berlin", func() time.Time { return answeredAt }
	e := w.engine("engine-planner", engine.Hooks{})
	conv, err := w.client.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "a table"); err != nil {
		t.Fatal(err)
	}
	w.runUntil(e, "the question", func() bool { return w.openObligations() == 1 })
	r := &partialRun{world: w}
	r.account, r.conversation, r.starter, r.o = w.waiting()
	if len(r.o.Asks) != 3 {
		t.Fatalf("asks %+v", r.o.Asks)
	}
	return r
}

func rawValues(values map[string]string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for k, v := range values {
		out[k] = json.RawMessage(v)
	}
	return out
}

func (r *partialRun) request(event string, version int, at time.Time, values map[string]string) engine.PartialAnswerRequest {
	return engine.PartialAnswerRequest{
		AccountID: r.account, ConversationID: r.conversation, TriggerEventID: event, ObligationID: r.o.ID, Version: version,
		By: r.starter, Values: rawValues(values), Now: func() time.Time { return at },
	}
}

func (r *partialRun) keep(event string, version int, at time.Time, values map[string]string) ([]string, error) {
	r.t.Helper()
	kept, _, err := r.keepAll(event, version, at, values)
	return kept, err
}

// keepAll is keep, with everything the question keeps afterwards.
func (r *partialRun) keepAll(event string, version int, at time.Time, values map[string]string) ([]string, []engine.KeptField, error) {
	r.t.Helper()
	return engine.KeepPartial(r.ctx, r.appDB(), r.request(event, version, at, values))
}

func (r *partialRun) mustKeep(event string, version int, at time.Time, values map[string]string, want ...string) {
	r.t.Helper()
	got, err := r.keep(event, version, at, values)
	if err != nil || !slices.Equal(got, want) {
		r.t.Fatalf("kept %v, %v; want %v", got, err, want)
	}
}

// question is the question as it is open now: the fields asked, and its version.
func (r *partialRun) question() (fields []string, version int) {
	r.t.Helper()
	open, err := engine.OpenObligations(r.ctx, r.appDB(), r.account, r.conversation)
	if err != nil || len(open) != 1 {
		r.t.Fatalf("open obligations = %v, %v", open, err)
	}
	for _, a := range open[0].Asks {
		fields = append(fields, a.Field)
	}
	return fields, open[0].Version
}

func (r *partialRun) wantQuestion(version int, fields ...string) {
	r.t.Helper()
	got, v := r.question()
	if v != version || !slices.Equal(got, fields) {
		r.t.Errorf("the question asks %v at version %d, want %v at %d", got, v, fields, version)
	}
}

// complete answers what is still asked, as it is open now.
func (r *partialRun) complete(event string, at time.Time, values, changes map[string]string) engine.ObligationAnswerReceipt {
	r.t.Helper()
	_, version := r.question()
	rec, err := engine.AnswerObligation(r.ctx, r.appDB(), engine.ObligationAnswerRequest{
		AccountID: r.account, ConversationID: r.conversation, TriggerEventID: event, ObligationID: r.o.ID, Version: version, By: r.starter,
		Values: rawValues(values), Changes: rawValues(changes), Now: func() time.Time { return at },
	})
	if err != nil {
		r.t.Fatal(err)
	}
	return rec
}

func (r *partialRun) payload() string {
	return r.str(`SELECT payload::text FROM robotelos_engine_waits WHERE kind = 'INPUT'`)
}

func (r *partialRun) command() string {
	return r.str(`SELECT status || ':' || coalesce(outcome, '') FROM robotelos_engine_commands WHERE kind = 'ANSWER'`)
}

const friday = `{"day":{"weekday":"friday"}}`

func TestAKeptValueNarrowsTheQuestionThatIsRead(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday}, "date")
	r.wantQuestion(2, "party_size", "time")
	var p struct {
		Given map[string]struct {
			Value json.RawMessage `json:"value"`
			At    time.Time       `json:"at"`
			Event string          `json:"trigger"`
		} `json:"given"`
	}
	if err := json.Unmarshal([]byte(r.payload()), &p); err != nil {
		t.Fatal(err)
	}
	g := p.Given["date"]
	if !strings.Contains(string(g.Value), "friday") || !g.At.Equal(answeredAt) || g.Event != "evt_1" {
		t.Errorf("kept %+v", g)
	}
}

// storedAsk is the list of asks as an engine reads it that knows nothing of kept values.
func (r *partialRun) storedAsk() []taskplanner.Ask {
	r.t.Helper()
	var p struct {
		Ask []taskplanner.Ask `json:"ask"`
	}
	if err := json.Unmarshal([]byte(r.payload()), &p); err != nil {
		r.t.Fatal(err)
	}
	return p.Ask
}

// The gateway and the engine are upgraded separately: an engine that does not know of kept values must refuse an answer that leaves
// them out, and not send the step with the planner's placeholder in their place.
func TestAnEngineThatDoesNotKnowKeptValuesRefusesTheRest(t *testing.T) {
	r := planBooking(t)
	before := r.storedAsk()
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday}, "date")
	stored := r.storedAsk()
	if !reflect.DeepEqual(stored, before) || len(stored) != 3 {
		t.Fatalf("the stored ask was changed: %+v", stored)
	}
	old := engine.Obligation{ID: r.o.ID, Version: 2, Asks: stored, Responders: r.o.Responders, ExpiresAt: r.o.ExpiresAt}
	err := old.Accept(engine.ObligationAnswer{
		ObligationID: r.o.ID, Version: 2, Responder: r.starter, Values: rawValues(map[string]string{"time": `"20:00"`, "party_size": `"2"`}),
	}, time.Now())
	if !errors.Is(err, engine.ErrAnswerIncomplete) {
		t.Errorf("an old engine took the rest alone: %v", err)
	}
}

// A gateway that does not know of kept values asks and sends everything: that answer is used as it is given.
func TestAnAnswerThatGivesEverythingAgainIsUsedAsGiven(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday, "time": `"21:00"`}, "date", "time")
	all := map[string]string{"date": `"2026-11-28"`, "time": `"20:00"`, "party_size": `"2"`}
	if rec := r.complete("evt_2", answeredAt, all, nil); rec.WillRefuse {
		t.Fatal("announced as refused")
	}
	e := r.engine("engine-2", engine.Hooks{})
	r.runUntil(e, "the day to be asked back", func() bool {
		return r.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 1
	})
	if err := r.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	r.runUntil(e, "the booking", func() bool {
		return r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`) == 1
	})
	got := r.opInput("reserve")
	if !strings.Contains(got, `"date":"2026-11-28"`) || !strings.Contains(got, `"time":"20:00"`) || !strings.Contains(got, `"party_size":2`) {
		t.Errorf("sent %s", got)
	}
}

func TestAnAnswerThatGivesSomeKeptValuesAgainIsRefused(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday, "time": `"21:00"`}, "date", "time")
	for name, values := range map[string]map[string]string{
		"one kept value beside the open one": {"date": friday, "party_size": `"2"`},
		"only kept values":                   {"date": friday, "time": `"21:00"`},
		"a field that was never asked":       {"party_size": `"2"`, "restaurant_name": `"Roma"`},
	} {
		_, err := r.answer(r.account, r.conversation, engine.Obligation{ID: r.o.ID}, r.starter, "evt_"+name, 2, values)
		if !errors.Is(err, engine.ErrAnswerIncomplete) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A day that the person did not say plainly is asked back, also when it was kept and the completing answer holds no day.
func TestADoubtfulKeptDayIsAskedBackAfterCompletion(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": `"2026-11-29"`}, "date")
	if rec := r.complete("evt_2", answeredAt, map[string]string{"time": `"20:00"`, "party_size": `"2"`}, nil); rec.WillRefuse {
		t.Fatal("announced as refused")
	}
	e := r.engine("engine-2", engine.Hooks{})
	sent := func() int { return r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`) }
	r.runUntil(e, "the day to be asked back", func() bool {
		return sent() > 0 || r.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) > 0
	})
	if sent() != 0 {
		t.Fatalf("sent before the yes: %s", r.opInput("reserve"))
	}
}

func TestARedeliveredPartialAnswerReportsTheSameAndChangesNothing(t *testing.T) {
	r := planBooking(t)
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday, "time": `"20:00"`}, "date", "time")
	before := r.payload()
	r.mustKeep("evt_1", 1, answeredAt.Add(time.Hour), map[string]string{"date": friday, "time": `"20:00"`}, "date", "time")
	r.wantQuestion(2, "party_size")
	if after := r.payload(); after != before {
		t.Errorf("redelivery changed the question:\n%s\n%s", before, after)
	}
}

func TestAPartialAnswerThatCannotBeTakenChangesNothing(t *testing.T) {
	r := planBooking(t)
	date := map[string]string{"date": friday}
	stored := r.payload()
	for _, tc := range []struct {
		name   string
		change func(*engine.PartialAnswerRequest)
		want   error
	}{
		{"a stale version", func(p *engine.PartialAnswerRequest) { p.Version = 2 }, engine.ErrObligationStale},
		{"another person", func(p *engine.PartialAnswerRequest) { p.By = "par_mallory" }, engine.ErrWrongResponder},
		{"another account", func(p *engine.PartialAnswerRequest) { p.AccountID = "acc_other" }, engine.ErrNothingToAnswer},
		{"another conversation", func(p *engine.PartialAnswerRequest) { p.ConversationID = "conv_other" }, engine.ErrNothingToAnswer},
		{"no value", func(p *engine.PartialAnswerRequest) { p.Values = nil }, engine.ErrAnswerIncomplete},
		{"a field that was not asked", func(p *engine.PartialAnswerRequest) {
			p.Values = rawValues(map[string]string{"restaurant_name": `"Roma"`})
		}, engine.ErrAnswerIncomplete},
		{"all that is asked", func(p *engine.PartialAnswerRequest) {
			p.Values = rawValues(map[string]string{"date": friday, "time": `"20:00"`, "party_size": `"2"`})
		}, engine.ErrAnswerIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := r.request("evt_"+tc.name, 1, answeredAt, date)
			tc.change(&req)
			kept, all, err := engine.KeepPartial(r.ctx, r.appDB(), req)
			if !errors.Is(err, tc.want) || len(kept) != 0 || len(all) != 0 {
				t.Errorf("kept %v, %v; want %v", kept, err, tc.want)
			}
			r.wantQuestion(1, "date", "party_size", "time")
			if got := r.payload(); got != stored {
				t.Errorf("the stored question changed: %s", got)
			}
		})
	}
	if _, _, err := engine.KeepPartial(r.ctx, r.appDB(), engine.PartialAnswerRequest{}); err == nil {
		t.Error("an empty request was taken")
	}
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_waits SET expires_at = now() - interval '1 second' WHERE kind = 'INPUT'`); err != nil {
		t.Fatal(err)
	}
	if kept, err := r.keep("evt_late", 1, answeredAt, date); !errors.Is(err, engine.ErrObligationExpired) || len(kept) != 0 {
		t.Errorf("after the expiry: %v, %v", kept, err)
	}
	if strings.Contains(r.payload(), `"given"`) {
		t.Errorf("something was kept: %s", r.payload())
	}
}

func TestOnlyAValidValueIsKept(t *testing.T) {
	r := planBooking(t)
	for i, bad := range []map[string]string{
		{"time": `"late"`}, {"party_size": `"99"`}, {"date": `{"day":{"weekday":"someday"}}`}, {"date": `{"time":"20:00"}`}, {"date": `null`},
	} {
		got, err := r.keep("evt_bad_"+string(rune('a'+i)), 1, answeredAt, bad)
		if err != nil || len(got) != 0 {
			t.Errorf("%v: kept %v, %v", bad, got, err)
		}
	}
	r.wantQuestion(1, "date", "party_size", "time")
	r.mustKeep("evt_mixed", 1, answeredAt, map[string]string{"date": friday, "time": `"late"`}, "date")
	r.wantQuestion(2, "party_size", "time")
	r.mustKeep("evt_number", 2, answeredAt, map[string]string{"party_size": `"4"`}, "party_size")
	r.wantQuestion(3, "time")
	if _, err := r.keep("evt_again", 3, answeredAt, map[string]string{"date": `{"day":{"weekday":"saturday"}}`}); !errors.Is(err, engine.ErrAnswerIncomplete) {
		t.Errorf("a kept value was offered again: %v", err)
	}
}

func TestAKeptValueDoesNotGoPastAnAnswerThatWaits(t *testing.T) {
	r := planBooking(t)
	r.complete("evt_all", answeredAt, map[string]string{"date": friday, "time": `"20:00"`, "party_size": `"2"`}, nil)
	r.mustKeep("evt_more", 1, answeredAt, map[string]string{"time": `"21:00"`})
	r.wantQuestion(1, "date", "party_size", "time")
}

// "Tomorrow", said a minute before midnight in the zone of the planning, is that day, however much later the rest is said. It has no
// known day to be checked against, so it is asked back although it came before the completing answer.
func TestADayKeptBeforeMidnightStaysThatDay(t *testing.T) {
	r := planBooking(t)
	said := time.Date(2026, 11, 26, 22, 59, 0, 0, time.UTC) // 23:59 in Berlin
	r.mustKeep("evt_1", 1, said, map[string]string{"date": `{"day":{"in_days":1}}`}, "date")
	if rec := r.complete("evt_2", said.Add(10*time.Hour), map[string]string{"time": `"20:00"`, "party_size": `"2"`}, nil); rec.WillRefuse {
		t.Fatal("announced as refused: the kept value belongs to the answer")
	}
	e := r.engine("engine-2", engine.Hooks{})
	r.runUntil(e, "the day to be asked back", func() bool {
		return r.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`) == 1
	})
	if err := r.decide("APPROVE", "evt_yes"); err != nil {
		t.Fatal(err)
	}
	r.runUntil(e, "the booking", func() bool {
		return r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`) == 1
	})
	if got := r.opInput("reserve"); !strings.Contains(got, `"date":"2026-11-27"`) || !strings.Contains(got, `"party_size":2`) {
		t.Errorf("sent %s", got)
	}
}

func TestARefusedCompletionAsksTheKeptValuesAgain(t *testing.T) {
	for _, tc := range []struct {
		name, outcome   string
		values, changes map[string]string
		willRefuse      bool
		version         int      // of the question after the refusal
		question        []string // what it asks then
		kept            bool     // whether something stays kept
		again           map[string]string
		wantKept        []string
		reAskKept       map[string]string // what the re-ask lists under kept; nil for no kept member
	}{
		// The refusal names the time, which was never kept: the kept date stays, nothing is written and the version stays.
		{"an invalid value", "ANSWER_INVALID", map[string]string{"time": `"late"`, "party_size": `"2"`}, nil, true,
			2, []string{"party_size", "time"}, true, map[string]string{"time": `"20:00"`}, []string{"time"}, map[string]string{"date": "2026-11-27"}},
		// The refusal names no field of the question: everything is asked again.
		{"a change that cannot be made", "ANSWER_CHANGE_REFUSED", map[string]string{"time": `"20:00"`, "party_size": `"2"`}, map[string]string{"nowhere.time": `"1"`}, false,
			3, []string{"date", "party_size", "time"}, false, map[string]string{"date": friday}, []string{"date"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := planBooking(t)
			r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday}, "date")
			stored := r.payload()
			if rec := r.complete("evt_2", answeredAt, tc.values, tc.changes); rec.WillRefuse != tc.willRefuse {
				t.Errorf("will refuse = %v", rec.WillRefuse)
			}
			r.runUntil(r.engine("engine-2", engine.Hooks{}), "the refusal", func() bool { return r.command() == "REJECTED:"+tc.outcome })
			r.wantQuestion(tc.version, tc.question...)
			if kept := strings.Contains(r.payload(), `"given"`); kept != tc.kept {
				t.Errorf("kept = %v, want %v: %s", kept, tc.kept, r.payload())
			}
			if tc.kept && r.payload() != stored {
				t.Errorf("a value that was not kept was refused, and the row was written:\n%s\n%s", stored, r.payload())
			}
			if stored := r.storedAsk(); len(stored) != 3 {
				t.Errorf("the stored ask is %+v", stored)
			}
			r.waitReAsk()
			if got := r.reAskFields(); !slices.Equal(got, tc.question) {
				t.Errorf("asked again for %v, want %v", got, tc.question)
			}
			if got := r.reAskKept(); !maps.Equal(got, tc.reAskKept) || (got == nil) != (tc.reAskKept == nil) {
				t.Errorf("the re-ask lists %v as kept, want %v", got, tc.reAskKept)
			}
			// The person can give it again.
			r.mustKeep("evt_3", tc.version, answeredAt, tc.again, tc.wantKept...)
		})
	}
}

// tamperGiven replaces the value that a question keeps for a field, as a value that was fine when it was kept and is not any more.
func (r *partialRun) tamperGiven(field, value string) {
	r.t.Helper()
	if _, err := r.admin.ExecContext(r.ctx, `
		UPDATE robotelos_engine_waits SET payload = jsonb_set(payload::jsonb, ARRAY['given', $1::text, 'value'], $2::jsonb)::json WHERE kind = 'INPUT'`,
		field, value); err != nil {
		r.t.Fatal(err)
	}
}

// tamperPlan gives the step a value outside the question that the contract refuses, in a plan whose digest is computed again.
func (r *partialRun) tamperPlan() {
	r.t.Helper()
	var raw string
	if err := r.admin.QueryRowContext(r.ctx, `SELECT plan::text FROM robotelos_engine_runs`).Scan(&raw); err != nil {
		r.t.Fatal(err)
	}
	var plan taskplanner.Plan
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		r.t.Fatal(err)
	}
	input := map[string]json.RawMessage{}
	if err := json.Unmarshal(plan.Steps[0].Input, &input); err != nil {
		r.t.Fatal(err)
	}
	input["restaurant_name"] = json.RawMessage(`""`)
	changed, err := json.Marshal(input)
	if err != nil {
		r.t.Fatal(err)
	}
	if plan, err = plan.WithStepChange(plan.Steps[0].Key, changed); err != nil {
		r.t.Fatal(err)
	}
	out, err := json.Marshal(plan)
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_runs SET plan = $1::json`, string(out)); err != nil {
		r.t.Fatal(err)
	}
}

// keptFields are the fields the stored question keeps, sorted.
func (r *partialRun) keptFields() []string {
	r.t.Helper()
	var p struct {
		Given map[string]json.RawMessage `json:"given"`
	}
	if err := json.Unmarshal([]byte(r.payload()), &p); err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for f := range p.Given {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}

// refuseAfterKeeping keeps the date and the time, lets prepare change what is stored, answers the rest and waits for the engine's
// refusal as ANSWER_INVALID and for the question to be put again.
func (r *partialRun) refuseAfterKeeping(prepare func()) {
	r.t.Helper()
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday, "time": `"21:00"`}, "date", "time")
	prepare()
	r.complete("evt_2", answeredAt, map[string]string{"party_size": `"2"`}, nil)
	r.runUntil(r.engine("engine-2", engine.Hooks{}), "the refusal", func() bool { return r.command() == "REJECTED:ANSWER_INVALID" })
	r.waitReAsk()
}

// One kept value is refused when the question completes: it is dropped and asked again, the others stay kept and are not asked.
func TestARefusedKeptValueIsDroppedAloneAndTheOthersStay(t *testing.T) {
	r := planBooking(t)
	r.refuseAfterKeeping(func() { r.tamperGiven("time", `"late"`) })
	r.wantQuestion(3, "party_size", "time")
	if got := r.keptFields(); !slices.Equal(got, []string{"date"}) {
		t.Errorf("kept %v, want the date alone", got)
	}
	if stored := r.storedAsk(); len(stored) != 3 {
		t.Errorf("the stored ask is %+v", stored)
	}
	got := r.reAsked()
	if got["date"] != nil || got["time"]["reason"] != "INVALID" || got["party_size"] == nil {
		t.Errorf("asked again for %v", got)
	}
	r.mustKeep("evt_3", 3, answeredAt, map[string]string{"time": `"20:00"`}, "time")
}

// A kept value that fails when it is composed again is dropped alone, as a refusal that names it.
func TestAKeptValueThatFailsCompositionAtCompletionIsDroppedAlone(t *testing.T) {
	r := planBooking(t)
	r.refuseAfterKeeping(func() { r.tamperGiven("date", `{"time":"20:00"}`) })
	r.wantQuestion(3, "date", "party_size")
	if got := r.keptFields(); !slices.Equal(got, []string{"time"}) {
		t.Errorf("kept %v, want the time alone", got)
	}
	if got := r.reAskFields(); !slices.Equal(got, []string{"date", "party_size"}) {
		t.Errorf("asked again for %v", got)
	}
}

// A refusal for a field that the question never asked cannot be mended through this question: everything is asked again.
func TestAFaultOutsideTheQuestionDropsAllKeptValues(t *testing.T) {
	r := planBooking(t)
	r.refuseAfterKeeping(r.tamperPlan)
	r.wantQuestion(3, "date", "party_size", "time")
	if got := r.keptFields(); len(got) != 0 {
		t.Errorf("kept %v, want nothing", got)
	}
	if got := r.reAskFields(); !slices.Equal(got, []string{"date", "party_size", "time"}) {
		t.Errorf("asked again for %v", got)
	}
}

// A refusal that names a kept field and a field outside the question drops only the kept field it names.
func TestAMixedFaultDropsOnlyTheNamedKeptValue(t *testing.T) {
	r := planBooking(t)
	r.refuseAfterKeeping(func() {
		r.tamperGiven("time", `"late"`)
		r.tamperPlan()
	})
	r.wantQuestion(3, "party_size", "time")
	if got := r.keptFields(); !slices.Equal(got, []string{"date"}) {
		t.Errorf("kept %v, want the date alone", got)
	}
	if got := r.reAskFields(); !slices.Equal(got, []string{"party_size", "time"}) {
		t.Errorf("asked again for %v", got)
	}
}

// An answer built on the version before a field-wise drop is stale.
func TestAnAnswerBuiltBeforeAFieldWiseDropIsStale(t *testing.T) {
	r := planBooking(t)
	r.refuseAfterKeeping(func() { r.tamperGiven("time", `"late"`) })
	_, err := engine.AnswerObligation(r.ctx, r.appDB(), engine.ObligationAnswerRequest{
		AccountID: r.account, ConversationID: r.conversation, TriggerEventID: "evt_old", ObligationID: r.o.ID, Version: 2, By: r.starter,
		Values: rawValues(map[string]string{"time": `"20:00"`, "party_size": `"2"`}), Now: func() time.Time { return answeredAt },
	})
	if !errors.Is(err, engine.ErrObligationStale) {
		t.Errorf("an answer for the version before the drop: %v", err)
	}
	r.wantQuestion(3, "party_size", "time")
}

// The same decision taken twice, and the message that kept the values delivered again, change nothing after a field-wise drop.
func TestARedeliveryAfterAFieldWiseDropKeepsAndBooksNothingTwice(t *testing.T) {
	r := planBooking(t)
	r.refuseAfterKeeping(func() { r.tamperGiven("time", `"late"`) })
	after := r.payload()
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_commands SET status = 'PENDING', outcome = '' WHERE kind = 'ANSWER'`); err != nil {
		t.Fatal(err)
	}
	r.runUntil(r.engine("engine-3", engine.Hooks{}), "the second decision", func() bool { return r.command() == "REJECTED:ANSWER_STALE" })
	if n := r.reAskOps(); n != 1 {
		t.Errorf("%d re-ask operations, want 1", n)
	}
	r.mustKeep("evt_1", 3, answeredAt.Add(time.Hour), map[string]string{"date": friday, "time": `"21:00"`}, "date")
	if got := r.payload(); got != after {
		t.Errorf("the redelivery changed the question:\n%s\n%s", after, got)
	}
	r.wantQuestion(3, "party_size", "time")
	if n := r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'c/%'`); n != 0 {
		t.Errorf("%d bookings", n)
	}
}

// The question changes between the engine's read of it and its decision: the answer is for an older question and resolves nothing.
func TestAnAnswerIsNotAppliedToAQuestionThatChangedMeanwhile(t *testing.T) {
	r := planBooking(t)
	r.complete("evt_all", answeredAt, map[string]string{"date": friday, "time": `"20:00"`, "party_size": `"2"`}, nil)
	e := r.engine("engine-2", engine.Hooks{})
	tx, err := r.admin.BeginTx(r.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(r.ctx, `UPDATE robotelos_engine_waits SET version = version + 1 WHERE kind = 'INPUT'`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for {
			if _, err := e.RunOnce(r.ctx); err != nil || r.ctx.Err() != nil {
				done <- err
				return
			}
			var status string
			if err := r.admin.QueryRowContext(r.ctx, `SELECT status FROM robotelos_engine_commands WHERE kind = 'ANSWER'`).Scan(&status); err != nil || status != "PENDING" {
				done <- err
				return
			}
		}
	}()
	r.eventually("the engine to wait for the question", func() bool {
		return r.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%robotelos_engine_waits SET status = ''RESOLVED''%'`) == 1
	})
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := r.command(); got != "REJECTED:ANSWER_STALE" {
		t.Errorf("the command ended as %s", got)
	}
	if n := r.count(`SELECT count(*) FROM robotelos_engine_plan_revisions`); n != 0 || r.openObligations() != 1 {
		t.Errorf("%d revisions, %d open questions", n, r.openObligations())
	}
}

// ---- L2: an answer refused as stale asks the question again (docs/architecture/design-lost-question.md) ----

// reAskOps counts the Operations that put the question again.
func (r *partialRun) reAskOps() int {
	r.t.Helper()
	return r.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/again/%'`)
}

// reAskFields are the fields the question was put again with, sorted.
func (r *partialRun) reAskFields() []string {
	r.t.Helper()
	var fields []string
	for f := range r.reAsked() {
		fields = append(fields, f)
	}
	slices.Sort(fields)
	return fields
}

// answerMeetsChangedQuestion records a complete answer, lets the engine read it, and changes the question with the given statement
// before the engine decides: the engine waits for the row lock of the question, the change commits, and the engine decides on an
// answer that was meant for the question as it was.
func (r *partialRun) answerMeetsChangedQuestion(update string) {
	r.t.Helper()
	r.complete("evt_all", answeredAt, map[string]string{"date": friday, "time": `"20:00"`, "party_size": `"2"`}, nil)
	e := r.engine("engine-2", engine.Hooks{})
	tx, err := r.admin.BeginTx(r.ctx, nil)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(r.ctx, update); err != nil {
		r.t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for {
			if _, err := e.RunOnce(r.ctx); err != nil || r.ctx.Err() != nil {
				done <- err
				return
			}
			var status string
			if err := r.admin.QueryRowContext(r.ctx, `SELECT status FROM robotelos_engine_commands WHERE kind = 'ANSWER'`).Scan(&status); err != nil || status != "PENDING" {
				done <- err
				return
			}
		}
	}()
	r.eventually("the engine to wait for the question", func() bool {
		return r.count(`SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%robotelos_engine_waits SET status = ''RESOLVED''%'`) == 1
	})
	if err := tx.Commit(); err != nil {
		r.t.Fatal(err)
	}
	if err := <-done; err != nil {
		r.t.Fatal(err)
	}
}

// The question was changed under the answer and is still open: the person is asked what is open now, once.
func TestAStaleAnswerToAnOpenQuestionAsksWhatIsOpenNow(t *testing.T) {
	r := planBooking(t)
	r.answerMeetsChangedQuestion(`UPDATE robotelos_engine_waits SET version = version + 1,
		payload = (payload::jsonb || '{"given":{"date":{"value":{"day":{"weekday":"friday"}},"at":"2026-11-25T10:00:00Z","trigger":"evt_k"}}}'::jsonb)::json
		WHERE kind = 'INPUT'`)
	if got := r.command(); got != "REJECTED:ANSWER_STALE" {
		t.Fatalf("the command ended as %s", got)
	}
	if n := r.reAskOps(); n != 1 {
		t.Fatalf("%d re-ask operations, want 1", n)
	}
	if got := r.reAskFields(); !slices.Equal(got, []string{"party_size", "time"}) {
		t.Errorf("asked again for %v, want what is open now: party_size and time", got)
	}
}

// A question that was answered or cancelled meanwhile is not asked again.
func TestAStaleAnswerToAClosedQuestionAsksNothing(t *testing.T) {
	r := planBooking(t)
	r.answerMeetsChangedQuestion(`UPDATE robotelos_engine_waits SET status = 'CANCELLED' WHERE kind = 'INPUT'`)
	if got := r.command(); got != "REJECTED:ANSWER_CLOSED" {
		t.Fatalf("the command ended as %s", got)
	}
	if n := r.reAskOps(); n != 0 {
		t.Errorf("%d re-ask operations for a closed question", n)
	}
}

// A question that lapsed is not asked again: the lapse has its own report. The answer is stale and the wait is still marked open, so
// this guard is exercised only when the lapse is looked at.
func TestAStaleAnswerToALapsedQuestionAsksNothing(t *testing.T) {
	r := planBooking(t)
	r.answerMeetsChangedQuestion(`UPDATE robotelos_engine_waits SET version = version + 1, expires_at = now() - interval '1 minute' WHERE kind = 'INPUT'`)
	if got := r.command(); got != "REJECTED:ANSWER_STALE" {
		t.Fatalf("the command ended as %s", got)
	}
	if n := r.reAskOps(); n != 0 {
		t.Errorf("%d re-ask operations for a lapsed question", n)
	}
}

// staleCommand records an answer for version 1 of a question that stands at version 2 with a kept value. The application cannot record
// it (AnswerObligation refuses version 1 after KeepPartial, and KeepPartial skips a question with a PENDING answer), so the command row
// is inserted directly: it is what a command recorded just before the question moved on looks like to the engine.
func (r *partialRun) staleCommand() {
	r.t.Helper()
	r.mustKeep("evt_1", 1, answeredAt, map[string]string{"date": friday}, "date")
	body, err := json.Marshal(map[string]any{
		"obligation_id": r.o.ID, "version": 1, "responder": r.starter, "at": answeredAt,
		"values": rawValues(map[string]string{"date": friday, "time": `"20:00"`, "party_size": `"2"`}),
	})
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.admin.ExecContext(r.ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject, payload)
		SELECT 'cmd_stale_direct', account_id, conversation_id, run_id, 'ANSWER', wait_id, $2::json FROM robotelos_engine_waits WHERE wait_id = $1`,
		r.o.ID, string(body)); err != nil {
		r.t.Fatal(err)
	}
}

// The engine refuses the answer at Accept: the answer names a version that is gone. The question is asked again with what is open, and
// what was kept stays kept (only a mendable refusal restores it).
func TestAnAnswerForAnOldVersionAsksWhatIsOpenAndKeepsTheKeptValues(t *testing.T) {
	r := planBooking(t)
	r.staleCommand()
	r.runUntil(r.engine("engine-2", engine.Hooks{}), "the refusal", func() bool { return r.command() == "REJECTED:ANSWER_STALE" })
	r.waitReAsk()
	if got := r.reAskFields(); !slices.Equal(got, []string{"party_size", "time"}) {
		t.Errorf("asked again for %v, want party_size and time", got)
	}
	if !strings.Contains(r.payload(), `"given"`) {
		t.Errorf("the kept value was dropped: %s", r.payload())
	}
	r.wantQuestion(2, "party_size", "time")
}

// A decision that is taken twice tells the person once.
func TestARepeatedStaleDecisionAsksOnce(t *testing.T) {
	r := planBooking(t)
	r.staleCommand()
	r.runUntil(r.engine("engine-2", engine.Hooks{}), "the refusal", func() bool { return r.command() == "REJECTED:ANSWER_STALE" })
	r.waitReAsk()
	if _, err := r.admin.ExecContext(r.ctx, `UPDATE robotelos_engine_commands SET status = 'PENDING', outcome = '' WHERE kind = 'ANSWER'`); err != nil {
		t.Fatal(err)
	}
	r.runUntil(r.engine("engine-3", engine.Hooks{}), "the second refusal", func() bool { return r.command() == "REJECTED:ANSWER_STALE" })
	if n := r.reAskOps(); n != 1 {
		t.Errorf("%d re-ask operations after the decision was taken twice, want 1", n)
	}
}
