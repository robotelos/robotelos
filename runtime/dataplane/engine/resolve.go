// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/foreign"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A step that ends a thing (taskplanner.Ending, ADR 0059 decision 12, robotelos/robotelos#981) says in its plan only that something is to be
// ended. When the step is reached, code lists the person's current things of that type and of the source that the capability speaks to, the
// model says in a small question of its own which one is meant, and the person is shown that one and asked for a yes. Only then is the
// identifier put in, by code and from the thing that was shown (design-cancel-with-approval.md, 3.3). What is kept of the things decides;
// neither the model nor the person ever names an identifier.

// errBookingUnknown says that the person has no thing that the step could mean: nothing is asked and nothing is written.
var errBookingUnknown = errors.New("engine: nothing the person has matches what they named")

// bookingsAmbiguous says that several things could be meant, as the person is shown them, never with an identifier.
type bookingsAmbiguous struct {
	Bookings []taskplanner.ListedThing
	More     bool // there are more than these
}

func (b *bookingsAmbiguous) Error() string {
	return fmt.Sprintf("engine: %d things match what the person named", len(b.Bookings))
}

// querier is what is read with: the database, or the transaction of a decision.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// errHeldByOther says that another step, under the stored key of the thing the step would end, came in between or may still take effect: the
// provider answers that key with the thing, so ending it would end what the other step relies on. It does not wrap errSupersedeUnknown:
// nothing of this step is unknown, and the run ends CANCELLED.
var errHeldByOther = errors.New("engine: another step relies on the resource under its stored key")

// errBookingChanged says that the thing the person was asked about is not there any more as they were shown it, or that the question does not
// say which one it was. Nothing is bound and nothing is written.
var errBookingChanged = errors.New("engine: the booking the person was asked about can no longer be cancelled as asked")

// pinnedBookingKey is the key of the wait payload that pins the thing an approval asks about, by its identifier. Only bindPinned reads it; the
// narrator, the interpreter and Descriptions never see it (OpenApprovals takes it out).
const pinnedBookingKey = "pinned_booking"

// pinnedRowsKey is the key of the wait payload that pins, with the thing, its stored idempotency key and the steps under that key that had
// ended when the question was opened (design-cancel-with-approval.md, 3.7). Only the creation after the yes reads it; OpenApprovals takes
// it out.
const pinnedRowsKey = "pinned_rows"

// endingPrefix starts the key of the Operation of the question which thing a step ends. The rest is the name of the Operation of the step, so
// a step that a change of the plan made another one is asked about anew.
const endingPrefix = "ending/"

func endingKey(p *taskplanner.Plan, step string) string {
	return endingPrefix + strings.TrimPrefix(opKeyFor(p, "cap:"+step), "c/")
}

// ends is the definition of a capability that ends a thing, if capability is one.
func (e *Engine) ends(capability string) (taskplanner.CapabilityDef, bool) {
	def, ok := e.cfg.Catalog.Lookup(capability)
	return def, ok && def.Ends != nil
}

// endable are the person's things that the capability can end, the newest first: of its type and its source, not over, not undone and not
// ended yet. With ids that are not nil, only those. An identifier of another source is never among them, and neither is what the plan makes
// in place of what it ends (Step.Instead).
func (e *Engine) endable(ctx context.Context, q querier, st *runState, def taskplanner.CapabilityDef, ids []string, limit int) ([]KeptThing, error) {
	if !e.cfg.KeepThings {
		return nil, nil
	}
	by := ThingReader{Account: st.Account, Principal: st.Request.Origin.Principal, Agent: st.Request.AgentID}
	var own []string
	for _, s := range st.Plan.Steps {
		if s.Instead {
			own = append(own, opKeyFor(st.Plan, "cap:"+s.Key))
		}
	}
	things, err := e.currentThings(ctx, q, by, []string{def.Ends.Type}, []string{e.sourceOf(def.ID)}, ids, e.now(), limit+len(own))
	if err != nil {
		return nil, err
	}
	things = slices.DeleteFunc(things, func(t KeptThing) bool { return t.RunID == st.ID && slices.Contains(own, t.OpKey) })
	return things[:min(limit, len(things))], nil
}

func (e *Engine) now() time.Time {
	if e.cfg.Now != nil {
		return e.cfg.Now()
	}
	return time.Now()
}

func (e *Engine) zone() string {
	if e.cfg.Zone == "" {
		return "UTC"
	}
	return e.cfg.Zone
}

