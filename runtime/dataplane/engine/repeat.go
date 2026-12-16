// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A repeat (robotelos#56): a planned action that another run of the same lineage and account, started by the same person, already carried out
// with the same capability and the same input. Its step key may differ, so its idempotency key differs, and sending it would do the thing a
// second time. The step is held and the person is asked, in words the narrator writes, whether they want it again: a yes is a new create
// under a key that ends in the id of the question, a no ends the run (the step fails, the stop is DECLINED). An earlier same step whose
// outcome is not settled holds the step back as uncertain, without a question.

// errRepeatUncertain says that the same step of another run of the conversation has an outcome that is not settled: AUTHORIZED,
// DISPATCHING, UNKNOWN, or CANCELLED after it was sent. The step is not sent and nobody is asked.
var errRepeatUncertain = errors.New("engine: the same step of another run of the conversation has an outcome that is not known")

// repeatKey is the key of the wait payload that marks a question as a repeat question and pins what it asks about: the digest of the input
// and the earlier steps that made it. Only createRepeatableOp and the stop after a no read it; OpenApprovals takes it out.
const repeatKey = "repeat_of"

// alreadyDoneKey is the key of the stop report's data that says, by the evidence of the earlier step, that what the person said no to was
// done before (narrator rule 12, DECLINED).
const alreadyDoneKey = "already_done"

type repeatPin struct {
	Digest string   `json:"digest"`
	Rows   []rowRef `json:"rows"`
}

// digestOf is the requested digest of an input.
func digestOf(input json.RawMessage) string {
	sum := sha256.Sum256(input)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// repeatable says whether a step is checked for a repeat: a planned action of a goal_task run in a conversation, whose capability does not
// wait for a yes anyway and whose step has no Approval or Confirm (slice 1 leaves those as they are).
func repeatable(st *runState, def taskplanner.CapabilityDef, stepKey string) bool {
	if st.Plan == nil || st.Conversation == "" || st.Request.Strategy == steps.StrategyReact || def.Kind != taskplanner.KindAction || def.RequiresApproval {
		return false
	}
	s := stepOf(st.Plan, "await:"+stepKey)
	return s != nil && !s.Approval && !s.Confirm
}

// createRepeatableOp is createOp for a planned action. In the decision that would write the Operation, under the supersede lock of the
// lineage, it reads the earlier same steps of the lineage and account: none that succeeded writes the Operation as createOp does; one that
// succeeded and was not released opens the repeat question instead (nothing is written for the step); one that is not settled refuses with
// errRepeatUncertain, and a superseding step that holds the earlier booking with errSupersedeUnknown. A yes to the repeat question, checked
// in the same transaction against its pin, writes the Operation with the question's id at the end of its key.
func (e *Engine) createRepeatableOp(ctx context.Context, st *runState, o op, def taskplanner.CapabilityDef, stepKey string) error {
	if !repeatable(st, def, stepKey) {
		return e.createOp(ctx, st, o)
	}
	node := "await:" + stepKey
	a, has := st.Approvals[node]
	repeatRow := has && a.Repeat && !absentApproval(st, a)
	if repeatRow && a.state() != taskplanner.ApprovalApproved {
		// The question is open, or answered with anything but a yes: the tree holds the step or fails it (repeatOutcomes); nothing to write.
		return nil
	}
	digest := digestOf(o.Input)
	asked := ""
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if err := lockSupersede(ctx, tx, st); err != nil {
			return err
		}
		if written, err := opWritten(ctx, tx, st, o.Key); err != nil || written {
			return err
		}
		if repeatRow && a.Fingerprint == expectedFingerprint(st, node) {
			yes, err := repeatYes(ctx, tx, st, a, digest)
			if err != nil {
				return err
			}
			if yes {
				o.KeySuffix = "/" + a.ID
				return e.insertOp(ctx, tx, st, o)
			}
		}
		earlier, err := e.earlierSame(ctx, tx, st, o.Capability, digest)
		if err != nil {
			return err
		}
		if len(earlier) == 0 {
			return e.insertOp(ctx, tx, st, o)
		}
		n := 0
		if has {
			n = a.Asked
		}
		asked = approvalReportKey(stepKey, n)
		return e.askRepeat(ctx, tx, st, repeatQuestion{
			node: node, key: asked, id: approvalWaitID(st.ID, node, n), objective: e.objectiveOf(ctx, st),
			def: def, input: o.Input, pin: repeatPin{Digest: digest, Rows: earlier},
		})
	})
	if err != nil {
		return err
	}
	key := o.Key
	if asked != "" {
		key = asked
		e.tel.wait(ctx, "approval", "opened")
	}
	if h := e.cfg.Hooks.AfterIntent; h != nil {
		return h(key)
	}
	return nil
}

