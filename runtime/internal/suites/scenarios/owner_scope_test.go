//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"
	"time"

	robotelos "github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// Goals belong to an owner, not to a conversation (ADR 0065, robotelos/robotelos#594 slice 0b, plan 3.74). A conversation is only where
// the person's words come in: a goal set in one conversation is told, put on hold, taken up again and stopped from another conversation of
// the same person with the same agent. Nobody else finds it: not another person, not the same person where others read along, not another
// agent, environment or account. Each rule runs over two unrelated goals (goalSets): watching a price, and an office appointment.

// OW1: the person sets a goal in one conversation and steers it from another one; the commands are recorded where they were said, and
// apply to the goal where it runs. What the engine tells when it applied a wish still goes to the conversation of the goal: reports go to
// the owner's stream in slice 2.
func TestOW1_AGoalSetInOneConversationIsSteeredFromAnother(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.watching}
			s := startGoals(t, goals)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			first, run := s.c.conv.ID(), s.runs[0]

			s.c = s.converse()
			second := s.c.conv.ID()
			if first == second {
				t.Fatal("one conversation, not two")
			}
			s.how("What is going on?", "", set.watching.objective+": WATCHING")

			hold, again, stop := "Leave the looking for now", "Look again", "Never mind the looking"
			s.interp.On(hold, InterpretSuspend).On(again, InterpretResume).On(stop, InterpretCancel)
			s.c.send(hold)
			s.eventually("the goal to be on hold", func() bool { return s.goalOfRun(run) == "SUSPENDED" })
			s.how("Are you looking?", "", set.watching.objective+": ON_HOLD")
			if w, err := engine.PausedWork(s.ctx, s.appDB(), alice.Account, "conv_elsewhere", engine.Owner{Environment: "test", Agent: "concierge", Principal: alice.ID}); err != nil || w == nil || w.RunID != run {
				t.Errorf("the owner's work on hold from elsewhere: %+v %v", w, err)
			}
			if w, err := engine.PausedWork(s.ctx, s.appDB(), alice.Account, "conv_elsewhere", engine.Owner{Environment: "test", Agent: "concierge", Principal: bob.ID}); err != nil || w != nil {
				t.Errorf("another person's work on hold: %+v %v", w, err)
			}
			s.c.send(again)
			s.eventually("the goal to go on", func() bool {
				return s.goalOfRun(run) == "ACTIVE" && s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE run_id = $1 AND kind = 'TIMER' AND status = 'OPEN'`, run) == 1
			})
			// The turn that took the goal up again was told it waits because the person said so.
			if paused := s.interp.OpenPaused(); len(paused) == 0 || len(paused[len(paused)-1]) != 1 || !strings.Contains(paused[len(paused)-1][0], set.watching.objective) {
				t.Errorf("the turn to go on was not told what waits: %q", paused)
			}
			s.c.send(stop)
			s.eventually("the goal to be dropped", func() bool {
				return s.goalOfRun(run) == "ABANDONED" && s.str(`SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, run) == "CANCELLED"
			})
			if got := s.str(`SELECT string_agg(kind || '@' || (conversation_id = $2)::text, ',' ORDER BY created_at) FROM robotelos_engine_commands WHERE run_id = $1`, run, second); got != "SUSPEND@true,RESUME@true,ABANDON@true" {
				t.Errorf("the commands: %s, want the three of the second conversation", got)
			}
			if got := s.str(`SELECT conversation_id FROM robotelos_engine_runs WHERE run_id = $1`, run); got != first {
				t.Errorf("the goal moved to %s", got)
			}
			if n := s.count(`SELECT count(*) FROM robotelos_engine_runs`); n != 1 {
				t.Errorf("%d runs: steering a goal from elsewhere started work", n)
			}
		})
	}
}

