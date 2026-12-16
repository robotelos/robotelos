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
}

// neverSent says whether an Operation is a tool call that was settled without being sent: it failed
// at attempt 0, and its refusal was stored as a result. A call that was sent has an attempt of 1 or more.
func neverSent(o op) bool {
	return o.Capability == steps.ToolKindMCP && o.State == steps.StateFailed && o.Attempt == 0 && len(o.Result) > 0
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