// earlierSame reads the steps of other runs of the lineage and account, started by the run's starter, with the capability and the requested
// digest. It returns the ones that succeeded and were not released by a done superseding step; it refuses when one is not settled
// (errRepeatUncertain) or when a superseding step holds a booking back (supersedeHeld). A FAILED step, and one cancelled before it was sent,
// did nothing and does not count.
func (e *Engine) earlierSame(ctx context.Context, tx *sql.Tx, st *runState, capability, digest string) ([]rowRef, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT o.run_id, o.op_key, o.state, o.attempt, COALESCE(o.result::text, '')
		FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		WHERE COALESCE(r.lineage_root, r.conversation_id) = $1 AND r.account_id = $2 AND o.account_id = $2
		  AND o.kind = 'capability' AND o.op_key LIKE 'c/%' AND o.capability = $3 AND o.requested_digest = $4 AND o.run_id <> $5
		  AND COALESCE((r.request::jsonb)->'origin'->>'Subject', '') = $6
		ORDER BY o.created_at, o.run_id, o.op_key`, st.lineage(), st.Account, capability, digest, st.ID, st.Request.Origin.Subject)
	if err != nil {
		return nil, fmt.Errorf("engine: read the earlier same steps: %w", err)
	}
	type row struct {
		ref     rowRef
		state   steps.OpState
		attempt int
		result  string
	}
	var found []row
	for rows.Next() {
		var r row
		var state string
		if err := rows.Scan(&r.ref.RunID, &r.ref.OpKey, &state, &r.attempt, &r.result); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("engine: read the earlier same steps: %w", err)
		}
		r.state = steps.OpState(state)
		found = append(found, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("engine: read the earlier same steps: %w", err)
	}
	_ = rows.Close()
	if len(found) == 0 {
		return nil, nil
	}
	fields := e.supersededFields(capability)
	var done map[string]bool
	held := newHolds()
	if len(fields) > 0 {
		if done, held, err = e.supersededBookings(ctx, tx, st, capability); err != nil {
			return nil, err
		}
	}
	var earlier []rowRef
	var holding []string
	uncertain := false
	for _, r := range found {
		switch r.state {
		case steps.StateSucceeded:
			released, hold := false, ""
			for _, f := range fields {
				id := stringField(json.RawMessage(r.result), f)
				switch {
				case id == "":
				case done[id]:
					released = true
				case held.open[id]:
					hold = id
				}
			}
			switch {
			case released:
			case hold != "":
				holding = append(holding, hold)
			default:
				earlier = append(earlier, r.ref)
			}
		case steps.StateAuthorized, steps.StateDispatching, steps.StateUnknown:
			uncertain = true
		case steps.StateCancelled:
			uncertain = uncertain || r.attempt > 0 // sent, it may have taken effect
		case steps.StateFailed:
		default:
			return nil, fmt.Errorf("engine: an earlier same step is in the state %q, which the repeat rule does not know", r.state)
		}
	}
	if len(holding) > 0 {
		return nil, held.err(holding)
	}
	if uncertain {
		return nil, errRepeatUncertain
	}
	return earlier, nil
}

// supersededFields are the output fields of capability that name the resource a superseding capability ends.
func (e *Engine) supersededFields(capability string) []string {
	var out []string
	for _, s := range taskplanner.Superseders(e.cfg.Catalog, capability) {
		for _, d := range s.Supersedes {
			if d.Capability == capability && d.Field != "" {
				out = append(out, d.Field)
			}
		}
	}
	return out
}

type repeatQuestion struct {
	node, key, id, objective string
	def                      taskplanner.CapabilityDef
	input                    json.RawMessage
	pin                      repeatPin
}

// askRepeat opens the repeat question in the transaction of the decision: the wait, with the pin and the fingerprint of the step, and the
// question as a report. Another approval of the run that is open is superseded: a run is asked one thing at a time.
func (e *Engine) askRepeat(ctx context.Context, tx *sql.Tx, st *runState, q repeatQuestion) error {
	ttl := e.cfg.ApprovalTTL
	if ttl <= 0 {
		ttl = DefaultApprovalTTL
	}
	what := q.def.ID
	if q.def.Description != "" {
		what = q.def.Description
	}
	var details any = map[string]any{}
	_ = json.Unmarshal(q.input, &details)
	data := map[string]any{"objective": q.objective, "what": what, "details": details, "repeat": true}
	in, err := e.reportInput(st, q.key, st.Request.Text, "approval.requested", data)
	if err != nil {
		return err
	}
	stored := map[string]any{repeatKey: q.pin}
	maps.Copy(stored, data)
	payload, err := json.Marshal(stored)
	if err != nil {
		return fmt.Errorf("engine: encode the repeat question: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET status = 'SUPERSEDED', resolution = 'another approval was asked', updated_at = now()
		 WHERE run_id = $1 AND kind = 'APPROVAL' AND status = 'OPEN' AND wait_id <> $2`, st.ID, q.id); err != nil {
		return fmt.Errorf("engine: supersede the open approval: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key, fingerprint)
		VALUES ($1, $2, $3, $4, 'APPROVAL', $5, $6, 1, now() + $7 * interval '1 second', $8, $9)
		ON CONFLICT (wait_id) DO NOTHING`,
		q.id, st.Account, st.Conversation, st.ID, st.Request.Text, string(payload), int64(ttl/time.Second)+boolInt64(ttl%time.Second != 0),
		q.node, expectedFingerprint(st, q.node)); err != nil {
		return fmt.Errorf("engine: open the repeat question: %w", err)
	}
	return e.insertOp(ctx, tx, st, op{Key: q.key, Kind: "capability", Capability: ReportCapability, Input: in})
}

// readRepeatPin reads the pin of a repeat question of the run, in the state given; ok is false when the row or its pin is missing.
func readRepeatPin(ctx context.Context, q querier, st *runState, a approvalRow, where string) (repeatPin, bool, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT payload::text FROM robotelos_engine_waits
		 WHERE wait_id = $1 AND run_id = $2 AND account_id = $3 AND kind = 'APPROVAL' AND fingerprint = $4 AND `+where,
		a.ID, st.ID, st.Account, a.Fingerprint)
	if err != nil {
		return repeatPin{}, false, fmt.Errorf("engine: read the repeat question %s: %w", a.ID, err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return repeatPin{}, false, rows.Err()
	}
	var payload string
	if err := rows.Scan(&payload); err != nil {
		return repeatPin{}, false, fmt.Errorf("engine: read the repeat question %s: %w", a.ID, err)
	}
	var stored map[string]json.RawMessage
	var pin repeatPin
	if json.Unmarshal([]byte(payload), &stored) != nil || json.Unmarshal(stored[repeatKey], &pin) != nil || pin.Digest == "" || len(pin.Rows) == 0 {
		return repeatPin{}, false, nil
	}
	return pin, true, nil
}

// repeatYes says whether the person's yes to the repeat question is a yes to this step now: the row is resolved APPROVED for the step's
// fingerprint and carries the repeat pin, and the pin is for the input the step would send. An ordinary yes of the node never is.
func repeatYes(ctx context.Context, tx *sql.Tx, st *runState, a approvalRow, digest string) (bool, error) {
	pin, ok, err := readRepeatPin(ctx, tx, st, a, `status = 'RESOLVED' AND resolution = 'APPROVED'`)
	if err != nil || !ok {
		return false, err
	}
	return pin.Digest == digest, nil
}

// repeatOutcomes tells the tree what has become of the repeat questions of its capability steps that have no Operation: an open question
// holds the step (Started), a yes lets it be decided again (no outcome), and anything else fails it. A no is Failed, not Refused: the
// earlier step did it, so a set of alternatives does not go on to its next branch.
func repeatOutcomes(st *runState, tree behavior.Tree, out map[string]behavior.Outcome) {
	for nodeKey, n := range tree.Nodes {
		if n.Kind != behavior.Capability {
			continue
		}
		if _, ok := out[nodeKey]; ok {
			continue
		}
		a, ok := st.Approvals["await:"+n.Step.Key]
		if !ok || !a.Repeat || absentApproval(st, a) {
			continue
		}
		switch a.state() {
		case taskplanner.ApprovalOpen:
			out[nodeKey] = behavior.Started
		case taskplanner.ApprovalApproved:
		default:
			out[nodeKey] = behavior.Failed
		}
	}
}

// repeatDeclined says whether the run failed on a no to a repeat question whose earlier step is still, by the ledger, done: SUCCEEDED in the
// run's lineage and account and not released by a done superseding step. Only then is the person told that it was done already.
func (e *Engine) repeatDeclined(ctx context.Context, st *runState) (bool, error) {
	for _, a := range st.Approvals {
		if !a.Repeat || a.state() != taskplanner.ApprovalRejected || absentApproval(st, a) {
			continue
		}
		pin, ok, err := readRepeatPin(ctx, e.cfg.DB, st, a, `status = 'RESOLVED' AND resolution = 'REJECTED'`)
		if err != nil || !ok {
			return false, err
		}
		for _, r := range pin.Rows {
			var capability, result string
			err := e.cfg.DB.QueryRowContext(ctx, `
				SELECT o.capability, COALESCE(o.result::text, '')
				FROM robotelos_engine_operations o JOIN robotelos_engine_runs r ON r.run_id = o.run_id
				WHERE o.run_id = $1 AND o.op_key = $2 AND COALESCE(r.lineage_root, r.conversation_id) = $3 AND r.account_id = $4 AND o.account_id = $4
				  AND o.state = 'SUCCEEDED' AND o.requested_digest = $5`, r.RunID, r.OpKey, st.lineage(), st.Account, pin.Digest).Scan(&capability, &result)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return false, fmt.Errorf("engine: read the earlier step %s/%s: %w", r.RunID, r.OpKey, err)
			}
			fields := e.supersededFields(capability)
			released := false
			if len(fields) > 0 {
				done, _, err := e.supersededBookings(ctx, e.cfg.DB, st, capability)
				if err != nil {
					return false, err
				}
				for _, f := range fields {
					if id := stringField(json.RawMessage(result), f); id != "" && done[id] {
						released = true
					}
				}
			}
			if !released {
				return true, nil
			}
		}
	}
	return false, nil
}
