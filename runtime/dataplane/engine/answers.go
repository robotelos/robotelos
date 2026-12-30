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
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/inputschema"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// The person's answer to an input obligation (docs/architecture/robotelos-agent/DESIGN-TASK-CONTRACT.md, step D). The application
// records it as a command and checks it as far as it can; the engine, which owns the progress, checks it again, fills the step in a
// new plan revision, and resolves the obligation, in one decision.

// ErrNothingToAnswer is returned when the obligation named does not exist in the conversation, or its run is not RUNNING.
var ErrNothingToAnswer = errors.New("engine: there is no such question to answer")

// ObligationAnswerRequest is the person's answer, as the application hands it over. TriggerEventID is the message that said it
// and names the command, so a message delivered twice is one answer.
type ObligationAnswerRequest struct {
	AccountID, ConversationID, TriggerEventID string
	ObligationID                              string
	Version                                   int
	By                                        string // the principal that answered
	Values                                    map[string]json.RawMessage
	// Changes are values of other steps that have not started, named "step.field", that the person gave in the same breath as the answer.
	// They are applied with the answer, in one decision, or not at all.
	Changes map[string]json.RawMessage
	// Words are the text of the message, written into the command: a time of day in the values that they do not show needs the person's
	// yes before the step is sent. Empty judges no time, as an older gateway that does not send them is judged.
	Words string
	// Now is the clock of the answer; nil selects time.Now. The instant is written into the command: a day the person gave in words such as
	// "tomorrow" is counted from it, whenever the command is applied.
	Now func() time.Time
}

// ObligationAnswerReceipt says which command was recorded.
type ObligationAnswerReceipt struct {
	CommandID, RunID string
	// Created is false when the same message had been recorded before.
	Created bool
	// WillRefuse says that the engine will refuse the values and ask again, so that the caller does not tell the person they were taken. The
	// command is recorded all the same: the engine decides.
	WillRefuse bool
}

// OpenObligations lists the obligations of the conversation's steps that are open and have not lapsed, of runs that are RUNNING: the
// engine claims no other run, so an answer to the question of a paused run would never be applied. It connects as the application role,
// bound to the account by row level security.
func OpenObligations(ctx context.Context, db *sql.DB, account, conversation string) ([]Obligation, error) {
	return OpenObligationsOf(ctx, db, account, conversation, Owner{})
}

