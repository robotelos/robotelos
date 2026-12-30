//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// What can happen around a handoff that is open for weeks (handoff_test.go): the world changes, the plan has more steps of the person,
// a message is lost, a reminder is late, and other goals are open beside it.

// revised is the plan of the case with the statement the revision of it needs: it quotes what the person said.
func (h handoffCase) revised() string { return strings.Replace(h.plan, h.statement, h.long(), 1) }

func (h handoffCase) long() string {
	return h.statement + " for the coffee machine at Elm Street 4 and the cuff"
}

func onlyStep(plan, step string) string {
	before, _, _ := strings.Cut(plan, `"steps":[`)
	return before + `"steps":[` + step + `]}`
}

// onItsOwn makes the steps of the claim need no other step, so that two parts fit into the three steps the planner may write.
func onItsOwn(d *taskplanner.CapabilityDef) {
	switch d.ID {
	case "claim.draft":
		d.InputTypes, d.InputSchema["required"] = nil, []any{"product"}
	case "claim.close":
		d.InputTypes, d.InputSchema["required"] = nil, []any{"submitted", "remedy", "evidence"}
	}
}

// besideStep is a step that the handoff of the case does not rest on, and besideFact what it finds out.
func (h handoffCase) besideStep() (step, fact string) {
	if h.name == "warranty" {
		return `{"key":"beside","capability":"form.prepare","input":{"address":"Elm Street 4"},"provenance":{"address":{"source":"user","confidence":1,"quote":"Elm Street 4"}}}`, "beside.form"
	}
	return `{"key":"beside","capability":"photo.list","input":{"product":"coffee machine"},"provenance":{"product":{"source":"user","confidence":1,"quote":"coffee machine"}}}`, "beside.letter"
}

// A fact changes that the handoff does not rest on: the question stays the same one, is not put again, and the values the person still
// owes are not filled in by the revision.
func TestHO11_AChangeBesideTheHandoffLeavesItsQuestionOpen(t *testing.T) {
	for _, h := range handoffCases() {
		t.Run(h.name, func(t *testing.T) {
			step, fact := h.besideStep()
			plan := strings.TrimSuffix(h.revised(), `]}`) + `,` + step + `]}`
			w, o := officeWorld(t, plan, onlyStep(plan, strings.Replace(step, `"beside"`, `"beside_again"`, 1)))
			w.catalog = officeCatalogWith(t, func(d *taskplanner.CapabilityDef) {
				if d.ID == "claim.draft" { // the claim still takes its number from the draft
					onItsOwn(d)
				}
			})
			w.interp.On(askBoth, InterpretWork).On(h.give, InterpretValues(h.values...))
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(askBoth, "Over to you")
			w.handoffParked(h.step)
			// The step that has nothing to do with the wait is written after it, and does not stand still for it.
			if w.count(`SELECT count(*) FROM robotelos_facts WHERE key = $1`, fact) != 1 {
				t.Error("the step beside the handoff has not run before the person was asked")
			}
			before := w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN'`)
			if err := w.factChanged(fact, "", "blurred", "evt_beside"); err != nil {
				t.Fatal(err)
			}
			w.eventually("the plan to be revised", func() bool { return w.str(`SELECT plan_revision FROM robotelos_engine_runs`) == "2" })
			w.handoffParked(h.step)
			if after := w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN'`); after != before {
				t.Errorf("the question %s was replaced by %s", before, after)
			}
			if n := o.called(h.record); n != 0 {
				t.Fatalf("the step ran %d times without what the person brings", n)
			}
			o.add(h.document, h.content)
			c.say(h.give, "Done: "+h.long())
			if n := w.saidTimes(nil, "Over to you"); n != 1 {
				t.Errorf("handed over %d times, want once", n)
			}
			if n := o.settledBy(h.document); n != 1 {
				t.Errorf("settled %d times, want once", n)
			}
		})
	}
}

