// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// What a person can ask about (robotelos/robotelos#855). GoalViews is the read side of the Goal Manager for a conversation: every goal
// that is open, those that ended last, and the standing goals, each with the state the ledger records. It decides nothing and writes
// nothing, so a question about a goal is no goal, no run and no command. It names no capability and reads no word of the person: which
// goal a question is about is chosen elsewhere, from the refs.

// GoalState is the state of a goal as a person is told about it, from a closed set.
type GoalState string

// The states of a goal.
const (
	GoalPlanning      GoalState = "PLANNING"       // there is no plan yet
	GoalWorking       GoalState = "WORKING"        // its steps are being carried out
	GoalChanging      GoalState = "CHANGING"       // a change of it, by the person or by the world, or a yes, a no or an answer, is being taken in
	GoalStopping      GoalState = "STOPPING"       // the person asked to stop it and it is not stopped yet
	GoalNeedsAnswer   GoalState = "NEEDS_ANSWER"   // it waits for values from the person (Asks)
	GoalNeedsApproval GoalState = "NEEDS_APPROVAL" // it waits for the person's yes (Asks)
	GoalWatching      GoalState = "WATCHING"       // it looks at a source again and again until something holds, at most until Until
	GoalWaiting       GoalState = "WAITING"        // it waits for a time (Until)
	GoalOnHold        GoalState = "ON_HOLD"        // the person asked it to wait
	GoalStopped       GoalState = "STOPPED"        // it stopped by itself and does not go on by itself (Reason)
	GoalAchieved      GoalState = "ACHIEVED"
	GoalDropped       GoalState = "DROPPED" // the person stopped it
	GoalEnded         GoalState = "ENDED"   // it ended without being achieved (Reason)
	// The states of a standing goal.
	GoalRepeats       GoalState = "REPEATS"        // its rounds fall due by its schedule
	GoalRepeatsPaused GoalState = "REPEATS_PAUSED" // no rounds are made until it is resumed (Reason)
	GoalRepeatsEnded  GoalState = "REPEATS_ENDED"
)

// Open says whether the goal is not over.
func (s GoalState) Open() bool {
	switch s {
	case GoalAchieved, GoalDropped, GoalEnded, GoalRepeatsEnded:
		return false
	}
	return true
}

// GoalView is one goal of a conversation as it stands now.
type GoalView struct {
	// Ref is the short label of the goal in its conversation, for a model to copy: the ref of its run (WorkItem.Ref), or s1, s2 for the
	// standing goals. It is never shown to the person.
	Ref   string
	RunID string // empty for a standing goal
	// Key names the goal for as long as it lives: the run that first asked for it, or the standing goal. It never reaches a client.
	Key string
	// Waits are the open questions and approvals the goal waits on, by id.
	Waits     []string
	Objective string
	State     GoalState
	// Reason is why a goal stopped or ended, a code of the narrator's stop reasons; for a standing goal why it is paused or ended.
	Reason string
	// Others says that another person asked for the goal: only they can answer, approve or change it. Nobody is named for a goal that
	// was set up without a principal.
	Others bool
	// Handoff says that what is asked is what the person comes back with after a step they do themselves (CapabilityDef.Handoff).
	Handoff bool
	// Done and Left are the steps of the plan that succeeded and those that are still to come while the goal is open and has not stopped, by their keys. Uncertain are the steps
	// whose outcome is not known.
	Done, Left, Uncertain []string
	// Asks are what the goal waits for from the person, one line each, in the words of the capability's description.
	Asks []string
	// Until is when a wait is over, or the end of a watch. Next is when a watch looks again, or a standing goal has its next round.
	Until, Next time.Time
	Updated     time.Time
	// Reports are the event ids of the messages that told the person how the goal ended or stopped.
	Reports []string
	// Schedule is set for a standing goal, and Round is the state of its latest round, if one was made.
	Schedule *StandingView
	Round    *GoalView
}

// maxEndedGoals is how many goals that are over are listed, the latest first to be kept; maxEndedStanding is the same for standing goals.
const (
	maxEndedGoals    = 10
	maxEndedStanding = 3
)

