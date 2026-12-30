// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// How the work is going (robotelos/robotelos#855). A person asks about a goal in their own words. Which goals there are and how they stand
// is read from the ledger (engine.GoalViews); which one the words mean is a choice from that closed list; the narrator writes the answer.
// Asking records nothing. Words that fit no goal, or several, are answered with what there is: reading is harmless, so the person is
// not asked back, and no goal is presented as the one they meant.

// statusID is the id of the fact that tells how the goals stand.
const statusID = "s1"

// What the fact is about: the one goal the words name, or all of them.
const (
	aboutOne = "ONE"
	aboutAll = "ALL"
)

// needsOther is the state of a goal that waits for an answer or a yes of the person who asked for it, told to somebody else.
const needsOther = "NEEDS_OTHER"

// Bounds of an answer about all goals and of the texts it carries.
const (
	maxToldGoals  = 8   // goals in one answer; the fact says how many more there are
	maxToldEnded  = 3   // of them, goals that are over
	maxObjective  = 200 // runes of a goal's words
	maxToldInAll  = 300 // runes of the message that ended a goal, among several goals
	maxToldAlone  = 700 // and for one goal
	maxKnownGoals = 24  // goals the interpreter is told about, the latest
)

// knownGoals tells the interpreter which goals the person can ask about.
func knownGoals(views []engine.GoalView) []interaction.KnownGoal {
	if len(views) > maxKnownGoals {
		views = views[len(views)-maxKnownGoals:]
	}
	out := make([]interaction.KnownGoal, len(views))
	for i, v := range views {
		out[i] = interaction.KnownGoal{Objective: clip(v.Objective, maxObjective), State: string(v.State)}
	}
	return out
}

// goalStatus is the fact that answers a question about the goals: the one the words mean, or all of them. It reads the state after the
// other wishes of the turn were recorded, so that it never tells a state the turn itself has just changed. With unchanged, the run of a
// goal the person asked to change and that could not be, the fact is about that goal and says so.
func (a *Agent) goalStatus(ctx context.Context, account string, last protocol.Event, prior []protocol.Event, unchanged string) (narrator.Fact, error) {
	views, err := engine.GoalViews(ctx, a.DB, account, last.ConversationID, last.Sender, ownerOf(ctx))
	if err != nil {
		return narrator.Fact{}, fmt.Errorf("goalagent: read how the goals stand: %w", err)
	}
	about, told, limit := aboutAll, overview(views), maxToldInAll
	i := slices.IndexFunc(views, func(v engine.GoalView) bool { return unchanged != "" && v.RunID == unchanged })
	if unchanged == "" {
		ref, err := a.chooseGoal(ctx, last, prior, views)
		if err != nil {
			return narrator.Fact{}, err
		}
		i = slices.IndexFunc(views, func(v engine.GoalView) bool { return v.Ref == ref })
	}
	if i >= 0 {
		about, told, limit = aboutOne, views[i:i+1], maxToldAlone
	}
	texts, err := a.reportTexts(ctx, account, last.ConversationID, told)
	if err != nil {
		return narrator.Fact{}, err
	}
	goals := make([]map[string]any, len(told))
	for i, v := range told {
		goals[i] = goalEntry(v, texts, limit)
	}
	data := map[string]any{"about": about, "goals": goals}
	if unchanged != "" {
		data["unchanged"] = true
	}
	if more := len(views) - len(told); about == aboutAll && more > 0 {
		data["more"] = more
	}
	return narrator.Fact{ID: statusID, Kind: narrator.KindGoalStatus, Data: data}, nil
}

// chooseGoal is the ref of the goal the words of the person name, or "" for all of them. A choice that cannot be made is not an error of
// the turn: everything there is answers the question too.
func (a *Agent) chooseGoal(ctx context.Context, last protocol.Event, prior []protocol.Event, views []engine.GoalView) (string, error) {
	if a.Chooser == nil || len(views) < 2 {
		return "", nil
	}
	candidates := make([]interaction.Candidate, len(views))
	for i, v := range views {
		candidates[i] = interaction.Candidate{Ref: v.Ref, Objective: clip(v.Objective, maxObjective), Status: string(v.State)}
	}
	ref, err := a.Chooser.Choose(ctx, firstText(last), interpreterHistory(prior), interaction.ActAskStatus, candidates)
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		a.log().WarnContext(ctx, "goalagent: which goal a question is about could not be chosen; all are told", "error", err)
		ref = ""
	}
	outcome := "chosen"
	if ref == "" {
		outcome = "all"
	}
	count(ctx, a.instruments().resolutions, obs.KeyOutcome.String(outcome))
	return ref, nil
}