// OpenObligationsOf is OpenObligations, with each question's run numbered as openWorkItems numbers the work of the conversation and of
// the owner (ADR 0065), so that a ref names the same run in the questions and in the work of one turn. The questions stay those of the
// conversation.
func OpenObligationsOf(ctx context.Context, db *sql.DB, account, conversation string, owner Owner) ([]Obligation, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("engine: begin the read of the open obligations: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return nil, fmt.Errorf("engine: set account: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT w.wait_id, w.task_key, w.version, w.payload::text, array_to_string(w.responders, ','), w.expires_at, w.status, w.untold_since, w.untold_trigger
		  FROM robotelos_engine_waits w
		  JOIN robotelos_engine_runs r ON r.run_id = w.run_id AND r.status = 'RUNNING'
		 WHERE w.conversation_id = $1 AND w.kind = 'INPUT' AND w.task_key <> '' AND w.status = 'OPEN' AND w.expires_at > now()
		 ORDER BY w.created_at, w.wait_id`, conversation)
	if err != nil {
		return nil, fmt.Errorf("engine: read the open obligations of %s: %w", conversation, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Obligation
	for rows.Next() {
		// Whether the question was told is read from its columns (untold.go), never from its payload.
		var since sql.NullTime
		var trigger sql.NullString
		o, err := scanObligation(rows, &since, &trigger)
		if err != nil {
			return nil, err
		}
		o.untoldColumns(since, trigger)
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("engine: close the read of the open obligations: %w", err)
	}
	if err := labelObligations(ctx, tx, scope{account, conversation, owner}, out); err != nil {
		return nil, err
	}
	return out, nil
}

// labelObligations says which run asked each question, and the ref of that run.
func labelObligations(ctx context.Context, tx *sql.Tx, s scope, obligations []Obligation) error {
	if len(obligations) == 0 {
		return nil
	}
	in, args := s.runs("r", 1)
	rows, err := tx.QueryContext(ctx, `
		SELECT w.wait_id, w.run_id, n.rank
		  FROM robotelos_engine_waits w
		  JOIN (SELECT run_id, row_number() OVER (ORDER BY created_at, run_id) AS rank FROM robotelos_engine_runs r WHERE `+in+`) n USING (run_id)
		 WHERE w.conversation_id = $1 AND w.kind = 'INPUT' AND w.task_key <> '' AND w.status = 'OPEN'`, args...)
	if err != nil {
		return fmt.Errorf("engine: read the runs of the open obligations of %s: %w", s.conversation, err)
	}
	defer func() { _ = rows.Close() }()
	byWait := map[string][2]string{}
	for rows.Next() {
		var wait, run string
		var rank int
		if err := rows.Scan(&wait, &run, &rank); err != nil {
			return fmt.Errorf("engine: scan the run of an obligation: %w", err)
		}
		byWait[wait] = [2]string{run, "g" + strconv.Itoa(rank)}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range obligations {
		if v, ok := byWait[obligations[i].ID]; ok {
			obligations[i].RunID, obligations[i].Ref = v[0], v[1]
		}
	}
	return nil
}

// scanObligation reads the columns every read of a question selects first; extra takes the columns a caller selects after them.
func scanObligation(rows interface{ Scan(...any) error }, extra ...any) (Obligation, error) {
	var o Obligation
	var payload, responders, status string
	if err := rows.Scan(append([]any{&o.ID, &o.Task, &o.Version, &payload, &responders, &o.ExpiresAt, &status}, extra...)...); err != nil {
		return Obligation{}, fmt.Errorf("engine: scan an obligation: %w", err)
	}
	o.Kind = ObligationInformation
	o.Resolved = status != waitOpen
	if responders != "" {
		o.Responders = strings.Split(responders, ",")
	}
	if err := o.readPayload(payload); err != nil {
		return Obligation{}, err
	}
	return o, nil
}

// readPayload takes what the question keeps (openTaskInputs).
func (o *Obligation) readPayload(payload string) error {
	var p struct {
		Ask    []taskplanner.Ask `json:"ask"`
		Zone   string            `json:"zone"`
		Days   map[string]string `json:"days"`
		Schema map[string]any    `json:"schema"`
		// OtherDays is absent in a question opened before it was kept: no day is known for a change then.
		OtherDays map[string]string    `json:"otherDays"`
		Given     map[string]keptValue `json:"given"`
		// Parts are the halves of a date-and-time field kept before the field was complete (dayparts.go). Such a field is still asked.
		Parts map[string]partValue `json:"parts"`
		// Superseded are the messages whose kept values were corrected (replace.go).
		Superseded []string `json:"superseded"`
		handedOver
	}
	if err := json.Unmarshal([]byte(payload), &p); err != nil {
		return fmt.Errorf("engine: the asks of %s cannot be read: %w", o.ID, err)
	}
	o.Asks, o.Zone, o.Days, o.Schema, o.OtherDays = p.Ask, p.Zone, p.Days, p.Schema, p.OtherDays
	o.handedOver = p.handedOver
	// The stored asks stay whole (partial.go): what is still open is computed here.
	o.asked, o.kept, o.parts, o.superseded = p.Ask, p.Given, p.Parts, p.Superseded
	if len(p.Given) > 0 {
		o.Asks = slices.DeleteFunc(slices.Clone(p.Ask), func(a taskplanner.Ask) bool {
			_, given := p.Given[a.Field]
			return given
		})
	}
	return nil
}

// answerBody is the payload of an ANSWER command.
type answerBody struct {
	ObligationID string                     `json:"obligation_id"`
	Version      int                        `json:"version"`
	Responder    string                     `json:"responder"`
	Values       map[string]json.RawMessage `json:"values"`
	Changes      map[string]json.RawMessage `json:"changes"`
	// At is the instant of the answer: a day said in words is counted from it. It is zero in a command recorded before it was kept.
	At time.Time `json:"at"`
	// Words are the text of the message, against which a time of day is judged. They are absent in a command recorded before they were
	// kept, or by an older gateway: no time is judged then.
	Words string `json:"words,omitempty"`
}

// findObligation reads the question of a step, and the run that asked it.
func findObligation(ctx context.Context, tx *sql.Tx, conversation, id string) (o Obligation, runID string, err error) {
	row := tx.QueryRowContext(ctx, `
		SELECT wait_id, task_key, version, payload::text, array_to_string(responders, ','), expires_at, status, run_id
		  FROM robotelos_engine_waits
		 WHERE wait_id = $1 AND conversation_id = $2 AND kind = 'INPUT' AND task_key <> ''`, id, conversation)
	var payload, responders, status string
	if err := row.Scan(&o.ID, &o.Task, &o.Version, &payload, &responders, &o.ExpiresAt, &status, &runID); errors.Is(err, sql.ErrNoRows) {
		return Obligation{}, "", ErrNothingToAnswer
	} else if err != nil {
		return Obligation{}, "", fmt.Errorf("engine: find the obligation %s: %w", id, err)
	}
	o.Kind, o.Resolved = ObligationInformation, status != waitOpen
	if responders != "" {
		o.Responders = strings.Split(responders, ",")
	}
	if err := o.readPayload(payload); err != nil {
		return Obligation{}, "", err
	}
	return o, runID, nil
}

// answerableRun returns ErrNothingToAnswer when the run is not RUNNING: the engine claims no other run, so an answer to its question would
// never be applied. It is a plain read; the application role may not lock a run.
func answerableRun(ctx context.Context, tx *sql.Tx, runID string) error {
	var status RunStatus
	err := tx.QueryRowContext(ctx, `SELECT status FROM robotelos_engine_runs WHERE run_id = $1`, runID).Scan(&status)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNothingToAnswer
	case err != nil:
		return fmt.Errorf("engine: read the status of the run %s: %w", runID, err)
	case status != runRunning:
		return ErrNothingToAnswer
	}
	return nil
}

// redelivered is what is said of a message whose command exists already.
func redelivered(ctx context.Context, tx *sql.Tx, conversation, id string) (rec ObligationAnswerReceipt, found bool, err error) {
	rec.CommandID = id
	var status, outcome, payload string
	err = tx.QueryRowContext(ctx, `
		SELECT run_id, status, coalesce(outcome, ''), payload::text FROM robotelos_engine_commands WHERE command_id = $1`, id).
		Scan(&rec.RunID, &status, &outcome, &payload)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return rec, false, nil
	case err != nil:
		return rec, false, fmt.Errorf("engine: look for the command %s: %w", id, err)
	}
	switch status {
	case "REJECTED":
		rec.WillRefuse = outcome == "ANSWER_INVALID"
	case "PENDING":
		var body answerBody
		if err := json.Unmarshal([]byte(payload), &body); err != nil {
			return rec, false, fmt.Errorf("engine: the command %s cannot be read: %w", id, err)
		}
		o, _, err := findObligation(ctx, tx, conversation, body.ObligationID)
		if err != nil {
			return rec, false, err
		}
		if rec.WillRefuse, err = willRefuse(ctx, tx, rec.RunID, o, ObligationAnswer{Values: body.Values}, body.At); err != nil {
			return rec, false, err
		}
	}
	return rec, true, nil
}

// AnswerObligation records the person's answer. It does not change the run: the engine decides. The obligation must be the
// conversation's; the version, the expiry, the responder and the values are checked here too (Obligation.Accept), so that the
// caller learns at once why an answer cannot be taken. What only the engine knows, the capability's input contract, is checked
// by the engine. A message that is delivered twice names the same command.
func AnswerObligation(ctx context.Context, db *sql.DB, r ObligationAnswerRequest) (ObligationAnswerReceipt, error) {
	if r.AccountID == "" || r.ConversationID == "" || r.TriggerEventID == "" || r.ObligationID == "" || r.By == "" {
		return ObligationAnswerReceipt{}, errors.New("engine: an answer needs account, conversation, message, obligation and the person who answers")
	}
	sum := sha256.Sum256([]byte("answer\x1f" + r.AccountID + "\x1f" + r.ConversationID + "\x1f" + r.TriggerEventID + "\x1f" + r.ObligationID))
	id := "cmd_" + hex.EncodeToString(sum[:12])
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ObligationAnswerReceipt{}, fmt.Errorf("engine: begin the answer: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, r.AccountID); err != nil {
		return ObligationAnswerReceipt{}, fmt.Errorf("engine: set account: %w", err)
	}
	if before, found, err := redelivered(ctx, tx, r.ConversationID, id); err != nil || found {
		return before, err // recorded before
	}
	rec := ObligationAnswerReceipt{CommandID: id}
	o, runID, err := findObligation(ctx, tx, r.ConversationID, r.ObligationID)
	if err != nil {
		return ObligationAnswerReceipt{}, err
	}
	rec.RunID = runID
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	at := now().UTC()
	answer := ObligationAnswer{CommandID: id, ObligationID: r.ObligationID, Version: r.Version, Responder: r.By, Values: r.Values, Words: r.Words}
	if err := o.Accept(answer, time.Now()); err != nil {
		return ObligationAnswerReceipt{}, err
	}
	// After Accept, so that a question that was closed or lapsed is still refused as such.
	if err := answerableRun(ctx, tx, runID); err != nil {
		return ObligationAnswerReceipt{}, err
	}
	for name := range r.Changes {
		if step, field, ok := strings.Cut(name, "."); !ok || step == "" || field == "" || strings.Contains(field, ".") {
			return ObligationAnswerReceipt{}, fmt.Errorf("%w: %q is not a step and a field", ErrChangeRefused, name)
		}
	}
	if rec.WillRefuse, err = willRefuse(ctx, tx, rec.RunID, o, answer, at); err != nil {
		return ObligationAnswerReceipt{}, err
	}
	body, err := json.Marshal(answerBody{ObligationID: r.ObligationID, Version: r.Version, Responder: r.By, Values: r.Values, Changes: r.Changes, At: at, Words: r.Words})
	if err != nil {
		return ObligationAnswerReceipt{}, fmt.Errorf("engine: encode the answer: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_commands (command_id, account_id, conversation_id, run_id, kind, subject, payload)
		VALUES ($1, $2, $3, $4, 'ANSWER', $5, $6)`, id, r.AccountID, r.ConversationID, rec.RunID, r.ObligationID, string(body)); err != nil {
		return ObligationAnswerReceipt{}, fmt.Errorf("engine: record the command %s: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return ObligationAnswerReceipt{}, fmt.Errorf("engine: commit the answer: %w", err)
	}
	rec.Created = true
	return rec, nil
}

// ---- the engine's side -----------------------------------------------------------

// answerCmd is a person's answer that the engine has not decided on yet. About is the question it answers (column subject).
type answerCmd struct {
	ID, About string
	Payload   []byte
}

func (e *Engine) loadAnswerCommands(ctx context.Context, st *runState) error {
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT command_id, subject, payload::text FROM robotelos_engine_commands
		 WHERE run_id = $1 AND kind = 'ANSWER' AND status = 'PENDING' ORDER BY created_at, command_id`, st.ID)
	if err != nil {
		return fmt.Errorf("engine: load answers of %s: %w", st.ID, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var c answerCmd
		var payload string
		if err := rows.Scan(&c.ID, &c.About, &payload); err != nil {
			return fmt.Errorf("engine: scan an answer: %w", err)
		}
		c.Payload = []byte(payload)
		st.AnswerCmds = append(st.AnswerCmds, c)
	}
	return rows.Err()
}

// answerOutcome names, in a closed set, why an answer was not taken.
func answerOutcome(err error) string {
	switch {
	case errors.Is(err, ErrObligationStale):
		return "ANSWER_STALE"
	case errors.Is(err, ErrObligationClosed):
		return "ANSWER_CLOSED"
	case errors.Is(err, ErrObligationExpired):
		return "ANSWER_EXPIRED"
	case errors.Is(err, ErrWrongResponder):
		return "ANSWER_NOT_ALLOWED"
	case errors.Is(err, ErrAnswerIncomplete):
		return "ANSWER_INCOMPLETE"
	case errors.Is(err, ErrAnswerInvalid):
		return "ANSWER_INVALID"
	case errors.Is(err, ErrChangeRefused):
		return "ANSWER_CHANGE_REFUSED"
	}
	return "ANSWER_REFUSED"
}

// applyAnswerCommand decides what the person's answer means for the run, in one decision. An answer that is for the obligation in
// its current version, from a responder who may answer, and whose values fit the capability's contract fills the step: the plan gets
// a revision with the filled input, the obligation is resolved, and the step can be sent. Any other answer changes nothing but
// the command, which records why.
func (e *Engine) applyAnswerCommand(ctx context.Context, st *runState, cmd answerCmd) error {
	var body answerBody
	var asked *Obligation   // the question, once it is known, so that a refusal can ask it again
	var faults []FieldFault // the values that were refused, so that the person is told why
	refuse := func(outcome string) error {
		err := e.decide(ctx, st, func(tx *sql.Tx) error {
			if err := e.finishCommand(ctx, tx, cmd.ID, "REJECTED", outcome); err != nil {
				return err
			}
			again := asked
			if asked != nil && mendable(outcome) && (len(asked.kept) > 0 || len(asked.parts) > 0) {
				restored, err := restoreKept(ctx, tx, *asked, refusedFields(faults), body.Values)
				if err != nil {
					return err
				}
				again = &restored
			}
			report := false
			if outcome == "ANSWER_STALE" {
				// The question moved on under the answer. If it is still open, the person is asked what is open now.
				fresh, err := e.openQuestion(ctx, tx, st, cmd.About)
				if err != nil {
					return err
				}
				again, report = fresh, fresh != nil
			}
			return e.askAgain(ctx, tx, st, cmd.ID, outcome, report, again, faults)
		})
		if err == nil {
			e.tel.command(ctx, "answer", "rejected")
			event(ctx, "robotelos.command.applied", obs.KeyKind.String("answer"), obs.KeyOutcome.String("REJECTED"))
		}
		return err
	}
	if err := json.Unmarshal(cmd.Payload, &body); err != nil {
		return refuse("ANSWER_REFUSED")
	}
	row := e.cfg.DB.QueryRowContext(ctx, `
		SELECT wait_id, task_key, version, payload::text, array_to_string(responders, ','), expires_at, status
		  FROM robotelos_engine_waits WHERE wait_id = $1 AND run_id = $2 AND kind = 'INPUT' AND task_key <> ''`, cmd.About, st.ID)
	o, err := scanObligation(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return refuse("ANSWER_REFUSED")
		}
		return err
	}
	asked = &o
	answer := ObligationAnswer{CommandID: cmd.ID, ObligationID: body.ObligationID, Version: body.Version, Responder: body.Responder, Values: body.Values, Words: body.Words}
	if err := o.Accept(answer, time.Now()); err != nil {
		return refuse(answerOutcome(err))
	}
	if st.Plan == nil {
		return refuse("ANSWER_REFUSED")
	}
	var step *taskplanner.Step
	for i := range st.Plan.Steps {
		if st.Plan.Steps[i].Key == o.Task {
			step = &st.Plan.Steps[i]
		}
	}
	if step == nil {
		return refuse("ANSWER_REFUSED")
	}
	def, ok := e.cfg.Catalog.Lookup(step.Capability)
	if !ok {
		return refuse("ANSWER_REFUSED")
	}
	if o.Zone == "" {
		// A question opened before the zone was kept with it: the zone of the planning that made the plan.
		var first planCall
		if calls := planningCalls(st); len(calls) > 0 && json.Unmarshal(calls[0].Input, &first) == nil {
			o.Zone = first.Input.Zone
		}
	}
	filled, doubt, err := o.take(answer, withoutBound(def, step.Bindings), step.Input, body.At)
	if err != nil {
		if invalid, ok := errors.AsType[*InputError](err); ok {
			faults = invalid.Faults
		}
		return refuse(answerOutcome(err))
	}
	revised, err := e.withAnswer(st, o.Task, filled, body.Changes)
	if err != nil {
		return refuse(answerOutcome(err))
	}
	// A day in doubt, or a time the person's words did not show, is asked back before the step is sent: the revision says so, and the step
	// then waits for a yes as a step of a capability that needs approval does. Such a step has that question already, and is asked once.
	if doubt && !step.Approval {
		if revised, err = revised.WithStepConfirm(o.Task); err != nil {
			return fmt.Errorf("engine: mark the step for confirmation: %w", err)
		}
	}
	// The same holds for a date that was changed beside the answer, step by step.
	for _, key := range e.changedDaysInDoubt(o, revised, body.Changes) {
		if revised, err = revised.WithStepConfirm(key); err != nil {
			return fmt.Errorf("engine: mark the changed step for confirmation: %w", err)
		}
	}
	planJSON, err := json.Marshal(revised)
	if err != nil {
		return fmt.Errorf("engine: encode the filled plan: %w", err)
	}
	lost := "" // why the question could not be resolved any more
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'RESOLVED', resolution = 'ANSWERED', untold_since = NULL, updated_at = now()
			 WHERE wait_id = $1 AND status = 'OPEN' AND version = $2`, o.ID, o.Version) // an answered question needs no telling (untold.go)
		if err != nil {
			return fmt.Errorf("engine: resolve the obligation %s: %w", o.ID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("engine: resolve the obligation %s: %w", o.ID, err)
		}
		if n == 0 {
			// Either it was closed, or it is still open and asks something else by now.
			var status string
			if err := tx.QueryRowContext(ctx, `SELECT status FROM robotelos_engine_waits WHERE wait_id = $1`, o.ID).Scan(&status); err != nil {
				return fmt.Errorf("engine: read the obligation %s: %w", o.ID, err)
			}
			lost = "ANSWER_CLOSED"
			if status == waitOpen {
				lost = "ANSWER_STALE"
				fresh, err := e.openQuestion(ctx, tx, st, o.ID)
				if err != nil {
					return err
				}
				if err := e.askAgain(ctx, tx, st, cmd.ID, lost, fresh != nil, fresh, nil); err != nil {
					return err
				}
			}
			return e.finishCommand(ctx, tx, cmd.ID, "REJECTED", lost)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_engine_plan_revisions (run_id, revision, account_id, plan, reason) VALUES ($1, $2, $3, $4, 'answer')`,
			st.ID, st.PlanRevision+1, st.Account, string(planJSON)); err != nil {
			return fmt.Errorf("engine: record the filled plan: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_runs SET plan = $2, plan_revision = $3, wake_at = now() WHERE run_id = $1`,
			st.ID, string(planJSON), st.PlanRevision+1); err != nil {
			return fmt.Errorf("engine: follow the filled plan: %w", err)
		}
		return e.finishCommand(ctx, tx, cmd.ID, "APPLIED", "ANSWERED")
	})
	if err == nil && lost != "" {
		e.tel.command(ctx, "answer", "rejected")
		event(ctx, "robotelos.command.applied", obs.KeyKind.String("answer"), obs.KeyOutcome.String("REJECTED"))
		return nil
	}
	if err == nil {
		e.tel.command(ctx, "answer", "applied")
		e.tel.wait(ctx, "input", "resolved")
		event(ctx, "robotelos.command.applied", obs.KeyKind.String("answer"), obs.KeyOutcome.String("APPLIED"))
	}
	return err
}