// A fact changes that the handoff rests on: what was prepared is out of date, so the old question closes, no reminder of it follows, and
// the person is handed the new one.
func TestHO12_AChangeUnderTheHandoffHandsItOverAgain(t *testing.T) {
	fact := map[string]string{"warranty": "draft.draft", "permit": "form.form", "reading": "guide.guide"}
	for _, h := range handoffCases() {
		t.Run(h.name, func(t *testing.T) {
			key, _, _ := strings.Cut(fact[h.name], ".")
			plan := h.revised()
			w, o := officeWorld(t, plan, strings.ReplaceAll(plan, `"`+key+`"`, `"`+key+`_new"`))
			w.interp.On(h.give, InterpretValues(h.values...))
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(h.ask, "Over to you")
			w.handoffParked(h.step)
			before := w.str(`SELECT wait_id FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN'`)
			if err := w.factChanged(fact[h.name], "", "OUTDATED", "evt_outdated"); err != nil {
				t.Fatal(err)
			}
			said := c.hear("Over to you")
			if last := said[len(said)-1]; !strings.Contains(last, h.prepared) || strings.Contains(last, "OUTDATED") {
				t.Errorf("the person was handed %q, want what was prepared anew and nothing out of date", last)
			}
			if got := w.str(`SELECT status || '/' || resolution FROM robotelos_engine_waits WHERE wait_id = $1`, before); got != "CANCELLED/the plan was changed" {
				t.Errorf("the old question is %s", got)
			}
			if n := w.openObligations(); n != 1 {
				t.Errorf("%d questions are open, want the new one", n)
			}
			w.handoffParked(h.step)
			o.add(h.document, h.content)
			c.say(h.give, "Done: "+h.long())
			if n := o.settledBy(h.document); n != 1 {
				t.Errorf("settled %d times, want once", n)
			}
		})
	}
}

// bothPlan is one goal with two steps of the person's own: what is prepared for the first, the first, and the second.
func bothPlan(first, second handoffCase) string {
	_, last, _ := strings.Cut(second.plan, `{"key":"`+second.step+`"`)
	last = `{"key":"` + second.step + `"` + last
	_, deps, _ := strings.Cut(last, `"dependsOn":`)
	deps, _, _ = strings.Cut(deps, `,`)
	return strings.TrimSuffix(first.plan, `]}`) + `,` + strings.Replace(last, `"dependsOn":`+deps+`,`, "", 1)
}

const askBoth = "Help me with the coffee machine claim and the permit for the shed at Elm Street 4, and I have a cuff"

// One goal with two handoffs, in either order: the second is opened and told only when the first is done.
func TestHO13_TwoHandoffsOfOneGoalComeOneAfterTheOther(t *testing.T) {
	cases := handoffCases()[:2]
	for i, first := range cases {
		second := cases[1-i]
		t.Run(first.name+" first", func(t *testing.T) {
			w, o := officeWorld(t, bothPlan(first, second))
			w.catalog = officeCatalogWith(t, onItsOwn)
			w.interp.On(askBoth, InterpretWork).On(first.give, InterpretValues(first.values...)).On(second.give, InterpretValues(second.values...))
			o.add(first.document, first.content)
			o.add(second.document, second.content)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			said := c.say(askBoth, "Over to you")
			if last := said[len(said)-1]; !strings.Contains(last, first.prepared) || strings.Contains(last, second.asks) {
				t.Errorf("first handed over %q", last)
			}
			w.handoffParked(first.step)
			if n := w.openObligations(); n != 1 {
				t.Errorf("%d questions are open, want only that of the first", n)
			}
			said = c.say(first.give, "Over to you")
			if last := said[len(said)-1]; !strings.Contains(last, second.asks) || strings.Contains(last, first.asks) {
				t.Errorf("then handed over %q", last)
			}
			w.handoffParked(second.step)
			if got := w.goalStatus(first.statement); got != "ACTIVE" {
				t.Errorf("goal %s after the first half, want ACTIVE", got)
			}
			c.say(second.give, "Done: "+first.statement)
			if a, b := o.settledBy(first.document), o.settledBy(second.document); a != 1 || b != 1 {
				t.Errorf("settled %d and %d times, want once each", a, b)
			}
		})
	}
}

