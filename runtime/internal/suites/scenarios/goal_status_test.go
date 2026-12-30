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

	"github.com/robotelos/robotelos/protocol/client/robotelos"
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

// waitThenAct is a goal of the kind of the set that waits for a time before it acts, and the capability it acts with.
func waitThenAct(set goalSet, at string) (goalOf, string) {
	if set.name == "evening" {
		return goalOf{"Book the table when the booking opens", tableAtTime(at), "On it", "Reserve a table for two at 19:00"}, "restaurant.reserve"
	}
	return goalOf{"Book the appointment when the calendar opens", strings.NewReplacer(
		`"Reserve a table for two at 19:00"`, `"Book the appointment when it opens"`, `"fact":"reservation.status","op":"equals","value":"confirmed"`, `"fact":"booked","op":"exists"`,
		"restaurant.reserve", "office.appointment.book", `{"date":"2030-06-15","party_size":2,"time":"19:00"}`, `{"permit":"permit","office":"north"}`,
		`{"reservation.status":"status","reservation.id":"reservation_id"}`, `{"booked":"receipt"}`).Replace(tableAtTime(at)), "On it", "Book the appointment when it opens"}, "office.appointment.book"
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
	// The repair's capabilities play no part here; without them the catalog stays under taskplanner.SelectionThreshold, so that the
	// scripted planner answers in one call and is not first asked to choose from an index.
	defs = slices.DeleteFunc(defs, func(d taskplanner.CapabilityDef) bool {
		return slices.Contains([]string{capabilities.PhotosRead, capabilities.DraftsWrite, capabilities.QuotesRecord, capabilities.CalendarBusy, capabilities.AppointmentRecord}, d.ID)
	})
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
	before := s.count(`SELECT count(*) FROM robotelos_goals`) // goals asked earlier, in this conversation or another one
	for i, g := range goals {
		s.c.say(g.say, g.until)
		s.eventually("the goal to stand: "+g.objective, func() bool {
			return s.count(`SELECT count(*) FROM robotelos_goals`) == before+i+1 && s.count(`SELECT count(*) FROM robotelos_goals g WHERE g.status = 'ACTIVE'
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
var internal = regexp.MustCompile(`(?i)\b(run|goal|conv|evt|std|cmd|wait|par)_[0-9a-z]+|\b[gs][0-9]+\b`)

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
			s.how("Is the daily one off?", "s1", set.schedule+": REPEATS_PAUSED (reason: STANDING_PERSON)")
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

// GS6: goals belong to the person, not to the conversation (ADR 0065): the goals the person set in another conversation with the same
// agent are told too, and none of another account.
func TestGS6_GoalsOfAnotherConversationAreToldAndNoneOfAnotherAccount(t *testing.T) {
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
			s.how("What is going on?", "", set.watching.objective+": WATCHING; "+set.ended.objective+": ACHIEVED")
			views, err := engine.GoalViews(s.ctx, s.appDB(), alice.Account, here, alice.ID, engine.Owner{})
			if err != nil || len(views) != 1 || views[0].State != engine.GoalWatching || views[0].Until.IsZero() || views[0].Next.IsZero() {
				t.Fatalf("the views of the first conversation alone: %+v %v", views, err)
			}
			if views, err := engine.GoalViews(s.ctx, s.appDB(), "acct_of_somebody_else", here, alice.ID, engine.Owner{Environment: "test", Agent: "concierge", Principal: alice.ID}); err != nil || len(views) != 0 {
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
			got := s.how("How is the daily one?", "", "All I have: "+set.schedule+": REPEATS_PAUSED (reason: STANDING_BUDGET) (last round: ACHIEVED).")
			if strings.Contains(got, ";") {
				t.Errorf("more than the one goal is told: %q", got)
			}
		})
	}
}

// GS9: a change of a goal that is still taking in another one is no new goal, and no answer to what another goal or request asks: the
// person is told that the first change is being taken in.
func TestGS9_AChangeOfAGoalThatIsBeingChangedIsNoNewGoal(t *testing.T) {
	for _, set := range goalSets() {
		for _, planned := range []bool{true, false} { // whether what asks for a value has a plan
			t.Run(set.name+map[bool]string{true: "/a goal asks", false: "/a request asks"}[planned], func(t *testing.T) {
				goals, answers := []goalOf{set.yes, set.value}, []string{set.other}
				if !planned {
					goals, answers = goals[:1], []string{AskForTime, set.other}
				}
				s := startGoals(t, goals, answers...)
				ctx, stop := context.WithCancel(s.ctx)
				ended := make(chan error, 1)
				e := s.engine("engine-1", engine.Hooks{})
				go func() { ended <- e.Run(ctx) }()
				s.ask(goals)
				if !planned {
					s.interp.On("Book a table for two", InterpretWork)
					s.c.say("Book a table for two", "Quick question")
					s.eventually("the question to be open", func() bool { return s.waits("OPEN") == 2 })
				}
				stop()
				<-ended

				s.interp.On("Do the first one another way", InterpretAmend).On("No, yet another way", InterpretAmend)
				s.chooser.On("Do the first one another way", "g1").On("No, yet another way", "g1")
				s.c.send("Do the first one another way")
				s.eventually("the change to be recorded", func() bool {
					return s.count(`SELECT count(*) FROM robotelos_engine_commands WHERE status = 'PENDING'`) == 1
				})
				before := s.ledger()
				s.c.say("No, yet another way", "Not changed. That one: "+set.yes.objective+": CHANGING.")
				if after := s.ledger(); after != before {
					t.Errorf("the change that was not taken left\n%s\nwant\n%s", after, before)
				}
				s.start(s.engine("engine-2", engine.Hooks{}))
				s.eventually("the first change to be carried out", func() bool { return s.goalOfRun(s.runs[0]) == "ACHIEVED" })
			})
		}
	}
}

// GS10: another member of the conversation may ask about a goal, and is told that it waits for somebody else. They cannot change it, and
// what they say about it starts nothing.
func TestGS10_AnotherMemberAsksButDoesNotChange(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.yes, set.watching}
			s := startGoals(t, goals)
			conv, err := s.client.StartGroup(s.ctx, "Together", "concierge")
			if err != nil {
				t.Fatal(err)
			}
			if err := conv.Invite(s.ctx, bob.ID, ""); err != nil {
				t.Fatal(err)
			}
			theirs, err := telephoneScenarioClient(t, s.world, bob, "text").Join(s.ctx, conv.ID())
			if err != nil {
				t.Fatal(err)
			}
			agent := ""
			for _, p := range conv.Participants() {
				if p.Kind == "agent" {
					agent = p.ID
				}
			}
			// tell sends the words to the agent and waits until a reply to the conversation has the text.
			tell := func(c *robotelos.Conversation, words, until string) {
				t.Helper()
				if err := c.Send(s.ctx, words, robotelos.Mention(agent)); err != nil {
					t.Fatal(err)
				}
				s.eventually(until, func() bool { return s.saidTimes(nil, until) > 0 })
			}
			s.start(s.engine("engine-1", engine.Hooks{}))
			for i, g := range goals {
				tell(conv, g.say, g.until)
				s.eventually("the goal to stand", func() bool {
					return s.count(`SELECT count(*) FROM robotelos_engine_runs r JOIN robotelos_engine_waits w USING (run_id) WHERE w.status = 'OPEN'`) == i+1
				})
			}
			s.interp.On("How is that going?", InterpretStatus).On("And for me?", InterpretStatus).On("Do that another way", InterpretAmend)
			s.chooser.On("How is that going?", "g1").On("And for me?", "g1").On("Do that another way", "g1")
			before := s.ledger()
			tell(theirs, "How is that going?", "That one: "+set.yes.objective+": NEEDS_OTHER")
			if n := s.saidTimes(nil, "(others: true)"); n != 1 {
				t.Errorf("the other member was told %d times that it is not theirs, want once", n)
			}
			tell(theirs, "Do that another way", "Not changed. That one: "+set.yes.objective+": NEEDS_OTHER")
			tell(conv, "And for me?", "That one: "+set.yes.objective+": NEEDS_APPROVAL")
			if n := s.saidTimes(nil, "(others: true)"); n != 2 {
				t.Errorf("%d replies say that it is not theirs, want only the two to the other member", n)
			}
			if after := s.ledger(); after != before {
				t.Errorf("the questions left\n%s\nwant\n%s", after, before)
			}
		})
	}
}

// GS11: a value the interpreter takes for a change of the goal that asks for it is the answer, although other goals can be changed: which
// goal is meant is not asked.
func TestGS11_AValueForWhatIsAskedIsTheAnswer(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.yes, set.value}
			s := startGoals(t, goals)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			s.interp.On("Make it this", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"AMEND_WORK","values":[{"field":"`+set.field+`","value":"`+set.given+`"}]}]}`)
			s.c.send("Make it this")
			s.eventually("the answer to reach the goal that asked", func() bool {
				return s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'RESOLVED' AND run_id = $1`, s.runs[1]) == 1
			})
			if n := len(s.chooser.Asked()); n != 0 {
				t.Errorf("which goal is meant was looked for %d times", n)
			}
			if n := s.count(`SELECT count(*) FROM robotelos_engine_commands WHERE kind = 'REPLAN'`) + s.count(`SELECT count(*) FROM robotelos_goals`) - len(goals); n != 0 {
				t.Errorf("%d changes or new goals", n)
			}
		})
	}
}

// GS12: a goal that waits for a time says until when, and a request that could not be done is told with why, although it never became a
// goal. A request whose question was answered is the goal it became, once. A stop and a question about the rest go in one turn.
func TestGS12_WhatWaitsForATimeAndWhatCouldNotBeDone(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goal, act := waitThenAct(set, inSeconds(300))
			s := startGoals(t, []goalOf{goal}, CannotSendMail, AskForTime, ReserveAnswer)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask([]goalOf{goal})
			s.interp.On("Send an email", InterpretWork).On("Book a table for two", InterpretWork).On("at 19:00", InterpretAnswer)
			s.c.say("Send an email", "cannot")
			s.how("Will it be done in time?", "g1", goal.objective+": WAITING.")
			told := s.how("And the email?", "g2", "That one: Send an email: ENDED (told: ")
			if !strings.Contains(told, "cannot") {
				t.Errorf("%q does not say why", told)
			}
			s.c.say("Book a table for two", "Quick question")
			s.eventually("the question to be open", func() bool { return s.waits("OPEN") == 2 }) // with the timer of the first
			s.c.say("at 19:00", "Done:")
			if all := s.how("What is there?", "", goal.objective+": WAITING"); strings.Count(all, ";") != 2 {
				t.Errorf("want the goal that waits, the request that ended and the table, once each: %q", all)
			}

			s.interp.On("Drop the first, and what about the email?", `{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"CANCEL_WORK"},{"key":"b","kind":"ASK_STATUS"}]}`)
			s.chooser.On("Drop the first, and what about the email?", "g2")
			s.c.say("Drop the first, and what about the email?", "That one: Send an email: ENDED")
			s.eventually("the goal to be dropped", func() bool { return s.goalOfRun(s.runs[0]) == "ABANDONED" })
			if n := s.count(`SELECT count(*) FROM robotelos_engine_operations WHERE run_id = $1 AND capability = $2`, s.runs[0], act); n != 0 {
				t.Errorf("%d calls of a goal that waited and was dropped", n)
			}
		})
	}
}

// GS13: of many schedules that are over only the last few are told, the latest ones, and the one that goes on always.
func TestGS13_OfTheSchedulesThatAreOverTheLastAreTold(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			s := startGoals(t, nil)
			conv := s.c.conv.ID()
			for i, name := range []string{"on", "first", "second", "third", "fourth", "fifth"} {
				id := "std_" + name
				s.stand(id, conv, time.Hour, 48*time.Hour, func(st *engine.Standing) { st.Text = set.schedule + ", the " + name })
				if i == 0 {
					continue
				}
				// The first ended first.
				if _, err := s.admin.ExecContext(s.ctx, `UPDATE robotelos_standing_goals SET status = 'ENDED', end_reason = 'until', updated_at = now() - $2 * interval '1 hour' WHERE standing_id = $1`, id, 10-i); err != nil {
					t.Fatal(err)
				}
			}
			got := s.how("What is there?", "", set.schedule+", the on: REPEATS;")
			for _, name := range []string{"third", "fourth", "fifth"} {
				if !strings.Contains(got, set.schedule+", the "+name+": REPEATS_ENDED (reason: STANDING_UNTIL)") {
					t.Errorf("%q does not tell the %s", got, name)
				}
			}
			if strings.Contains(got, "the first") || strings.Contains(got, "the second") {
				t.Errorf("%q tells what ended long ago", got)
			}
			// What is left out does not change the ref of the others, and is not read at all.
			views, err := engine.GoalViews(s.ctx, s.appDB(), alice.Account, conv, alice.ID, engine.Owner{})
			var refs []string
			for _, v := range views {
				refs = append(refs, v.Ref)
			}
			if want := []string{"s1", "s4", "s5", "s6"}; err != nil || !slices.Equal(refs, want) {
				t.Errorf("the schedules read are %v %v, want %v", refs, err, want)
			}
			s.how("What about the last of them?", "s6", "That one: "+set.schedule+", the fifth: REPEATS_ENDED")
		})
	}
}

// GS14: a goal that waits for what the person does themselves (robotelos/robotelos#783) is told as that, with what they come back with,
// beside other goals. Asking neither puts the handoff again nor closes it, and it can still be finished.
func TestGS14_AGoalWhoseNextStepIsThePersonsOwn(t *testing.T) {
	eachHandoff(t, func(t *testing.T, w *world, o *office, h handoffCase) {
		const visit = "Book a visit at Birch Road 1"
		w.model.answers = append(w.model.answers, json.RawMessage(`{"planFormat":"semantic-v2","status":"PLAN","goal":{"statement":"Book a visit"},"steps":[`+
			`{"key":"birch","capability":"visit.book","input":{"address":"Birch Road 1"},"provenance":{"address":{"source":"user","confidence":1,"quote":"Birch Road 1"}}}]}`))
		w.interp.On(visit, InterpretWork)
		o.add(h.document, h.content)
		w.start(w.engine("engine-1", engine.Hooks{}))
		s := &severalGoals{world: w, c: w.converse()}
		s.c.say(h.ask, "Over to you")
		w.handoffParked(h.step)
		s.c.say(visit, "yes or no")
		handedOver := w.saidTimes(nil, "Over to you")

		before := s.ledger()
		one := s.how("How is the thing I have to do?", "g1", "That one: "+h.statement+": NEEDS_ANSWER")
		if !strings.Contains(one, h.asks) || !strings.Contains(one, "(handoff: true)") {
			t.Errorf("%q does not say that the step is the person's own, or what they come back with", one)
		}
		all := s.how("What is there?", "", "Book a visit: NEEDS_APPROVAL")
		if !strings.Contains(all, h.statement+": NEEDS_ANSWER") || strings.Count(all, "handoff: true") != 1 {
			t.Errorf("all: %q", all)
		}
		if after := s.ledger(); after != before {
			t.Errorf("asking left\n%s\nwant\n%s", after, before)
		}
		if n := w.saidTimes(nil, "Over to you"); n != handedOver {
			t.Errorf("handed over %d times after the questions, want %d", n, handedOver)
		}
		s.c.say(h.give, "Done: "+h.statement)
		s.how("And now?", "g1", "That one: "+h.statement+": ACHIEVED")
	})
}
