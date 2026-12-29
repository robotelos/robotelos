// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// A standing goal is a goal that is kept, not achieved once: every period, one slot falls due, and the slot asks for the same piece of
// work again. The slot's work is an ordinary run, planned and admitted like any other, so nothing of what a run needs is special here.
// What is new is only the schedule and the decision about each slot, and both are one transaction: the row of the standing goal is
// locked, every slot that fell due is decided once (the pair standing/slot is the key, so no slot has two decisions), the runs are
// made and the schedule moves on. A crash leaves nothing half done; two engines cannot make two runs for one slot.

// SlotRef says which slot of which standing goal a run is the work of.
type SlotRef struct {
	Standing string `json:"standing"`
	Slot     int64  `json:"slot"`
}

// Notice is a run that tells the person something, about their standing goal or about a thing that starts, and does nothing else. It has no plan: the engine posts
// the report and ends the run. Reason is a stop reason of the narrator, and the words are written from it.
type Notice struct {
	Reason string `json:"reason"`
	// Telling says that the notice tells the person that a thing starts (tellings.go), and which.
	Telling *TellingRef `json:"telling,omitempty"`
}

// The policies of a standing goal.
const (
	CatchUpLatest = "latest" // slots that came due while nothing could act are skipped but the latest, which is made
	CatchUpAll    = "all"    // every slot that came due is made
	OverlapSkip   = "skip"   // a slot that falls due while the one before it still works is skipped, and the person is told once
	OverlapQueue  = "queue"  // it is made all the same
)

// maxSlotsPerPass bounds the slots one pass decides; the rest are decided by the next pass.
const maxSlotsPerPass = 64

// Standing is a request for a goal that is kept.
type Standing struct {
	ID             string
	AccountID      string
	ConversationID string
	AgentID        string
	// Environment is the environment the agent serves: with AgentID and the principal of Origin it is the owner (OwnerOf).
	Environment string
	// Text is what each slot asks for, as the person said it.
	Text   string
	Origin Origin
	// Every is the period; the first slot falls due one period after the goal was made. Until is the end, a time in the future.
	Every time.Duration
	// Calendar, instead of Every, makes the slots fall due by the calendar: the first at the first time the calendar names after the
	// goal was made. At most one of Every and Calendar is set, and On, Every or Calendar.
	Calendar *Calendar
	// On makes a slot fall due for each observation of one of these keys within the horizon (ADR 0052 decision 7), alone or beside the
	// slots of Every or Calendar, where an event brings a round forward (ADR 0056 decision 5): the slot is keyed by the key and the version
	// of the event, so a duplicate event starts nothing.
	On []string
	// MaxPerPeriod and LimitPeriod are the firing limit of an event-triggered goal (ADR 0052 decision 8): at most MaxPerPeriod runs
	// within any LimitPeriod; an event beyond is a skipped slot, told once per streak. Zero is DefaultStandingFirings a day; at most
	// MaxStandingFirings.
	MaxPerPeriod int
	LimitPeriod  time.Duration
	Until        time.Time
	// MaxSlots is the budget: how many runs may be made in all. Zero sets none.
	MaxSlots int
	// CatchUp and Overlap are the policies; empty is CatchUpLatest and OverlapSkip.
	CatchUp string
	Overlap string
	// CatchUpWindow is how late a slot may be found and still be made (Temporal's catch-up window): a slot found later is skipped
	// as late and the person is told once per streak. Zero sets none.
	CatchUpWindow time.Duration
	// Jitter delays the start of each slot's run by up to this much, by an offset derived from the slot (Temporal's jitter), so that
	// the rounds of many goals that fall due at the same minute do not all start at once. The decision about the slot is not delayed.
	// Zero sets none; at most MaxStandingJitter.
	Jitter time.Duration
}

// MaxStandingJitter bounds the jitter of a standing goal.
const MaxStandingJitter = time.Hour

// The firing limit of an event-triggered standing goal: the default, the platform maximum and the default period.
const (
	DefaultStandingFirings = 4
	MaxStandingFirings     = 96
	DefaultStandingLimit   = 24 * time.Hour
	// MaxStandingKeys bounds the keys of an event-triggered goal; MaxStandingKeyLength the length of one.
	MaxStandingKeys      = 8
	MaxStandingKeyLength = 200
)

