//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A person manages their schedules in words (robotelos/robotelos#829, plan 3.24): list, pause, resume and end are capabilities like any
// other, planned and admitted by the engine; their provider acts only on the schedules of the call's conversation, names one by words of
// its task, refuses a name that matches none or several, and makes each change once by the key of the call. A resume goes on at the
// schedule's next time and makes no missed round; after a failed round it lets the next one run; after a spent budget it needs more.

// heal makes the source answer again.
func (p *Source) heal() { p.mu.Lock(); defer p.mu.Unlock(); p.Failing = 0 }

// schedules is the provider of the schedule capabilities on the engine's database role.
func (w *world) schedules() *capabilities.Schedules {
	w.t.Helper()
	s, err := capabilities.NewSchedules(pgtest.OpenDB(w.t, w.sch.Engine, 4))
	if err != nil {
		w.t.Fatal(err)
	}
	return s.WithPeople(capabilities.ConversationPeople(w.conv))
}

// change calls a schedule capability as the engine would, with the key of the call.
func (w *world) change(s *capabilities.Schedules, conv, capability, input, key string) (string, error) {
	w.t.Helper()
	out, err := s.Invoke(w.ctx, engine.Call{
		AccountID: alice.Account, ConversationID: conv, Principal: alice.ID, Capability: capability, Input: json.RawMessage(input), IdempotencyKey: key,
	})
	if err != nil {
		return "", err
	}
	var r struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		w.t.Fatalf("%s answered %s: %v", capability, out, err)
	}
	return r.Status, nil
}

func (w *world) standingState(id string) string {
	return w.str(`SELECT status || '/' || end_reason FROM robotelos_standing_goals WHERE standing_id = $1`, id)
}

// roundsInOrder checks what holds across a pause and a resume: the slots are numbered 1..n without a gap and each made slot has one run.
// The due times may jump, by the rounds that were not made while it was paused.
func (w *world) roundsInOrder(id string) {
	w.t.Helper()
	if n, top := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = $1`, id),
		w.count(`SELECT COALESCE(max(slot), 0) FROM robotelos_standing_slots WHERE standing_id = $1`, id); n != top {
		w.t.Errorf("%d slots decided but the highest is %d: a slot was lost", n, top)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_slots s WHERE standing_id = $1 AND decision = 'SPAWNED'
		AND (SELECT count(*) FROM robotelos_engine_runs r WHERE r.run_id = s.run_id) <> 1`, id); n != 0 {
		w.t.Errorf("%d made slots have no run or more than one", n)
	}
}

func isRefused(err error, want error) bool {
	return errors.Is(err, engine.ErrRefused) && errors.Is(err, want)
}

