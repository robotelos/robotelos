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
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

// DefaultInputTTL is how long a question waits for its answer before it lapses.
const DefaultInputTTL = 30 * time.Minute

// ErrWaitClosed is returned when an answer arrives for a question that is no longer open: it
// was answered, cancelled or has lapsed.
var ErrWaitClosed = errors.New("engine: the question is no longer open")

// Wait is a run that ended with a question to the person, and waits for the answer. The
// answer is a new run (Request.Answers) that is planned together with the request.
type Wait struct {
	ID             string
	AccountID      string
	ConversationID string
	RunID          string
	Request        string // the request with the answers so far
	Asked          int    // how often the person has been asked about it, this time included
	Payload        json.RawMessage
	ExpiresAt      time.Time
}

// Descriptions says what was asked, one line per value, for the interpreter: the words of the
// capability's description, and the guess when one is on offer to confirm.
func (w Wait) Descriptions() []string {
	var data struct {
		Ask []struct {
			Description string          `json:"description"`
			Field       string          `json:"field"`
			Reason      string          `json:"reason"`
			Assumed     json.RawMessage `json:"assumed"`
			Options     json.RawMessage `json:"options"`
		} `json:"ask"`
	}
	if json.Unmarshal(w.Payload, &data) != nil {
		return nil
	}
	var out []string
	for _, a := range data.Ask {
		line := a.Description
		if line == "" {
			line = a.Field
		}
		if a.Reason == taskplanner.AskConfirm && len(a.Assumed) > 0 {
			line += " (a guess is on offer for the person to confirm: " + string(a.Assumed) + ")"
		}
		if a.Reason == taskplanner.AskWhich && len(a.Options) > 0 {
			line += " (the things on offer: " + string(a.Options) + ")"
		}
		out = append(out, line)
	}
	return out
}

// OpenInput returns the question of the conversation that is open, has not lapsed and that principal may answer, or nil. A
// question names the person who started the run as its responder: what another member of a shared conversation says is not read
// against it. A question that names no one is nobody's to answer and is shown to nobody. It connects as the application role, bound
// to the account by row level security.
func OpenInput(ctx context.Context, db *sql.DB, account, conversation, principal string) (*Wait, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("engine: begin the read of the open question: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return nil, fmt.Errorf("engine: set account: %w", err)
	}
	var w Wait
	var payload string
	err = tx.QueryRowContext(ctx, `
		SELECT wait_id, account_id, conversation_id, run_id, request, asked, payload::text, expires_at
		  FROM robotelos_engine_waits
		 WHERE conversation_id = $1 AND kind = 'INPUT' AND status = 'OPEN' AND task_key = '' AND expires_at > now()
		   AND $2 = ANY(responders)
		 ORDER BY created_at DESC LIMIT 1`, conversation, principal).
		Scan(&w.ID, &w.AccountID, &w.ConversationID, &w.RunID, &w.Request, &w.Asked, &payload, &w.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("engine: read the open question of %s: %w", conversation, err)
	}
	w.Payload = json.RawMessage(payload)
	return &w, nil
}

// SubmitAnswer closes the question and submits the run that carries the answer, in one
// transaction, so that an answer is taken once. r.Text is what the person said; the run gets the
// request of the question as its text and the answer as Answers. A message that is delivered
// twice names the same run and finds the question closed by the first: that is not an error. Only a responder of the question
// answers it (r.Origin.Principal, ErrNotYourWork); the question stays open and no run is made for anyone else. A question of another
// conversation is not this one's to answer (ErrWaitClosed).
//
// The run carries the words of the request and of the answer, so it says a path (Origin.Via) only when both came by the same one. A request
// asked through a gateway and answered with the person's own sign-in is not direct.
func SubmitAnswer(ctx context.Context, db *sql.DB, w Wait, r Request) (runID string, created bool, err error) {
	answer := r.Text
	r.Text, r.Answers, r.Asked, r.WaitID = w.Request, []string{answer}, w.Asked, w.ID
	// How often a person is asked for values is bounded (MaxAsks). The question which thing is meant asks for none and is asked once, so it
	// takes nothing from that bound: without the thing the request would have gone on.
	if asksOnlyWhich(w.Payload) {
		r.Asked--
	}
	asked, err := pathOfQuestion(ctx, db, r.AccountID, w.ID)
	if err != nil {
		return "", false, err
	}
	if asked != r.Origin.Via {
		r.Origin.Via = ""
	}
	return submit(ctx, db, r, func(tx *sql.Tx) error {
		var responders string
		err := tx.QueryRowContext(ctx, `
			SELECT array_to_string(responders, ',') FROM robotelos_engine_waits WHERE wait_id = $1 AND conversation_id = $2 FOR UPDATE`,
			w.ID, r.ConversationID).Scan(&responders)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrWaitClosed
		}
		if err != nil {
			return fmt.Errorf("engine: read the question %s: %w", w.ID, err)
		}
		if err := requireResponder(responders, r.Origin.Principal); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_waits SET status = 'RESOLVED', resolution = $2, updated_at = now()
			 WHERE wait_id = $1 AND conversation_id = $3 AND status = 'OPEN' AND expires_at > now()`, w.ID, r.TriggerEventID, r.ConversationID)
		if err != nil {
			return fmt.Errorf("engine: close the question %s: %w", w.ID, err)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_engine_runs WHERE run_id = $1)`, RunID(r)).Scan(&exists); err != nil {
			return fmt.Errorf("engine: look for the run of the answer: %w", err)
		}
		if exists {
			return nil
		}
		return ErrWaitClosed
	})
}