// OW2: nobody else finds the person's goal: another person in their own conversation, the person in a conversation that another person
// shares, and the engine for another agent, environment or account. Their words change nothing.
func TestOW2_NobodyElseFindsThePersonsGoal(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.watching}
			s := startGoals(t, goals)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			run := s.runs[0]
			stop := "Never mind the looking"
			s.interp.On(stop, InterpretCancel)
			before := s.ledger()

			// Another person, alone with the same agent.
			mine, err := telephoneScenarioClient(t, s.world, bob, "text").Start(s.ctx, "concierge", "Dinner")
			if err != nil {
				t.Fatal(err)
			}
			b := &talk{w: s.world, conv: mine}
			b.say(stop, "nothing to stop")

			// The person, where another person reads along.
			group, err := s.client.StartGroup(s.ctx, "Friends", "concierge")
			if err != nil {
				t.Fatal(err)
			}
			if err := group.Invite(s.ctx, bob.ID, ""); err != nil {
				t.Fatal(err)
			}
			if _, err := telephoneScenarioClient(t, s.world, bob, "text").Join(s.ctx, group.ID()); err != nil {
				t.Fatal(err)
			}
			g := &talk{w: s.world, conv: group}
			g.sayTo(groupAgent(t, g), stop, "nothing to stop")

			if got := s.ledger(); got != before {
				t.Errorf("words of others changed the person's work:\n%s\nwant\n%s", got, before)
			}
			if got := s.goalOfRun(run); got != "ACTIVE" {
				t.Errorf("the person's goal is %s", got)
			}

			// The engine finds the work for its owner only, from any conversation.
			owner := engine.Owner{Environment: "test", Agent: "concierge", Principal: alice.ID}
			for name, o := range map[string]engine.Owner{
				"another person":      {Environment: "test", Agent: "concierge", Principal: bob.ID},
				"another agent":       {Environment: "test", Agent: "butler", Principal: alice.ID},
				"another environment": {Environment: "prod", Agent: "concierge", Principal: alice.ID},
				"nobody":              {},
			} {
				if items, err := engine.OpenWorkItems(s.ctx, s.appDB(), alice.Account, "conv_elsewhere", o); err != nil || len(items) != 0 {
					t.Errorf("%s finds %+v %v", name, items, err)
				}
				if views, err := engine.GoalViews(s.ctx, s.appDB(), alice.Account, "conv_elsewhere", alice.ID, o); err != nil || len(views) != 0 {
					t.Errorf("%s is told %+v %v", name, views, err)
				}
			}
			if items, err := engine.OpenWorkItems(s.ctx, s.appDB(), "acct_of_somebody_else", "conv_elsewhere", owner); err != nil || len(items) != 0 {
				t.Errorf("another account finds %+v %v", items, err)
			}
			items, err := engine.OpenWorkItems(s.ctx, s.appDB(), alice.Account, "conv_elsewhere", owner)
			if err != nil || len(items) != 1 || items[0].RunID != run {
				t.Fatalf("the owner finds %+v %v, want the goal", items, err)
			}
			views, err := engine.GoalViews(s.ctx, s.appDB(), alice.Account, "conv_elsewhere", alice.ID, owner)
			if err != nil || len(views) != 1 || views[0].RunID != run || !strings.Contains(views[0].Objective, set.watching.objective) {
				t.Fatalf("the owner is told %+v %v, want the goal", views, err)
			}

			// A run whose environment was not filled yet is the owner's in any environment, and an agent that states no environment
			// finds the owner's runs whatever environment they were given.
			for name, o := range map[string]engine.Owner{"the environment": owner, "no environment": {Agent: "concierge", Principal: alice.ID}} {
				if items, err := engine.OpenWorkItems(s.ctx, s.appDB(), alice.Account, "conv_elsewhere", o); err != nil || len(items) != 1 {
					t.Errorf("with %s the owner finds %+v %v", name, items, err)
				}
			}
			s.exec(`UPDATE robotelos_engine_runs SET owner_environment = NULL WHERE run_id = $1`, run)
			if items, err := engine.OpenWorkItems(s.ctx, s.appDB(), alice.Account, "conv_elsewhere", owner); err != nil || len(items) != 1 {
				t.Errorf("a run without its environment yet: %+v %v", items, err)
			}
			s.exec(`UPDATE robotelos_engine_runs SET owner_environment = 'test' WHERE run_id = $1`, run) // as the engine fills it
		})
	}
}

// OW3: a schedule the person set up in one conversation is told in another, and one of another person is not.
func TestOW3_APersonsScheduleIsToldInTheirOtherConversation(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.watching}
			s := startGoals(t, goals, set.ended.plan)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			here := s.c.conv.ID()
			s.stand("std_daily", here, 24*time.Hour, 30*24*time.Hour, func(st *engine.Standing) {
				st.Text, st.Environment, st.Origin = set.schedule, "test", engine.Origin{Principal: alice.ID}
			})
			s.stand("std_bobs", here, 24*time.Hour, 30*24*time.Hour, func(st *engine.Standing) {
				st.Text, st.Environment, st.Origin = set.schedule+" for bob", "test", engine.Origin{Principal: bob.ID}
			})

			s.c = s.converse()
			s.stand("std_weekly", s.c.conv.ID(), 7*24*time.Hour, 30*24*time.Hour, func(st *engine.Standing) {
				st.Text, st.Environment, st.Origin = set.schedule+", weekly", "test", engine.Origin{Principal: alice.ID}
			})
			got := s.how("What is going on?", "", set.watching.objective+": WATCHING; "+set.schedule+": REPEATS")
			if strings.Contains(got, "for bob") || !strings.Contains(got, set.schedule+", weekly: REPEATS") {
				t.Errorf("want the person's two schedules and none of another person: %q", got)
			}
			// Two schedules of two conversations never share a ref: the one the words name is the one told.
			views, err := engine.GoalViews(s.ctx, s.appDB(), alice.Account, s.c.conv.ID(), alice.ID, engine.Owner{Environment: "test", Agent: "concierge", Principal: alice.ID})
			if err != nil {
				t.Fatal(err)
			}
			refs := map[string]string{}
			for _, v := range views {
				if other, dup := refs[v.Ref]; dup {
					t.Errorf("%q and %q share the ref %s", other, v.Objective, v.Ref)
				}
				refs[v.Ref] = v.Objective
			}
			for ref, objective := range refs {
				if objective == set.schedule+", weekly" {
					s.how("And the weekly one?", ref, "That one: "+set.schedule+", weekly: REPEATS")
				}
			}
		})
	}
}