// Two ways to the same goal, each ending with the person: when the first is refused, the second is handed over, and never before.
func TestHO14_TheNextWayIsHandedOverWhenTheFirstIsRefused(t *testing.T) {
	cases := handoffCases()[:2]
	for i, first := range cases {
		second := cases[1-i]
		t.Run(first.name+" first", func(t *testing.T) {
			plan := strings.TrimSuffix(bothPlan(first, second), `}`) + `,"alternatives":[{"key":"way","branches":["` + first.step + `","` + second.step + `"]}]}`
			w, o := officeWorld(t, plan)
			w.catalog = officeCatalogWith(t, func(d *taskplanner.CapabilityDef) {
				onItsOwn(d)
				if d.Handoff != nil {
					d.Serves = []string{"settlement"}
				}
			})
			w.interp.On(askBoth, InterpretWork).On(first.give, InterpretValues(first.values...)).On(second.give, InterpretValues(second.values...))
			o.add(first.document, "refused")
			o.add(second.document, second.content)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(askBoth, "Over to you")
			w.handoffParked(first.step)
			if n := w.openObligations(); n != 1 {
				t.Errorf("%d questions are open, want that of the first way only", n)
			}
			c.say(first.give, "Over to you")
			w.handoffParked(second.step)
			c.say(second.give, "Done: "+first.statement)
			if a, b := o.settledBy(first.document), o.settledBy(second.document); a != 0 || b != 1 {
				t.Errorf("settled %d and %d times, want only the second", a, b)
			}
		})
	}
}

// An ordinary question of the same plan comes first and holds the plan back; the handoff is not mentioned with it.
func TestHO15_AnOrdinaryQuestionComesBeforeTheHandoff(t *testing.T) {
	missing := map[string][2]string{
		"warranty": {`"provenance":{"product":{"source":"user","confidence":1,"quote":"coffee machine"}}`, "product"},
		"reading":  {`"provenance":{"device":{"source":"user","confidence":1,"quote":"cuff"}}`, "device"},
		"permit":   {`"provenance":{"address":{"source":"user","confidence":1,"quote":"Elm Street 4"}}`, "address"},
	}
	for _, h := range handoffCases() {
		t.Run(h.name, func(t *testing.T) {
			m := missing[h.name]
			w, o := officeWorld(t, strings.Replace(h.plan, m[0], `"provenance":{"`+m[1]+`":{"source":"default","confidence":0,"quote":""}}`, 1))
			value := map[string]string{"product": "coffee machine", "address": "Elm Street 4", "device": "cuff"}[m[1]]
			w.interp.On("Here it is", InterpretValues(m[1], value)).On(h.give, InterpretValues(h.values...))
			o.add(h.document, h.content)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(h.ask, "Quick question")
			if n := w.openObligations(); n != 1 {
				t.Errorf("%d questions are open, want only the ordinary one", n)
			}
			if n := o.called("claim.draft") + o.called("form.prepare") + o.called("cuff.guide"); n != 0 {
				t.Errorf("%d steps ran before the question was answered", n)
			}
			c.say("Here it is", "Over to you")
			w.handoffParked(h.step)
			c.say(h.give, "Done: "+h.statement)
		})
	}
}