// SM1: two schedules of unrelated sources in one conversation, and one in another. The list shows the two of the conversation; a change
// lands on the one its words name, never on one of another conversation; words that name none or both change nothing; an ended schedule
// cannot be resumed; the same call made twice changes once.
func TestSM1_ASchedulesIsNamedByItsWordsWithinItsConversation(t *testing.T) {
	w, conv := standingRig(t, briefPlan(), map[string]engine.Provider{})
	other, err := w.client.Start(w.ctx, "concierge", "Other")
	if err != nil {
		t.Fatal(err)
	}
	w.stand("std_price", conv, time.Hour, 48*time.Hour, func(s *engine.Standing) { s.Text = "Tell me the camera price" })
	w.stand("std_permit", conv, 2*time.Hour, 48*time.Hour, func(s *engine.Standing) { s.Text = "Tell me the status of the permit" })
	w.stand("std_elsewhere", other.ID(), time.Hour, 48*time.Hour, func(s *engine.Standing) { s.Text = "Tell me the status of the permit" })
	s := w.schedules()

	out, err := s.Invoke(w.ctx, engine.Call{AccountID: alice.Account, ConversationID: conv, Capability: capabilities.ScheduleList, Input: json.RawMessage(`{}`), IdempotencyKey: "k-list"})
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Schedules []engine.StandingView `json:"schedules"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Schedules) != 2 || list.Schedules[0].Task != "Tell me the camera price" || list.Schedules[1].Task != "Tell me the status of the permit" {
		t.Fatalf("the list is %s, want the two schedules of the conversation", out)
	}
	if list.Schedules[1].Every["unit"] != "hours" || list.Schedules[1].Status != "ACTIVE" {
		t.Errorf("the permit schedule is shown as %+v", list.Schedules[1])
	}

	if got, err := w.change(s, conv, capabilities.SchedulePause, `{"task":"Permit"}`, "k1"); err != nil || got != "paused" {
		t.Fatalf("pause the permit: %q %v", got, err)
	}
	if w.standingState("std_permit") != "PAUSED/person" || w.standingState("std_price") != "ACTIVE/" || w.standingState("std_elsewhere") != "ACTIVE/" {
		t.Errorf("after the pause: permit %s, price %s, elsewhere %s", w.standingState("std_permit"), w.standingState("std_price"), w.standingState("std_elsewhere"))
	}
	if _, err := w.change(s, conv, capabilities.ScheduleEnd, `{"task":"tell me"}`, "k2"); !isRefused(err, engine.ErrStandingAmbiguous) {
		t.Errorf("words that name both: %v", err)
	}
	if _, err := w.change(s, conv, capabilities.ScheduleEnd, `{}`, "k3"); !isRefused(err, engine.ErrStandingAmbiguous) {
		t.Errorf("no words with two schedules: %v", err)
	}
	if _, err := w.change(s, conv, capabilities.SchedulePause, `{"task":"weather"}`, "k4"); !isRefused(err, engine.ErrStandingNotFound) {
		t.Errorf("words that name none: %v", err)
	}
	if w.standingState("std_price") != "ACTIVE/" || w.standingState("std_permit") != "PAUSED/person" {
		t.Error("a refused change changed a schedule")
	}

	if got, err := w.change(s, conv, capabilities.ScheduleEnd, `{"task":"camera"}`, "k5"); err != nil || got != "ended" {
		t.Fatalf("end the price: %q %v", got, err)
	}
	if _, err := w.change(s, conv, capabilities.ScheduleResume, `{"task":"camera"}`, "k6"); !isRefused(err, engine.ErrStandingEnded) {
		t.Errorf("resume an ended schedule: %v", err)
	}
	// One schedule is left: no words name it.
	if got, err := w.change(s, conv, capabilities.ScheduleResume, `{}`, "k7"); err != nil || got != "active" {
		t.Fatalf("resume the only one: %q %v", got, err)
	}
	// The same call again, as after a lost answer: nothing changes twice, and the evidence of the call says what it left.
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person' WHERE standing_id = 'std_permit'`)
	if got, err := w.change(s, conv, capabilities.ScheduleResume, `{}`, "k7"); err != nil || got != "paused" || w.standingState("std_permit") != "PAUSED/person" {
		t.Errorf("a repeated call changed again: %q %v %s", got, err, w.standingState("std_permit"))
	}
	if res, found, err := s.Lookup(w.ctx, engine.Call{AccountID: alice.Account, Capability: capabilities.ScheduleResume, IdempotencyKey: "k7"}); err != nil || !found || !strings.Contains(string(res), "paused") {
		t.Errorf("the lookup of the call: %s %v %v", res, found, err)
	}
	if _, found, _ := s.Lookup(w.ctx, engine.Call{AccountID: alice.Account, Capability: capabilities.ScheduleResume, IdempotencyKey: "never"}); found {
		t.Error("a call that was never made was found")
	}
	if w.standingState("std_elsewhere") != "ACTIVE/" {
		t.Error("a schedule of another conversation was changed")
	}
}

