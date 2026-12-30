// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/planning/behavior"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// An allowance is what a person said yes to in advance: one capability, conditions on the input that is sent, a time and a number of uses.
// A step that needs approval and stays inside an allowance of the person who started the run goes on as if they had said yes, once per
// use; a step outside it is asked, as ever, and nothing is sent until the yes. What the allowance covers is judged twice: when the step
// is to be asked about (askAbout) and again on the bytes that are about to be sent (fireGate), so a binding that resolves differently
// cannot slip past a cap.
//
// A round of a standing goal runs while nobody watches, so it uses only an allowance that names that standing goal, and an allowance that
// names a standing goal is used only by its rounds (ADR 0052 decision 6, robotelos/robotelos#837). A general yes in advance never lets a
// schedule write unasked: the round asks instead.

// MaxAllowanceHorizon bounds how far ahead an allowance may reach.
const MaxAllowanceHorizon = 400 * 24 * time.Hour

// Allowance is one advance yes.
type Allowance struct {
	ID          string
	AccountID   string
	PrincipalID string
	Capability  string
	// Conds are conditions on the input of the step, in the language of a watch. All of them must hold.
	Conds   []taskplanner.Cond
	Until   time.Time
	MaxUses int
	// Standing names the standing goal whose rounds may use the allowance, and only they. Empty is an allowance for the work a person
	// starts. The goal must be one of the account that the same person set up.
	Standing string
}

// ErrAllowanceStanding refuses an allowance that names a standing goal which is not one the person set up in the account.
var ErrAllowanceStanding = errors.New("engine: the allowance names no standing goal of the person")

// Allow records an allowance. It is for whoever has verified the person's yes, and holds the role of the engine. Repeating a call with the
// same ID changes nothing and reports false.
func Allow(ctx context.Context, db *sql.DB, a Allowance) (bool, error) {
	if a.ID == "" || a.AccountID == "" || a.PrincipalID == "" || a.Capability == "" || a.MaxUses < 1 {
		return false, errors.New("engine: an allowance needs an id, an account, a principal, a capability and at least one use")
	}
	if len(a.Conds) == 0 {
		return false, fmt.Errorf("engine: allowance %s has no condition: a yes in advance needs bounds", a.ID)
	}
	if err := taskplanner.ValidateConds(a.Conds); err != nil {
		return false, fmt.Errorf("engine: allowance %s: %w", a.ID, err)
	}
	if a.Until.IsZero() || time.Until(a.Until) > MaxAllowanceHorizon {
		return false, fmt.Errorf("engine: allowance %s reaches too far or has no end", a.ID)
	}
	conds, err := json.Marshal(append([]taskplanner.Cond{}, a.Conds...))
	if err != nil {
		return false, fmt.Errorf("engine: allowance %s: %w", a.ID, err)
	}
	if a.Standing != "" {
		var owned bool
		if err := db.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM robotelos_standing_goals
			                WHERE standing_id = $1 AND account_id = $2 AND request::jsonb -> 'origin' ->> 'Subject' = $3)`,
			a.Standing, a.AccountID, a.PrincipalID).Scan(&owned); err != nil {
			return false, fmt.Errorf("engine: allowance %s: look up its standing goal: %w", a.ID, err)
		}
		if !owned {
			return false, fmt.Errorf("%w: allowance %s", ErrAllowanceStanding, a.ID)
		}
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO robotelos_allowances (allowance_id, account_id, principal_id, capability, conds, valid_until, max_uses, standing_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')) ON CONFLICT (allowance_id) DO NOTHING`,
		a.ID, a.AccountID, a.PrincipalID, a.Capability, string(conds), a.Until.UTC(), a.MaxUses, a.Standing)
	if err != nil {
		return false, fmt.Errorf("engine: record allowance %s: %w", a.ID, pglock.Classify(err))
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// Revoke ends an allowance of an account. An approval that it gave and whose step was not sent yet is withdrawn at the gate.
func Revoke(ctx context.Context, db *sql.DB, account, id string) error {
	_, err := db.ExecContext(ctx, `UPDATE robotelos_allowances SET revoked_at = now() WHERE allowance_id = $1 AND account_id = $2 AND revoked_at IS NULL`, id, account)
	if err != nil {
		return fmt.Errorf("engine: revoke allowance %s: %w", id, pglock.Classify(err))
	}
	return nil
}

var errAllowanceSpent = errors.New("engine: the allowance has no use left")

// allowanceKey is the key under which an allowance is named in the payload of the approval that it gave.
const allowanceKey = "allowance"

// rowQuerier is a database or a transaction.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// coverByAllowance gives the approval of a step by an allowance of the person who started the run, when one covers the input as it will
// be sent: for a round of a standing goal an allowance that names that goal, for any other run one that names none, and never for a run that follows an undone goal. It reports whether the step was approved. The use, the approval and the wake are one commit, and a use is counted once for a
// step and its fingerprint, however often this is decided.
func (e *Engine) coverByAllowance(ctx context.Context, st *runState, step *taskplanner.Step, aw behavior.AwaitRequest) (bool, error) {
	principal := st.Request.Origin.Principal
	if principal == "" || st.Request.Follows != "" {
		// Work that starts because a source reported an effect undone uses no allowance: nobody checked the report, so a wrong one would
		// do the work twice (robotelos/robotelos#880).
		return false, nil
	}
	input, err := e.resolveBindings(st, step.Key, step.Input)
	if err != nil {
		return false, nil // the step asks, and the binding fails where it always did
	}
	standing := ""
	if st.Request.Slot != nil {
		standing = st.Request.Slot.Standing
	}
	rows, err := e.cfg.DB.QueryContext(ctx, `
		SELECT allowance_id, conds FROM robotelos_allowances
		 WHERE account_id = $1 AND principal_id = $2 AND capability = $3 AND standing_id IS NOT DISTINCT FROM NULLIF($4, '')
		   AND revoked_at IS NULL AND valid_until > now() ORDER BY created_at, allowance_id`,
		st.Account, principal, step.Capability, standing)
	if err != nil {
		return false, fmt.Errorf("engine: look for an allowance: %w", err)
	}
	var candidates []string
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			_ = rows.Close()
			return false, err
		}
		var conds []taskplanner.Cond
		if json.Unmarshal(raw, &conds) == nil {
			if ok, err := taskplanner.CondsHold(conds, input); err == nil && ok {
				candidates = append(candidates, id)
			}
		}
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	fingerprint := approvalFingerprint(st, *step) // the bound values the allowance was checked against are part of it
	n := st.Approvals[aw.NodeKey].Asked
	for _, id := range candidates {
		err := e.decide(ctx, st, func(tx *sql.Tx) error {
			var maxUses int
			var revoked sql.NullTime
			var valid bool
			if err := tx.QueryRowContext(ctx, `SELECT max_uses, revoked_at, valid_until > now() FROM robotelos_allowances WHERE allowance_id = $1 FOR UPDATE`, id).
				Scan(&maxUses, &revoked, &valid); err != nil {
				return fmt.Errorf("engine: lock allowance %s: %w", id, err)
			}
			if revoked.Valid || !valid {
				return errAllowanceSpent
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO robotelos_allowance_uses (allowance_id, run_id, node_key, fingerprint, account_id) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT DO NOTHING`, id, st.ID, aw.NodeKey, fingerprint, st.Account); err != nil {
				return fmt.Errorf("engine: count a use of allowance %s: %w", id, pglock.Classify(err))
			}
			var used int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM robotelos_allowance_uses WHERE allowance_id = $1`, id).Scan(&used); err != nil {
				return fmt.Errorf("engine: count the uses of allowance %s: %w", id, err)
			}
			if used > maxUses {
				return errAllowanceSpent // rolls the use back
			}
			payload, _ := json.Marshal(map[string]string{allowanceKey: id})
			res, err := tx.ExecContext(ctx, `
				INSERT INTO robotelos_engine_waits (wait_id, account_id, conversation_id, run_id, kind, status, resolution, request, payload, asked, expires_at, node_key, fingerprint)
				VALUES ($1, $2, $3, $4, 'APPROVAL', 'RESOLVED', 'APPROVED', $5, $6, 1, now(), $7, $8)
				ON CONFLICT (wait_id) DO NOTHING`,
				approvalWaitID(st.ID, aw.NodeKey, n), st.Account, st.Conversation, st.ID, st.Request.Text, string(payload), aw.NodeKey, fingerprint)
			if err != nil {
				return fmt.Errorf("engine: approve by allowance: %w", err)
			}
			if rows, _ := res.RowsAffected(); rows == 0 {
				return errAllowanceSpent // the step is already asked: the use is rolled back and the person decides
			}
			return nil
		})
		if errors.Is(err, errAllowanceSpent) {
			continue
		}
		return err == nil, err
	}
	return false, nil
}

