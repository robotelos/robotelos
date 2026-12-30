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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/goals"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// DefaultApprovalTTL is how long an approval waits for the person's answer before it lapses, where nothing says how long the answer is of
// use (questionLife).
const DefaultApprovalTTL = 30 * time.Minute

// ErrNothingToApprove is returned when the conversation has no approval that is open and has
// not lapsed, or when the one named is not the conversation's.
var ErrNothingToApprove = errors.New("engine: there is nothing to approve")

// Approval is a step of a run that waits for the person's yes.
type Approval struct {
	ID             string
	AccountID      string
	ConversationID string
	RunID          string
	// Payload is what was asked, as the narrator was told: the objective, what would be done and
	// with which values.
	Payload   json.RawMessage
	ExpiresAt time.Time
	// QuestionEventID is the event id of the message that asked this approval, the one the report Operation of the question posts with.
	// It is empty when it cannot be derived for certain: a yes to it can then not be shown to answer a question that was heard.
	QuestionEventID string
}

// EndsSomething says whether the yes would end a thing the person has, such as cancel a booking: the question then carries its facts.
func (a Approval) EndsSomething() bool {
	var data struct {
		Booking bool `json:"booking"`
	}
	return json.Unmarshal(a.Payload, &data) == nil && data.Booking
}

// Descriptions says what the person is asked to say yes or no to, for the interpreter: what would be
// done, in the words of the capability's description, and with which values.
func (a Approval) Descriptions() []string {
	var data struct {
		What    string          `json:"what"`
		Details json.RawMessage `json:"details"`
	}
	if json.Unmarshal(a.Payload, &data) != nil || data.What == "" {
		return []string{"a step that waits for a yes"}
	}
	line := data.What
	if len(data.Details) > 0 && string(data.Details) != "{}" && string(data.Details) != "null" {
		line += " " + string(data.Details)
	}
	return []string{line}
}