// GoalViews lists the goals of the conversation: the open ones and the last that ended, in the order they were asked for, then the
// standing ones. A round of a standing goal is part of that goal and is not listed by itself, and a goal that was undone and done again
// is listed once, as the one that did it again. A request that ended without a goal (it could not be done, or was stopped before there
// was a plan) is over like a goal. by is the principal who asks (GoalView.Others). It connects as the application role, bound to the account by row level security.
//
// The goals are those of the conversation and, for an owner, the owner's goals in every other conversation (ADR 0065): a goal set on
// the phone is told in the app.
func GoalViews(ctx context.Context, db *sql.DB, account, conversation, by string, owner Owner) ([]GoalView, error) {
	return goalViews(ctx, db, account, conversation, by, owner, []string{conversation}, 0)
}

// goalViews is GoalViews with the questions and approvals of the conversations askedIn, and with every run that ended within endedWithin,
// however many those are: a client that was told a goal as open is told how it ended.
func goalViews(ctx context.Context, db *sql.DB, account, conversation, by string, owner Owner, askedIn []string, endedWithin time.Duration) ([]GoalView, error) {
	// What the person is asked is read as the turn that answers it reads it, so both speak of the same questions.
	asks, handoffs, yes, waits := map[string][]string{}, map[string]bool{}, map[string][]string{}, map[string][]string{}
	for _, asked := range askedIn {
		obligations, err := OpenObligationsOf(ctx, db, account, asked, owner)
		if err != nil {
			return nil, err
		}
		approvals, err := OpenApprovals(ctx, db, account, asked)
		if err != nil {
			return nil, err
		}
		for _, o := range obligations {
			handoffs[o.RunID] = handoffs[o.RunID] || o.Handoff
			waits[o.RunID] = append(waits[o.RunID], o.ID)
			for _, a := range o.Asks {
				asks[o.RunID] = append(asks[o.RunID], askWords(a))
			}
		}
		for _, a := range approvals {
			waits[a.RunID] = append(waits[a.RunID], a.ID)
			yes[a.RunID] = append(yes[a.RunID], a.Descriptions()...)
		}
	}

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, fmt.Errorf("engine: begin the read of the goals: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return nil, fmt.Errorf("engine: set account: %w", err)
	}
	schedules, err := listStanding(ctx, tx, account, conversation, "", owner, maxEndedStanding, endedWithin)
	if err != nil {
		return nil, err
	}
	runs, err := goalRuns(ctx, tx, scope{account, conversation, owner}, schedules, endedWithin)
	if err != nil {
		return nil, err
	}
	if err := goalOperations(ctx, tx, runs); err != nil {
		return nil, err
	}
	if err := standingBefore(ctx, tx, runs); err != nil {
		return nil, err
	}
	if err := askers(ctx, tx, runs); err != nil {
		return nil, err
	}
	var out []GoalView
	rounds := map[string]*GoalView{}
	for _, r := range runs {
		v := r.view(asks[r.id], yes[r.id])
		v.Handoff = v.State == GoalNeedsAnswer && handoffs[r.id]
		v.Others = r.starter != "" && r.starter != by
		v.Waits, v.Key = waits[r.id], r.id
		if r.asker != "" {
			v.Key = r.asker
		}
		if r.question != nil {
			v.Waits = append(v.Waits, r.questionID)
		}
		if r.standing != "" {
			rounds[r.standing] = &v // the runs come in the order they were made: the latest round stays
			continue
		}
		out = append(out, v)
	}
	return append(out, standingViews(schedules, rounds, by)...), nil
}

// askWords is one value the person is asked for, in the words of the capability's description.
func askWords(a taskplanner.Ask) string {
	if a.Description != "" {
		return a.Description
	}
	return a.Field
}