// allowanceStillCovers is asked at the gate for a step whose approval was given by an allowance: it must not be revoked or over, and
// its conditions must hold on the input that is about to be sent. It says true for a step that no allowance approved.
func (e *Engine) allowanceStillCovers(ctx context.Context, q rowQuerier, st *runState, o op, nodeKey string, lock bool) (bool, error) {
	var id string
	err := q.QueryRowContext(ctx, `
		SELECT coalesce(payload::jsonb ->> $3, '') FROM robotelos_engine_waits
		 WHERE run_id = $1 AND kind = 'APPROVAL' AND node_key = $2 AND status = 'RESOLVED' AND resolution = 'APPROVED'
		 ORDER BY created_at DESC, wait_id DESC LIMIT 1`, st.ID, nodeKey, allowanceKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && id == "") {
		return true, nil // approved by the person
	}
	if err != nil {
		return false, fmt.Errorf("engine: read the approval of %s: %w", nodeKey, err)
	}
	var raw []byte
	var valid bool
	share := ""
	if lock {
		share = " FOR SHARE"
	}
	err = q.QueryRowContext(ctx, `SELECT conds, revoked_at IS NULL AND valid_until > now() FROM robotelos_allowances WHERE allowance_id = $1`+share, id).Scan(&raw, &valid)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("engine: read allowance %s: %w", id, err)
	}
	if !valid {
		return false, nil
	}
	var conds []taskplanner.Cond
	if json.Unmarshal(raw, &conds) != nil {
		return false, nil
	}
	ok, cerr := taskplanner.CondsHold(conds, o.Input)
	return cerr == nil && ok, nil
}
