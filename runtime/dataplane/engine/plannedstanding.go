// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// A request for work that is kept is planned as a standing schedule (taskplanner.StatusStanding), not as steps. The run of that request
// stores the standing goal and tells the person what was set up; it does nothing else, and it ends. Each round is a run of its own, made
// by SpawnDue with the task of the schedule as its request, and planned and admitted when it falls due.
//
// The standing goal's id derives from the run, so a run that is decided again (after a crash) stores nothing twice. A round cannot set
// up another schedule: a schedule that makes schedules would have no bound.

// standingIDOf is the id of the standing goal that the run with id runID sets up.
func standingIDOf(runID string) string {
	sum := sha256.Sum256([]byte("standing/" + runID))
	return "std_" + hex.EncodeToString(sum[:12])
}

// standUp stores the standing goal of a checked schedule and posts the report that tells the person.
func (e *Engine) standUp(ctx context.Context, st *runState, s taskplanner.Standing) error {
	if st.Request.Slot != nil || st.Request.Notice != nil {
		return e.reportPlanless(ctx, st, reportUnsupported, narratorFact("plan.unsupported", map[string]any{"reason": "a scheduled round cannot set up another schedule"}))
	}
	g := Standing{
		ID: standingIDOf(st.ID), AccountID: st.Account, ConversationID: st.Conversation, AgentID: st.Request.AgentID, Environment: st.Request.Environment,
		Text: s.Task, Origin: st.Request.Origin, Every: s.Every, Until: s.Until, MaxSlots: s.MaxSlots, CatchUpWindow: s.CatchUpWindow, Jitter: s.Jitter,
		On: s.On, MaxPerPeriod: s.MaxPerDay,
	}
	if c := s.Calendar; c != nil {
		days := make([]time.Weekday, len(c.Days))
		for i, d := range c.Days {
			days[i] = time.Weekday(d)
		}
		g.Calendar = &Calendar{At: c.At, Days: days, Zone: c.Zone}
	}
	if _, err := Stand(ctx, e.cfg.DB, g); err != nil {
		if errors.Is(err, ErrNoOwner) {
			return e.reportPlanless(ctx, st, reportUnsupported, narratorFact("work.limit", map[string]any{"reason": "NOT_SIGNED_IN"}))
		}
		if reason := refusedStanding(err, e.cfg.Zone); reason != "" {
			return e.reportPlanless(ctx, st, reportUnsupported, narratorFact("plan.unsupported", map[string]any{"reason": reason}))
		}
		return fmt.Errorf("engine: set up the standing goal of %s: %w", st.ID, err)
	}
	return e.reportPlanless(ctx, st, reportStanding, narratorFact("standing.created", standingFactData(s, e.cfg.Zone)))
}

// refusedStanding is the reason the person is told for a schedule that was not set up, empty for a fault that is not theirs to know.
func refusedStanding(err error, zone string) string {
	if same := (*StandingExistsError)(nil); errors.As(err, &same) {
		loc, err := time.LoadLocation(cmp.Or(same.Zone, zone)) // as standing.created gave it
		if err != nil {
			loc = time.UTC
		}
		reason := same.Error() + ", until " + same.Until.In(loc).Format("2006-01-02 15:04")
		if same.Paused {
			reason += "; it is paused and can be resumed"
		}
		return reason
	}
	for _, refusal := range []error{ErrStandingNoRound, ErrStandingFull} {
		if errors.Is(err, refusal) {
			return refusal.Error()
		}
	}
	return ""
}

// standingFactData is what the person is told about a schedule that was set up: the task, when it falls due and until when, in words
// the narrator copies and does not compute. A period is given in the largest unit that divides it.
func standingFactData(s taskplanner.Standing, zone string) map[string]any {
	data := map[string]any{"task": s.Task}
	loc := time.UTC
	if len(s.On) > 0 {
		data["on"], data["per_day"] = s.On, s.MaxPerDay
	}
	switch c := s.Calendar; {
	case len(s.On) > 0 && c == nil && s.Every == 0:
		if l, err := time.LoadLocation(zone); err == nil && zone != "" {
			loc = l
		}
	case c != nil:
		if l, err := time.LoadLocation(c.Zone); err == nil {
			loc = l
		}
		days := make([]string, len(c.Days))
		for i, d := range c.Days {
			days[i] = strings.ToLower(time.Weekday(d).String())
		}
		data["at"], data["days"], data["zone"] = c.At, days, c.Zone
	default:
		if l, err := time.LoadLocation(zone); err == nil && zone != "" {
			loc = l
		}
		data["every"] = periodWords(s.Every)
	}
	data["until"] = s.Until.In(loc).Format("2006-01-02 15:04")
	if s.MaxSlots > 0 {
		data["rounds"] = s.MaxSlots
	}
	return data
}

// periodWords is a period as a number and the largest unit that divides it.
func periodWords(d time.Duration) map[string]any {
	for _, u := range []struct {
		name string
		d    time.Duration
	}{{"weeks", 7 * 24 * time.Hour}, {"days", 24 * time.Hour}, {"hours", time.Hour}, {"minutes", time.Minute}} {
		if d >= u.d && d%u.d == 0 {
			return map[string]any{"value": int64(d / u.d), "unit": u.name}
		}
	}
	return map[string]any{"value": int64(d / time.Second), "unit": "seconds"}
}