// What the person brings back can need their yes before it is used: first the handoff, then the approval, each once.
func TestHO16_AHandoffThatNeedsAYesIsAskedForItAfterTheValues(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
		w.catalog = officeCatalogWith(t, func(d *taskplanner.CapabilityDef) {
			if d.Handoff != nil {
				d.Approval = taskplanner.AskAlways
			}
		})
		w.interp.On("Yes, do it", InterpretApprove)
		o.add(h.document, h.content)
		w.start(w.engine("engine-1", engine.Hooks{}))
		c := w.converse()
		c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		if n := w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'APPROVAL'`); n != 0 {
			t.Errorf("%d approvals were asked before there was anything to approve", n)
		}
		c.say(h.give, "yes or no")
		if n := o.settledBy(h.document); n != 0 {
			t.Errorf("recorded %d times without the yes", n)
		}
		w.eventually("the approval to be open", func() bool { return w.approvalStatus() == "OPEN/" })
		c.say("Yes, do it", "Done: "+h.statement)
		if n := o.settledBy(h.document); n != 1 {
			t.Errorf("recorded %d times, want once", n)
		}
	})
}

// The message that hands the work over is lost: the next turn, or the next reminder, hands it over whole, with what was prepared.
func TestHO17_ALostHandoverReachesThePersonWithWhatWasPrepared(t *testing.T) {
	for _, byTurn := range []bool{true, false} {
		eachHandoff(t, func(t *testing.T, w *world, _ *office, h handoffCase) {
			w.interp.On("Good morning", InterpretChat())
			w.narr.FailFor(narrator.KindPlanNeedsInput)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(h.ask, "On it")
			w.eventually("the handover to be given up", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND untold_since IS NOT NULL`) == 1
			})
			w.narr.Heal(narrator.KindPlanNeedsInput)
			var said []string
			if byTurn {
				said = c.say("Good morning", "Over to you")
			} else {
				w.handoffParked(h.step) // the clock only jumps once the run has put down when it wakes
				w.pass(h.period + time.Hour)
				said = c.hear("Over to you")
			}
			if last := said[len(said)-1]; !strings.Contains(last, h.prepared) {
				t.Errorf("by turn %v: the person heard %q, want what was prepared", byTurn, last)
			}
			w.eventually("the question to count as told", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND untold_since IS NULL`) == 1
			})
		})
	}
}

// A reminder that could not be written yet is not sent any more once the person answered or put the work on hold.
func TestHO18_AReminderThatIsLateIsNotSentAnyMore(t *testing.T) {
	for _, answered := range []bool{true, false} {
		eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
			o.add(h.document, h.content)
			w.interp.On("Put that on hold", InterpretSuspend)
			stop := w.stoppable(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(h.ask, "Over to you")
			w.handoffParked(h.step)
			w.narr.FailFor(narrator.KindPlanNeedsInput)
			w.pass(h.period + time.Hour)
			w.eventually("the reminder to be tried in vain", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/remind/%' AND attempt >= 1`) == 1
			})
			stop()
			// Whatever the interrupted attempt left, the reminder is due to be tried again.
			w.exec(`UPDATE robotelos_engine_operations SET state = 'AUTHORIZED' WHERE op_key LIKE 'r/ask/remind/%'`)
			words := "Put that on hold"
			if answered {
				words = h.give
			}
			if err := c.conv.Send(w.ctx, words); err != nil {
				t.Fatal(err)
			}
			w.eventually("the wish to be recorded", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_commands WHERE status = 'PENDING'`) == 1
			})
			w.narr.Heal(narrator.KindPlanNeedsInput)
			w.start(w.engine("engine-2", engine.Hooks{}))
			w.eventually("the reminder to be dropped", func() bool {
				return w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'r/ask/remind/%' AND state = 'CANCELLED'`) == 1
			})
			if answered {
				c.hear("Done: " + h.statement)
			}
			if n := w.saidTimes(nil, "A reminder"); n != 0 {
				t.Errorf("answered %v: reminded %d times", answered, n)
			}
		})
	}
}

// Several engines work on the same runs: every handover, reminder and effect is made once.
func TestHO19_WithSeveralEnginesEverythingHappensOnce(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
		o.add(h.document, h.content)
		for _, name := range []string{"engine-1", "engine-2", "engine-3"} {
			w.start(w.engine(name, engine.Hooks{}))
		}
		c := w.converse()
		c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		w.pass(h.period + time.Hour)
		c.hear("A reminder")
		w.handoffParked(h.step)
		c.say(h.give, "Done: "+h.statement)
		for _, text := range []string{"Over to you", "A reminder", "Done: "} {
			if n := w.saidTimes(nil, text); n != 1 {
				t.Errorf("%q was said %d times, want once", text, n)
			}
		}
		if n := o.settledBy(h.document); n != 1 {
			t.Errorf("settled %d times, want once", n)
		}
	})
}