// goalRun is what the views read of a run.
type goalRun struct {
	id, objective, goal string
	starter             string // the principal who asked for it
	rank                int
	status              RunStatus
	plan                *taskplanner.Plan
	revision            int
	standing            string // the standing goal whose round the run is
	pending             bool   // a change is recorded and not applied yet; work that is on hold keeps one until it goes on
	stopping            bool   // the person asked to stop it
	question            []byte // the open question of a request that has no plan
	timers              map[string]time.Time
	updated             time.Time
	ops                 map[string]steps.OpState
	goalID              string
	asker               string   // the run that first asked, when this one carries on from an answered question
	questionID          string   // the wait of the open question of a request that has no plan
	redo                bool     // it does again one step of an earlier goal (redo.go)
	before              []string // the steps of the goals before it that were done and that no later goal did again
}

// goalRuns reads the runs of the conversation that stand for a goal: those that go on or stopped by themselves, a request whose
// question is open, and the last ones that ended. A request whose question was answered goes on in the run of the answer, and one that set
// up a schedule goes on as the schedule: neither is read. Of the rounds of each of the schedules it reads the latest that is open and the
// latest that ended. Every run is numbered as openWorkItems numbers it, so a ref names the same work in both.
func goalRuns(ctx context.Context, tx *sql.Tx, s scope, schedules []StandingView, endedWithin time.Duration) ([]*goalRun, error) {
	in, args := s.runs("r", 1)
	ids := make([]string, len(schedules))
	for i, s := range schedules {
		ids[i] = s.id
	}
	standing, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("engine: encode the schedules: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		WITH n AS (
			SELECT run_id, coalesce(goal_id, '') AS goal_id, status, request::jsonb AS request, plan::text AS plan, plan_revision, revisable, updated_at, `+leftBehind("r")+` AS left_behind,
			       row_number() OVER (ORDER BY created_at, run_id) AS rank
			  FROM robotelos_engine_runs r WHERE `+in+`
		), known AS (
			SELECT n.*, coalesce(g.objective, '') AS objective, coalesce(g.status, '') AS goal,
			       coalesce(n.request->'slot'->>'standing', '') AS standing, w.payload AS question, coalesce(w.wait_id, '') AS question_id,
			       n.status IN ('RUNNING', 'PAUSED') AND NOT n.left_behind AND coalesce(g.status, '') <> 'ACHIEVED' OR w.wait_id IS NOT NULL AS open
			  FROM n
			  LEFT JOIN robotelos_goals g ON g.goal_id = n.goal_id
			  LEFT JOIN robotelos_engine_waits w ON w.run_id = n.run_id AND w.kind = 'INPUT' AND w.task_key = '' AND w.status = 'OPEN' AND w.expires_at > now()
			 WHERE coalesce(n.request->'notice', 'null') = 'null' AND coalesce(n.request->>'strategy', '') = ''
			   AND (n.request->'slot'->>'standing' IS NULL OR n.request->'slot'->>'standing' IN (SELECT jsonb_array_elements_text($7::jsonb)))
			   AND NOT EXISTS (SELECT 1 FROM robotelos_goals f WHERE f.follows_goal_id = n.goal_id)
		), ranked AS (
			SELECT known.*, row_number() OVER (PARTITION BY open, standing ORDER BY rank DESC) AS latest FROM known
			 WHERE open OR goal <> ''
			    OR NOT EXISTS (SELECT 1 FROM robotelos_engine_waits a WHERE a.run_id = known.run_id AND a.kind = 'INPUT' AND a.task_key = '' AND a.status = 'RESOLVED')
			   AND NOT EXISTS (SELECT 1 FROM robotelos_engine_operations o WHERE o.run_id = known.run_id AND o.op_key = $8)
		)
		SELECT r.run_id, r.rank, r.status, r.request::text, coalesce(r.request->'origin'->>'Subject', ''), coalesce(r.plan, ''), r.plan_revision, r.updated_at, r.objective, r.goal, r.standing,
		       coalesce(r.question::text, ''), r.question_id, r.goal_id, coalesce(r.request->'redo', 'null') <> 'null',
		       (r.status = 'RUNNING' OR r.revisable) AND EXISTS (SELECT 1 FROM robotelos_engine_commands c
		                 WHERE c.run_id = r.run_id AND c.status = 'PENDING' AND (r.goal <> 'SUSPENDED' OR c.kind = 'RESUME')),
		       EXISTS (SELECT 1 FROM robotelos_engine_commands c WHERE c.run_id = r.run_id AND c.kind = 'ABANDON' AND c.payload::jsonb ->> 'undone' IS NULL),
		       coalesce((SELECT jsonb_object_agg(t.wait_id, to_char(t.expires_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))
		                   FROM robotelos_engine_waits t WHERE t.run_id = r.run_id AND t.kind = 'TIMER' AND t.status = 'OPEN'), '{}')::text
		  FROM ranked r
		 WHERE CASE WHEN r.standing <> '' THEN r.latest = 1 WHEN r.open THEN true ELSE r.latest <= $6 OR r.updated_at > now() - make_interval(secs => $9) END
		 ORDER BY r.rank`, append(args, maxEndedGoals, string(standing), reportStanding, endedWithin.Seconds())...)
	if err != nil {
		return nil, fmt.Errorf("engine: read the goals of %s: %w", s.conversation, err)
	}
	defer func() { _ = rows.Close() }()
	var out []*goalRun
	for rows.Next() {
		r := &goalRun{ops: map[string]steps.OpState{}}
		var request, plan, question, timers string
		if err := rows.Scan(&r.id, &r.rank, &r.status, &request, &r.starter, &plan, &r.revision, &r.updated, &r.objective, &r.goal, &r.standing,
			&question, &r.questionID, &r.goalID, &r.redo, &r.pending, &r.stopping, &timers); err != nil {
			return nil, fmt.Errorf("engine: scan a goal: %w", err)
		}
		if r.objective == "" {
			r.objective = objectiveOf([]byte(request))
		}
		if plan != "" {
			r.plan = &taskplanner.Plan{}
			if err := json.Unmarshal([]byte(plan), r.plan); err != nil {
				return nil, fmt.Errorf("engine: read the plan of %s: %w", r.id, err)
			}
		}
		if question != "" {
			r.question = []byte(question)
		}
		if err := json.Unmarshal([]byte(timers), &r.timers); err != nil {
			return nil, fmt.Errorf("engine: read the timers of %s: %w", r.id, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// askers fills, for each run that carries on from an answered question about a missing value, the run that first asked.
func askers(ctx context.Context, tx *sql.Tx, runs []*goalRun) error {
	if len(runs) == 0 {
		return nil
	}
	byID := map[string]*goalRun{}
	ids := make([]string, 0, len(runs))
	for _, r := range runs {
		byID[r.id] = r
		ids = append(ids, r.id)
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("engine: encode the runs: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		WITH RECURSIVE up (run_id, asker, depth) AS (
			SELECT run_id, run_id, 0 FROM robotelos_engine_runs WHERE run_id IN (SELECT jsonb_array_elements_text($1::jsonb))
			 UNION ALL
			SELECT up.run_id, w.run_id, up.depth + 1 FROM up
			  JOIN robotelos_engine_runs r ON r.run_id = up.asker
			  JOIN robotelos_engine_waits w ON w.wait_id = r.request::jsonb ->> 'wait_id' AND w.kind = 'INPUT' AND w.task_key = ''
			 WHERE up.depth < 32
		)
		SELECT DISTINCT ON (run_id) run_id, asker FROM up WHERE depth > 0 ORDER BY run_id, depth DESC`, string(in))
	if err != nil {
		return fmt.Errorf("engine: read who first asked: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var run, asker string
		if err := rows.Scan(&run, &asker); err != nil {
			return fmt.Errorf("engine: scan who first asked: %w", err)
		}
		byID[run].asker = asker
	}
	return rows.Err()
}