// meant is the id of the thing that the step ends. waiting is true while the engine waits for the answer of the model. Nothing that fits is
// errBookingUnknown, and several that fit are bookingsAmbiguous. The answer decides nothing on its own: the person is shown the thing. So
// one that is no answer counts as unclear, and the only thing there is is taken for an unclear one.
func (e *Engine) meant(ctx context.Context, st *runState, step taskplanner.Step, def taskplanner.CapabilityDef) (thing string, waiting bool, err error) {
	if c := st.Request.Cancel; c != nil {
		return c.ThingID, false, nil // which thing it is was settled when the run was made
	}
	key := endingKey(st.Plan, step.Key)
	var call referCall
	o, made := st.Ops[key]
	if made {
		if err := json.Unmarshal(o.Input, &call); err != nil {
			return "", false, fmt.Errorf("engine: read the question which thing %s ends: %w", step.Key, err)
		}
	} else {
		things, err := e.endable(ctx, e.cfg.DB, st, def, nil, taskplanner.MaxListedThings+1)
		if err != nil {
			return "", false, err
		}
		if len(things) == 0 {
			return "", false, errBookingUnknown
		}
		call = referCall{Kind: "refer", Input: taskplanner.ReferInput{
			Request: taskplanner.RequestWithAnswers(st.Request.Text, append(slices.Clone(st.Request.Answers), step.Said)),
			Now:     e.now().UTC(), Zone: e.zone(), Capability: def.ID, Ends: true,
		}}
		call.PromptVersion = call.Input.Prompt().Ref()
		call.addNewest(things, e.zone())
		raw, err := json.Marshal(call)
		if err != nil {
			return "", false, fmt.Errorf("engine: encode the question which thing %s ends: %w", step.Key, err)
		}
		if ask := (op{Key: key, Kind: "model", Capability: "planner", Input: raw}); !e.overBudget(st, ask) {
			return "", true, e.createOp(ctx, st, ask)
		}
	}
	picked, err := taskplanner.ReferUnclear, error(nil)
	if made && o.State == steps.StateSucceeded {
		if picked, err = taskplanner.DecodeRefer(o.Result, len(call.ThingIDs)); err != nil {
			picked = taskplanner.ReferUnclear
		}
	}
	switch {
	case picked == taskplanner.ReferNone && !call.Input.More:
		return "", false, errBookingUnknown
	case picked == taskplanner.ReferNone: // of the newest: an older one may be meant
	case picked != taskplanner.ReferUnclear:
		n, _ := strconv.Atoi(picked)
		return call.ThingIDs[n-1], false, nil
	case len(call.ThingIDs) == 1:
		return call.ThingIDs[0], false, nil
	}
	return "", false, &bookingsAmbiguous{Bookings: call.Input.Things, More: call.Input.More}
}

// standing is the thing as it is now, when the capability can still end it: gone is the error when it cannot. A step that ends it and that is
// open, or whose outcome is not known, gives errSupersedeUnknown.
func (e *Engine) standing(ctx context.Context, q querier, st *runState, def taskplanner.CapabilityDef, id string, gone error) (KeptThing, error) {
	things, err := e.endable(ctx, q, st, def, []string{id}, 1)
	if err != nil {
		return KeptThing{}, err
	}
	if len(things) == 0 {
		return KeptThing{}, gone
	}
	t := things[0]
	ending, err := e.endingSteps(ctx, q, st.Account, t.Type, t.Source, []string{t.ExternalID})
	if err != nil {
		return KeptThing{}, err
	}
	held := newHolds()
	for _, s := range ending {
		_, holding, err := s.effect()
		if err != nil {
			return KeptThing{}, err
		}
		if holding {
			held.add(s.thing, s.state, s.code)
		}
	}
	if len(held.open) > 0 {
		return KeptThing{}, held.err([]string{t.ExternalID})
	}
	return t, nil
}

// thingFacts are what the person is told of a thing before they say yes to its end: its type, its time and its values, never the identifier.
// None when there is neither a time nor a value, because the person could not tell which thing it is.
func (e *Engine) thingFacts(t KeptThing) map[string]any {
	shown := listed(t, e.zone())
	if shown.Starts == "" && len(shown.Values) == 0 {
		return nil
	}
	var facts map[string]any
	_ = json.Unmarshal(mustJSON(shown), &facts)
	values, _ := facts["values"].(map[string]any)
	facts["cancel"] = cancelTermsOf(values)
	if values != nil && len(values) == 0 {
		delete(facts, "values")
	}
	return facts
}