// finishCommand records how a command ended.
func (e *Engine) finishCommand(ctx context.Context, tx *sql.Tx, id, status, outcome string) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_commands SET status = $2, outcome = $3, updated_at = now() WHERE command_id = $1`, id, status, outcome); err != nil {
		return fmt.Errorf("engine: finish the command %s: %w", id, err)
	}
	return nil
}

// withAnswer is the plan with the answered step filled and the changes made, or why it cannot be: the whole answer is taken or none of it.
// A change names a step and a field ("taxi.time"). The step must exist and must not have started (no operation of it exists), must not
// wait for values of its own (its answer is another one), and the field must be one of its input; the input that results must pass the
// capability's contract, as an answer does.
func (e *Engine) withAnswer(st *runState, task string, filled json.RawMessage, changes map[string]json.RawMessage) (taskplanner.Plan, error) {
	inputs := map[string]json.RawMessage{}
	if task != "" {
		inputs[task] = filled
	}
	names := make([]string, 0, len(changes))
	for name := range changes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		stepKey, field, ok := strings.Cut(name, ".")
		if !ok || stepKey == "" || field == "" {
			return taskplanner.Plan{}, fmt.Errorf("%w: %q", ErrChangeRefused, name)
		}
		var step *taskplanner.Step
		for i := range st.Plan.Steps {
			if st.Plan.Steps[i].Key == stepKey {
				step = &st.Plan.Steps[i]
			}
		}
		switch {
		case step == nil:
			return taskplanner.Plan{}, fmt.Errorf("%w: the plan has no step %q", ErrChangeRefused, stepKey)
		case slices.Contains(step.Open, field):
			// An open value is answered by its own question, not changed: the plan waits for it.
			return taskplanner.Plan{}, fmt.Errorf("%w: %q of step %q is still open", ErrChangeRefused, field, stepKey)
		case stepStarted(st, stepKey):
			return taskplanner.Plan{}, fmt.Errorf("%w: step %q has started", ErrChangeRefused, stepKey)
		}
		def, ok := e.cfg.Catalog.Lookup(step.Capability)
		if !ok {
			return taskplanner.Plan{}, fmt.Errorf("%w: step %q has no capability", ErrChangeRefused, stepKey)
		}
		if props, _ := def.InputSchema["properties"].(map[string]any); props[field] == nil || slices.Contains(def.InternalInputs, field) {
			return taskplanner.Plan{}, fmt.Errorf("%w: step %q has no field %q", ErrChangeRefused, stepKey, field)
		}
		base := step.Input
		if in, ok := inputs[stepKey]; ok {
			base = in
		}
		values := map[string]json.RawMessage{}
		if err := json.Unmarshal(base, &values); err != nil {
			return taskplanner.Plan{}, fmt.Errorf("%w: the input of step %q is not an object", ErrChangeRefused, stepKey)
		}
		values[field] = typed(def.InputSchema, field, changes[name])
		merged, err := json.Marshal(values)
		if err != nil {
			return taskplanner.Plan{}, fmt.Errorf("engine: encode the changed input: %w", err)
		}
		inputs[stepKey] = merged
	}
	stepKeys := make([]string, 0, len(inputs))
	for k := range inputs {
		stepKeys = append(stepKeys, k)
	}
	sort.Strings(stepKeys)
	revised := *st.Plan
	for _, stepKey := range stepKeys {
		for _, s := range revised.Steps {
			if s.Key != stepKey {
				continue
			}
			if def, ok := e.cfg.Catalog.Lookup(s.Capability); ok {
				if issues := inputschema.Validate(withoutBound(def, s.Bindings).InputSchema, inputs[stepKey]); len(issues) > 0 {
					return taskplanner.Plan{}, fmt.Errorf("%w: step %q: %s %s", ErrAnswerInvalid, stepKey, issues[0].Path, issues[0].Code)
				}
			}
		}
		var err error
		// The step that was answered is filled and waits for nothing; another step that waits goes on waiting for what it waited for.
		if stepKey == task {
			revised, err = revised.WithStepInput(stepKey, inputs[stepKey])
		} else {
			revised, err = revised.WithStepChange(stepKey, inputs[stepKey])
		}
		if err != nil {
			return taskplanner.Plan{}, fmt.Errorf("%w: %w", ErrChangeRefused, err)
		}
	}
	return revised, nil
}

// stepStarted says whether an operation of the step exists: the step was sent, or is being, and what is in it can no longer be changed.
func stepStarted(st *runState, stepKey string) bool {
	for key := range st.Ops {
		if parts := strings.SplitN(key, "/", 3); len(parts) == 3 && parts[0] == "c" && parts[2] == stepKey {
			return true
		}
	}
	return false
}

// ChangeableValue is a value that the person may change while a question about other values is open: a value in a step that has not
// started and waits for nothing, named with its step.
type ChangeableValue struct {
	Field       string // "step.field"
	Description string
	Now         string // the value as it is, as text
}

// ChangeableValues lists the values the person may change together with an answer: the input of the steps of the conversation's
// running plan that have not started and wait for nothing. It connects as the application role, bound to the account by row level
// security. The description is the capability and the field: the engine's catalog is not the application's.
func ChangeableValues(ctx context.Context, db *sql.DB, account, conversation string) ([]ChangeableValue, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("engine: begin the read of the changeable values: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return nil, fmt.Errorf("engine: set account: %w", err)
	}
	var runID, planJSON string
	err = tx.QueryRowContext(ctx, `
		SELECT run_id, plan::text FROM robotelos_engine_runs
		 WHERE conversation_id = $1 AND status = 'RUNNING' AND plan IS NOT NULL
		 ORDER BY created_at DESC LIMIT 1`, conversation).Scan(&runID, &planJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("engine: read the plan of %s: %w", conversation, err)
	}
	var plan taskplanner.Plan
	if err := json.Unmarshal([]byte(planJSON), &plan); err != nil {
		return nil, fmt.Errorf("engine: the plan of %s cannot be read: %w", runID, err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT op_key FROM robotelos_engine_operations WHERE run_id = $1 AND op_key LIKE 'c/%'`, runID)
	if err != nil {
		return nil, fmt.Errorf("engine: read the operations of %s: %w", runID, err)
	}
	defer func() { _ = rows.Close() }()
	st := &runState{Ops: map[string]op{}}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("engine: scan an operation: %w", err)
		}
		st.Ops[key] = op{Key: key}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []ChangeableValue
	for _, s := range plan.Steps {
		if stepStarted(st, s.Key) {
			continue
		}
		var values map[string]json.RawMessage
		if json.Unmarshal(s.Input, &values) != nil {
			continue
		}
		fields := make([]string, 0, len(values))
		for f := range values {
			fields = append(fields, f)
		}
		sort.Strings(fields)
		for _, f := range fields {
			if slices.Contains(s.InternalInputs, f) {
				continue // the system's own: no person is told of it
			}
			if slices.Contains(s.Open, f) {
				continue // an open value is answered by its own question
			}
			now := string(values[f])
			var text string
			if json.Unmarshal(values[f], &text) == nil {
				now = text
			}
			out = append(out, ChangeableValue{Field: s.Key + "." + f, Description: s.Capability + ": " + f, Now: now})
		}
	}
	return out, nil
}

