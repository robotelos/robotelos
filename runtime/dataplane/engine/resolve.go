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
	sup, ok := taskplanner.ResolvingSupersede(def)
	if !ok {
		return "", fmt.Errorf("engine: %s names no booking by reference", def.ID)
	}
	var given map[string]json.RawMessage
	if len(reference) > 0 {
		if err := json.Unmarshal(reference, &given); err != nil {
			return "", fmt.Errorf("engine: read the reference of %s: %w", def.ID, err)
		}
	}
	bookings, err := readBookings(ctx, q, st, sup)
	if err != nil {
		return "", err
	}
	done, open, err := e.supersededBookings(ctx, q, st, sup.Capability)
	if err != nil {
		return "", err
	}
	var matched []booking
	for _, b := range bookings {
		if done[b.id] || !matches(sup.Reference, given, b.input) {
			continue
		}
		matched = append(matched, b)
	}
	for _, b := range matched {
		if open[b.id] {
			return "", errSupersedeUnknown
		}
	}
	switch len(matched) {
	case 0:
		return "", errBookingUnknown
	case 1:
		return matched[0].id, nil
	}
	amb := &bookingsAmbiguous{}
	for _, b := range matched {
		facts := map[string]any{}
		for _, f := range sup.Reference {
			var v any
			if raw, has := b.input[f]; has && json.Unmarshal(raw, &v) == nil {
				facts[f] = v
			}
		}
		amb.Bookings = append(amb.Bookings, facts)
	}
	return "", amb
}

// booking is a SUCCEEDED step of the superseded capability: the id it returned and the input it was made with.
type booking struct {
	id    string
	input map[string]json.RawMessage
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
// SUCCEEDED step ended, open the ids a step names whose outcome is open or not known (AUTHORIZED, DISPATCHING, UNKNOWN, FAILED, and
// CANCELLED once it was sent), as releasedKey reads them.
func (e *Engine) supersededBookings(ctx context.Context, q querier, st *runState, capability string) (done, open map[string]bool, err error) {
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
		SELECT o.capability, o.state, o.attempt, o.input::text
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2
		  AND o.kind = 'capability' AND o.capability = ANY($3)`, st.lineage(), st.Account, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("engine: read the superseding steps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	done, open = map[string]bool{}, map[string]bool{}
	for rows.Next() {
		var capability, state, input string
		var attempt int
		if err := rows.Scan(&capability, &state, &attempt, &input); err != nil {
			return nil, nil, fmt.Errorf("engine: read the superseding steps: %w", err)
		}
		id := stringField(json.RawMessage(input), field[capability])
		if id == "" {
			continue
		}
		switch steps.OpState(state) {
		case steps.StateSucceeded:
			done[id] = true
		case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown, steps.StateFailed:
			open[id] = true
		case steps.StateCancelled:
			if attempt > 0 { // sent, it may have taken effect; never sent, it did nothing
				open[id] = true
			}
		default:
			return nil, nil, fmt.Errorf("engine: a superseding step is in the state %q, which the resolution does not know", state)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("engine: read the superseding steps: %w", err)
	}
	return done, open, nil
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
func (e *Engine) createBoundOp(ctx context.Context, st *runState, o op, def taskplanner.CapabilityDef) error {
	sup, ok := taskplanner.ResolvingSupersede(def)
	if !ok {
		return fmt.Errorf("engine: %s names no booking by reference", def.ID)
	}
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "supersede/"+st.Account+"/"+st.lineage()); err != nil {
			return fmt.Errorf("lock the conversation: %w", err)
		}
		id, err := e.resolveBooking(ctx, tx, st, def, o.Input)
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
	for _, why := range []string{stopBookingUnknown, stopBookingAmbiguous} {
		if _, ok := st.Ops[stopReportRoot+strings.ToLower(why)]; ok {
			done, err := e.stop(ctx, st, strings.ToLower(why), "the booking reference was refused", why)
			return true, done, err
		}
	}
	return false, false, nil
}

// bookingRefusal stops the run for a refused booking reference; handled is false for any other error.
func (e *Engine) bookingRefusal(ctx context.Context, st *runState, key string, err error) (handled, done bool, _ error) {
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

// checkBookingBeforeApproval resolves the booking a step names before the person is asked for a yes, as a read: a reference that names no
// booking, or several, is refused and no approval is raised. The bind itself is made when the step is decided (createBoundOp).
func (e *Engine) checkBookingBeforeApproval(ctx context.Context, st *runState, nodeKey string) (handled, done bool, err error) {
	step := stepOf(st.Plan, nodeKey)
	if step == nil {
		return false, false, nil
	}
	def, ok := e.byReference(step.Capability)
	if !ok {
		return false, false, nil
	}
	if handled, done, err := e.earlierBookingRefusal(ctx, st); handled {
		return handled, done, err
	}
	_, rerr := e.resolveBooking(ctx, e.cfg.DB, st, def, step.Input)
	if errors.Is(rerr, errSupersedeUnknown) {
		done, err := e.stopRun(ctx, st, "unknown_outcome", step.Key+" is held back: a step that supersedes the booking has an unknown outcome", stopUncertain)
		return true, done, err
	}
	if handled, done, err := e.bookingRefusal(ctx, st, step.Key, rerr); handled {
		return handled, done, err
	}
	return rerr != nil, false, rerr
}
