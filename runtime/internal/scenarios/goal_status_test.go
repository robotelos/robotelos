//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A person with several goals at once asks how one of them is going, and changes one, by describing it (robotelos/robotelos#855, plan
// 3.31). Every scenario runs with two unrelated sets of goals of the same kinds: one that waits for a yes, one that waits for a value, one
// that watches a source, one that is over, and one that repeats. The words and the capabilities differ, the kinds and the answers do not.

// goalOf is one goal of a set: what the person writes for it, the plan it gets, what they are told when it stands, and its own words.
type goalOf struct {
	say, plan, until, objective string
}

// goalSet is a set of goals of the same person.
type goalSet struct {
	name                        string
	yes, value, watching, ended goalOf
	field, given                string // the value the person is asked for, and what they give
	other                       string // the plan after a change of the goal that waits for the yes
	schedule                    string // the task of the goal that repeats
}

const (
	oneAppointment = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book the appointment at the north office"},
	  "steps":[{"key":"book","capability":"office.appointment.book","input":{"permit":"permit","office":"north"}}]}`
	readThePermit = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book the appointment at the north office"},
	  "steps":[{"key":"look","capability":"catalog.item.get","input":{"item":"permit"}}]}`
	lampAtAGuess = `{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Order a lamp"},
	  "steps":[{"key":"order","capability":"shop.order.place","input":{"product":"lamp","price":1},"provenance":{"price":{"source":"default","confidence":0.1},"product":{"source":"user","confidence":1}}}]}`
)

func goalSets() []goalSet {
	return []goalSet{
		{
			name:     "evening",
			yes:      goalOf{askToGo, JustATaxi, "yes or no", "Get to the restaurant"},
			value:    goalOf{"Book a table for tonight at 19:00", GuessedParty, "Quick question", "Reserve a table"},
			watching: goalOf{"Tell me when the camera gets cheap", priceWatch(inSeconds(300)), "On it", "Tell me when the camera costs less than 800"},
			ended:    goalOf{"What does the camera cost?", briefPlan(), "Done:", "Brief me on the camera price"},
			field:    "party_size", given: "4", other: OnFootInstead, schedule: "Tell me the camera price every day",
		},
		{
			name:     "office",
			yes:      goalOf{"Book the appointment at the north office", oneAppointment, "yes or no", "Book the appointment at the north office"},
			value:    goalOf{"Order a lamp", lampAtAGuess, "Quick question", "Order a lamp"},
			watching: goalOf{"Tell me when the shirt comes in red", itemWatch("shirt", `"field":"variants","op":"contains","value":"red"`, inSeconds(300)), "On it", "Tell me when shirt is as asked"},
			ended:    goalOf{"How is my permit?", briefItemPlan(), "Done:", "Tell me the status of the permit"},
			field:    "price", given: "40", other: readThePermit, schedule: "Tell me the status of the permit every day",
		},
	}
}