// mendable says whether the person can mend what was refused, and so is asked again.
func mendable(outcome string) bool {
	switch outcome {
	case "ANSWER_INVALID", "ANSWER_CHANGE_REFUSED", "ANSWER_INCOMPLETE":
		return true
	}
	return false
}

// askAgain tells the person that the answer could not be used and puts the question to them again, in the decision that refuses it. It is
// an Operation like any other report, named after the command, so that a decision taken twice tells them once. Only an answer the
// person could mend is reported: an old question that was answered meanwhile, or one that lapsed, is not (the lapse has its own report), and
// neither is an answer from someone who may not give it.
//
// report says that the outcome is reported although it is not mendable: a stale answer to a question that is still open (openQuestion).
// It does not make the outcome mendable, so the kept values are not restored for it.
func (e *Engine) askAgain(ctx context.Context, tx *sql.Tx, st *runState, cmdID, outcome string, report bool, o *Obligation, faults []FieldFault) error {
	if (!mendable(outcome) && !report) || o == nil {
		return nil
	}
	key := "r/ask/again/" + strings.TrimPrefix(cmdID, "cmd_")
	// The guesses still asked to confirm get refs, with their keys beside the facts: a refused one is asked as INVALID.
	entries := reaskEntries(o.Asks, faults)
	confirm := guessRefs{}
	confirm.mark(entries, o.Asks, func(taskplanner.Ask) string { return o.ID }, faults)
	in, err := reportInputAsking(st, key, narratorFact("plan.needs_input", needsInputData(entries, o.Kept())), confirm)
	if err != nil {
		return err
	}
	return e.insertOp(ctx, tx, st, op{Key: key, Kind: "capability", Capability: ReportCapability, Input: in})
}