// SM2: a round fails and pauses the schedule; the source is fixed and the person resumes it. The next round runs, once, with the default
// policies (a slot is skipped while one before it works: the failed round must not count as working), and the failure is not told again.
func TestSM2_AResumeAfterAFailedRoundRunsTheNextRound(t *testing.T) {
	for _, c := range []struct {
		name, plan, capability, task string
		answers                      []string
	}{
		{"price", briefPlan(), "shop.price.get", "camera", prices(900)},
		{"permit", briefItemPlan(), "catalog.item.get", "permit", []string{`{"status":"granted"}`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := &Source{Answers: c.answers, Failing: 1000}
			w, conv := standingRig(t, c.plan, map[string]engine.Provider{c.capability: src})
			w.stand("std_fix", conv, time.Second, time.Minute, func(s *engine.Standing) { s.Text = "Tell me the " + c.task })
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.eventually("the schedule to pause", func() bool { return w.standingState("std_fix") == "PAUSED/failure" })
			src.heal()
			if got, err := w.change(w.schedules(), conv, capabilities.ScheduleResume, `{"task":"`+c.task+`"}`, "k-resume"); err != nil || got != "active" {
				t.Fatalf("resume: %q %v", got, err)
			}
			w.eventually("the next round to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) >= 1
			})
			if n := w.slots("std_fix", "SKIPPED_FAILED"); n != 1 {
				t.Errorf("%d slots skipped for the failure, want the one before the resume", n)
			}
			if n := w.slots("std_fix", "SKIPPED_OVERLAP"); n != 0 {
				t.Errorf("%d slots skipped because the failed round counted as working", n)
			}
			if state := w.standingState("std_fix"); state != "ACTIVE/" {
				t.Errorf("the schedule is %s after a good round, want active", state)
			}
			if n := w.saidTimes(nil, "did not work"); n != 1 {
				t.Errorf("the failure was told %d times, want once", n)
			}
			w.roundsInOrder("std_fix")
		})
	}
}

// SM3: a budget of one round is spent and the schedule pauses. A resume without more rounds is refused; with two more it makes exactly two
// more rounds, also when the same call is made twice, and pauses again.
func TestSM3_AResumeAfterTheBudgetNeedsMoreRoundsAndAddsThemOnce(t *testing.T) {
	for _, c := range []struct {
		name, plan, capability, task string
		read                         func() *Source
	}{
		{"price", briefPlan(), "shop.price.get", "camera", func() *Source { return &Source{Answers: prices(900)} }},
		{"permit", briefItemPlan(), "catalog.item.get", "permit", func() *Source { return &Source{Answers: []string{`{"status":"granted"}`}} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := c.read()
			w, conv := standingRig(t, c.plan, map[string]engine.Provider{c.capability: src})
			w.stand("std_more", conv, time.Second, time.Minute, func(s *engine.Standing) { s.MaxSlots, s.Text = 1, "Tell me the "+c.task })
			w.start(w.engine("engine-1", engine.Hooks{}))
			w.eventually("the budget to be spent", func() bool { return w.standingState("std_more") == "PAUSED/budget" })
			s := w.schedules()
			if _, err := w.change(s, conv, capabilities.ScheduleResume, `{"task":"`+c.task+`"}`, "k-none"); !isRefused(err, engine.ErrStandingNeedsMore) {
				t.Fatalf("a resume without more rounds: %v", err)
			}
			for range 2 { // the second call is a repeat of the first: the engine lost its answer
				if got, err := w.change(s, conv, capabilities.ScheduleResume, `{"task":"`+c.task+`","more_rounds":2}`, "k-more"); err != nil || got == "" {
					t.Fatalf("resume with two more: %q %v", got, err)
				}
			}
			if n := w.count(`SELECT max_slots FROM robotelos_standing_goals WHERE standing_id = 'std_more'`); n != 3 {
				t.Errorf("the budget is %d, want 3: the repeated call added again", n)
			}
			w.eventually("the new budget to be spent", func() bool {
				return w.standingState("std_more") == "PAUSED/budget" && w.slots("std_more", "SPAWNED") == 3
			})
			w.eventually("the rounds to be done", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == 3
			})
			time.Sleep(1500 * time.Millisecond) // a fourth round would show now
			if n := w.slots("std_more", "SPAWNED"); n != 3 || src.Reads() != 3 {
				t.Errorf("%d rounds and %d reads, want 3 each", n, src.Reads())
			}
			w.roundsInOrder("std_more")
		})
	}
}