// askable reads the thing that a question is about, in the transaction that opens the question and under the lock: what the person is shown,
// and what the wait keeps so that the yes is for this thing.
func (e *Engine) askable(ctx context.Context, tx *sql.Tx, st *runState, def taskplanner.CapabilityDef, id string) (facts, pins map[string]any, err error) {
	if err := lockEndings(ctx, tx, st.Account); err != nil {
		return nil, nil, err
	}
	t, err := e.standing(ctx, tx, st, def, id, errBookingUnknown)
	if err != nil {
		return nil, nil, err
	}
	// A thing the person cannot be told about is none they can say yes to: refused, nothing is asked.
	if facts = e.thingFacts(t); facts == nil {
		return nil, nil, errBookingUnknown
	}
	// The steps under the stored key of the thing that have ended now are pinned with it: at the yes, any other step under that key holds
	// the step back (checkPinnedRows, design-cancel-with-approval.md, 3.7).
	rows, err := e.pinRows(ctx, tx, st.Account, t)
	if err != nil {
		return nil, nil, err
	}
	return facts, map[string]any{pinnedBookingKey: t.ExternalID, pinnedRowsKey: rows}, nil
}

// bindPinned is the identifier of the thing the person said yes to. The pin is read from the step's own approval in the transaction of the
// decision, and it is not trusted on its own: the thing must be one of the person's that the capability can end now (standing), and its facts
// must be the details of the question that was put to the person (the engine's report Operation of that approval).
func (e *Engine) bindPinned(ctx context.Context, tx *sql.Tx, st *runState, def taskplanner.CapabilityDef, stepKey string) (string, error) {
	a, ok := st.Approvals["await:"+stepKey]
	if !ok || a.state() != taskplanner.ApprovalApproved || a.Fingerprint != expectedFingerprint(st, a.NodeKey) {
		return "", errBookingChanged
	}
	var payload string
	err := tx.QueryRowContext(ctx, `
		SELECT payload::text FROM robotelos_engine_waits
		 WHERE wait_id = $1 AND run_id = $2 AND account_id = $3 AND kind = 'APPROVAL' AND status = 'RESOLVED' AND resolution = 'APPROVED'
		   AND fingerprint = $4`, a.ID, st.ID, st.Account, a.Fingerprint).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errBookingChanged
	}
	if err != nil {
		return "", fmt.Errorf("engine: read the approval of %s: %w", stepKey, err)
	}
	pin := stringField(json.RawMessage(payload), pinnedBookingKey)
	if pin == "" {
		return "", errBookingChanged
	}
	var report string
	err = tx.QueryRowContext(ctx, `
		SELECT input::text FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2 AND account_id = $3 AND capability = $4`,
		st.ID, approvalReportKey(stepKey, a.Asked-1), st.Account, ReportCapability).Scan(&report)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errBookingChanged
	}
	if err != nil {
		return "", fmt.Errorf("engine: read the question of %s: %w", stepKey, err)
	}
	var asked struct {
		Facts []struct {
			Kind string `json:"kind"`
			Data struct {
				Details json.RawMessage `json:"details"`
			} `json:"data"`
		} `json:"facts"`
	}
	if err := json.Unmarshal([]byte(report), &asked); err != nil {
		return "", errBookingChanged
	}
	var shown json.RawMessage
	for _, f := range asked.Facts {
		if f.Kind == "approval.requested" {
			shown = f.Data.Details
		}
	}
	id := thingID(st.Account, st.Request.Origin.Principal, e.sourceOf(def.ID), def.Ends.Type, pin)
	t, err := e.standing(ctx, tx, st, def, id, errBookingChanged)
	if err != nil {
		return "", err
	}
	if facts := e.thingFacts(t); facts == nil || !sameValue(mustJSON(facts), shown) {
		return "", errBookingChanged
	}
	if err := e.checkPinnedRows(ctx, tx, st.Account, t, json.RawMessage(payload)); err != nil {
		return "", err
	}
	return pin, nil
}

func sameValue(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && bytes.Equal(mustJSON(x), mustJSON(y))
}

