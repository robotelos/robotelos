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
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A step of a capability that names a booking by reference (taskplanner.Supersede.Reference) is bound by the engine: the step carries what
// the person said about the booking, and the engine finds the one booking of the run's account and lineage that it names and sends only its
// id (design-cancel-with-approval.md, 3.3). Only an id the ledger holds for this account can be bound; the model never supplies one.

// errBookingUnknown says that no booking of the account's lineage matches the reference: nothing is bound and nothing is written.
var errBookingUnknown = errors.New("engine: no booking matches what the person named")

// bookingsAmbiguous says that several bookings match the reference. Bookings are their facts (the reference fields of each booking's input),
// never an id, in the order they were made.
type bookingsAmbiguous struct {
	Bookings []map[string]any
}

func (b *bookingsAmbiguous) Error() string {
	return fmt.Sprintf("engine: %d bookings match what the person named", len(b.Bookings))
}

// querier is what the resolution reads with: the database for the read before an approval, the transaction of the decision for the bind.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// resolveBooking returns the id of the one booking the reference names. Candidates are the SUCCEEDED steps of the superseded capability in
// the run's lineage and account, one per id (a replay stores the same booking twice), less the bookings a SUCCEEDED superseding step ended.
// Only the reference fields the step gives filter; a text is compared trimmed and without case. A matching booking with a superseding step
// that is open or whose outcome is not known (the rule of releasedKey) gives errSupersedeUnknown.
func (e *Engine) resolveBooking(ctx context.Context, q querier, st *runState, def taskplanner.CapabilityDef, reference json.RawMessage) (string, error) {
	b, err := e.resolveOneBooking(ctx, q, st, def, reference)
	return b.id, err
}

// resolveOneBooking is resolveBooking that returns the booking: its id and the input it was made with.
func (e *Engine) resolveOneBooking(ctx context.Context, q querier, st *runState, def taskplanner.CapabilityDef, reference json.RawMessage) (booking, error) {
	sup, ok := taskplanner.ResolvingSupersede(def)
	if !ok {
		return booking{}, fmt.Errorf("engine: %s names no booking by reference", def.ID)
	}
	var given map[string]json.RawMessage
	if len(reference) > 0 {
		if err := json.Unmarshal(reference, &given); err != nil {
			return booking{}, fmt.Errorf("engine: read the reference of %s: %w", def.ID, err)
		}
	}
	bookings, err := readBookings(ctx, q, st, sup)
	if err != nil {
		return booking{}, err
	}
	done, held, err := e.supersededBookings(ctx, q, st, sup.Capability)
	if err != nil {
		return booking{}, err
	}
	var matched []booking
	for _, b := range bookings {
		if done[b.id] || !matches(sup.Reference, given, b.input) {
			continue
		}
		matched = append(matched, b)
	}
	var holding []string
	for _, b := range matched {
		if held.open[b.id] {
			holding = append(holding, b.id)
		}
	}
	if len(holding) > 0 {
		return booking{}, held.err(holding)
	}
	switch len(matched) {
	case 0:
		return booking{}, errBookingUnknown
	case 1:
		return matched[0], nil
	}
	amb := &bookingsAmbiguous{}
	for _, b := range matched {
		amb.Bookings = append(amb.Bookings, b.facts(sup.Reference))
	}
	return booking{}, amb
}

// errHeldByOther says that another step of the lineage, under the stored key of the resource the step would end, came in between or may
// still take effect: the provider answers that key with the resource, so ending it would end what the other step relies on. It does not
// wrap errSupersedeUnknown: nothing of this step is unknown, and the run ends CANCELLED.
var errHeldByOther = errors.New("engine: another step relies on the resource under its stored key")

// the pin is missing, or the pin does not name the booking the person was shown. Nothing is bound and nothing is written.
var errBookingChanged = errors.New("engine: the booking the person was asked about can no longer be cancelled as asked")

// pinnedBookingKey is the key of the wait payload that pins the booking an approval asks about. Only bindPinned reads it; the narrator, the
// interpreter and Descriptions never see it (OpenApprovals takes it out).
const pinnedBookingKey = "pinned_booking"