// OpenApprovals returns the approvals of the conversation that are open and have not lapsed, oldest first: one for each piece of work that
// waits for a yes. It connects as the application role, bound to the account by row level security.
func OpenApprovals(ctx context.Context, db *sql.DB, account, conversation string) ([]Approval, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("engine: begin the read of the open approvals: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return nil, fmt.Errorf("engine: set account: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT w.wait_id, w.account_id, w.conversation_id, w.run_id, w.payload::text, w.expires_at, w.node_key,
		       (SELECT count(*) FROM robotelos_engine_waits o WHERE o.run_id = w.run_id AND o.kind = 'APPROVAL' AND o.node_key = w.node_key)
		  FROM robotelos_engine_waits w
		 WHERE w.conversation_id = $1 AND w.kind = 'APPROVAL' AND w.status = 'OPEN' AND w.expires_at > now()
		 ORDER BY w.created_at, w.wait_id`, conversation)
	if err != nil {
		return nil, fmt.Errorf("engine: read the open approvals of %s: %w", conversation, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Approval
	for rows.Next() {
		var a Approval
		var payload, node string
		var asked int
		if err := rows.Scan(&a.ID, &a.AccountID, &a.ConversationID, &a.RunID, &payload, &a.ExpiresAt, &node, &asked); err != nil {
			return nil, fmt.Errorf("engine: scan an approval: %w", err)
		}
		a.Payload = withoutPin(payload)
		// The open approval of a node is its newest, named by how many there are (loadApprovals); questionEventID checks the name.
		a.QuestionEventID = questionEventID(a.RunID, a.ID, node, asked-1)
		out = append(out, a)
	}
	return out, rows.Err()
}

// withoutPin is the payload of an approval as what was asked: the booking an approval pins, and the steps pinned with it (pinnedRowsKey),
// are the engine's (bindPinned), as is that a yes is a new request (newRequestKey), not a fact for anyone who reads the question.
func withoutPin(payload string) json.RawMessage {
	var data map[string]json.RawMessage
	if json.Unmarshal([]byte(payload), &data) != nil {
		return json.RawMessage(payload)
	}
	_, pin := data[pinnedBookingKey]
	_, set := data[pinnedRowsKey]
	_, again := data[newRequestKey]
	if !pin && !set && !again {
		return json.RawMessage(payload)
	}
	delete(data, pinnedBookingKey)
	delete(data, pinnedRowsKey)
	delete(data, newRequestKey)
	return mustJSON(data)
}

// OpenApproval returns the approval of the conversation that is open and has not lapsed, or nil. When two goals each wait for a yes, a yes
// that names none approves neither: ErrAmbiguous, and the caller asks the person which (OpenApprovals lists them).
func OpenApproval(ctx context.Context, db *sql.DB, account, conversation string) (*Approval, error) {
	all, err := OpenApprovals(ctx, db, account, conversation)
	switch {
	case err != nil:
		return nil, err
	case len(all) == 0:
		return nil, nil
	case len(all) > 1:
		return nil, ErrAmbiguous
	}
	return &all[0], nil
}

// The two decisions a person gives.
const (
	DecisionApprove = "APPROVE"
	DecisionReject  = "REJECT"
)

// ApprovalDecision is the person's yes or no to the approval of the conversation.
type ApprovalDecision struct {
	AccountID      string
	ConversationID string
	TriggerEventID string // the message that said it; it names the command
	Decision       string // DecisionApprove or DecisionReject
	WaitID         string // the approval that was asked; from OpenApproval
	// By is the principal that said it. Only the principal that started the run is taken (ErrNotYourWork).
	By string
}

// ApprovalReceipt says which command was recorded.
type ApprovalReceipt struct {
	CommandID string
	RunID     string
	// Created is false when the same message had been recorded before.
	Created bool
}

// RequestApproval records the person's yes or no. It does not change the run or the approval: the
// engine, which owns the progress, checks that the approval is still open and still fits the
// step, and decides. The approval must be the conversation's, open and not lapsed: another
// conversation, another account or a closed approval give ErrNothingToApprove. A message that is
// delivered twice names the same command.
func RequestApproval(ctx context.Context, db *sql.DB, d ApprovalDecision) (ApprovalReceipt, error) {
	if d.AccountID == "" || d.ConversationID == "" || d.TriggerEventID == "" || d.WaitID == "" || (d.Decision != DecisionApprove && d.Decision != DecisionReject) {
		return ApprovalReceipt{}, errors.New("engine: an approval decision needs account, conversation, message, approval and a decision of approve or reject")
	}
	sum := sha256.Sum256([]byte("approval\x1f" + d.AccountID + "\x1f" + d.ConversationID + "\x1f" + d.TriggerEventID + "\x1f" + d.Decision))
	id := "cmd_" + hex.EncodeToString(sum[:12])
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ApprovalReceipt{}, fmt.Errorf("engine: begin approval: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, d.AccountID); err != nil {
		return ApprovalReceipt{}, fmt.Errorf("engine: set account: %w", err)
	}
	rec := ApprovalReceipt{CommandID: id}
	err = tx.QueryRowContext(ctx, `SELECT run_id FROM robotelos_engine_commands WHERE command_id = $1`, id).Scan(&rec.RunID)
	switch {
	case err == nil:
		return rec, nil // asked before
	case !errors.Is(err, sql.ErrNoRows):
		return ApprovalReceipt{}, fmt.Errorf("engine: look for the command %s: %w", id, err)
	}
	err = tx.QueryRowContext(ctx, `
		SELECT run_id FROM robotelos_engine_waits
		 WHERE wait_id = $1 AND conversation_id = $2 AND kind = 'APPROVAL' AND status = 'OPEN' AND expires_at > now()`,
		d.WaitID, d.ConversationID).Scan(&rec.RunID)
	if errors.Is(err, sql.ErrNoRows) {
		return ApprovalReceipt{}, ErrNothingToApprove
	}
	if err != nil {
		return ApprovalReceipt{}, fmt.Errorf("engine: find the approval %s: %w", d.WaitID, err)
	}
	if err := requireStarterOf(ctx, tx, rec.RunID, d.By); err != nil {
		return ApprovalReceipt{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject)
		VALUES ($1, $2, $3, $4, $5, $6)`, id, d.AccountID, d.ConversationID, rec.RunID, d.Decision, d.WaitID); err != nil {
		return ApprovalReceipt{}, fmt.Errorf("engine: record the command %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return ApprovalReceipt{}, fmt.Errorf("engine: commit approval: %w", err)
	}
	rec.Created = true
	return rec, nil
}

// ---- the engine's side -----------------------------------------------------------

// approvalRow is an approval of the run as the engine reads it.
type approvalRow struct {
	ID, NodeKey, Status, Resolution, Fingerprint string
	ExpiresAt                                    time.Time
	// Asked is how many approvals the run has had for this node; this row is the newest of them.
	Asked int
	// NewRequest says that a yes to the question is a new request to the provider (donebefore.go).
	NewRequest bool
}

// resolutionPlanChanged is what a question says that was closed because a change of the work took its step away.
const resolutionPlanChanged = "the plan was changed"

// absent reports whether the row no longer speaks for the step, whose fingerprint is now current: the system closed it, either for
// something else than what the step is now, or by a change of the work. The step is then asked again, in a row of its own, so that
// a yes given for this one counts for nothing. A no and a lapse stay final.
func (a approvalRow) absent(current string) bool {
	if a.Status != waitCancelled && a.Status != waitSuperseded {
		return false
	}
	return a.Fingerprint != current || a.Resolution == resolutionPlanChanged
}

// approvalCmd is the person's yes or no that the engine has not decided on yet. About is the approval it answers (column subject).
type approvalCmd struct{ ID, Kind, About string }

// state is the approval's state in the words of the lifecycle: the table keeps a closed approval as
// RESOLVED with what it was resolved to.
func (a approvalRow) state() string {
	if a.Status == waitResolved {
		switch a.Resolution {
		case "APPROVED":
			return taskplanner.ApprovalApproved
		case "REJECTED":
			return taskplanner.ApprovalRejected
		}
		return taskplanner.ApprovalCancelled
	}
	return map[string]string{
		waitOpen: taskplanner.ApprovalOpen, waitExpired: taskplanner.ApprovalExpired,
		waitCancelled: taskplanner.ApprovalCancelled, waitSuperseded: taskplanner.ApprovalSuperseded,
	}[a.Status]
}

func (e *Engine) loadApprovals(ctx context.Context, st *runState) error {
	st.Approvals = map[string]approvalRow{}
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT wait_id, node_key, status, resolution, fingerprint, expires_at, COALESCE(payload::jsonb -> '`+newRequestKey+`' = 'true', false)
		  FROM robotelos_engine_waits WHERE run_id = $1 AND kind = 'APPROVAL' ORDER BY created_at, wait_id`, st.ID)
	if err != nil {
		return fmt.Errorf("engine: load approvals of %s: %w", st.ID, err)
	}
	defer func() { _ = rows.Close() }()
	byID, asked := map[string]approvalRow{}, map[string]int{}
	for rows.Next() {
		var a approvalRow
		if err := rows.Scan(&a.ID, &a.NodeKey, &a.Status, &a.Resolution, &a.Fingerprint, &a.ExpiresAt, &a.NewRequest); err != nil {
			return fmt.Errorf("engine: scan approval: %w", err)
		}
		byID[a.ID] = a
		asked[a.NodeKey]++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// The newest is named by how many there are, not by a clock. Older rows stay as they are: a command for one of them is refused.
	for node, n := range asked {
		a, ok := byID[approvalWaitID(st.ID, node, n-1)]
		if !ok {
			return fmt.Errorf("engine: load approvals of %s: the newest of %s is missing", st.ID, node)
		}
		a.Asked = n
		st.Approvals[node] = a
	}
	cmds, err := e.cfg.DB.QueryContext(ctx, `
		SELECT command_id, kind, subject FROM robotelos_engine_commands
		 WHERE run_id = $1 AND kind IN ('APPROVE', 'REJECT') AND status = 'PENDING' ORDER BY created_at, command_id`, st.ID)
	if err != nil {
		return fmt.Errorf("engine: load approval commands of %s: %w", st.ID, err)
	}
	defer func() { _ = cmds.Close() }()
	for cmds.Next() {
		var c approvalCmd
		if err := cmds.Scan(&c.ID, &c.Kind, &c.About); err != nil {
			return fmt.Errorf("engine: scan approval command: %w", err)
		}
		st.ApprovalCmds = append(st.ApprovalCmds, c)
	}
	return cmds.Err()
}

// approvalWaitID names the n-th approval of a node, counted from 0.
func approvalWaitID(runID, nodeKey string, n int) string {
	name := runID + "/approval/" + nodeKey
	if n > 0 {
		name += "/" + strconv.Itoa(n)
	}
	sum := sha256.Sum256([]byte(name))
	return "wait_" + hex.EncodeToString(sum[:12])
}

// approvalReportKey names the Operation that puts the n-th question of a step, so that each question is sent, and only once.
func approvalReportKey(stepKey string, n int) string {
	if n > 0 {
		return "r/approval/" + stepKey + "/" + strconv.Itoa(n)
	}
	return "r/approval/" + stepKey
}

// questionEventID is the event id of the question that opened waitID, the n-th approval of a node, counted from 0. It is empty when waitID
// is not the id the engine gives that approval, or the node is no step: such a question cannot be shown to have been heard.
func questionEventID(runID, waitID, nodeKey string, n int) string {
	step, ok := strings.CutPrefix(nodeKey, "await:")
	if !ok || step == "" || n < 0 || approvalWaitID(runID, nodeKey, n) != waitID {
		return ""
	}
	return reportEventID(runID, approvalReportKey(step, n))
}

// absentApproval reports whether the run's newest approval of a node no longer speaks for it (approvalRow.absent) and its yes was not
// used. A used yes keeps the row in force whatever the step is now: asking again would send the step a second time.
func absentApproval(st *runState, a approvalRow) bool {
	if !a.absent(expectedFingerprint(st, a.NodeKey)) {
		return false
	}
	o, ok := st.Ops[a.authorizedOpKey()]
	return !ok || o.didNothing()
}

// authorizedOpKey names the one Operation a yes for this row lets be sent: what opKeyFor gave the step when it was asked about, read
// from the fingerprint ("sha256:" and the identity of the step), because a revision may have pinned the step anew since.
func (a approvalRow) authorizedOpKey() string {
	identity := strings.TrimPrefix(a.Fingerprint, "sha256:")
	return "c/" + identity[:min(8, len(identity))] + "/" + strings.TrimPrefix(a.NodeKey, "await:")
}

// expectedFingerprint is what the approval of a node has to be for: this step of this plan.
func expectedFingerprint(st *runState, nodeKey string) string {
	step := stepOf(st.Plan, nodeKey)
	if step == nil {
		return ""
	}
	return approvalFingerprint(st, *step)
}

func stepOf(p *taskplanner.Plan, nodeKey string) *taskplanner.Step {
	key := nodeKey[len("await:"):]
	for i := range p.Steps {
		if p.Steps[i].Key == key {
			return &p.Steps[i]
		}
	}
	return nil
}

// applyApprovalCommand decides what the person's yes or no means for the run, in one decision. An
// approval that is open and fits the step is resolved as they said; one that lapsed, no longer fits
// the step, or was decided already is left as it is and the command is rejected, so that a late
// yes cannot undo a no and a yes for something else sends nothing.
func (e *Engine) applyApprovalCommand(ctx context.Context, st *runState, cmd approvalCmd) error {
	decision := taskplanner.ApprovalApprove
	if cmd.Kind == DecisionReject {
		decision = taskplanner.ApprovalReject
	}
	var row *approvalRow
	for _, a := range st.Approvals {
		if a.ID == cmd.About {
			a := a
			row = &a
		}
	}
	newStatus, resolution, status, outcome := "", "", "REJECTED", "NO_SUCH_APPROVAL"
	switch {
	case row == nil:
	case row.state() == taskplanner.ApprovalOpen && !row.ExpiresAt.After(time.Now()):
		newStatus, outcome = waitExpired, "EXPIRED"
	case row.state() == taskplanner.ApprovalOpen && decision == taskplanner.ApprovalApprove && row.Fingerprint != expectedFingerprint(st, row.NodeKey):
		newStatus, outcome = waitSuperseded, "SUPERSEDED"
	default:
		to, ok := taskplanner.NextApprovalState(row.state(), decision)
		switch {
		case !ok:
			outcome = "ALREADY_DECIDED"
		case row.state() == to:
			status, outcome = "APPLIED", to // the same decision again
		default:
			newStatus, resolution, status, outcome = waitResolved, to, "APPLIED", to
		}
	}
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if newStatus != "" {
			if _, err := tx.ExecContext(ctx, `
				UPDATE robotelos_engine_waits SET status = $2, resolution = $3, updated_at = now() WHERE wait_id = $1 AND status = 'OPEN'`,
				row.ID, newStatus, resolution); err != nil {
				return fmt.Errorf("engine: decide the approval %s: %w", row.ID, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_commands SET status = $2, outcome = $3, updated_at = now() WHERE command_id = $1`,
			cmd.ID, status, outcome); err != nil {
			return fmt.Errorf("engine: apply the command %s: %w", cmd.ID, err)
		}
		return nil
	})
	if err == nil {
		kind := map[string]string{DecisionApprove: "approve", DecisionReject: "reject"}[cmd.Kind]
		result := "rejected"
		if status == "APPLIED" {
			result = "applied"
		}
		e.tel.command(ctx, kind, result)
		event(ctx, "robotelos.command.applied", obs.KeyKind.String(kind), obs.KeyOutcome.String(status))
		if newStatus == waitResolved {
			e.tel.wait(ctx, "approval", "resolved")
		} else if newStatus != "" {
			e.tel.wait(ctx, "approval", map[string]string{waitExpired: "expired", waitSuperseded: "superseded"}[newStatus])
		}
	}
	return err
}