// goalOperations reads how the steps and the reports of the runs ended: which, and in which state, never an input or a result, which
// the application role cannot read.
func goalOperations(ctx context.Context, tx *sql.Tx, runs []*goalRun) error {
	if len(runs) == 0 {
		return nil
	}
	byID := map[string]*goalRun{}
	ids := make([]string, 0, len(runs))
	for _, r := range runs {
		byID[r.id] = r
		ids = append(ids, r.id)
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("engine: encode the runs: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT run_id, op_key, state FROM robotelos_engine_operations
		 WHERE run_id IN (SELECT jsonb_array_elements_text($1::jsonb)) AND kind = 'capability'`, string(in))
	if err != nil {
		return fmt.Errorf("engine: read the steps of the goals: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var run, key string
		var state steps.OpState
		if err := rows.Scan(&run, &key, &state); err != nil {
			return fmt.Errorf("engine: scan a step: %w", err)
		}
		byID[run].ops[key] = state
	}
	return rows.Err()
}

// standingBefore fills, for each run that does one step of an earlier goal again, which steps of the goals before it still stand. Such a goal is
// listed in place of those before it, so it says what they did as well: a step that was done and that no goal after it took up again.
func standingBefore(ctx context.Context, tx *sql.Tx, runs []*goalRun) error {
	var ids []string
	for _, r := range runs {
		if r.redo && r.goalID != "" {
			ids = append(ids, r.goalID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	in, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("engine: encode the goals that follow: %w", err)
	}
	// The goals before, and beside each what followed it directly.
	rows, err := tx.QueryContext(ctx, `
		WITH RECURSIVE up (goal_id, follows) AS (
			SELECT goal_id, follows_goal_id FROM robotelos_goals WHERE goal_id IN (SELECT jsonb_array_elements_text($1::jsonb))
			 UNION
			SELECT g.goal_id, g.follows_goal_id FROM robotelos_goals g JOIN up ON g.goal_id = up.follows
		)
		SELECT g.goal_id, coalesce(g.follows_goal_id, ''), g.status, r.run_id, coalesce(r.plan::text, '')
		  FROM robotelos_goals g JOIN robotelos_engine_runs r ON r.goal_id = g.goal_id
		 WHERE g.goal_id IN (SELECT goal_id FROM up) OR g.follows_goal_id IN (SELECT goal_id FROM up)`, string(in))
	if err != nil {
		return fmt.Errorf("engine: read the goals before: %w", err)
	}
	defer func() { _ = rows.Close() }()
	family, follows, again := map[string]*goalRun{}, map[string]string{}, map[string]map[string]bool{}
	var all []*goalRun
	for rows.Next() {
		r := &goalRun{ops: map[string]steps.OpState{}}
		var before, plan string
		if err := rows.Scan(&r.goalID, &before, &r.goal, &r.id, &plan); err != nil {
			return fmt.Errorf("engine: scan a goal before: %w", err)
		}
		if plan != "" {
			r.plan = &taskplanner.Plan{}
			if err := json.Unmarshal([]byte(plan), r.plan); err != nil {
				return fmt.Errorf("engine: read the plan of %s: %w", r.id, err)
			}
			if again[before] == nil {
				again[before] = map[string]bool{}
			}
			for _, s := range r.plan.Steps {
				again[before][s.Key] = true
			}
		}
		family[r.goalID], follows[r.goalID] = r, before
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("engine: read the goals before: %w", err)
	}
	if err := goalOperations(ctx, tx, all); err != nil {
		return err
	}
	for _, r := range runs {
		if !r.redo {
			continue
		}
		for id := follows[r.goalID]; id != "" && family[id] != nil; id = follows[id] {
			var v GoalView
			family[id].steps(&v)
			for _, key := range v.Done {
				if !again[id][key] && !slices.Contains(r.before, key) {
					r.before = append(r.before, key)
				}
			}
		}
	}
	return nil
}

// view derives the state of the goal of a run. asks are the values and yes the step the person is asked about.
func (r *goalRun) view(asks, yes []string) GoalView {
	v := GoalView{Ref: "g" + strconv.Itoa(r.rank), RunID: r.id, Objective: r.objective, Updated: r.updated}
	r.steps(&v)
	v.Done = append(v.Done, r.before...)
	why, stop := r.stopReport()
	over := r.status != runRunning && r.status != runPaused && r.question == nil
	switch {
	case r.goal == "ACHIEVED":
		v.State = GoalAchieved
		v.Reports = r.reports("r/", "/achieved")
	case r.goal == "ABANDONED" && (r.stopping || why == ""), over && r.stopping:
		v.State, v.Reports = GoalDropped, r.reports("r/abandon/", "")
	case over && why == "": // there was no plan: the person was told so, or why not
		v.State, v.Reports = GoalEnded, append(r.reports(reportUnsupported, ""), r.reports(reportBlocked, "")...)
	case r.goal == "ABANDONED", over:
		v.State, v.Reason, v.Reports = GoalEnded, why, stop
	case r.stopping:
		v.State = GoalStopping
	case r.pending:
		v.State = GoalChanging
	case r.question != nil:
		v.State, v.Asks = GoalNeedsAnswer, Wait{Payload: r.question}.Descriptions()
	case r.status == runPaused:
		v.State, v.Reason, v.Reports = GoalStopped, why, stop
	case r.goal == "SUSPENDED":
		v.State = GoalOnHold
	case len(yes) > 0:
		v.State, v.Asks = GoalNeedsApproval, yes
	case len(asks) > 0:
		v.State, v.Asks = GoalNeedsAnswer, asks
	case r.waits(&v):
	case r.plan == nil && r.goal == "":
		v.State = GoalPlanning
	default:
		v.State = GoalWorking
	}
	if !v.State.Open() || v.State == GoalStopped {
		v.Left = nil // nothing more comes by itself
	}
	return v
}

// steps fills what was done, what is left and what is in doubt, from the plan and the ledger. A step of a watch is done when a step
// that depends on it was sent; until then it is what the goal is doing.
func (r *goalRun) steps(v *GoalView) {
	if r.plan == nil {
		return
	}
	state := func(s taskplanner.Step) (steps.OpState, bool) {
		o, ok := r.ops[opKeyFor(r.plan, "cap:"+s.Key)]
		return o, ok
	}
	settled := map[string]bool{} // the branches of a set of alternatives of which one succeeded: the others are not left to do
	for _, a := range r.plan.Alternatives {
		if slices.ContainsFunc(r.plan.Steps, func(s taskplanner.Step) bool {
			o, _ := state(s)
			return slices.Contains(a.Branches, s.Key) && o == steps.StateSucceeded
		}) {
			for _, b := range a.Branches {
				settled[b] = true
			}
		}
	}
	begunAfter := func(key string) bool {
		return slices.ContainsFunc(r.plan.Steps, func(later taskplanner.Step) bool {
			_, begun := state(later)
			return begun && slices.Contains(later.DependsOn, key)
		})
	}
	for _, s := range r.plan.Steps {
		o, sent := state(s)
		passed := s.Watch != nil && (r.goal == "ACHIEVED" || slices.ContainsFunc(r.plan.Steps, func(later taskplanner.Step) bool {
			_, begun := state(later)
			return begun && slices.Contains(later.DependsOn, s.Key)
		}))
		// A request that waits for its answer has a timer and is not done (later.go).
		// Between two readings of it no timer is open, so the readings in the ledger say so too.
		waiting := s.Watch == nil && (r.timed(s.Key) || !passed && r.goal != "ACHIEVED" && !begunAfter(s.Key) && r.reading(opKeyFor(r.plan, "cap:"+s.Key)))
		switch {
		case waiting:
			v.Left = append(v.Left, s.Key)
		case o == steps.StateSucceeded, passed:
			v.Done = append(v.Done, s.Key)
		case o == steps.StateUnknown:
			v.Uncertain = append(v.Uncertain, s.Key)
		case sent && (o == steps.StateFailed || o == steps.StateCancelled), settled[s.Key]:
		default:
			v.Left = append(v.Left, s.Key)
		}
	}
}

// reading says whether a reading of a request that was taken is under way: the step is answered later (later.go). Once a reading has its
// result, the step is done, or a timer of the next reading is open.
func (r *goalRun) reading(opKey string) bool {
	for key, state := range r.ops {
		if key != opKey && baseKey(key) == opKey+readSuffix && state != steps.StateSucceeded && state != steps.StateFailed && state != steps.StateCancelled {
			return true
		}
	}
	return false
}

// timed says whether the step has an open timer.
func (r *goalRun) timed(step string) bool {
	for id := range r.timers {
		if baseKey(id) == r.id+"/timer/cap:"+step {
			return true
		}
	}
	return false
}

// waits says whether the goal waits for a time or watches a source now: its timer is open. The first such step of the plan speaks for
// the goal.
func (r *goalRun) waits(v *GoalView) bool {
	if r.plan == nil {
		return false
	}
	for _, s := range r.plan.Steps {
		if s.Watch == nil {
			continue
		}
		for id, due := range r.timers {
			if baseKey(id) != r.id+"/timer/cap:"+s.Key {
				continue
			}
			until, err := s.Watch.Horizon()
			if err != nil {
				continue
			}
			v.State, v.Until = GoalWaiting, until
			if !s.Watch.PureWait() {
				v.State, v.Next = GoalWatching, due
			}
			return true
		}
	}
	return false
}

// stopReport is why the run stopped, and the message that said so: the report of the stop under the plan it has now (stopReportKey), or of
// a change of the world that left out something the goal promised, whose key names the command and no reason (droppedStopKey). The ledger
// does not tell this role which of two stops came last: then no reason is given, and what both messages said is left out.
func (r *goalRun) stopReport() (why string, events []string) {
	for _, key := range sortedOps(r.ops) {
		rest, ok := strings.CutPrefix(key, stopReportRoot)
		if !ok {
			continue
		}
		word, rev, revised := strings.Cut(rest, "/")
		if strings.HasPrefix(word, "cmd_") {
			word = stopChanged
		} else if revised != (r.revision > 1) || revised && rev != strconv.Itoa(r.revision) {
			continue
		}
		if why != "" && !strings.EqualFold(why, word) {
			return "", nil
		}
		why, events = strings.ToUpper(word), nil
		if r.ops[key] == steps.StateSucceeded {
			events = []string{reportEventID(r.id, key)}
		}
	}
	return why, events
}

// reports are the messages of the reports whose key starts with prefix and ends in suffix.
func (r *goalRun) reports(prefix, suffix string) []string {
	var out []string
	for _, key := range sortedOps(r.ops) {
		if strings.HasPrefix(key, prefix) && strings.HasSuffix(key, suffix) && r.ops[key] == steps.StateSucceeded {
			out = append(out, reportEventID(r.id, key))
		}
	}
	return out
}

func sortedOps(ops map[string]steps.OpState) []string {
	keys := make([]string, 0, len(ops))
	for k := range ops {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// standingReasons are the codes of why a schedule is paused or ended, as the person is told them.
var standingReasons = map[string]string{"budget": "STANDING_BUDGET", "failure": "STANDING_FAILED", "until": "STANDING_UNTIL", "person": "STANDING_PERSON", "left": "STANDING_LEFT"}

// standingViews are the standing goals, each with its latest round.
func standingViews(schedules []StandingView, rounds map[string]*GoalView, by string) []GoalView {
	out := make([]GoalView, len(schedules))
	for i, s := range schedules {
		v := GoalView{
			Ref: "s" + strconv.Itoa(s.number), Key: s.id, Objective: s.Task, State: GoalRepeatsEnded, Reason: standingReasons[s.Reason], Updated: s.updated,
			Others: s.starter != "" && s.starter != by, Schedule: &schedules[i], Round: rounds[s.id],
		}
		switch s.Status {
		case "ACTIVE":
			v.State = GoalRepeats
			if len(s.On) == 0 { // a goal that events start has no next time
				v.Next = s.next
			}
		case "PAUSED":
			v.State = GoalRepeatsPaused
		}
		out[i] = v
	}
	return out
}