// pinnedRowsKey is the key of the wait payload that pins, with the resource, its stored idempotency key and the steps under that key that had
// succeeded when the question was opened (design-cancel-with-approval.md, 3.7). Only the creation after the yes reads it; OpenApprovals
// takes it out.
const pinnedRowsKey = "pinned_rows"

// bindPinned is the id of the booking the person said yes to, for a step that names a booking by reference and waits for a yes. The pin is
// read from the step's own approval in the transaction of the decision, and it is not trusted on its own: the booking must be one of the run's
// account and lineage (readBookings), not ended by a superseding step, and its facts must be the details of the question that was put to
// the person (the engine's report Operation of that approval).
func (e *Engine) bindPinned(ctx context.Context, tx *sql.Tx, st *runState, sup taskplanner.Supersede, stepKey string) (string, error) {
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
	bookings, err := readBookings(ctx, tx, st, sup)
	if err != nil {
		return "", err
	}
	done, held, err := e.supersededBookings(ctx, tx, st, sup.Capability)
	if err != nil {
		return "", err
	}
	for _, b := range bookings {
		if b.id != pin {
			continue
		}
		switch {
		case held.open[pin]:
			return "", held.err([]string{pin})
		case done[pin], showsNothing(shown), !sameValue(mustJSON(b.facts(sup.Reference)), shown):
			return "", errBookingChanged
		}
		if err := checkPinnedRows(ctx, tx, st, sup, pin, json.RawMessage(payload)); err != nil {
			return "", err
		}
		return pin, nil
	}
	return "", errBookingChanged
}

// showsNothing says whether the details of a question tell the person nothing: missing, null, not readable, or an empty object. A booking
// is never bound, nor asked about, with nothing shown.
func showsNothing(details json.RawMessage) bool {
	var v map[string]any
	return json.Unmarshal(details, &v) != nil || len(v) == 0
}

// booking is a SUCCEEDED step of the superseded capability: the id it returned and the input it was made with.
type booking struct {
	id    string
	input map[string]json.RawMessage
}

// facts are the reference fields of the booking's input, as the person is told them: never the id.
func (b booking) facts(fields []string) map[string]any {
	facts := map[string]any{}
	for _, f := range fields {
		var v any
		if raw, has := b.input[f]; has && json.Unmarshal(raw, &v) == nil {
			facts[f] = v
		}
	}
	return facts
}