// goalsCatalog has the capabilities of both sets.
func goalsCatalog(t *testing.T) *taskplanner.Registry {
	t.Helper()
	defs := allowanceCatalog(t).List()
	for _, d := range transportCatalog(t).List() {
		if i := slices.IndexFunc(defs, func(have taskplanner.CapabilityDef) bool { return have.ID == d.ID }); i >= 0 {
			defs[i] = d
		} else {
			defs = append(defs, d)
		}
	}
	reg, err := taskplanner.NewRegistry(defs...)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// severalGoals is a conversation in which the person has asked for the goals, one after the other, and every one of them stands: the yes
// and the value are asked for, the source is watched. more are the answers of the planner after those.
type severalGoals struct {
	*world
	c              *talk
	order, booking *Writer
	runs           []string
}

func startGoals(t *testing.T, goals []goalOf, more ...string) *severalGoals {
	t.Helper()
	var plans []string
	for _, g := range goals {
		plans = append(plans, g.plan)
	}
	w := newWorld(t, append(plans, more...)...)
	w.catalog = goalsCatalog(t)
	s := &severalGoals{world: w, order: &Writer{}, booking: &Writer{}}
	w.providers = map[string]engine.Provider{
		"restaurant.reserve": w.rest, "taxi.book": w.taxi, "route.walk": &walker{}, "shop.order.place": s.order, "office.appointment.book": s.booking,
		"shop.price.get": &Source{Answers: prices(950)}, "catalog.item.get": &Source{Answers: []string{`{"status":"pending","variants":["blue"],"stock":{},"version":"1"}`}},
	}
	s.c = w.converse()
	for _, g := range goals {
		w.interp.On(g.say, InterpretWork)
	}
	return s
}

func (s *severalGoals) ask(goals []goalOf) {
	s.t.Helper()
	for i, g := range goals {
		s.c.say(g.say, g.until)
		s.eventually("the goal to stand: "+g.objective, func() bool {
			return s.count(`SELECT count(*) FROM robotelos_goals`) == i+1 && s.count(`SELECT count(*) FROM robotelos_goals g WHERE g.status = 'ACTIVE'
				AND NOT EXISTS (SELECT 1 FROM robotelos_engine_runs r JOIN robotelos_engine_waits w USING (run_id) WHERE r.goal_id = g.goal_id AND w.status = 'OPEN')`) == 0
		})
		s.runs = append(s.runs, s.str(`SELECT run_id FROM robotelos_engine_runs ORDER BY created_at DESC LIMIT 1`))
	}
}

func parallel(t *testing.T, set goalSet, more ...string) *severalGoals {
	t.Helper()
	goals := []goalOf{set.yes, set.value, set.watching, set.ended}
	s := startGoals(t, goals, more...)
	s.start(s.engine("engine-1", engine.Hooks{}))
	s.ask(goals)
	return s
}

// how asks about a goal in words the models are told the meaning of: ref is the goal they mean, "" for none in particular.
func (s *severalGoals) how(words, ref, want string) string {
	s.t.Helper()
	s.interp.On(words, InterpretStatus)
	if ref != "" {
		s.chooser.On(words, ref)
	}
	until := "That one: "
	if ref == "" || strings.HasPrefix(want, "All I have") {
		until = "All I have: "
	}
	said := s.c.say(words, until)
	got := said[len(said)-1]
	if !strings.Contains(got, want) {
		s.t.Errorf("%q was answered with %q, want %q in it", words, got, want)
	}
	return got
}

// ledger is what a question must leave as it was: the goals, runs, commands, questions, calls of a provider and of the planner. The source
// that is watched is read on, so queries are not counted.
func (s *severalGoals) ledger() string {
	s.t.Helper()
	return s.str(`SELECT concat_ws(' ', (SELECT count(*) FROM robotelos_goals), (SELECT count(*) FROM robotelos_engine_runs),
		(SELECT count(*) FROM robotelos_engine_commands), (SELECT string_agg(wait_id || status || version, ',' ORDER BY wait_id) FROM robotelos_engine_waits WHERE kind <> 'TIMER'),
		(SELECT string_agg(run_id || plan_revision, ',' ORDER BY run_id) FROM robotelos_engine_runs),
		(SELECT count(*) FROM robotelos_engine_operations WHERE op_key LIKE 'm%'))`)
}

// internal is what no person may be shown: the ids of the platform and the refs the models copy.
var internal = regexp.MustCompile(`\b(run|goal|conv|evt|std|cmd|wait)_[0-9a-z]+|\b[gs][0-9]+\b`)

func (s *severalGoals) goalOfRun(run string) string {
	s.t.Helper()
	return s.str(`SELECT g.status FROM robotelos_goals g JOIN robotelos_engine_runs r USING (goal_id) WHERE r.run_id = $1`, run)
}

// GS1: each goal is asked about by describing it, and the answer is about that goal and says its recorded state. A goal that repeats is
// one goal, with its schedule and its last round. Asking records nothing, and nothing internal is told.
func TestGS1_EachGoalIsAskedAboutByDescribingIt(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			s := parallel(t, set)
			s.stand("std_daily", s.c.conv.ID(), 24*time.Hour, 30*24*time.Hour, func(st *engine.Standing) { st.Text = set.schedule })
			s.exec(`UPDATE robotelos_standing_goals SET next_slot_at = now() WHERE standing_id = 'std_daily'`)
			s.c.hear("Done:")
			before := s.ledger()

			for _, q := range []struct{ words, ref, want string }{
				{"What about the first thing?", "g1", "That one: " + set.yes.objective + ": NEEDS_APPROVAL (asks:"},
				{"And the second?", "g2", "That one: " + set.value.objective + ": NEEDS_ANSWER (asks:"},
				{"Are you still looking?", "g3", "That one: " + set.watching.objective + ": WATCHING."},
				{"What came of my question?", "g4", "That one: " + set.ended.objective + ": ACHIEVED (told: Done:"},
				{"And the daily one?", "s1", "That one: " + set.schedule + ": REPEATS (last round: ACHIEVED)"},
			} {
				if got := s.how(q.words, q.ref, q.want); internal.MatchString(got) {
					t.Errorf("the reply shows %q", internal.FindString(got))
				}
			}
			if after := s.ledger(); after != before {
				t.Errorf("asking changed what is recorded:\n%s\n%s", before, after)
			}

			told := s.interp.Goals()
			if last := told[len(told)-1]; len(last) != 5 {
				t.Errorf("the interpreter was told of %+v, want the five goals", last)
			}
			asked := s.chooser.Asked()
			if last := asked[len(asked)-1]; last.Act != interaction.ActAskStatus || len(last.Candidates) != 5 {
				t.Errorf("the chooser was asked %+v, want the five goals for ASK_STATUS", last)
			}
			for _, r := range s.narr.Requests() {
				for _, f := range r.Facts {
					if b, _ := json.Marshal(f.Data); f.Kind == narrator.KindGoalStatus && internal.Match(b) {
						t.Errorf("the narrator was given %q: %s", internal.Find(b), b)
					}
				}
			}

			// What the person changes about the schedule is what they are told next.
			if got, err := s.change(s.schedules(), s.c.conv.ID(), capabilities.SchedulePause, `{}`, "k-pause"); err != nil || got != "paused" {
				t.Fatalf("pause: %q %v", got, err)
			}
			s.how("Is the daily one off?", "s1", set.schedule+": REPEATS_PAUSED (reason: PERSON)")
		})
	}
}