// MaxStandings is how many schedules one person may have in an account that are not over: each of them starts whole runs for as long as it
// stands. A goal without a person (Origin.Subject) counts with the others of its conversation that have none.
const MaxStandings = 20

// Why a standing goal is not recorded (robotelos/robotelos#918). Nothing was stored, and the person can do something about it.
var (
	ErrStandingNoRound = errors.New("the schedule would end before its first round")
	ErrStandingFull    = errors.New("there are as many schedules as one person may have: end one first")
)

// StandingExistsError says that the person already has the same schedule in the conversation: the same task, falling due at the same times.
type StandingExistsError struct {
	Until time.Time
	// Zone is the one of its calendar, empty without one.
	Zone   string
	Paused bool
}

func (e *StandingExistsError) Error() string { return "the same schedule is already set up" }

// Stand records a standing goal. It connects as the application role, bound to the account by row level security, and is safe to call
// again: created is false when the goal exists. A goal that would never have a round, one the person has already, and one beyond
// MaxStandings are refused.
func Stand(ctx context.Context, db *sql.DB, s Standing) (created bool, err error) {
	if s.ID == "" || s.AccountID == "" || s.ConversationID == "" || s.Text == "" {
		return false, errors.New("engine: a standing goal needs an id, an account, a conversation and a text")
	}
	if len(s.On) > 0 {
		if err := checkStandingKeys(s.On); err != nil {
			return false, err
		}
	}
	switch {
	case s.Calendar != nil && s.Every != 0:
		return false, errors.New("engine: a standing goal has one of a period and a calendar, with keys or without")
	case len(s.On) > 0 && s.Calendar == nil && s.Every == 0: // events alone
	case s.Calendar != nil:
		if err := s.Calendar.check(); err != nil {
			return false, err
		}
	case s.Every < time.Second || s.Every > 400*24*time.Hour:
		return false, errors.New("engine: the period of a standing goal is from one second to 400 days")
	}
	if !s.Until.After(time.Now()) || time.Until(s.Until) > MaxStandingHorizon {
		return false, errors.New("engine: the end of a standing goal is in the future and within the horizon")
	}
	if s.CatchUpWindow < 0 || s.CatchUpWindow > MaxStandingHorizon {
		return false, errors.New("engine: the catch-up window of a standing goal is from zero to the horizon")
	}
	if s.Jitter < 0 || s.Jitter > MaxStandingJitter {
		return false, errors.New("engine: the jitter of a standing goal is from zero to an hour")
	}
	if s.MaxSlots < 0 {
		return false, errors.New("engine: the budget of a standing goal is not negative")
	}
	if s.MaxPerPeriod == 0 {
		s.MaxPerPeriod = DefaultStandingFirings
	}
	if s.LimitPeriod == 0 {
		s.LimitPeriod = DefaultStandingLimit
	}
	if s.MaxPerPeriod < 1 || s.MaxPerPeriod > MaxStandingFirings || s.LimitPeriod < time.Minute || s.LimitPeriod > MaxStandingHorizon {
		return false, errors.New("engine: the firing limit of a standing goal is from 1 to 96 runs within a minute to the horizon")
	}
	if s.CatchUp == "" {
		s.CatchUp = CatchUpLatest
	}
	if s.Overlap == "" {
		s.Overlap = OverlapSkip
	}
	if (s.CatchUp != CatchUpLatest && s.CatchUp != CatchUpAll) || (s.Overlap != OverlapSkip && s.Overlap != OverlapQueue) {
		return false, errors.New("engine: a standing goal has a catch-up and an overlap policy that does not exist")
	}
	request := Request{AccountID: s.AccountID, ConversationID: s.ConversationID, AgentID: s.AgentID, Environment: s.Environment, Text: s.Text, Origin: s.Origin}
	body, err := json.Marshal(request)
	if err != nil {
		return false, fmt.Errorf("engine: encode the request of %s: %w", s.ID, err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("engine: begin stand: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, s.AccountID); err != nil {
		return false, fmt.Errorf("engine: set account: %w", err)
	}
	var now time.Time // the first slot is computed from the clock of the database, as every later one is
	if err := tx.QueryRowContext(ctx, `SELECT now()`).Scan(&now); err != nil {
		return false, fmt.Errorf("engine: read the clock: %w", err)
	}
	every, first, calendar, keys := sql.NullInt64{}, now.Add(s.Every), sql.NullString{}, sql.NullString{}
	if len(s.On) > 0 {
		raw, err := json.Marshal(s.On)
		if err != nil {
			return false, fmt.Errorf("engine: encode the keys of %s: %w", s.ID, err)
		}
		keys = sql.NullString{String: string(raw), Valid: true}
	}
	switch {
	case len(s.On) > 0 && s.Calendar == nil && s.Every == 0:
		// Events make the slots; the schedule pass only ends the goal when its horizon passes.
		first = s.Until
	case s.Calendar != nil:
		raw, err := json.Marshal(s.Calendar)
		if err != nil {
			return false, fmt.Errorf("engine: encode the calendar of %s: %w", s.ID, err)
		}
		first, calendar = s.Calendar.after(now), sql.NullString{String: string(raw), Valid: true}
	default:
		every = sql.NullInt64{Int64: int64(s.Every / time.Second), Valid: true}
	}
	if exists, err := standable(ctx, tx, s, now); err != nil || exists {
		return false, err
	}
	if len(s.On) == 0 && first.After(s.Until) { // an event may come at any time before the end
		return false, ErrStandingNoRound
	}
	ownerEnv, ownerAgent, ownerPrincipal := OwnerOf(request).Columns()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_standing_goals (standing_id, account_id, conversation_id, agent_id, request, every_seconds, calendar, trigger_keys, next_slot_at, until_at, max_slots, catch_up, overlap, catch_up_window_seconds, jitter_seconds, max_per_period, limit_period_seconds,
		                                      owner_environment, owner_agent, owner_principal)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, CASE WHEN $8::jsonb IS NULL THEN NULL ELSE ARRAY(SELECT jsonb_array_elements_text($8::jsonb)) END,
		        $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
		ON CONFLICT (standing_id) DO NOTHING`,
		s.ID, s.AccountID, s.ConversationID, s.AgentID, string(body), every, calendar, keys, first.UTC(), s.Until.UTC(), s.MaxSlots, s.CatchUp, s.Overlap,
		int64(s.CatchUpWindow/time.Second), int64(s.Jitter/time.Second), s.MaxPerPeriod, int64(s.LimitPeriod/time.Second),
		ownerEnv, ownerAgent, ownerPrincipal)
	if err != nil {
		return false, fmt.Errorf("engine: stand %s: %w", s.ID, pglock.Classify(err))
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("engine: commit stand: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// standable says whether the goal is recorded already (a run that is decided again after a crash), and refuses one that the person has
// already under another id or that is beyond MaxStandings. A lock makes the look and the insert that follows one decision for the person.
// A goal that will have no round any more is over for this, though nothing has marked it yet.
func standable(ctx context.Context, tx *sql.Tx, s Standing, now time.Time) (exists bool, err error) {
	owner := s.Origin.Subject
	if owner == "" {
		owner = "conversation/" + s.ConversationID
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "standing/"+s.AccountID+"/"+owner); err != nil {
		return false, fmt.Errorf("engine: lock the schedules of %s: %w", owner, pglock.Classify(err))
	}
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_standing_goals WHERE standing_id = $1)`, s.ID).Scan(&exists); err != nil {
		return false, fmt.Errorf("engine: look for %s: %w", s.ID, err)
	}
	if exists {
		return true, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT conversation_id, request->>'text', every_seconds, calendar, COALESCE(to_jsonb(trigger_keys), '[]'), next_slot_at, until_at
		     , status = 'PAUSED'
		  FROM robotelos_standing_goals
		 WHERE account_id = $1 AND COALESCE(request->'origin'->>'Subject', '') = $2 AND ($2 <> '' OR conversation_id = $3)
		   AND status <> 'ENDED' AND until_at > now()`, s.AccountID, s.Origin.Subject, s.ConversationID)
	if err != nil {
		return false, fmt.Errorf("engine: look at the schedules of %s: %w", owner, err)
	}
	defer func() { _ = rows.Close() }()
	stand := 0
	var same *StandingExistsError
	for rows.Next() {
		var conversation, text string
		var paused bool
		var calendar, keys []byte
		var h horizon
		if err := rows.Scan(&conversation, &text, &h.every, &calendar, &keys, &h.next, &h.until, &paused); err != nil {
			return false, fmt.Errorf("engine: read a schedule of %s: %w", owner, err)
		}
		if err := h.read(calendar, keys); err != nil {
			return false, err
		}
		if _, left, err := h.roundLeft(now); err != nil {
			return false, err
		} else if !left {
			continue
		}
		stand++
		if conversation == s.ConversationID && strings.EqualFold(strings.TrimSpace(text), strings.TrimSpace(s.Text)) && h.falls(s) {
			same = &StandingExistsError{Until: h.until, Paused: paused}
			if h.calendar != nil {
				same.Zone = h.calendar.Zone
			}
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("engine: look at the schedules of %s: %w", owner, err)
	}
	switch {
	case same != nil:
		return false, same
	case stand >= MaxStandings:
		return false, ErrStandingFull
	}
	return false, nil
}

// horizon is when the rounds of a stored schedule fall due, and its end.
type horizon struct {
	every       sql.NullInt64
	calendar    *Calendar
	keys        []string
	next, until time.Time
}

func (h *horizon) read(calendar, keys []byte) error {
	if calendar != nil {
		if err := json.Unmarshal(calendar, &h.calendar); err != nil {
			return fmt.Errorf("engine: read the calendar: %w", err)
		}
	}
	if err := json.Unmarshal(keys, &h.keys); err != nil {
		return fmt.Errorf("engine: read the keys: %w", err)
	}
	return nil
}

// step is the step from one slot to the next.
func (h *horizon) step() (func(time.Time) time.Time, error) {
	if h.calendar != nil {
		return h.calendar.after, nil
	}
	period := time.Duration(h.every.Int64) * time.Second
	if period <= 0 {
		return nil, errors.New("engine: the schedule has no period")
	}
	return func(t time.Time) time.Time { return t.Add(period) }, nil
}

// roundLeft says whether a round can still fall due before the end, and when the next by the clock would. The rounds that a paused schedule
// missed are not made, so its next one is after now. An event can bring a round at any time until the end.
func (h *horizon) roundLeft(now time.Time) (next time.Time, left bool, err error) {
	next = h.next
	if h.calendar == nil && !h.every.Valid { // events alone
		return next, h.until.After(now), nil
	}
	step, err := h.step()
	if err != nil {
		return next, false, err
	}
	for !next.After(now) {
		next = step(next)
	}
	return next, h.until.After(now) && (len(h.keys) > 0 || !next.After(h.until)), nil
}

// falls says whether the rounds fall due as those of s do. The order of the days and of the keys means nothing.
func (h *horizon) falls(s Standing) bool {
	if h.every.Int64 != int64(s.Every/time.Second) || !sameSet(h.keys, s.On) || (h.calendar == nil) != (s.Calendar == nil) {
		return false
	}
	return h.calendar == nil || h.calendar.At == s.Calendar.At && h.calendar.Zone == s.Calendar.Zone && sameSet(h.calendar.Days, s.Calendar.Days)
}

func sameSet[T cmp.Ordered](a, b []T) bool {
	sorted := func(v []T) []T { v = slices.Clone(v); slices.Sort(v); return slices.Compact(v) }
	return slices.Equal(sorted(a), sorted(b))
}

// MaxStandingHorizon bounds how far ahead a standing goal may end.
const MaxStandingHorizon = 400 * 24 * time.Hour

// checkStandingKeys checks the observation keys of an event-triggered standing goal.
func checkStandingKeys(keys []string) error {
	if len(keys) > MaxStandingKeys {
		return errors.New("engine: a standing goal names at most 8 keys")
	}
	for _, k := range keys {
		if k == "" || len(k) > MaxStandingKeyLength || strings.ContainsRune(k, 0) {
			return errors.New("engine: a key of a standing goal has 1 to 200 characters")
		}
	}
	return nil
}

// slotDue is one slot that has fallen due.
type slotDue struct {
	N   int64
	Due time.Time
}

// dueSlots lists the slots that have fallen due at now, from the first that is still undecided (due at next, numbered n), at most
// most of them and none after until. A pure function of its arguments: the clock is the one that is passed in.
func dueSlots(next time.Time, n int64, every time.Duration, now, until time.Time, most int) []slotDue {
	return dueSlotsBy(next, n, func(t time.Time) time.Time { return t.Add(every) }, now, until, most)
}

// dueSlotsBy is dueSlots for any schedule: step is the due time of the slot after the one due at its argument.
func dueSlotsBy(next time.Time, n int64, step func(time.Time) time.Time, now, until time.Time, most int) []slotDue {
	var out []slotDue
	for t := next; !t.After(now) && !t.After(until) && len(out) < most; t = step(t) {
		out = append(out, slotDue{N: n + int64(len(out)), Due: t})
	}
	return out
}

// dueSlotsLatestBy is dueSlotsLatest for any schedule. It walks every due slot, so it is for schedules whose slots are hours apart
// (a calendar), not seconds: a calendar absent for the whole horizon walks about 400 slots.
func dueSlotsLatestBy(next time.Time, n int64, step func(time.Time) time.Time, now, until time.Time, most int) []slotDue {
	if most < 1 {
		return nil
	}
	var out []slotDue
	k := int64(0)
	for t := next; !t.After(now) && !t.After(until); t = step(t) {
		out = append(out, slotDue{N: n + k, Due: t})
		k++
		if len(out) > most {
			out = out[1:]
		}
	}
	return out
}

// dueSlotsLatest is dueSlots for the policy "latest": the last due slot is always the true latest, however long the absence was, and up
// to most-1 slots just before it come with it, to be recorded as skipped. Slots before those are not recorded; the schedule jumps over them.
func dueSlotsLatest(next time.Time, n int64, every time.Duration, now, until time.Time, most int) []slotDue {
	end := now
	if until.Before(end) {
		end = until
	}
	if end.Before(next) || every <= 0 || most < 1 {
		return nil
	}
	k := int64(end.Sub(next)/every) + 1 // slots due, numbered n .. n+k-1
	first := int64(0)
	if k > int64(most) {
		first = k - int64(most)
	}
	out := make([]slotDue, 0, k-first)
	for i := first; i < k; i++ {
		out = append(out, slotDue{N: n + i, Due: next.Add(time.Duration(i) * every)})
	}
	return out
}

// SpawnDue decides the slots that have fallen due of one standing goal and makes their runs. It reports whether there was a standing
// goal with something due.
func (e *Engine) SpawnDue(ctx context.Context) (bool, error) {
	tx, err := e.cfg.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("engine: begin spawn: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var (
		id, account, conversation, agent, catchUp, overlap string
		raw                                                []byte
		maxSlots, windowSeconds, jitterSeconds             int
		every                                              sql.NullInt64
		calendarRaw                                        []byte
		next, until, now                                   time.Time
		nextN                                              int64
		onEvents                                           bool
	)
	err = tx.QueryRowContext(ctx, `
		SELECT standing_id, account_id, conversation_id, agent_id, request, every_seconds, calendar, next_slot_at, next_slot, until_at, max_slots, catch_up, overlap, catch_up_window_seconds, jitter_seconds, (trigger_keys IS NOT NULL AND every_seconds IS NULL AND calendar IS NULL), now()
		  FROM robotelos_standing_goals
		 WHERE status = 'ACTIVE' AND (next_slot_at <= now() OR until_at <= now())
		 ORDER BY next_slot_at LIMIT 1 FOR UPDATE SKIP LOCKED`).
		Scan(&id, &account, &conversation, &agent, &raw, &every, &calendarRaw, &next, &nextN, &until, &maxSlots, &catchUp, &overlap, &windowSeconds, &jitterSeconds, &onEvents, &now)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("engine: claim a standing goal: %w", pglock.Classify(err))
	}
	var tmpl Request
	if err := json.Unmarshal(raw, &tmpl); err != nil {
		return false, fmt.Errorf("engine: the request of standing goal %s cannot be read: %w", id, err)
	}
	period := time.Duration(every.Int64) * time.Second
	step := func(t time.Time) time.Time { return t.Add(period) }
	var due []slotDue
	switch {
	case onEvents: // events make its slots; it was claimed because its horizon passed
	case calendarRaw != nil:
		var cal Calendar
		if err := json.Unmarshal(calendarRaw, &cal); err != nil {
			return false, fmt.Errorf("engine: the calendar of standing goal %s cannot be read: %w", id, err)
		}
		step = cal.after
		due = dueSlotsBy(next, nextN, step, now, until, maxSlotsPerPass)
		if catchUp == CatchUpLatest {
			due = dueSlotsLatestBy(next, nextN, step, now, until, maxSlotsPerPass)
		}
	default:
		due = dueSlots(next, nextN, period, now, until, maxSlotsPerPass)
		if catchUp == CatchUpLatest {
			due = dueSlotsLatest(next, nextN, period, now, until, maxSlotsPerPass)
		}
	}
	if len(due) == 0 { // the end has come
		over, err := goals.Standing{Status: goals.StandingActive}.Expire()
		if err != nil {
			return false, fmt.Errorf("engine: end standing goal %s: %w", id, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE robotelos_standing_goals SET status = $2, end_reason = $3, updated_at = now() WHERE standing_id = $1`, id, over.Status, over.Reason); err != nil {
			return false, fmt.Errorf("engine: end standing goal %s: %w", id, err)
		}
		if err := tx.Commit(); err != nil {
			return false, fmt.Errorf("engine: commit standing goal %s: %w", id, err)
		}
		return true, nil
	}
	g, err := loadSlotGoal(ctx, tx, id, account, conversation, agent, overlap, tmpl, maxSlots, time.Duration(jitterSeconds)*time.Second)
	if err != nil {
		return false, err
	}
	window := time.Duration(windowSeconds) * time.Second
	last := due[len(due)-1]
	for _, d := range due {
		if catchUp == CatchUpLatest && d.N != last.N {
			if err := g.record(ctx, tx, d, goals.SlotSkippedCatchUp, "", nil); err != nil {
				return false, err
			}
			continue
		}
		late := window > 0 && now.Sub(d.Due) > window
		if err := g.decide(ctx, tx, d, late, step(d.Due).Sub(d.Due), nil); err != nil {
			return false, err
		}
		if g.state.Status != goals.StandingActive {
			break
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_standing_goals SET next_slot_at = $2, next_slot = $3, status = $4, end_reason = $5, updated_at = now() WHERE standing_id = $1`,
		id, step(last.Due), last.N+1, g.state.Status, g.state.Reason); err != nil {
		return false, fmt.Errorf("engine: advance standing goal %s: %w", id, pglock.Classify(err))
	}
	if h := e.cfg.Hooks.BeforeStandingCommit; h != nil {
		if err := h(id); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("engine: commit standing goal %s: %w", id, err)
	}
	return true, nil
}

// noticeFor is the reason a skip is told with, empty for a skip that is silent: a catch-up skips slots nobody was waiting for.
func noticeFor(decision goals.SlotDecision) string {
	switch decision {
	case goals.SlotSkippedOverlap:
		return "STANDING_OVERLAP"
	case goals.SlotSkippedFull:
		return "STANDING_FULL"
	case goals.SlotSkippedBudget:
		return "STANDING_BUDGET"
	case goals.SlotSkippedLate:
		return "STANDING_LATE"
	case goals.SlotSkippedFailed:
		return "STANDING_FAILED"
	case goals.SlotSkippedLimit:
		return "STANDING_LIMIT"
	}
	return ""
}

// slotWorking says that a run of an earlier slot of the standing goal is still running or paused. A run that was cancelled or completed
// does not count, nor does a failed round the person resumed the goal after (failure_seen_slot): it waits for someone to look at it,
// and would otherwise hold back every round after the resume.
func slotWorking(ctx context.Context, tx *sql.Tx, standing string) (bool, error) {
	var open int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM robotelos_standing_slots s JOIN robotelos_engine_runs r ON r.run_id = s.run_id
		 WHERE s.standing_id = $1 AND s.decision = 'SPAWNED' AND r.status IN ('RUNNING', 'PAUSED')
		   AND NOT (r.status = 'PAUSED' AND s.slot <= (SELECT failure_seen_slot FROM robotelos_standing_goals WHERE standing_id = $1))`,
		standing).Scan(&open); err != nil {
		return true, fmt.Errorf("engine: look for working slots of %s: %w", standing, err)
	}
	return open > 0, nil
}

// lastRoundFailed says that the run of the latest slot that made one stopped and was paused for someone to look at, unless the person
// resumed the goal after it (failure_seen_slot). A run that waits for
// the person, or that the person paused, is RUNNING; one that the person cancelled is CANCELLED: neither is a failure.
func lastRoundFailed(ctx context.Context, tx *sql.Tx, standing string) (bool, error) {
	var status string
	err := tx.QueryRowContext(ctx, `
		SELECT r.status FROM robotelos_standing_slots s JOIN robotelos_engine_runs r ON r.run_id = s.run_id
		 WHERE s.standing_id = $1 AND s.decision = 'SPAWNED'
		   AND s.slot > (SELECT failure_seen_slot FROM robotelos_standing_goals WHERE standing_id = $1)
		 ORDER BY s.slot DESC LIMIT 1`, standing).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("engine: read the last round of %s: %w", standing, err)
	}
	return status == "PAUSED", nil
}