// readBookings reads the bookings of the run's lineage and account, one per id, in the order they were made.
func readBookings(ctx context.Context, q querier, st *runState, sup taskplanner.Supersede) ([]booking, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT o.input::text, o.result::text
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2
		  AND o.kind = 'capability' AND o.capability = $3 AND o.state = 'SUCCEEDED'
		ORDER BY o.created_at, o.run_id, o.op_key`, st.lineage(), st.Account, sup.Capability)
	if err != nil {
		return nil, fmt.Errorf("engine: read the bookings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []booking
	seen := map[string]bool{}
	for rows.Next() {
		var input string
		var result sql.NullString
		if err := rows.Scan(&input, &result); err != nil {
			return nil, fmt.Errorf("engine: read the bookings: %w", err)
		}
		id := stringField(json.RawMessage(result.String), sup.Field)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		b := booking{id: id}
		_ = json.Unmarshal([]byte(input), &b.input)
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read the bookings: %w", err)
	}
	return out, nil
}

// supersededBookings reads the steps of the capabilities that supersede capability in the run's lineage and account: done names the ids a
// SUCCEEDED step ended, held the ids a step names whose outcome is open or not known (AUTHORIZED, DISPATCHING, UNKNOWN, FAILED, and
// CANCELLED once it was sent), as releasedKey reads them.
func (e *Engine) supersededBookings(ctx context.Context, q querier, st *runState, capability string) (done map[string]bool, held holds, err error) {
	field := map[string]string{}
	for _, s := range taskplanner.Superseders(e.cfg.Catalog, capability) {
		for _, d := range s.Supersedes {
			if d.Capability == capability {
				field[s.ID] = d.Field
			}
		}
	}
	ids := make([]string, 0, len(field))
	for id := range field {
		ids = append(ids, id)
	}
	rows, err := q.QueryContext(ctx, `
		SELECT o.capability, o.state, o.attempt, o.input::text, COALESCE(o.outcome_code, '')
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2
		  AND o.kind = 'capability' AND o.capability = ANY($3)`, st.lineage(), st.Account, ids)
	if err != nil {
		return nil, holds{}, fmt.Errorf("engine: read the superseding steps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	done, held = map[string]bool{}, newHolds()
	for rows.Next() {
		var capability, state, input, code string
		var attempt int
		if err := rows.Scan(&capability, &state, &attempt, &input, &code); err != nil {
			return nil, holds{}, fmt.Errorf("engine: read the superseding steps: %w", err)
		}
		id := stringField(json.RawMessage(input), field[capability])
		if id == "" {
			continue
		}
		switch steps.OpState(state) {
		case steps.StateSucceeded:
			done[id] = true
		case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown, steps.StateFailed:
			held.add(id, steps.OpState(state), code)
		case steps.StateCancelled:
			if attempt > 0 { // sent, it may have taken effect; never sent, it did nothing
				held.add(id, steps.OpState(state), code)
			}
		default:
			return nil, holds{}, fmt.Errorf("engine: a superseding step is in the state %q, which the resolution does not know", state)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, holds{}, fmt.Errorf("engine: read the superseding steps: %w", err)
	}
	return done, held, nil
}

// matches says whether a booking's input has the values the reference gives for the reference fields. A field the reference does not give
// does not filter; a field the reference gives and the booking lacks does not match.
func matches(fields []string, given, booking map[string]json.RawMessage) bool {
	for _, f := range fields {
		want, has := given[f]
		if !has {
			continue
		}
		got, ok := booking[f]
		if !ok || !sameValue(want, got) {
			return false
		}
	}
	return true
}

func sameValue(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	switch xv := x.(type) {
	case string:
		yv, ok := y.(string)
		return ok && strings.EqualFold(strings.TrimSpace(xv), strings.TrimSpace(yv))
	case float64:
		yv, ok := y.(float64)
		return ok && xv == yv
	}
	return bytes.Equal(mustJSON(x), mustJSON(y))
}

// createBoundOp is createOp for a step that names a booking by reference: in the transaction of the decision, under the supersede lock of
// the lineage, the booking is resolved and the Operation is written with only its id ({"<field>": "<id>"}). A refusal writes nothing.
// A capability that waits for a yes binds the booking pinned when the person was asked (bindPinned), never another one.
func (e *Engine) createBoundOp(ctx context.Context, st *runState, o op, def taskplanner.CapabilityDef, stepKey string) error {
	sup, ok := taskplanner.ResolvingSupersede(def)
	if !ok {
		return fmt.Errorf("engine: %s names no booking by reference", def.ID)
	}
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if err := lockSupersede(ctx, tx, st); err != nil {
			return err
		}
		// A retry of a decision that was taken already (the Operation of this step is written): nothing is bound or checked again, and
		// nothing is refused. The row was checked when it was written, and since then it holds every later step under the key back
		// (releasedKey).
		if written, err := opWritten(ctx, tx, st, o.Key); err != nil || written {
			return err
		}
		var id string
		var err error
		if waitsForYes(st, def, stepKey) {
			id, err = e.bindPinned(ctx, tx, st, sup, stepKey)
		} else {
			id, err = e.resolveBooking(ctx, tx, st, def, o.Input)
			if err == nil {
				// Without a question there is no time between the resolution and the write: every step under the stored keys of the
				// resource that succeeded is part of what the person relies on now, and only a step that is open, or may still take
				// effect, holds it back.
				err = checkUnpinned(ctx, tx, st, sup, id)
			}
		}
		if err != nil {
			return err
		}
		bound, err := json.Marshal(map[string]string{sup.Field: id})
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

// waitsForYes says whether the step binds the booking pinned when the person was asked (bindPinned) rather than resolving it now: the step
// waits for a yes (Approval, or Confirm for a day in doubt), its capability needs one, or the step has a question that is for this very
// step, in whatever state. The last keeps a step whose mark a change of the work dropped from taking the unpinned path while its question
// is open: bindPinned then refuses. A step whose identity changed has no such question and is resolved by reference.
func waitsForYes(st *runState, def taskplanner.CapabilityDef, stepKey string) bool {
	if def.RequiresApproval {
		return true
	}
	if st.Plan == nil {
		return false // a run without a plan has no step and no question of one: it binds by reference
	}
	node := "await:" + stepKey
	if s := stepOf(st.Plan, node); s != nil && (s.Approval || s.Confirm) {
		return true
	}
	a, asked := st.Approvals[node]
	return asked && a.Fingerprint != "" && a.Fingerprint == expectedFingerprint(st, node)
}

// lockSupersede takes the supersede lock of the run's account and lineage for the transaction.
func lockSupersede(ctx context.Context, tx *sql.Tx, st *runState) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "supersede/"+st.Account+"/"+st.lineage()); err != nil {
		return fmt.Errorf("lock the conversation: %w", err)
	}
	return nil
}

// byReference is the definition of a capability that names a booking by reference, if capability is one.
func (e *Engine) byReference(capability string) (taskplanner.CapabilityDef, bool) {
	def, ok := e.cfg.Catalog.Lookup(capability)
	if !ok {
		return taskplanner.CapabilityDef{}, false
	}
	if _, ok := taskplanner.ResolvingSupersede(def); !ok {
		return taskplanner.CapabilityDef{}, false
	}
	return def, true
}

// earlierBookingRefusal goes on with a refusal of a booking reference that the run reported already: the run is not resolved again, so a
// booking that landed since the person was told is not cancelled by it. Only the reasons of a refused reference count; a run that paused
// for another reason and resumed holds old reports that do not stop it.
func (e *Engine) earlierBookingRefusal(ctx context.Context, st *runState) (handled, done bool, err error) {
	for _, why := range []string{stopBookingUnknown, stopBookingAmbiguous, stopBookingChanged, stopHeldByOther} {
		if _, ok := st.Ops[stopReportKey(st, why)]; ok {
			done, err := e.stop(ctx, st, strings.ToLower(why), "the booking reference was refused", why)
			return true, done, err
		}
	}
	return false, false, nil
}

// bookingRefusal stops the run for a refused booking reference; handled is false for any other error. A superseding step of the booking
// whose outcome is not known stops the run as an unknown outcome, the rule of supersede.go.
func (e *Engine) bookingRefusal(ctx context.Context, st *runState, key string, err error) (handled, done bool, _ error) {
	if errors.Is(err, errSupersedeUnknown) {
		done, err := e.stopHeld(ctx, st, key, err, key+" is held back: a step that supersedes the booking has an unknown outcome")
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
		done, err := e.stop(ctx, st, "booking_unknown", key+" names no booking of the conversation", stopBookingUnknown)
		return true, done, err
	}
	if amb, ok := errors.AsType[*bookingsAmbiguous](err); ok {
		done, err := e.stopWith(ctx, st, "booking_ambiguous", fmt.Sprintf("%s names %d bookings", key, len(amb.Bookings)), stopBookingAmbiguous,
			map[string]any{"bookings": amb.Bookings})
		return true, done, err
	}
	return false, false, nil
}

// askAbout opens the approval of a step. For a step that names a booking by reference, a refusal that was reported already goes on, and the
// booking is resolved once, in the transaction that opens the approval (openApproval): a reference that names no booking, or several, is
// refused and no approval is raised.
func (e *Engine) askAbout(ctx context.Context, st *runState, aw behavior.AwaitRequest) (bool, error) {
	step := stepOf(st.Plan, aw.NodeKey)
	if step != nil {
		if _, ok := e.byReference(step.Capability); ok {
			if handled, done, err := e.earlierBookingRefusal(ctx, st); handled {
				return done, err
			}
		}
	}
	if step != nil {
		// A person who said yes in advance to this kind of step, within bounds, is not asked again (allowance.go). Work that a standing
		// goal made is unattended: only an allowance that names that goal covers it, and otherwise it asks.
		if covered, err := e.coverByAllowance(ctx, st, step, aw); covered || err != nil {
			return true, err
		}
	}
	err := e.openApproval(ctx, st, aw)
	if step != nil {
		if handled, done, rerr := e.bookingRefusal(ctx, st, step.Key, err); handled {
			return done, rerr
		}
	}
	return true, err
}

// The steps under the stored key of a resource (design-cancel-with-approval.md, 3.7). A step that makes the resource again with the same
// input in the lineage is sent under the same stored key (idemKeyFor), and the provider answers that key with the resource it made first. A
// step that supersedes the resource, created while such a step is open or after it succeeded, would end what that step relies on. The rule
// reads only the declaration (Supersede.Capability, Supersede.Field) and the stored key, of the run's account and lineage.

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
// person relied on when the decision was taken (the pinned set, or, without a question, every one). A step that is open or of unknown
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

// storedKeys are the distinct stored keys of the SUCCEEDED steps of sup.Capability in the run's account and lineage whose result names id.
func storedKeys(ctx context.Context, q querier, st *runState, sup taskplanner.Supersede, id string) ([]string, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT o.idempotency_key, o.result::text
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2
		  AND o.kind = 'capability' AND o.capability = $3 AND o.state = 'SUCCEEDED'
		ORDER BY o.created_at, o.run_id, o.op_key`, st.lineage(), st.Account, sup.Capability)
	if err != nil {
		return nil, fmt.Errorf("engine: read the stored keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	seen := map[string]bool{}
	for rows.Next() {
		var key string
		var result sql.NullString
		if err := rows.Scan(&key, &result); err != nil {
			return nil, fmt.Errorf("engine: read the stored keys: %w", err)
		}
		if stringField(json.RawMessage(result.String), sup.Field) != id || seen[key] {
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("engine: read the stored keys: %w", err)
	}
	return keys, nil
}

// keyedRows are the steps of the run's account and lineage under the stored key, of any capability and in any state.
func keyedRows(ctx context.Context, q querier, st *runState, key string) ([]keyedRow, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT o.run_id, o.op_key, o.state, o.attempt
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2 AND o.idempotency_key = $3
		ORDER BY o.created_at, o.run_id, o.op_key`, st.lineage(), st.Account, key)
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

// pinRows is the pinned set of a question about the resource id, read in the transaction that opens it, under the supersede lock. A resource
// whose succeeded steps carry more than one stored key is refused rather than one key picked. Every step under the key that has ended
// (SUCCEEDED, FAILED or CANCELLED) goes into the set; a step that is still open or of unknown outcome would make the question futile, so it
// is refused too and nothing is asked.
func pinRows(ctx context.Context, q querier, st *runState, sup taskplanner.Supersede, id string) (pinnedRows, error) {
	keys, err := storedKeys(ctx, q, st, sup, id)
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
	rows, err := keyedRows(ctx, q, st, keys[0])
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

// checkPinnedRows is the check at the yes, in the transaction that would create the superseding step, under the supersede lock and before it
// is written: a step under the pinned key that is open or of unknown outcome holds it back, and so does one that ended outside the pinned
// set (unless it was cancelled before it was ever sent), and a succeeded step that names the resource under another key. A question without its pinned set (an older binary, or a payload that was
// changed) binds nothing.
func checkPinnedRows(ctx context.Context, q querier, st *runState, sup taskplanner.Supersede, id string, payload json.RawMessage) error {
	var stored map[string]json.RawMessage
	if json.Unmarshal(payload, &stored) != nil {
		return errBookingChanged
	}
	var pinned pinnedRows
	if raw, ok := stored[pinnedRowsKey]; !ok || json.Unmarshal(raw, &pinned) != nil || pinned.Key == "" || len(pinned.Rows) == 0 {
		return errBookingChanged
	}
	keys, err := storedKeys(ctx, q, st, sup, id)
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
	rows, err := keyedRows(ctx, q, st, pinned.Key)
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

// checkUnpinned is the rule for a step that binds without a question: the resolution and the write are one transaction, so every step that
// has ended under any stored key of the resource is part of what is known, and only a step that is open or of unknown outcome holds it back.
func checkUnpinned(ctx context.Context, q querier, st *runState, sup taskplanner.Supersede, id string) error {
	keys, err := storedKeys(ctx, q, st, sup, id)
	if err != nil {
		return err
	}
	for _, k := range keys {
		rows, err := keyedRows(ctx, q, st, k)
		if err != nil {
			return err
		}
		for _, r := range rows {
			held, err := holdsUnderKey(r, true)
			if err != nil {
				return err
			}
			if held {
				return errHeldByOther
			}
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