// pathOfQuestion is the path of the run that asked the question, empty when it is not known. The path of a run never changes, so it may be
// read before the transaction that takes the answer.
func pathOfQuestion(ctx context.Context, db *sql.DB, account, waitID string) (string, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", fmt.Errorf("engine: begin the read of the path of a question: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return "", fmt.Errorf("engine: set account: %w", err)
	}
	var via string
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(r.owner_via, '') FROM robotelos_engine_waits w JOIN robotelos_engine_runs r ON r.run_id = w.run_id
		 WHERE w.wait_id = $1`, waitID).Scan(&via)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("engine: read the path of the question %s: %w", waitID, err)
	}
	return via, nil
}

// CancelWait closes an open question that the person did not answer, because they asked for
// something else. Closing one that is already closed, or that is not of the conversation, is not an error. Only a responder of the
// question (by) may put it aside: anyone else gets ErrNotYourWork and the question stays open.
func CancelWait(ctx context.Context, db *sql.DB, account, conversation, waitID, by string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("engine: begin cancel: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return fmt.Errorf("engine: set account: %w", err)
	}
	var responders string
	err = tx.QueryRowContext(ctx, `
		SELECT array_to_string(responders, ',') FROM robotelos_engine_waits
		 WHERE wait_id = $1 AND conversation_id = $2 AND status = 'OPEN' FOR UPDATE`, waitID, conversation).Scan(&responders)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("engine: read the question %s: %w", waitID, err)
	}
	if err := requireResponder(responders, by); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET status = 'CANCELLED', resolution = 'replaced by another request', untold_since = NULL, updated_at = now()
		 WHERE wait_id = $1 AND conversation_id = $2 AND status = 'OPEN'`, waitID, conversation); err != nil {
		return fmt.Errorf("engine: cancel the question %s: %w", waitID, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("engine: commit cancel: %w", err)
	}
	return nil
}

// requireResponder refuses by unless the question names by: as for requireStarter, an empty by is refused, and a question that names
// no responder (its run has no starter) is answered by nobody. responders is the column as array_to_string(responders, ',') gives it.
func requireResponder(responders, by string) error {
	if responders == "" || by == "" || !slices.Contains(strings.Split(responders, ","), by) {
		return ErrNotYourWork
	}
	return nil
}

// respondersOf is the text[] literal of the responders of a question that a run of principal asks: the principal, or no one when the run
// was started without a principal. A question that names no one is answered by no one (requireResponder, Obligation.admits).
func respondersOf(principal string) string {
	if principal == "" {
		return "{}"
	}
	return "{" + strconv.Quote(principal) + "}" // a principal's id has no quote or comma
}

// waitID is derived from the run, so that a decision that is taken twice opens one question.
func waitID(runID string) string {
	sum := sha256.Sum256([]byte(runID + "/input"))
	return "wait_" + hex.EncodeToString(sum[:12])
}

// openInputWait opens the question that the run's report asked, for ttl, in the decision that completes the run. The question is the
// question of the principal that started the run: only they answer it or put it aside (SubmitAnswer, CancelWait). Their question of
// the conversation that belongs to no step (no plan has asked it yet) is superseded: a person has one of those open at a time. The
// questions of other members and the questions that the steps of goals ask are theirs and stay open.
func (e *Engine) openInputWait(ctx context.Context, tx *sql.Tx, st *runState, payload json.RawMessage, ttl time.Duration) error {
	id := waitID(st.ID)
	responders := respondersOf(st.Request.Origin.Principal)
	if _, err := tx.ExecContext(ctx, `
		UPDATE robotelos_engine_waits SET status = 'CANCELLED', resolution = 'superseded', untold_since = NULL, updated_at = now()
		 WHERE conversation_id = $1 AND kind = 'INPUT' AND status = 'OPEN' AND task_key = '' AND responders = $3::text[] AND wait_id <> $2`,
		st.Conversation, id, responders); err != nil {
		return fmt.Errorf("engine: supersede the open question: %w", err)
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, request, payload, asked, expires_at, responders)
		VALUES ($1, $2, $3, $4, 'INPUT', $5, $6, $7, now() + $8 * interval '1 second', $9::text[])
		ON CONFLICT (wait_id) DO NOTHING`,
		id, st.Account, st.Conversation, st.ID, taskplanner.RequestWithAnswers(st.Request.Text, st.Request.Answers),
		string(payload), st.Request.Asked+1, int64(ttl/time.Second), responders)
	if err != nil {
		return fmt.Errorf("engine: open the question: %w", err)
	}
	return nil
}