// settleApprovals closes what has run out: an approval that lapsed before anyone answered, and an
// approval that was given for something other than what the step is now. It reports whether it
// changed anything.
func (e *Engine) settleApprovals(ctx context.Context, st *runState) (bool, error) {
	now := time.Now()
	for _, a := range st.Approvals {
		var to, why string
		switch {
		case a.state() == taskplanner.ApprovalOpen && !a.ExpiresAt.After(now):
			to, why = waitExpired, "expired"
		case a.state() == taskplanner.ApprovalApproved && a.Fingerprint != expectedFingerprint(st, a.NodeKey):
			to, why = waitSuperseded, "superseded"
		default:
			continue
		}
		err := e.decide(ctx, st, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_waits SET status = $2, updated_at = now() WHERE wait_id = $1 AND status IN ('OPEN', 'RESOLVED')`, a.ID, to)
			if err != nil {
				return fmt.Errorf("engine: close the approval %s: %w", a.ID, err)
			}
			return nil
		})
		if err == nil {
			e.tel.wait(ctx, "approval", why)
		}
		return true, err
	}
	return false, nil
}

// approvalOutcomes tells the tree what has become of the approvals it waits for.
func approvalOutcomes(st *runState, tree behavior.Tree, out map[string]behavior.Outcome) {
	for key, n := range tree.Nodes {
		if n.Kind != behavior.Await {
			continue
		}
		a, ok := st.Approvals[key]
		if !ok || absentApproval(st, a) {
			continue
		}
		switch a.state() {
		case taskplanner.ApprovalOpen:
			out[key] = behavior.Started
		case taskplanner.ApprovalApproved:
			out[key] = behavior.Succeeded
		case taskplanner.ApprovalRejected:
			// The person said no: nothing was done, and a set of alternatives may go on.
			out[key] = behavior.Refused
		default:
			// Lapsed, cancelled or superseded: no evidence of a no, so the set ends here (issue #46).
			out[key] = behavior.Failed
		}
	}
}

// openApproval asks the person, in the decision that opens the approval: the wait, and the
// question as a report that is an Operation like any other. Nothing of the step is sent. An
// approval that was open in the conversation for another run is superseded: a conversation is asked
// one thing at a time. thing is the id of the thing that the step ends, for a step that ends one (askAbout).
func (e *Engine) openApproval(ctx context.Context, st *runState, aw behavior.AwaitRequest, thing string) error {
	step := stepOf(st.Plan, aw.NodeKey)
	if step == nil {
		return e.pause(ctx, st, "plan_unreadable", "the plan has no step for "+aw.NodeKey)
	}
	what := step.Capability
	if def, ok := e.capDef(step.Capability); ok && def.Description != "" {
		what = def.Description
	}
	input := step.Input
	if len(step.Bindings) > 0 {
		// The person says yes to the values the step will run with: those that earlier steps made and code binds, such as the time a
		// recorded offer names, are shown too, and the yes is for them (approvalFingerprint). A binding that cannot be read is never asked
		// about with the values left out: the run stops as it would when the step is sent.
		bound, err := e.resolveBindings(st, step.Key, step.Input)
		if err != nil {
			return e.pause(ctx, st, "binding_unresolved", err.Error())
		}
		input = bound
	}
	ttl, err := e.questionLife(ctx, st, *step, input, e.cfg.ApprovalTTL, DefaultApprovalTTL)
	if err != nil {
		return err
	}
	var hidden []string
	var details any = map[string]any{}
	_ = json.Unmarshal(e.shownInput(step.Capability, input), &details)
	if m, ok := details.(map[string]any); ok {
		// A value bound from an output that the producer keeps for the system (an id) is not shown either.
		for field, b := range step.Bindings {
			if producer, found := planStep(st.Plan, b.Step); found {
				if def, known := e.capDef(producer.Capability); known && slices.Contains(def.Internal, b.Output) {
					delete(m, field)
					hidden = append(hidden, field)
				}
			}
		}
	}
	objective := e.objectiveOf(ctx, st)
	// Where two times the goal found so far take up the same holder at once, the person is told before they say yes, not only once the goal
	// is reached (ADR 0057 decision 7): an offered time that collides with a busy one is said with the question.
	var found overlapReport
	if e.hasSpans(st.Plan) {
		recorded, err := e.goalFacts(ctx, st.Account, st.GoalID)
		if err != nil {
			return err
		}
		found = e.overlaps(st.Plan, e.withoutInternal(st.Plan, recorded))
	}
	n := st.Approvals[aw.NodeKey].Asked // 0 for the first question
	key := approvalReportKey(step.Key, n)
	id := approvalWaitID(st.ID, aw.NodeKey, n)
	endDef, ending := e.ends(step.Capability)
	concerns := st.Affected
	if ending && (concerns == nil || len(concerns.things)+concerns.private == 0) {
		// The person hears what was made for the thing before they give it up. The question itself names the thing.
		a, err := e.affectedBy(ctx, e.cfg.DB, st, thing)
		if err != nil {
			return err
		}
		a.thing, concerns = nil, &a
		st.Affected = nil // the question names one set of things
	}
	var stands []standingStep
	if st.Request.Redo != nil {
		if stands, err = e.stillStanding(ctx, st); err != nil {
			return err
		}
	}
	var gone *taskplanner.ListedThing
	if c := st.Request.Cancel; c != nil && c.Gone != "" {
		t, ok, err := e.thingByID(ctx, ThingReader{Account: st.Account, Principal: st.Request.Origin.Principal, Agent: st.Request.AgentID}, c.Gone)
		if err != nil {
			return err
		}
		if ok {
			l := listed(t, e.zone())
			l.Values, gone = shortened(l.Values), &l
		}
	}
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		data := map[string]any{"objective": objective, "what": what, "details": details}
		if gone != nil { // the person did not ask for this step: they are told why they are asked
			data["no_longer_takes_place"] = gone
			markForeign(data, "no_longer_takes_place")
		}
		addStanding(data, stands)
		if len(found.list) > 0 {
			data["overlaps"] = found.list
		}
		if found.more > 0 {
			data["overlaps_more"] = found.more
		}
		if st.Request.Follows != "" {
			// A source reported that the effect of an achieved goal was undone, and nobody read whether that is so (effects.go): the
			// person who decides is told where the question comes from.
			data["reported_undone"] = true
		}
		if stays := e.staysBeside(st, *step); len(stays) > 0 {
			// The step would make a second thing beside one that took effect and that nothing ends: the person is told what stays.
			data["stays"] = stays
		}
		earlier, err := e.doneBefore(ctx, tx, st, step.Capability, input, hidden)
		if err != nil {
			return err
		}
		if earlier.mine {
			data[doneBeforeKey] = true
		}
		data = concerns.addTo(data)
		stored := map[string]any{}
		if earlier.any {
			stored[newRequestKey] = true
		}
		if ending {
			// The person is shown what they would lose and never its identifier, which is pinned in the wait, where only the bind after
			// the yes reads it (bindPinned).
			facts, pins, err := e.askable(ctx, tx, st, endDef, thing)
			if err != nil {
				return err
			}
			data["details"], data["booking"] = facts, true
			maps.Copy(stored, pins)
		}
		told := data
		if st.Request.Press != nil || ending || len(step.Bindings) > 0 {
			// The details are those of an item that a source listed, of a booking as it was kept, or values earlier steps made, and not
			// the person's words.
			told = maps.Clone(data)
			markForeign(told, "details")
		}
		in, err := e.reportInput(st, key, st.Request.Text, "approval.requested", told)
		if err != nil {
			return err
		}
		if concerns != nil && concerns.alone {
			stored[DataMadeForAlone] = true
		}
		maps.Copy(stored, told) // with its mark: the question is told from here when it is asked again (goalagent.askAgain)
		payload, err := json.Marshal(stored)
		if err != nil {
			return fmt.Errorf("engine: encode the approval: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'SUPERSEDED', resolution = 'another approval was asked', updated_at = now()
			 WHERE run_id = $1 AND kind = 'APPROVAL' AND status = 'OPEN' AND wait_id <> $2`, st.ID, id); err != nil {
			return fmt.Errorf("engine: supersede the open approval: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, node_key, fingerprint)
			VALUES ($1, $2, $3, $4, 'APPROVAL', $5, $6, 1, now() + $7 * interval '1 second', $8, $9)
			ON CONFLICT (wait_id) DO NOTHING`,
			id, st.Account, st.Conversation, st.ID, st.Request.Text, string(payload), int64(ttl/time.Second)+boolInt64(ttl%time.Second != 0),
			aw.NodeKey, approvalFingerprint(st, *step)); err != nil {
			return fmt.Errorf("engine: open the approval: %w", err)
		}
		return e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
	})
	if err == nil {
		e.tel.wait(ctx, "approval", "opened")
	}
	if err == nil {
		if h := e.cfg.Hooks.AfterIntent; h != nil {
			return h(key)
		}
	}
	return err
}

func boolInt64(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// cancelAfterStop ends a run that stopped because the person said no or did not answer: it is their
// decision, not a fault, so the run is not paused. The goal is given up and what was never sent
// is cancelled; what was done stays done, and the report said so.
func (e *Engine) cancelAfterStop(ctx context.Context, st *runState, reason string) error {
	var g *goals.Goal
	var revision int64
	var evs []goals.Event
	if st.GoalID != "" {
		loaded, err := goals.Load(ctx, e.cfg.DB, st.GoalID)
		if err != nil {
			return err
		}
		abandoned, events, aerr := loaded.Abandon(reason, time.Now().UTC())
		switch {
		case aerr == nil:
			g, revision, evs = &abandoned, loaded.Revision, events
		case errors.Is(aerr, goals.ErrWrongStatus):
			// The goal is finished already: there is nothing to give up.
		default:
			return fmt.Errorf("engine: give up the goal: %w", aerr)
		}
	}
	var offers []Request
	if strings.EqualFold(reason, stopDeclined) { // the person does not want it again; one who did not answer is not asked more
		var err error
		if offers, err = e.wentWith(ctx, st); err != nil {
			return err
		}
	}
	err := e.decide(ctx, st, func(tx *sql.Tx) error {
		if err := e.endCancelled(ctx, tx, st, g, revision, evs); err != nil {
			return err
		}
		return askLater(ctx, tx, offers)
	})
	if err == nil {
		e.runEnded(ctx, st, "cancelled")
	}
	return err
}

func (e *Engine) endCancelled(ctx context.Context, tx *sql.Tx, st *runState, g *goals.Goal, revision int64, evs []goals.Event) error {
	if g != nil {
		if err := goals.Save(ctx, tx, *g, revision, evs); err != nil {
			return fmt.Errorf("engine: save the goal that was given up: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_operations SET state = 'CANCELLED', updated_at = now()
		 WHERE run_id = $1 AND state = 'AUTHORIZED' AND attempt = 0`, st.ID); err != nil {
		return fmt.Errorf("engine: cancel what was never sent: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET status = 'CANCELLED', untold_since = NULL, updated_at = now() WHERE run_id = $1 AND kind IN ('APPROVAL', 'INPUT') AND status = 'OPEN'`, st.ID); err != nil {
		return fmt.Errorf("engine: close the approvals and the questions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET status = 'CANCELLED', wake_at = NULL WHERE run_id = $1`, st.ID); err != nil {
		return fmt.Errorf("engine: end run %s as cancelled: %w", st.ID, err)
	}
	return nil
}

// Questions tells the notifier which messages of the engine asked a question that is no longer open (notify.Questions, ADR 0053): the
// message that asked an approval whose wait is answered, withdrawn or lapsed. A message that asked an approval still open, or that is no
// approval question of this conversation, is not closed. DB is the engine role.
type Questions struct {
	DB *sql.DB
}

// Closed implements notify.Questions.
func (q Questions) Closed(ctx context.Context, account, conversation, eventID string) (bool, error) {
	rows, err := q.DB.QueryContext(ctx, `
		SELECT w.wait_id, w.run_id, w.node_key, w.status = 'OPEN' AND w.expires_at > now(),
		       (SELECT count(*) FROM robotelos_engine_waits o WHERE o.run_id = w.run_id AND o.kind = 'APPROVAL' AND o.node_key = w.node_key)
		  FROM robotelos_engine_waits w
		 WHERE w.account_id = $1 AND w.conversation_id = $2 AND w.kind = 'APPROVAL'`, account, conversation)
	if err != nil {
		return false, fmt.Errorf("engine: read the approvals of %s: %w", conversation, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var wait, run, node string
		var open bool
		var n int
		if err := rows.Scan(&wait, &run, &node, &open, &n); err != nil {
			return false, fmt.Errorf("engine: scan an approval: %w", err)
		}
		// The question of a wait is named by its place among the waits of its node; the place is found by the wait's own id.
		for i := range n {
			if questionEventID(run, wait, node, i) == eventID {
				return !open, nil
			}
		}
	}
	return false, rows.Err()
}

// staysBeside lists what stays when the step is carried out: the steps that took effect before the person changed the plan and made a thing
// of the type that the step makes (taskplanner.Step.Beside), in the words of their capabilities and with the values the person may see.
func (e *Engine) staysBeside(st *runState, step taskplanner.Step) []map[string]any {
	var out []map[string]any
	for _, key := range step.Beside {
		kept, ok := planStep(st.Plan, key)
		if !ok {
			continue
		}
		what := kept.Capability
		if def, known := e.capDef(kept.Capability); known && def.Description != "" {
			what = def.Description
		}
		var details any = map[string]any{}
		_ = json.Unmarshal(e.shownInput(kept.Capability, kept.Input), &details)
		out = append(out, map[string]any{"what": what, "details": details})
	}
	return out
}