// SM4: a schedule paused for five hours of hourly rounds is resumed. It goes on at its next time after now: the five missed rounds are not
// made, now or later.
func TestSM4_AResumeMakesNoMissedRound(t *testing.T) {
	src := &Source{Answers: prices(900)}
	w, conv := standingRig(t, briefPlan(), map[string]engine.Provider{"shop.price.get": src})
	w.stand("std_away", conv, time.Hour, 48*time.Hour, func(s *engine.Standing) { s.CatchUp = engine.CatchUpAll })
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person', next_slot_at = now() - interval '5 hours' - interval '10 minutes'
		WHERE standing_id = 'std_away'`)
	w.start(w.engine("engine-1", engine.Hooks{}))
	if got, err := w.change(w.schedules(), conv, capabilities.ScheduleResume, `{"task":"camera"}`, "k-back"); err != nil || got != "active" {
		t.Fatalf("resume: %q %v", got, err)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_standing_goals WHERE standing_id = 'std_away'
		AND next_slot_at > now() AND next_slot_at <= now() + interval '1 hour'`); n != 1 {
		t.Errorf("the next round is not the next time after now: %s", w.str(`SELECT next_slot_at::text FROM robotelos_standing_goals`))
	}
	time.Sleep(1500 * time.Millisecond) // a missed round would be made now
	if n := w.count(`SELECT count(*) FROM robotelos_standing_slots WHERE standing_id = 'std_away'`); n != 0 || src.Reads() != 0 {
		t.Errorf("%d slots decided and %d reads after the resume, want none: a missed round was made", n, src.Reads())
	}
}