// GS2: a question about everything names every goal with its state; words that fit none, or a chooser that cannot be reached, are answered
// the same way, and no goal is presented as the one that was meant.
func TestGS2_AQuestionAboutNoGoalInParticularIsAnsweredWithAll(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			s := parallel(t, set)
			before := s.ledger()
			all := "All I have: " + set.yes.objective + ": NEEDS_APPROVAL"
			for _, words := range []string{"What are you doing for me?", "How is my tax return going?"} {
				got := s.how(words, "", all)
				for _, part := range []string{set.value.objective + ": NEEDS_ANSWER", set.watching.objective + ": WATCHING", set.ended.objective + ": ACHIEVED"} {
					if !strings.Contains(got, part) {
						t.Errorf("%q leaves out %q: %q", words, part, got)
					}
				}
			}
			s.chooser.Down()
			s.how("And the first thing?", "g1", all)
			if after := s.ledger(); after != before {
				t.Errorf("asking changed what is recorded:\n%s\n%s", before, after)
			}
		})
	}
}

// GS3: while one goal waits for a value, the person changes another by describing it. Only that one is planned again; the question stays
// open, and its answer still goes to the goal that asked. A change of the goal that asks, or one that names none, plans nothing.
func TestGS3_AGoalIsChangedWhileAnotherWaitsForAValue(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.yes, set.value}
			s := startGoals(t, goals, set.other)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			yes, value := s.runs[0], s.runs[1]

			s.interp.On("Make that different", InterpretAmend).On("Change the thing you asked about", InterpretAmend).On("Do the first one another way", InterpretAmend).
				On("Take this", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"ANSWER_INPUT","values":[{"field":"`+set.field+`","value":"`+set.given+`"}]}]}`)
			s.chooser.On("Change the thing you asked about", "g2").On("Do the first one another way", "g1")

			s.c.say("Make that different", "Which one do you mean?")
			s.c.say("Change the thing you asked about", "Quick question")
			if n := s.count(`SELECT count(*) FROM robotelos_engine_commands`); n != 0 {
				t.Fatalf("%d commands for a change that is about no goal that can be changed", n)
			}

			s.c.say("Do the first one another way", "Done: "+set.yes.objective)
			if got := s.str(`SELECT string_agg(plan_revision::text, ' ' ORDER BY created_at) FROM robotelos_engine_runs`); got != "2 1" {
				t.Errorf("the plans are at revisions %s, want only the first revised", got)
			}
			if n := s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND run_id = $1`, value); n != 1 {
				t.Errorf("%d questions of the other goal are open, want it as it was", n)
			}
			works := s.interp.OpenWorks()
			if last := works[len(works)-1]; !slices.Equal(last, []string{set.yes.objective}) {
				t.Errorf("the interpreter was told that %v can be changed, want only the goal that asks nothing", last)
			}
			s.how("How are the two?", "", set.yes.objective+": ACHIEVED")

			s.c.say("Take this", "")
			s.eventually("the answer to reach the goal that asked", func() bool {
				return s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'RESOLVED' AND run_id = $1`, value) == 1
			})
			if got := s.goalOfRun(yes); got != "ACHIEVED" {
				t.Errorf("the changed goal is %s", got)
			}
			if n := s.count(`SELECT count(*) FROM robotelos_goals`); n != 2 {
				t.Errorf("%d goals, want the two: a change is no new goal", n)
			}
		})
	}
}

// GS4: one goal is put on hold, taken up again and stopped by describing it, while the others go on untouched. The state that is told
// is right after each step, also from an engine that took over.
func TestGS4_OneGoalIsPausedResumedAndStoppedWhileTheOthersGoOn(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.yes, set.value, set.watching}
			s := startGoals(t, goals)
			run := func(owner string) (stop func()) {
				ctx, cancel := context.WithCancel(s.ctx)
				ended := make(chan error, 1)
				e := s.engine(owner, engine.Hooks{})
				go func() { ended <- e.Run(ctx) }()
				return func() { cancel(); <-ended }
			}
			stop := run("engine-1")
			s.ask(goals)
			untouched := func(step string) {
				t.Helper()
				for _, run := range s.runs[:2] {
					if got := s.str(`SELECT g.status || '/' || r.plan_revision || '/' || (SELECT count(*) FROM robotelos_engine_waits w WHERE w.run_id = r.run_id AND w.status = 'OPEN')
						FROM robotelos_goals g JOIN robotelos_engine_runs r USING (goal_id) WHERE r.run_id = $1`, run); got != "ACTIVE/1/1" {
						t.Errorf("%s: another goal is %s, want it untouched", step, got)
					}
				}
			}
			s.interp.On("Leave the looking for now", InterpretSuspend).On("Look again", InterpretResume).On("Never mind the looking", InterpretCancel)
			for _, words := range []string{"Leave the looking for now", "Look again", "Never mind the looking"} {
				s.chooser.On(words, "g3")
			}

			s.c.say("Leave the looking for now", "")
			s.eventually("the goal to be on hold", func() bool { return s.goalOfRun(s.runs[2]) == "SUSPENDED" })
			s.how("Are you looking?", "g3", set.watching.objective+": ON_HOLD.")
			untouched("on hold")

			// While no engine runs, a wish is recorded and not applied: that is what is told.
			stop()
			s.c.send("Look again")
			s.eventually("the wish to be recorded", func() bool {
				return s.count(`SELECT count(*) FROM robotelos_engine_commands WHERE status = 'PENDING'`) == 1
			})
			s.how("Did you get that?", "g3", set.watching.objective+": CHANGING.")
			stop = run("engine-2")
			s.eventually("the goal to go on", func() bool {
				return s.goalOfRun(s.runs[2]) == "ACTIVE" && s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE run_id = $1 AND kind = 'TIMER' AND status = 'OPEN'`, s.runs[2]) == 1
			})
			s.how("Are you looking again?", "g3", set.watching.objective+": WATCHING.")
			untouched("taken up again")

			stop()
			s.c.send("Never mind the looking")
			s.eventually("the stop to be recorded", func() bool {
				return s.count(`SELECT count(*) FROM robotelos_engine_commands WHERE status = 'PENDING'`) == 1
			})
			s.how("Did you hear me?", "g3", set.watching.objective+": STOPPING.")
			defer run("engine-3")()
			s.eventually("the goal to be dropped and told", func() bool {
				return s.goalOfRun(s.runs[2]) == "ABANDONED" && s.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, s.runs[2]) == "CANCELLED"
			})
			s.how("Did you stop looking?", "g3", set.watching.objective+": DROPPED (told: Stopped:")
			s.how("And the first?", "g1", set.yes.objective+": NEEDS_APPROVAL")
			untouched("stopped")
		})
	}
}