// openQuestion reads the question as it stands now, in the decision's transaction, or nil when it is not open any more or has lapsed.
func (e *Engine) openQuestion(ctx context.Context, tx *sql.Tx, st *runState, waitID string) (*Obligation, error) {
	o, err := scanObligation(tx.QueryRowContext(ctx, `
		SELECT wait_id, task_key, version, payload::text, array_to_string(responders, ','), expires_at, status
		  FROM robotelos_engine_waits
		 WHERE wait_id = $1 AND run_id = $2 AND kind = 'INPUT' AND task_key <> '' AND status = 'OPEN' AND expires_at > now()`, waitID, st.ID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("engine: read the open question %s: %w", waitID, err)
	}
	return &o, nil
}

// reaskEntries are the asks as they are put again. The entry of a field whose value was refused says so (INVALID) and says what the
// field accepts; the others stay as they were asked.
func reaskEntries(asks []taskplanner.Ask, faults []FieldFault) []map[string]any {
	out := make([]map[string]any, 0, len(asks))
	for _, a := range asks {
		entry := map[string]any{"capability": a.Capability, "field": a.Field, "reason": a.Reason, "description": a.Description}
		if len(a.Assumed) > 0 {
			var assumed any
			if json.Unmarshal(a.Assumed, &assumed) == nil {
				entry["assumed"] = assumed
			}
		}
		for _, f := range faults {
			if field, _, _ := strings.Cut(strings.TrimPrefix(f.Path, "/"), "/"); field == a.Field {
				entry["reason"], entry["constraint"] = taskplanner.AskInvalid, f.Constraint
				break
			}
		}
		out = append(out, entry)
	}
	return out
}

// needsInputData is the data of a plan.needs_input fact: what is asked, and, when the question keeps values, those under kept, so that
// the person is not asked for them again. A question that keeps nothing has no kept member.
func needsInputData(asks []map[string]any, kept []KeptField) map[string]any {
	data := map[string]any{"ask": asks}
	if len(kept) > 0 {
		entries := make([]map[string]any, 0, len(kept))
		for _, k := range kept {
			entries = append(entries, map[string]any{"field": k.Field, "description": k.Description, "value": k.Value})
		}
		data["kept"] = entries
	}
	return data
}