// SM5: the person asks in words. The planner plans the change like any other step, the engine admits and makes it, and the person hears
// it is done; the other schedule of the conversation is untouched. Two schedules, two changes.
func TestSM5_APersonPausesOrEndsAScheduleInWords(t *testing.T) {
	for _, c := range []struct {
		name, request, capability, words, changed, kept, want string
	}{
		{"pause the permit", "Pause the permit briefing", capabilities.SchedulePause, "permit", "std_permit", "std_price", "PAUSED/person"},
		{"end the price", "Stop telling me the camera price", capabilities.ScheduleEnd, "camera price", "std_price", "std_permit", "ENDED/person"},
	} {
		t.Run(c.name, func(t *testing.T) {
			plan := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + c.request + `",
			  "successCriteria":[{"key":"done","fact":"schedule.status","op":"exists"}]},
			  "steps":[{"key":"change","capability":"` + c.capability + `","input":{"task":"` + c.words + `"},"dependsOn":[],"produces":{"schedule.status":"status"}}]}`
			w := newWorld(t, plan)
			w.catalog = watchCatalog(t) // the product catalog in it holds the schedule capabilities
			s := w.schedules()
			w.providers = map[string]engine.Provider{
				"shop.price.get":          &Source{Answers: prices(900)},
				capabilities.ScheduleList: s, capabilities.SchedulePause: s, capabilities.ScheduleResume: s, capabilities.ScheduleEnd: s,
			}
			w.interp.On(c.request, InterpretWork)
			conv, err := w.client.Start(w.ctx, "concierge", "Briefings")
			if err != nil {
				t.Fatal(err)
			}
			w.stand("std_price", conv.ID(), time.Hour, 48*time.Hour, func(s *engine.Standing) { s.Text = "Tell me the camera price" })
			w.stand("std_permit", conv.ID(), time.Hour, 48*time.Hour, func(s *engine.Standing) { s.Text = "Tell me the status of the permit" })
			w.start(w.engine("engine-1", engine.Hooks{}))
			if err := conv.Send(w.ctx, c.request); err != nil {
				t.Fatal(err)
			}
			if c.capability == capabilities.ScheduleEnd {
				w.eventually("the end to wait for the yes", func() bool { return w.openApprovals() == 1 })
				if got := w.standingState(c.changed); got != "ACTIVE/" {
					t.Fatalf("%s is %s before the yes", c.changed, got)
				}
				w.decideOpen("APPROVE", "evt_yes")
			}
			for {
				m, err := conv.Next(w.ctx)
				if err != nil {
					t.Fatalf("waiting for the answer: %v", err)
				}
				if !m.Mine && strings.Contains(m.Text, "Done:") {
					break
				}
			}
			if got := w.standingState(c.changed); got != c.want {
				t.Errorf("%s is %s, want %s", c.changed, got, c.want)
			}
			if got := w.standingState(c.kept); got != "ACTIVE/" {
				t.Errorf("%s is %s, want it untouched", c.kept, got)
			}
			if n := w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`); n != 1 {
				t.Errorf("%d goals achieved, want the one change", n)
			}
			asked := 0
			if c.capability == capabilities.ScheduleEnd {
				asked = 1
			}
			if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != asked {
				t.Errorf("asked for %d approvals, want %d", n, asked)
			}
		})
	}
}

// SM6 (robotelos/robotelos#597): a person with two unrelated responsibilities, a weekly briefing and a watch for a cancellation, asks in
// words what runs for them and hears for each when it runs next and how the last time went. Then they pause the briefing while one of its
// rounds is running: the rounds to come stop, the running one goes on, and the answer says so. The watch is untouched.
func TestSM6_APersonInspectsTheirResponsibilitiesAndPausesOneWhileItRuns(t *testing.T) {
	const (
		ask   = "What runs for me?"
		pause = "Pause the weekly briefing"
	)
	list := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + ask + `",
	  "successCriteria":[{"key":"done","fact":"schedule.count","op":"exists"}]},
	  "steps":[{"key":"list","capability":"schedule.list","input":{},"dependsOn":[],"produces":{"schedule.count":"count"}}]}`
	change := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + pause + `",
	  "successCriteria":[{"key":"done","fact":"schedule.status","op":"exists"}]},
	  "steps":[{"key":"change","capability":"schedule.pause","input":{"task":"weekly briefing"},"dependsOn":[],"produces":{"schedule.status":"status"}}]}`
	w := newWorld(t, list, change)
	w.catalog = watchCatalog(t)
	s := w.schedules()
	w.providers = map[string]engine.Provider{
		"shop.price.get":          &Source{Answers: prices(900)},
		capabilities.ScheduleList: s, capabilities.SchedulePause: s, capabilities.ScheduleResume: s, capabilities.ScheduleEnd: s,
	}
	w.interp.On(ask, InterpretWork)
	w.interp.On(pause, InterpretWork)
	conv, err := w.client.Start(w.ctx, "concierge", "Responsibilities")
	if err != nil {
		t.Fatal(err)
	}
	w.stand("std_brief", conv.ID(), 0, 30*24*time.Hour, func(s *engine.Standing) {
		s.Text, s.Every = "Give me the weekly briefing", 0
		s.Calendar = &engine.Calendar{At: "07:00", Days: []time.Weekday{time.Monday}, Zone: "Europe/Berlin"}
	})
	w.stand("std_watch", conv.ID(), 6*time.Hour, 30*24*time.Hour, func(s *engine.Standing) { s.Text = "Watch for a cancellation at the dentist" })
	// Each has had a round: the briefing's is running now, the watch's was skipped because it came too late.
	w.exec(`
		INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, request, status, fact_seq, lineage_root, wake_at, owner_environment, owner_agent, owner_principal)
		SELECT 'run_brief_1', $1, $2, json_build_object('text', 'Give me the weekly briefing', 'agent_id', agent_id, 'environment', owner_environment, 'origin', request::jsonb->'origin'),
		       'RUNNING', 0, $2, now() + interval '1 day', owner_environment, owner_agent, owner_principal
		  FROM robotelos_standing_goals WHERE standing_id = 'std_brief'`, alice.Account, conv.ID())
	w.exec(`
		INSERT INTO robotelos_standing_slots (standing_id, slot, account_id, due_at, decision, run_id)
		VALUES ('std_brief', 1, $1, '2026-12-21 06:00+00', 'SPAWNED', 'run_brief_1'), ('std_watch', 1, $1, '2026-12-22 03:00+00', 'SKIPPED_LATE', NULL)`, alice.Account)
	w.start(w.engine("engine-1", engine.Hooks{}))
	say := func(text string) {
		t.Helper()
		if err := conv.Send(w.ctx, text); err != nil {
			t.Fatal(err)
		}
		for {
			m, err := conv.Next(w.ctx)
			if err != nil {
				t.Fatalf("waiting for the answer to %q: %v", text, err)
			}
			if !m.Mine && strings.Contains(m.Text, "Done:") {
				return
			}
		}
	}
	result := func(capability string) map[string]any {
		t.Helper()
		var out map[string]any
		if err := json.Unmarshal([]byte(w.str(`SELECT result::text FROM robotelos_engine_operations WHERE capability = $1 AND state = 'SUCCEEDED'`, capability)), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	say(ask)
	listed := result(capabilities.ScheduleList)
	rows, _ := listed["schedules"].([]any)
	if len(rows) != 2 {
		t.Fatalf("listed %v, want both responsibilities", listed)
	}
	byTask := map[string]map[string]any{}
	for _, r := range rows {
		m := r.(map[string]any)
		byTask[m["task"].(string)] = m
	}
	brief, watch := byTask["Give me the weekly briefing"], byTask["Watch for a cancellation at the dentist"]
	if brief == nil || !strings.HasSuffix(fmt.Sprint(brief["next"]), " 07:00") ||
		fmt.Sprint(brief["last"]) != "map[at:2026-12-21 07:00 outcome:running]" {
		t.Errorf("the briefing: %v", brief)
	}
	if watch == nil || watch["next"] == nil || fmt.Sprint(watch["last"]) != "map[at:2026-12-22 03:00 outcome:skipped why:late]" {
		t.Errorf("the watch: %v", watch)
	}

	say(pause)
	paused := result(capabilities.SchedulePause)
	if paused["status"] != "paused" || paused["current_round"] != "running" {
		t.Errorf("the pause said %v, want paused with the round still running", paused)
	}
	if got := w.standingState("std_brief"); got != "PAUSED/person" {
		t.Errorf("the briefing is %s", got)
	}
	if got := w.standingState("std_watch"); got != "ACTIVE/" {
		t.Errorf("the watch is %s, want it untouched", got)
	}
	if got := w.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = 'run_brief_1'`); got != "RUNNING" {
		t.Errorf("the running round is %s, want it to go on", got)
	}
}