// GS5: a question about a goal is answered when the conversation has as many open goals as it may, and with none at all it is no question
// about a goal.
func TestGS5_AQuestionIsAnsweredAtTheLimitOfOpenGoals(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.watching}
			for _, more := range []string{" too", " as well", " also", " please"} {
				g := set.watching
				g.say += more
				goals = append(goals, g)
			}
			s := startGoals(t, goals)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			if len(goals) != engine.MaxOpenGoals {
				t.Fatalf("%d goals are not the limit", len(goals))
			}
			if got := s.how("What is going on?", "", "All I have: "); strings.Count(got, ": WATCHING") != engine.MaxOpenGoals {
				t.Errorf("not every goal is named: %q", got)
			}
			if n := s.count(`SELECT count(*) FROM robotelos_engine_runs`); n != engine.MaxOpenGoals {
				t.Errorf("%d runs after the question", n)
			}
		})
	}
}

// GS6: only the goals of the conversation are told: not those of another conversation of the person, and none of another account.
func TestGS6_GoalsOfAnotherConversationOrAccountAreNotTold(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.watching}
			s := startGoals(t, goals, set.ended.plan)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			here := s.c.conv.ID()

			s.c = s.converse()
			s.interp.On(set.ended.say, InterpretWork)
			s.c.say(set.ended.say, "Done:")
			if got := s.how("What is going on?", "", set.ended.objective+": ACHIEVED"); strings.Contains(got, set.watching.objective) {
				t.Errorf("a goal of another conversation is told: %q", got)
			}
			views, err := engine.GoalViews(s.ctx, s.appDB(), alice.Account, here)
			if err != nil || len(views) != 1 || views[0].State != engine.GoalWatching || views[0].Until.IsZero() || views[0].Next.IsZero() {
				t.Fatalf("the views of the first conversation: %+v %v", views, err)
			}
			if views, err := engine.GoalViews(s.ctx, s.appDB(), "acct_of_somebody_else", here); err != nil || len(views) != 0 {
				t.Errorf("another account sees %+v %v", views, err)
			}
		})
	}
}