// createBoundOp is createOp for a step that ends a thing: in the transaction of the decision and under the lock of the endings, the thing the
// person said yes to is bound (bindPinned) and the Operation is written with only its identifier ({"<input>": "<id>"}). A step that has no
// yes, for whatever reason, is refused, and a refusal writes nothing.
func (e *Engine) createBoundOp(ctx context.Context, st *runState, o op, def taskplanner.CapabilityDef, stepKey string) error {
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if err := lockEndings(ctx, tx, st.Account); err != nil {
			return err
		}
		// A retry of a decision that was taken already (the Operation of this step is written): nothing is bound or checked again, and
		// nothing is refused. The row was checked when it was written, and since then it holds every later step under the key back
		// (releasedKey).
		if written, err := opWritten(ctx, tx, st, o.Key); err != nil || written {
			return err
		}
		id, err := e.bindPinned(ctx, tx, st, def, stepKey)
		if err != nil {
			return err
		}
		bound, err := json.Marshal(map[string]string{def.Ends.Input: id})
		if err != nil {
			return fmt.Errorf("encode the bound input: %w", err)
		}
		o.Input = bound
		return e.insertOp(ctx, tx, st, o)
	})
	if err != nil {
		return err
	}
	if h := e.cfg.Hooks.AfterIntent; h != nil {
		return h(o.Key)
	}
	return nil
}

// lockEndings lets the steps of an account that end things, and those that make a thing that can be ended, be decided one after the other:
// the cancel that committed is seen by the rebooking, or the rebooking is keyed before the cancel exists. The lock is the account's, because
// a thing of one conversation can be ended from another one, and so a transaction never needs two of them. It ends with the transaction. The
// run row is locked first by commit, so two runs cannot wait for each other.
func lockEndings(ctx context.Context, tx *sql.Tx, account string) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "supersede/"+account); err != nil {
		return fmt.Errorf("lock the endings of the account: %w", err)
	}
	return nil
}

// earlierBookingRefusal goes on with a refusal that the run reported already: which thing is meant is not decided again, so a
// booking that landed since the person was told is not cancelled by it. Only the reasons of bookingRefusal count; a run that paused
// for another reason and resumed holds old reports that do not stop it.
func (e *Engine) earlierBookingRefusal(ctx context.Context, st *runState) (handled, done bool, err error) {
	for _, why := range []string{stopBookingUnknown, stopBookingAmbiguous, stopBookingChanged, stopHeldByOther} {
		if _, ok := st.Ops[stopReportKey(st, why)]; ok {
			done, err := e.stop(ctx, st, strings.ToLower(why), "what the step should end was refused", why)
			return true, done, err
		}
	}
	return false, false, nil
}

// bookingRefusal stops the run because the step has no one thing to end; handled is false for any other error. A superseding step of the booking
// whose outcome is not known stops the run as an unknown outcome, the rule of supersede.go.
func (e *Engine) bookingRefusal(ctx context.Context, st *runState, key string, err error) (handled, done bool, _ error) {
	if errors.Is(err, errSupersedeUnknown) {
		done, err := e.stopHeld(ctx, st, key, err, key+" is held back: a step that ends the same booking has an unknown outcome")
		return true, done, err
	}
	if errors.Is(err, errHeldByOther) {
		done, err := e.stop(ctx, st, "held_by_other", key+" is held back: another step relies on the resource under its stored key", stopHeldByOther)
		return true, done, err
	}
	if errors.Is(err, errBookingChanged) {
		done, err := e.stop(ctx, st, "booking_changed", key+" names a booking that can no longer be cancelled as asked", stopBookingChanged)
		return true, done, err
	}
	if errors.Is(err, errBookingUnknown) {
		done, err := e.stop(ctx, st, "booking_unknown", key+" ends nothing that the person has", stopBookingUnknown)
		return true, done, err
	}
	if amb, ok := errors.AsType[*bookingsAmbiguous](err); ok {
		data := map[string]any{"bookings": amb.Bookings, foreign.ForeignWords: []string{"bookings"}}
		if amb.More {
			data["more"] = true
		}
		done, err := e.stopWith(ctx, st, "booking_ambiguous", fmt.Sprintf("%s may mean %d things", key, len(amb.Bookings)), stopBookingAmbiguous, data)
		return true, done, err
	}
	return false, false, nil
}