// SM7 (robotelos/robotelos#597): a person set up a watch in one conversation and asks, in another, what runs for them and to pause it. They
// hear about both of theirs, the watch marked as set up elsewhere, and the pause reaches it. A schedule another person set up elsewhere is
// neither listed nor changed.
func TestSM7_APersonManagesWhatRunsForThemFromAnotherConversation(t *testing.T) {
	const (
		ask   = "What runs for me?"
		pause = "Pause the dentist watch"
	)
	list := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + ask + `",
	  "successCriteria":[{"key":"done","fact":"schedule.count","op":"exists"}]},
	  "steps":[{"key":"list","capability":"schedule.list","input":{},"dependsOn":[],"produces":{"schedule.count":"count"}}]}`
	change := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + pause + `",
	  "successCriteria":[{"key":"done","fact":"schedule.status","op":"exists"}]},
	  "steps":[{"key":"change","capability":"schedule.pause","input":{"task":"dentist"},"dependsOn":[],"produces":{"schedule.status":"status"}}]}`
	w := newWorld(t, list, change)
	w.catalog = watchCatalog(t)
	s := w.schedules()
	w.providers = map[string]engine.Provider{
		"shop.price.get":          &Source{Answers: prices(900)},
		capabilities.ScheduleList: s, capabilities.SchedulePause: s, capabilities.ScheduleResume: s, capabilities.ScheduleEnd: s,
	}
	w.interp.On(ask, InterpretWork)
	w.interp.On(pause, InterpretWork)
	health, err := w.client.Start(w.ctx, "concierge", "Health")
	if err != nil {
		t.Fatal(err)
	}
	home, err := w.client.Start(w.ctx, "concierge", "Home")
	if err != nil {
		t.Fatal(err)
	}
	by := func(subject string) func(*engine.Standing) {
		return func(s *engine.Standing) { s.Origin = engine.Origin{Principal: subject} }
	}
	w.stand("std_dentist", health.ID(), 6*time.Hour, 30*24*time.Hour, func(s *engine.Standing) {
		by(alice.ID)(s)
		s.Text = "Watch for a cancellation at the dentist"
	})
	w.stand("std_bills", home.ID(), 24*time.Hour, 30*24*time.Hour, func(s *engine.Standing) {
		by(alice.ID)(s)
		s.Text = "Tell me when a bill is due"
	})
	w.stand("std_other", "conv_somebody_else", 6*time.Hour, 30*24*time.Hour, func(s *engine.Standing) {
		by("par_carol")(s)
		s.Text = "Watch for a cancellation at the dentist for Carol"
	})
	w.start(w.engine("engine-1", engine.Hooks{}))
	say := func(text string) {
		t.Helper()
		if err := home.Send(w.ctx, text); err != nil {
			t.Fatal(err)
		}
		for {
			m, err := home.Next(w.ctx)
			if err != nil {
				t.Fatalf("waiting for the answer to %q: %v", text, err)
			}
			if !m.Mine && strings.Contains(m.Text, "Done:") {
				return
			}
		}
	}
	result := func(capability string) map[string]any {
		t.Helper()
		var out map[string]any
		if err := json.Unmarshal([]byte(w.str(`SELECT result::text FROM robotelos_engine_operations WHERE capability = $1 AND state = 'SUCCEEDED'`, capability)), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	say(ask)
	rows, _ := result(capabilities.ScheduleList)["schedules"].([]any)
	got := map[string]any{}
	for _, r := range rows {
		m := r.(map[string]any)
		got[m["task"].(string)] = m["elsewhere"]
	}
	if elsewhere, _ := got["Watch for a cancellation at the dentist"].(bool); len(got) != 2 || !elsewhere || got["Tell me when a bill is due"] != nil {
		t.Errorf("listed %v, want the person's two, the dentist watch marked elsewhere", got)
	}

	say(pause)
	if got := w.standingState("std_dentist"); got != "PAUSED/person" {
		t.Errorf("the dentist watch is %s, want paused from the other conversation", got)
	}
	for _, id := range []string{"std_bills", "std_other"} {
		if got := w.standingState(id); got != "ACTIVE/" {
			t.Errorf("%s is %s, want it untouched", id, got)
		}
	}
}

// SM8 (robotelos/robotelos#597): the same question in a group conversation, where Bob reads along. What Alice set up in her other
// conversation is hers: the answer counts it and does not tell it.
func TestSM8_InAGroupWhatThePersonSetUpElsewhereIsCountedNotTold(t *testing.T) {
	const ask = "What runs for me?"
	list := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + ask + `",
	  "successCriteria":[{"key":"done","fact":"schedule.count","op":"exists"}]},
	  "steps":[{"key":"list","capability":"schedule.list","input":{},"dependsOn":[],"produces":{"schedule.count":"count"}}]}`
	w := newWorld(t, list)
	w.catalog = watchCatalog(t)
	s := w.schedules()
	w.providers = map[string]engine.Provider{
		"shop.price.get":          &Source{Answers: prices(900)},
		capabilities.ScheduleList: s, capabilities.SchedulePause: s, capabilities.ScheduleResume: s, capabilities.ScheduleEnd: s,
	}
	w.interp.On(ask, InterpretWork)
	health, err := w.client.Start(w.ctx, "concierge", "Health")
	if err != nil {
		t.Fatal(err)
	}
	group, err := w.client.StartGroup(w.ctx, "Flat", "concierge")
	if err != nil {
		t.Fatal(err)
	}
	if err := group.Invite(w.ctx, bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := telephoneScenarioClient(t, w, bob, "text").Join(w.ctx, group.ID()); err != nil {
		t.Fatal(err)
	}
	w.stand("std_dentist", health.ID(), 6*time.Hour, 30*24*time.Hour, func(s *engine.Standing) {
		s.Origin, s.Text = engine.Origin{Principal: alice.ID}, "Watch for a cancellation at the dentist"
	})
	w.stand("std_bins", group.ID(), 24*time.Hour, 30*24*time.Hour, func(s *engine.Standing) {
		s.Origin, s.Text = engine.Origin{Principal: alice.ID}, "Remind us to take out the bins"
	})
	w.start(w.engine("engine-1", engine.Hooks{}))
	var agent string // in a group the agent answers when it is addressed
	for _, p := range group.Participants() {
		if p.Kind == "agent" {
			agent = p.ID
		}
	}
	if err := group.Send(w.ctx, ask, robotelos.Mention(agent)); err != nil {
		t.Fatal(err)
	}
	for {
		m, err := group.Next(w.ctx)
		if err != nil {
			t.Fatalf("waiting for the answer: %v", err)
		}
		if !m.Mine && strings.Contains(m.Text, "Done:") {
			break
		}
	}
	raw := w.str(`SELECT result::text FROM robotelos_engine_operations WHERE capability = 'schedule.list' AND state = 'SUCCEEDED'`)
	if strings.Contains(raw, "dentist") {
		t.Errorf("the group heard of the dentist watch: %s", raw)
	}
	var out struct {
		Schedules []engine.StandingView `json:"schedules"`
		Elsewhere int                   `json:"elsewhere_count"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Schedules) != 1 || out.Schedules[0].Task != "Remind us to take out the bins" || out.Elsewhere != 1 {
		t.Errorf("listed %+v, want the group's bins and one counted elsewhere", out)
	}
}