// What the person brings is judged when it is recorded as the engine judges it later: an input that an earlier step gives is not theirs.
func TestHO20_AnAnswerIsNotRefusedForWhatAnEarlierStepGives(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
		o.add(h.document, h.content)
		w.start(w.engine("engine-1", engine.Hooks{}))
		c := w.converse()
		c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		account, conversation, starter, q := w.waiting()
		values := map[string]string{}
		for pair := range slices.Chunk(h.values, 2) {
			values[pair[0]] = jsonString(pair[1])
		}
		rec, err := w.answer(account, conversation, q, starter, "ev_all", q.Version, values)
		if err != nil || rec.WillRefuse {
			t.Fatalf("will refuse %v, %v", rec.WillRefuse, err)
		}
		c.hear("Done: " + h.statement)
	})
}

// A person with three goals speaks about each in their own words, never with an id: what they put on hold, take up, drop or finish is
// that goal, and the others go on as they were. Words that fit several are asked about and change nothing.
func TestHO21_SeveralGoalsAreAddressedInThePersonsWords(t *testing.T) {
	const (
		askVisit  = "Book a visit at Birch Road 1"
		visitPlan = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a visit"},"steps":[` +
			`{"key":"visit","capability":"visit.book","input":{"address":"Birch Road 1"},"provenance":{"address":{"source":"user","confidence":1,"quote":"Birch Road 1"}}}]}`
	)
	refs := map[string]string{"warranty": "g1", "permit": "g2"}
	cases := handoffCases()[:2]
	for i, h := range cases {
		dropped := cases[1-i]
		t.Run(h.name, func(t *testing.T) {
			hold, on, drop := "Leave the "+h.name+" for now", "Go on with the "+h.name, "Forget about the "+dropped.name
			w, o := officeWorld(t, claimPlan, permitPlan, visitPlan)
			w.interp.On(askVisit, InterpretWork).On("Forget it", InterpretCancel).
				On(hold, InterpretSuspend).On(on, InterpretResume).On(drop, InterpretCancel).On(h.give, InterpretValues(h.values...))
			w.chooser.On(hold, refs[h.name]).On(on, refs[h.name]).On(drop, refs[dropped.name])
			o.add(h.document, h.content)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(askClaim, "Over to you")
			w.handoffParked("close")
			c.say(askPermit, "Over to you")
			w.handoffParked("permit")
			c.say(askVisit, "yes or no")
			states := func(want ...string) {
				t.Helper()
				for j, s := range []string{h.statement, dropped.statement, "Book a visit"} {
					if got := w.goalStatus(s); got != want[j] {
						t.Errorf("%s is %s, want %s", s, got, want[j])
					}
				}
			}
			said := c.say("Forget it", "Which one do you mean?")
			for _, id := range []string{"g1", "g2", "g3", "run_", "goal_"} {
				if strings.Contains(said[len(said)-1], id) {
					t.Errorf("the person is shown an id: %q", said[len(said)-1])
				}
			}
			states("ACTIVE", "ACTIVE", "ACTIVE")

			c.say(hold, "")
			w.eventually("that goal to be on hold", func() bool { return w.goalStatus(h.statement) == "SUSPENDED" })
			states("SUSPENDED", "ACTIVE", "ACTIVE")
			// Both would be due for a reminder. The approval of the visit keeps its time.
			w.exec(`UPDATE robotelos_engine_waits SET expires_at = expires_at - $1 * interval '1 second' WHERE status = 'OPEN' AND kind <> 'APPROVAL'`, seconds(15*day))
			w.exec(`UPDATE robotelos_engine_runs SET wake_at = now() WHERE status = 'RUNNING'`)
			c.hear("A reminder")
			if n := w.saidTimes(nil, "A reminder"); n != 1 {
				t.Errorf("%d reminders, want only that of the goal that is not on hold", n)
			}

			c.say(on, "")
			w.eventually("that goal to go on", func() bool { return w.goalStatus(h.statement) == "ACTIVE" })
			c.say(drop, "Stopped: "+dropped.statement)
			states("ACTIVE", "ABANDONED", "ACTIVE")
			c.say(h.give, "Done: "+h.statement)
			states("ACHIEVED", "ABANDONED", "ACTIVE")
			if n := o.settledBy(h.document); n != 1 {
				t.Errorf("settled %d times, want once", n)
			}
		})
	}
}