// GS7: a yes and a question in one turn: the yes is carried out for the goal that waits for it, and the question is answered.
func TestGS7_AYesAndAQuestionInOneTurn(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.yes, set.watching}
			s := startGoals(t, goals)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			words := "Yes, go ahead, and are you still looking?"
			s.interp.On(words, InterpretApproveAndStatus)
			s.chooser.On(words, "g2")
			said := strings.Join(s.c.say(words, "That one: "+set.watching.objective+": WATCHING."), "\n")
			if !strings.Contains(said, "Done: "+set.yes.objective) {
				s.eventually("the step to be done", func() bool { return s.goalOfRun(s.runs[0]) == "ACHIEVED" })
			}
			_, rides := s.taxi.Counts()
			if n := rides + s.booking.Count(); n != 1 {
				t.Errorf("%d calls for one yes", n)
			}
		})
	}
}

// GS8: a schedule that used up its rounds is told as paused, with why and how its last round went. Neither its rounds nor the message that
// told the person are goals of their own.
func TestGS8_AScheduleThatPausedItselfIsOneGoal(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			s := startGoals(t, []goalOf{set.ended})
			s.stand("std_twice", s.c.conv.ID(), time.Second, time.Hour, func(st *engine.Standing) { st.Text, st.MaxSlots = set.schedule, 2 })
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.eventually("the schedule to pause and the person to be told", func() bool {
				return s.standingState("std_twice") == "PAUSED/budget" && s.saidTimes(nil, "used up") == 1
			})
			got := s.how("How is the daily one?", "", "All I have: "+set.schedule+": REPEATS_PAUSED (reason: BUDGET) (last round: ACHIEVED).")
			if strings.Contains(got, ";") {
				t.Errorf("more than the one goal is told: %q", got)
			}
		})
	}
}