// askAbout opens the approval of a step. For a step that ends a thing, a refusal that was reported already goes on, and it is settled first
// which thing is meant (meant): when there is none, or several, no question is opened. The thing is read once more in the transaction that
// opens the approval.
func (e *Engine) askAbout(ctx context.Context, st *runState, aw behavior.AwaitRequest) (bool, error) {
	step := stepOf(st.Plan, aw.NodeKey)
	if step == nil {
		return true, e.openApproval(ctx, st, aw, "")
	}
	if def, ok := e.ends(step.Capability); ok {
		if handled, done, err := e.earlierBookingRefusal(ctx, st); handled {
			return done, err
		}
		// No yes in advance covers it: an allowance has conditions on the input, and the input does not say which thing it is.
		thing, waiting, err := e.meant(ctx, st, *step, def)
		if waiting {
			return true, err
		}
		if err == nil {
			err = e.openApproval(ctx, st, aw, thing)
		}
		if handled, done, rerr := e.bookingRefusal(ctx, st, step.Key, err); handled {
			return done, rerr
		}
		return true, err
	}
	// A person who said yes in advance to this kind of step, within bounds, is not asked again (allowance.go). Work that a standing
	// goal made is unattended: only an allowance that names that goal covers it, and otherwise it asks.
	// What is made in place of a thing that the plan ends needs a yes of its own, and so does what is made beside one that stays.
	if !step.Instead && len(step.Beside) == 0 {
		if covered, err := e.coverByAllowance(ctx, st, step, aw); covered || err != nil {
			return true, err
		}
	}
	return true, e.openApproval(ctx, st, aw, "")
}

// The steps under the stored key of a thing (design-cancel-with-approval.md, 3.7). A step that makes the thing again with the same input in the
// conversation is sent under the same stored key (idemKeyFor), and the provider answers that key with the thing it made first. A step that
// ends the thing, created while such a step is open or after it succeeded, would end what that step relies on. The rule reads only what the
// capabilities declare, their source and the stored key, of the account.

// pinnedRows is what a question pins besides the resource: its stored key and the steps under that key that had ended when it was opened. It is written only into the wait, never into what the person or the narrator is given.
type pinnedRows struct {
	Key  string   `json:"key"`
	Rows []rowRef `json:"rows"`
}

type rowRef struct {
	RunID string `json:"run_id"`
	OpKey string `json:"op_key"`
}

// keyedRow is a step under one stored key.
type keyedRow struct {
	ref     rowRef
	state   steps.OpState
	attempt int
}

// holdsUnderKey says whether a step under the stored key holds the superseding step back; known says whether the step is part of what the
// person relied on when they were asked (the pinned set). A step that is open or of unknown
// outcome holds it back, known or not: it may still take effect under the key. A known step that ended (SUCCEEDED, FAILED or CANCELLED)
// does not: the engine never sends or changes it again, and whatever it did under the key is the resource the person was shown, as the
// provider answers a repeated key with the resource it made first. A step that ended outside the set holds it back, unless it was cancelled
// before it was ever sent (attempt 0) and so did nothing: a FAILED step, or a CANCELLED step that was sent, may have taken effect at the
// provider, and nothing in the ledger proves that it did not (a FAILED row is written for a refusal and for a lost answer alike). A state
// the rule does not know is an error.
func holdsUnderKey(r keyedRow, known bool) (bool, error) {
	switch r.state {
	case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
		return true, nil
	case steps.StateSucceeded, steps.StateFailed:
		return !known, nil
	case steps.StateCancelled:
		return !known && r.attempt > 0, nil
	}
	return false, fmt.Errorf("engine: a step under the stored key is in the state %q, which the rule does not know", r.state)
}