// Two goals of the same kind wait on the person for the same values: what they bring goes to the one it was said about.
func TestHO22_TwoGoalsOfOneKindAreToldApart(t *testing.T) {
	for _, h := range handoffCases() {
		t.Run(h.name, func(t *testing.T) {
			const again = "And the same for the other one, the coffee machine of my sister at Elm Street 4 who has a cuff"
			w, o := officeWorld(t, h.plan, strings.Replace(h.plan, h.statement, "The other one", 1))
			var second []string
			for pair := range slices.Chunk(h.values, 2) {
				second = append(second, "g2."+h.step+"."+pair[0], pair[1])
			}
			w.interp.On(again, InterpretWork).On(h.give, InterpretValues(second...))
			o.add(h.document, h.content)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(h.ask, "Over to you")
			w.handoffParked(h.step)
			c.say(again, "Over to you")
			w.eventually("both to wait on the person", func() bool { return w.openObligations() == 2 })
			c.say(h.give, "Done: The other one")
			if a, b := w.goalStatus(h.statement), w.goalStatus("The other one"); a != "ACTIVE" || b != "ACHIEVED" {
				t.Errorf("the first is %s and the other %s", a, b)
			}
			if n := w.openObligations(); n != 1 {
				t.Errorf("%d questions are open, want the first one's", n)
			}
		})
	}
}

// What the person reports has happened: a day is counted back, a number is a number, and the values arrive as the capability declares them.
func TestHO23_ADayThatHasBeenIsCountedBack(t *testing.T) {
	today := time.Now().UTC()
	for _, tc := range []struct {
		name, day string
		want      time.Time
	}{
		{"yesterday", `{"in_days":-1}`, today.AddDate(0, 0, -1)},
		{"today", `{"in_days":0}`, today},
		{"a weekday", `{"weekday":"` + strings.ToLower(today.AddDate(0, 0, -3).Weekday().String()) + `"}`, today.AddDate(0, 0, -3)},
		{"a date", fmt.Sprintf(`{"on_month":%d,"on_day":%d}`, today.AddDate(0, 0, -20).Month(), today.AddDate(0, 0, -20).Day()), today.AddDate(0, 0, -20)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const said = "132, left arm, and I told you when"
			w, o := officeWorld(t, readingPlan)
			w.interp.On(said, `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[`+
				`{"field":"systolic","value":"132"},{"field":"arm","value":"left"},{"field":"measured_on","value":"","day":`+tc.day+`}]}]}`)
			o.add("cuff", "calibrated")
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(askReading, "Over to you")
			w.handoffParked("reading")
			c.say(said, "Done: Take the blood pressure")
			if got := w.opInput("reading"); !strings.Contains(got, tc.want.Format(time.DateOnly)) || !regexp.MustCompile(`"systolic": ?132\b`).MatchString(got) {
				t.Errorf("recorded %s, want the number 132 on %s", got, tc.want.Format(time.DateOnly))
			}
		})
	}
}