// overview is what is told when the question is about no goal in particular, in the order of the views: every goal that is open and the
// last few that are over. Beyond the bound, what waits for the person comes first, then what goes on, then what is over.
func overview(views []engine.GoalView) []engine.GoalView {
	class := func(v engine.GoalView) int {
		switch {
		case v.State == engine.GoalNeedsAnswer, v.State == engine.GoalNeedsApproval, v.State == engine.GoalStopped:
			return 0
		case v.State.Open():
			return 1
		}
		return 2
	}
	order := make([]int, len(views))
	for i := range views {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		if c := cmp.Compare(class(views[i]), class(views[j])); c != 0 {
			return c
		}
		return views[j].Updated.Compare(views[i].Updated)
	})
	open := len(views)
	if i := slices.IndexFunc(order, func(i int) bool { return class(views[i]) == 2 }); i >= 0 {
		open = i
	}
	order = order[:min(len(order), open+maxToldEnded, maxToldGoals)]
	slices.Sort(order)
	out := make([]engine.GoalView, len(order))
	for k, i := range order {
		out[k] = views[i]
	}
	return out
}

// goalEntry is one goal in the data of the fact: only what its state has, and no ref or id.
func goalEntry(v engine.GoalView, texts map[string]string, limit int) map[string]any {
	e := map[string]any{"goal": clip(v.Objective, maxObjective), "state": string(v.State)}
	set := func(key string, value any, has bool) {
		if has {
			e[key] = value
		}
	}
	if v.Others && (v.State == engine.GoalNeedsAnswer || v.State == engine.GoalNeedsApproval) {
		e["state"] = needsOther // what is asked is not for this person to answer
		v.Asks, v.Handoff = nil, false
	}
	set("others", true, v.Others)
	set("reason", v.Reason, v.Reason != "")
	set("done", v.Done, len(v.Done) > 0)
	set("left", v.Left, len(v.Left) > 0)
	set("uncertain", v.Uncertain, len(v.Uncertain) > 0)
	set("asks", v.Asks, len(v.Asks) > 0)
	set("handoff", true, v.Handoff)
	loc := time.UTC
	if v.Schedule != nil {
		if l, err := time.LoadLocation(v.Schedule.Zone); err == nil {
			loc = l
		}
		maps.Copy(e, scheduleEntry(*v.Schedule))
	}
	set("until", localTime(v.Until, loc), !v.Until.IsZero())
	set("next", localTime(v.Next, loc), !v.Next.IsZero())
	set("zone", loc.String(), e["until"] != nil || e["next"] != nil)
	for _, id := range v.Reports {
		if t := texts[id]; t != "" {
			e["told"] = clip(t, limit)
		}
	}
	if v.Round != nil {
		e["round"] = goalEntry(*v.Round, texts, limit)
		delete(e["round"].(map[string]any), "goal") // the words of the round are those of the goal
	}
	return e
}

// scheduleEntry is when a standing goal has its rounds, in the shape of a standing.created fact, and how many it had.
func scheduleEntry(s engine.StandingView) map[string]any {
	when := map[string]any{}
	switch {
	case len(s.On) > 0:
		when["on"], when["limit"] = s.On, s.Limit
	case s.At != "":
		when["at"], when["days"], when["zone"] = s.At, s.Days, s.Zone
	default:
		when["every"] = s.Every
	}
	out := map[string]any{"when": when, "until": s.Until, "made": s.Done}
	if s.Rounds > 0 {
		out["rounds"] = s.Rounds
	}
	return out
}

func localTime(t time.Time, loc *time.Location) string { return t.In(loc).Format("2006-01-02 15:04") }

// reportTexts reads what the person was told when the goals ended or stopped, by the event of the message. The answer about a goal that is
// over rests on it, because the results of a run are not readable here. A message that is not there is left out.
func (a *Agent) reportTexts(ctx context.Context, account, conversation string, views []engine.GoalView) (map[string]string, error) {
	var ids []string
	for _, v := range views {
		ids = append(ids, v.Reports...)
		if v.Round != nil {
			ids = append(ids, v.Round.Reports...)
		}
	}
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	err := a.Conversations.View(store.WithAccount(ctx, account), conversation, func(r store.Reader) error {
		for _, id := range ids {
			if ev, ok := r.Event(id); ok && ev.Event.Type == protocol.TypeMessage {
				out[id] = firstText(ev.Event)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("goalagent: read what was told of the goals: %w", err)
	}
	return out, nil
}

// clip bounds a text, by runes.
func clip(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}