// conversationFull says that the conversation has as much open work as it may.
func conversationFull(ctx context.Context, tx *sql.Tx, conversation string) (bool, error) {
	if err := lockConversation(ctx, tx, conversation); err != nil {
		return false, err
	}
	var open int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM robotelos_engine_runs r LEFT JOIN robotelos_goals g ON g.goal_id = r.goal_id
		 WHERE r.conversation_id = $1 AND r.status IN ('RUNNING', 'PAUSED')
		   AND (g.goal_id IS NULL OR g.status IN ('PROPOSED', 'ACTIVE', 'BLOCKED', 'SUSPENDED')) AND NOT `+foundNothing("r"), conversation).Scan(&open); err != nil {
		return false, fmt.Errorf("engine: count the open work of %s: %w", conversation, err)
	}
	return open >= MaxOpenGoals, nil
}

// lockConversation takes the lock Submit takes, so that counting the open work of a conversation and adding a run is one decision.
func lockConversation(ctx context.Context, tx *sql.Tx, conversation string) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "goals/"+conversation); err != nil {
		return fmt.Errorf("engine: lock conversation %s: %w", conversation, pglock.Classify(err))
	}
	return nil
}

// jitterOf is the delay of the run of slot n of a standing goal: derived from the slot, so every engine computes the same one, in
// [0, jitter], and below the period, so that a round never starts after the next one is due.
func jitterOf(standing string, n int64, jitter, period time.Duration) time.Duration {
	if period > 0 && jitter >= period {
		jitter = period - time.Second
	}
	if jitter <= 0 {
		return 0
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", standing, n)))
	return time.Duration(binary.BigEndian.Uint64(sum[:8])%uint64(jitter/time.Second+1)) * time.Second
}

// insertRunAfter stores a run in the caller's transaction, once (the run id is derived from the trigger event), first due after delay.
func insertRunAfter(ctx context.Context, tx *sql.Tx, r Request, delay time.Duration) (string, error) {
	body, err := json.Marshal(r)
	if err != nil {
		return "", fmt.Errorf("engine: encode request: %w", err)
	}
	if err := lockConversation(ctx, tx, r.ConversationID); err != nil {
		return "", err
	}
	root, found, err := lineageRootTx(ctx, tx, r.AccountID, r.ConversationID)
	if err != nil {
		return "", err
	}
	if !found {
		root = r.ConversationID
	}
	runID := RunID(r)
	env, agent, principal := OwnerOf(r).Columns()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, lineage_root, request, wake_at, owner_environment, owner_agent, owner_principal)
		VALUES ($1, $2, $3, $4, $5, now() + make_interval(secs => $6), $7, $8, $9) ON CONFLICT (run_id) DO NOTHING`,
		runID, r.AccountID, r.ConversationID, root, string(body), delay.Seconds(), env, agent, principal); err != nil {
		return "", fmt.Errorf("engine: make run %s: %w", runID, pglock.Classify(err))
	}
	return runID, nil
}