// The person changes the very goal that waits on them: what was prepared is made anew and handed over, the old draft and its question are
// gone, and it is the same goal.
func TestHO24_TheGoalThatWaitsOnThePersonCanBeChanged(t *testing.T) {
	changes := map[string]struct{ from, to, words, fresh string }{
		"warranty": {"coffee machine", "grinder", "It is the grinder that broke, not the other one", "my grinder from"},
		"permit":   {"Elm Street 4", "Oak Street 9", "We moved it, the address is Oak Street 9 now", "Form 12 for Oak Street 9"},
		"reading":  {"cuff", "wrist band", "I use the wrist band instead", "Sit still with the wrist band"},
	}
	for _, h := range handoffCases() {
		t.Run(h.name, func(t *testing.T) {
			ch := changes[h.name]
			var again string
			for _, key := range []string{"draft", "form", "guide"} {
				if strings.Contains(h.plan, `{"key":"`+key+`"`) {
					again = strings.ReplaceAll(strings.ReplaceAll(h.plan, `"`+key+`"`, `"`+key+`_new"`), `"`+ch.from+`"`, `"`+ch.to+`"`)
				}
			}
			w, o := officeWorld(t, h.plan, again)
			w.interp.On(ch.words, InterpretAmend).On(h.give, InterpretValues(h.values...))
			o.add(h.document, h.content)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(h.ask, "Over to you")
			w.handoffParked(h.step)
			said := c.say(ch.words, "Over to you")
			if last := said[len(said)-1]; !strings.Contains(last, ch.fresh) || strings.Contains(last, h.prepared) {
				t.Errorf("handed over %q, want only what was prepared after the change", last)
			}
			w.handoffParked(h.step)
			if n := w.openObligations(); n != 1 {
				t.Errorf("%d questions are open, want one", n)
			}
			c.say(h.give, "Done: "+h.statement)
			if n, g := o.settledBy(h.document), w.count(`SELECT count(*) FROM robotelos_goals`); n != 1 || g != 1 {
				t.Errorf("settled %d times for %d goals, want one of each", n, g)
			}
		})
	}
}

// Weeks later the draft is wanted again: the person asks for it in their words, and with two goals open it is the one they mean.
func TestHO25_ThePersonCanHaveTheDraftAgain(t *testing.T) {
	cases := handoffCases()
	for i, h := range cases {
		other := cases[(i+1)%len(cases)]
		t.Run(h.name, func(t *testing.T) {
			again := "Give me the text for the " + h.name + " again"
			w, _ := officeWorld(t, h.plan, other.plan)
			w.interp.On(again, InterpretRepeat)
			w.chooser.On(again, "g1")
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(h.ask, "Over to you")
			w.handoffParked(h.step)
			c.say(other.ask, "Over to you")
			w.handoffParked(other.step)
			said := c.say(again, "Over to you")
			if last := said[len(said)-1]; !strings.Contains(last, h.prepared) || strings.Contains(last, other.prepared) {
				t.Errorf("given again: %q", last)
			}
			if n := w.openObligations(); n != 2 {
				t.Errorf("%d questions are open, want both", n)
			}
		})
	}
}

// A planner that writes a result nobody has given, whatever it says about where it is from, does not spare the person the question.
func TestHO26_AResultThePlannerMadeUpIsNotUsed(t *testing.T) {
	made := map[string]string{
		"warranty": `{"submitted":"Monday","remedy":"replacement","evidence":"doc-delivery"}`, "permit": `{"notice":"doc-notice"}`,
		"reading": `{"systolic":120,"arm":"left","measured_on":"2030-01-01"}`,
	}
	for _, label := range []string{`{"source":"derived","confidence":1,"quote":""}`, `{"source":"inferred","confidence":0.99,"quote":""}`, `{"source":"user","confidence":1,"quote":"it is all settled"}`} {
		eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
			var in map[string]any
			if err := json.Unmarshal([]byte(made[h.name]), &in); err != nil {
				t.Fatal(err)
			}
			labels := map[string]json.RawMessage{}
			for field := range in {
				labels[field] = json.RawMessage(label)
			}
			provenance, _ := json.Marshal(labels)
			before, _, _ := strings.Cut(h.plan, `{"key":"`+h.step+`"`)
			w.model.answers = []json.RawMessage{json.RawMessage(before + `{"key":"` + h.step + `","capability":"` + h.record + `","input":` + made[h.name] + `,"provenance":` + string(provenance) + `}]}`)}
			o.add(h.document, h.content)
			w.start(w.engine("engine-1", engine.Hooks{}))
			c := w.converse()
			c.say(h.ask, "Over to you")
			w.handoffParked(h.step)
			if n := o.called(h.record); n != 0 {
				t.Errorf("%s: a made up result was recorded %d times", label, n)
			}
		})
	}
}
