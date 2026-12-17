// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// refusalText is what the model is told about a call that was never sent, by reason. The text is
// fixed: it names no tool, no argument and nothing a person or a model wrote. A reason that is not
// listed cannot be settled.
var refusalText = map[string]string{
	steps.ReasonNotLinked:  "this tool is not available",
	steps.ReasonNotAllowed: "this tool may not be used by this account",
	// The final step of a run offers no tools. The run pauses afterwards, so this text is stored but no model reads it.
	steps.ReasonNoToolsInFinalStep: "no tools are available in this final step; answer in text",
	// A conversation pinned without an effective revision may not reach any MCP server. The text names no server.
	steps.ReasonNoRevision: "tools are not available in this conversation",
	// The engine settles these when it would send: the stored flags or the release refuse the call.
	steps.ReasonNeedsApproval:   "this tool needs an approval, which is not available here; it was not run",
	steps.ReasonUserToken:       "this tool needs the user's sign-in, which is not available here; it was not run",
	steps.ReasonReleaseInactive: "this agent release is no longer active; the tool was not run",
	// The release could not be checked within the step: nothing was sent, and the text names no store or error.
	steps.ReasonReleaseCheckUnavailable: "it could not be checked whether this agent release is active; the tool was not run",
	// The connection was not found or could not be opened: tools/call was never sent.
	steps.ReasonNotSent: "the tool could not be reached; it was not run",
}

// neverSent says whether an Operation is a tool call that was settled without being sent: it is FAILED and a
// refusal was stored as its result. Only a settlement stores the result of a FAILED tool call (recordTx stores a
// result only for SUCCEEDED), so the attempt does not matter: a call settled at intent has attempt 0, one settled
// at send time after its mark has attempt 1, and neither reached tools/call.
func neverSent(o op) bool {
	return o.Capability == steps.ToolKindMCP && o.State == steps.StateFailed && len(o.Result) > 0
}

// refusedCall says whether a settled call was refused, by its reason: a call whose connection could not be
// opened was not refused, it failed before it was sent.
func refusedCall(o op) bool {
	return neverSent(o) && o.Error != steps.ReasonNotSent
}

// settleUnsent settles a tool call that was not sent as FAILED with the refusal text of reason as its result, in
// a commit fenced by the epoch. It applies only while the Operation still has the state and the attempt it was
// read with (AUTHORIZED before the mark, DISPATCHING after it); otherwise errStale. It bumps the fact sequence and
// wakes the run, as a recorded outcome does, so a run that gives its claim back after it is taken up again.
func (e *Engine) settleUnsent(ctx context.Context, st *runState, o op, from steps.OpState, attempt int, reason string) error {
	text, ok := refusalText[reason]
	if !ok {
		return fmt.Errorf("engine: settle %s: no text for the reason %s", o.Key, reason)
	}
	result, err := json.Marshal(steps.ToolOutput{IsError: true, Text: text})
	if err != nil {
		return fmt.Errorf("engine: encode the settlement of %s: %w", o.Key, err)
	}
	sum := sha256.Sum256(result)
	err = e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_operations
			SET state = 'FAILED', result = $5, result_digest = $6, error = $7, updated_at = now()
			WHERE run_id = $1 AND op_key = $2 AND state = $3 AND attempt = $4 AND capability = $8`,
			st.ID, o.Key, from, attempt, string(result), "sha256:"+hex.EncodeToString(sum[:]), reason, steps.ToolKindMCP)
		if err != nil {
			return fmt.Errorf("settle the operation: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("settle the operation: %w", err)
		} else if n == 0 {
			return errStale
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE robotelos_engine_runs SET fact_seq = fact_seq + 1, wake_at = now(), updated_at = now() WHERE run_id = $1`, st.ID); err != nil {
			return fmt.Errorf("engine: wake %s: %w", st.ID, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	e.tel.toolDenied(ctx, reason)
	e.logReact(ctx, st.ID, o.Key, "tool_refused", reason)
	return nil
}

// insertSettledOp records a tool call that is never sent: the Operation is FAILED at attempt 0 with
// the reason as its error and the refusal as its result, in the transaction of the decision. It
// sends nothing. A second insert of the same key changes nothing. After the commit it counts the
// refusal once, only when this call wrote the row, so a retried or restarted decision does not count again.
func (e *Engine) insertSettledOp(ctx context.Context, st *runState, key string, input json.RawMessage, reason, text string) error {
	result, err := json.Marshal(steps.ToolOutput{IsError: true, Text: text})
	if err != nil {
		return fmt.Errorf("engine: encode the refusal of %s: %w", key, err)
	}
	inSum := sha256.Sum256(input)
	resSum := sha256.Sum256(result)
	var inserted int64
	err = e.decide(ctx, st, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO robotelos_engine_operations (run_id, op_key, account_id, kind, capability, input, requested_digest, idempotency_key, state, attempt, result, result_digest, error)
			VALUES ($1, $2, $3, 'capability', $4, $5, $6, $7, 'FAILED', 0, $8, $9, $10)
			ON CONFLICT (run_id, op_key) DO NOTHING`,
			st.ID, key, st.Account, steps.ToolKindMCP, string(input), "sha256:"+hex.EncodeToString(inSum[:]), st.ID+"/"+key,
			string(result), "sha256:"+hex.EncodeToString(resSum[:]), reason)
		if err != nil {
			return fmt.Errorf("record the settled operation: %w", err)
		}
		inserted, err = res.RowsAffected()
		if err != nil {
			return fmt.Errorf("record the settled operation: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if inserted > 0 {
		e.tel.toolDenied(ctx, reason)
		e.logReact(ctx, st.ID, key, "tool_refused", reason)
	}
	if h := e.cfg.Hooks.AfterIntent; h != nil {
		return h(key)
	}
	return nil
}