// OW4: the person changes a goal from another conversation; the change is carried out on the goal, and is no new goal.
func TestOW4_AGoalIsChangedFromAnotherConversation(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			goals := []goalOf{set.yes}
			s := startGoals(t, goals, set.other)
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask(goals)
			run := s.runs[0]

			s.c = s.converse()
			second := s.c.conv.ID()
			change := "Do it another way"
			s.interp.On(change, InterpretAmend)
			s.c.send(change)
			s.eventually("the change to be carried out", func() bool {
				return s.str(`SELECT coalesce(max(status || '/' || outcome), '') FROM robotelos_engine_commands WHERE kind = 'REPLAN' AND run_id = $1 AND conversation_id = $2`, run, second) == "APPLIED/REVISED"
			})
			s.eventually("the changed goal to be reached", func() bool { return s.goalOfRun(run) == "ACHIEVED" })
			if got := s.str(`SELECT string_agg(plan_revision::text, ' ' ORDER BY created_at) FROM robotelos_engine_runs`); got != "2" {
				t.Errorf("the plans are at revisions %s, want the one goal revised", got)
			}
		})
	}
}

// OW5: with goals in two conversations, words in one of them name either goal: the refs number the person's goals across both, and the
// goal the words name is stopped while the other stays.
func TestOW5_WordsNameAGoalOfAnotherConversationAmongSeveral(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			s := startGoals(t, []goalOf{set.yes, set.watching})
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask([]goalOf{set.yes})
			s.c = s.converse()
			s.ask([]goalOf{set.yes, set.watching}[1:])
			first, second := s.runs[0], s.runs[1]
			if s.str(`SELECT conversation_id FROM robotelos_engine_runs WHERE run_id = $1`, first) == s.c.conv.ID() {
				t.Fatal("both goals are in one conversation")
			}

			stop := "Forget the first one"
			s.interp.On(stop, InterpretCancel)
			s.chooser.On(stop, "g1")
			s.c.send(stop)
			s.eventually("the goal of the other conversation to be dropped", func() bool { return s.goalOfRun(first) == "ABANDONED" })
			if got := s.goalOfRun(second); got != "ACTIVE" {
				t.Errorf("the goal of this conversation is %s", got)
			}
		})
	}
}

// OW6: a question of a goal in this conversation and the goals of another conversation are numbered alike in one turn: the ref of the
// run that asks is the same in the questions and in the work.
func TestOW6_AQuestionAndTheWorkNameTheRunWithOneRef(t *testing.T) {
	for _, set := range goalSets() {
		t.Run(set.name, func(t *testing.T) {
			s := startGoals(t, []goalOf{set.watching, set.value})
			s.start(s.engine("engine-1", engine.Hooks{}))
			s.ask([]goalOf{set.watching})
			s.c = s.converse()
			s.c.say(set.value.say, set.value.until)
			s.eventually("the question to be open", func() bool {
				return s.count(`SELECT count(*) FROM robotelos_engine_waits WHERE kind = 'INPUT' AND status = 'OPEN' AND task_key <> ''`) == 1
			})
			owner := engine.Owner{Environment: "test", Agent: "concierge", Principal: alice.ID}
			open, err := engine.OpenObligationsOf(s.ctx, s.appDB(), alice.Account, s.c.conv.ID(), owner)
			if err != nil || len(open) != 1 {
				t.Fatalf("the questions: %+v %v", open, err)
			}
			items, err := engine.OpenWorkItems(s.ctx, s.appDB(), alice.Account, s.c.conv.ID(), owner)
			if err != nil {
				t.Fatal(err)
			}
			for _, it := range items {
				if it.RunID == open[0].RunID && it.Ref != open[0].Ref {
					t.Errorf("the run that asks is %s in the work and %s in the question", it.Ref, open[0].Ref)
				}
			}
			if open[0].Ref != "g2" {
				t.Errorf("the run that asks is %s, want g2 after the goal of the other conversation", open[0].Ref)
			}
		})
	}
}

// groupAgent is the agent that takes part in the conversation.
func groupAgent(t *testing.T, c *talk) string {
	t.Helper()
	for _, p := range c.conv.Participants() {
		if p.Kind == "agent" {
			return p.ID
		}
	}
	t.Fatal("the conversation has no agent")
	return ""
}

// sayTo is say, with the agent named, as a turn in a conversation of several people must.
func (c *talk) sayTo(agent, text, until string) []string {
	c.w.t.Helper()
	if err := c.conv.Send(c.w.ctx, text, robotelos.Mention(agent)); err != nil {
		c.w.t.Fatal(err)
	}
	return c.hear(until)
}