// storedKeys are the distinct stored keys of the SUCCEEDED steps of the account that made the thing: every capability of its source that makes
// its type counts.
func (e *Engine) storedKeys(ctx context.Context, q querier, account string, t KeptThing) ([]string, error) {
	makers := map[string]taskplanner.Thing{}
	var ids []string
	for _, d := range taskplanner.Makers(e.cfg.Catalog, t.Type) {
		if e.sourceOf(d.ID) == t.Source {
			makers[d.ID] = *d.Makes
			ids = append(ids, d.ID)
		}
	}
	rows, err := q.QueryContext(ctx, `
		SELECT o.idempotency_key, o.capability, o.result::text
		FROM robotelos_engine_operations o
		WHERE o.account_id = $1 AND o.kind = 'capability' AND o.capability = ANY($2) AND o.state = 'SUCCEEDED'
		ORDER BY o.created_at, o.run_id, o.op_key`, account, ids)
	if err != nil {
		return nil, fmt.Errorf("engine: read the stored keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var key, capability string
		var result sql.NullString
		if err := rows.Scan(&key, &capability, &result); err != nil {
			return nil, fmt.Errorf("engine: read the stored keys: %w", err)
		}
		id, ok := makers[capability].Identifier(json.RawMessage(result.String))
		if ok && id == t.ExternalID && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read the stored keys: %w", err)
	}
	return keys, nil
}

// keyedRows are the steps of the account under the stored key, of any capability and in any state.
func keyedRows(ctx context.Context, q querier, account, key string) ([]keyedRow, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT o.run_id, o.op_key, o.state, o.attempt
		FROM robotelos_engine_operations o
		WHERE o.account_id = $1 AND o.idempotency_key = $2
		ORDER BY o.created_at, o.run_id, o.op_key`, account, key)
	if err != nil {
		return nil, fmt.Errorf("engine: read the steps under the stored key: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []keyedRow
	for rows.Next() {
		var r keyedRow
		var state string
		if err := rows.Scan(&r.ref.RunID, &r.ref.OpKey, &state, &r.attempt); err != nil {
			return nil, fmt.Errorf("engine: read the steps under the stored key: %w", err)
		}
		r.state = steps.OpState(state)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read the steps under the stored key: %w", err)
	}
	return out, nil
}

// pinRows is the pinned set of a question about the thing, read in the transaction that opens it, under the lock. A resource
// whose succeeded steps carry more than one stored key is refused rather than one key picked. Every step under the key that has ended
// (SUCCEEDED, FAILED or CANCELLED) goes into the set; a step that is still open or of unknown outcome would make the question futile, so it
// is refused too and nothing is asked.
func (e *Engine) pinRows(ctx context.Context, q querier, account string, t KeptThing) (pinnedRows, error) {
	keys, err := e.storedKeys(ctx, q, account, t)
	if err != nil {
		return pinnedRows{}, err
	}
	switch len(keys) {
	case 0:
		return pinnedRows{}, errBookingUnknown
	case 1:
	default:
		return pinnedRows{}, errHeldByOther
	}
	rows, err := keyedRows(ctx, q, account, keys[0])
	if err != nil {
		return pinnedRows{}, err
	}
	out := pinnedRows{Key: keys[0], Rows: []rowRef{}}
	for _, r := range rows {
		// Taken as known, a step holds back only while it is open or of unknown outcome; every other one has ended and is pinned.
		held, err := holdsUnderKey(r, true)
		if err != nil {
			return pinnedRows{}, err
		}
		if held {
			return pinnedRows{}, errHeldByOther
		}
		out.Rows = append(out.Rows, r.ref)
	}
	return out, nil
}

// checkPinnedRows is the check at the yes, in the transaction that would create the superseding step, under the lock and before it
// is written: a step under the pinned key that is open or of unknown outcome holds it back, and so does one that ended outside the pinned
// set (unless it was cancelled before it was ever sent), and a succeeded step that names the resource under another key. A question without its pinned set (an older binary, or a payload that was
// changed) binds nothing.
func (e *Engine) checkPinnedRows(ctx context.Context, q querier, account string, t KeptThing, payload json.RawMessage) error {
	var stored map[string]json.RawMessage
	if json.Unmarshal(payload, &stored) != nil {
		return errBookingChanged
	}
	var pinned pinnedRows
	if raw, ok := stored[pinnedRowsKey]; !ok || json.Unmarshal(raw, &pinned) != nil || pinned.Key == "" || len(pinned.Rows) == 0 {
		return errBookingChanged
	}
	keys, err := e.storedKeys(ctx, q, account, t)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k != pinned.Key {
			return errHeldByOther
		}
	}
	known := map[rowRef]bool{}
	for _, r := range pinned.Rows {
		known[r] = true
	}
	rows, err := keyedRows(ctx, q, account, pinned.Key)
	if err != nil {
		return err
	}
	for _, r := range rows {
		held, err := holdsUnderKey(r, known[r.ref])
		if err != nil {
			return err
		}
		if held {
			return errHeldByOther
		}
	}
	return nil
}

// opWritten says whether the run's Operation of the key is written.
func opWritten(ctx context.Context, tx *sql.Tx, st *runState, key string) (bool, error) {
	var written bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_engine_operations WHERE run_id = $1 AND op_key = $2)`, st.ID, key).Scan(&written); err != nil {
		return false, fmt.Errorf("engine: read the operation %s: %w", key, err)
	}
	return written, nil
}
