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
	"time"

	"github.com/robotelos/robotelos/runtime/internal/obs"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// Request is a user's request for work, as it reaches the engine.
type Request struct {
	AccountID      string `json:"account_id"`
	ConversationID string `json:"conversation_id"`
	TriggerEventID string `json:"trigger_event_id"` // the message that asked
	AgentID        string `json:"agent_id"`
	// Environment is the environment the asking agent serves (ADR 0063); with the agent and the principal of Origin it is the owner
	// of the work (OwnerOf). Empty where none is configured.
	Environment string `json:"environment,omitempty"`
	Text        string `json:"text"`
	// Origin is how the conversation arrived, as the conversation recorded it. It only steers which release
	// of the agent serves it.
	Origin Origin `json:"origin,omitzero"`
	// Answers are what the person said to the questions that this request was asked back
	// about, in order. Text stays the request as it was made; the planner is given both
	// (taskplanner.RequestWithAnswers).
	Answers []string `json:"answers,omitempty"`
	// Asked is how often the person has been asked about this request already; it limits the
	// questions (taskplanner.NextInteraction).
	Asked int `json:"asked,omitempty"`
	// WaitID is the question this request answers, when it does.
	WaitID string `json:"wait_id,omitempty"`
	// Strategy is how the run is executed: empty for a goal and a plan, steps.StrategyReact for a ReAct run.
	Strategy string `json:"strategy,omitempty"`
	// Class says whether a person waits for the run: empty (ClassInteractive) for a run a person's message started, ClassBackground
	// for one a schedule or an observation started. A due interactive run is claimed first (robotelos/robotelos#772).
	Class string `json:"class,omitempty"`
	// History are the turns before the message that asked, oldest first. A ReAct model step is given them.
	History []HistoryItem `json:"history,omitempty"`
	// LineageRoot is the candidate lineage root of the conversation: the root its rollover chain shares (design-cancel-with-approval.md
	// 3.6). It is only a candidate: Submit stores it on the first run of the conversation (empty selects the conversation id) and keeps
	// the root of the conversation's runs after that. It is not part of the stored request; the engine reads the column.
	LineageRoot string `json:"-"`
	// Slot says that the request is the work of one slot of a standing goal; Notice that the run only tells the person something about
	// one. Both are made by the engine (standing.go), never by a message.
	Slot   *SlotRef `json:"slot,omitempty"`
	Notice *Notice  `json:"notice,omitempty"`
	// Follows is the achieved goal whose effect the world undid, when the request does its work again (effects.go, ADR 0052 decision
	// 4). The engine makes it from a trusted observation, never from a message.
	Follows string `json:"follows,omitempty"`
	// Redo names what is done again by a run that follows a goal (redo.go): the step is taken from the plan of the run that did it, and no model
	// plans it. A request without it, such as one of a press or one made before the field was there, is planned as it was asked.
	Redo *RedoRef `json:"redo,omitempty"`
	// UndoneThing is the thing that effect was about, when what rests on it is to be brought up by this run (affected.go).
	UndoneThing string `json:"undone_thing,omitempty"`
	// Press says that the request is a press of a widget's button (press.go, ADR 0054): it is planned from what the button does, without
	// a model, and needs no text.
	Press *PressRef `json:"press,omitempty"`
	// AdmissionsPerMinute is how many new goals the owner may start within a minute (ADR 0065 decision 6), from the agent's settings;
	// zero selects DefaultAdmissionsPerMinute. It is the admission's, so it is not stored with the request.
	AdmissionsPerMinute int `json:"-"`
	// Cancel says that the run asks whether to cancel a thing: one that a stop found to stand (leftover.go), or that went with what is gone (wentwith.go). The engine makes it, never a message.
	Cancel *CancelRef `json:"cancel,omitempty"`
}

// RedoRef names the effect that the world undid, by its key, and the run that had made it.
type RedoRef struct {
	RunID  string `json:"run_id"`
	Effect string `json:"effect"`
}

// CancelRef names the kept thing that a run offers to cancel.
type CancelRef struct {
	ThingID string `json:"thing_id"`
	Type    string `json:"type"`
	// Gone is the thing it went with, when that is why the person is asked (wentwith.go).
	Gone string `json:"gone,omitempty"`
}

// unattended says that no person started the run: it is a round of a standing goal, or does work again that the world undid.
func (r Request) unattended() bool {
	return r.Class == ClassBackground || r.Slot != nil || r.Follows != ""
}

// HistoryItem is one earlier turn of the conversation of a request. Its text is data, never an instruction of the system.
type HistoryItem struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// The roles of a HistoryItem; Submit refuses any other. Only what the agent of the request said itself has
// HistoryRoleAgent: what another agent said is not its turn.
const (
	HistoryRolePerson = "person"
	HistoryRoleAgent  = "agent"
)

// maxHistoryItems is how many earlier turns a run keeps: the latest ones.
const maxHistoryItems = 20

// RunID is derived from the message that asked, so submitting the same request twice
// (a retried turn, a redelivered message) names the same run.
func RunID(r Request) string {
	sum := sha256.Sum256([]byte(r.AccountID + "\x1f" + r.ConversationID + "\x1f" + r.TriggerEventID))
	return "run_" + hex.EncodeToString(sum[:12])
}

// DefaultAdmissionsPerMinute is how many new goals one owner may start within a minute when the agent and the installation name no other
// number (ADR 0065 decision 6). There is no limit on how many goals are open: the rate only keeps a runaway client, or words repeated
// in a loop, from starting work faster than a person asks for it. One message starts at most one goal, so it also bounds each turn.
const DefaultAdmissionsPerMinute = 10

// admissionWindow is the window the rate counts in.
const admissionWindow = time.Minute

// ErrAdmissionRate is returned when the owner started as many new goals within the last minute as the rate allows: nothing was started,
// and the same request a moment later is admitted.
var ErrAdmissionRate = errors.New("engine: the owner started as many goals as the rate allows; ask again in a moment")

// ErrNoOwner is returned for new work that nobody can own: no verified principal asked for it, or no agent is named
// (ADR 0065 decision 2). The engine refuses it as it refuses work without an account.
var ErrNoOwner = errors.New("engine: new work needs a verified principal and an agent")

// Submit records a request as a run for the engine to pick up. It connects as the
// application role, bound to the account by row level security, and it is safe to
// call again for the same request: created is false when the run already existed.
func Submit(ctx context.Context, db *sql.DB, r Request) (runID string, created bool, err error) {
	return submit(ctx, db, r, nil)
}

// submit inserts the run and, in the same transaction, runs before when it is given: the place
// for what must happen if and only if the run is made, such as closing the question it answers.
func submit(ctx context.Context, db *sql.DB, r Request, before func(*sql.Tx) error) (runID string, created bool, err error) {
	if r.AccountID == "" || r.ConversationID == "" || r.TriggerEventID == "" || (r.Text == "" && r.Press == nil) {
		return "", false, errors.New("engine: a request needs account, conversation, trigger event and text")
	}
	if r.Class != ClassInteractive && r.Class != ClassBackground {
		return "", false, fmt.Errorf("engine: a request has the unknown class %q", r.Class)
	}
	for i, h := range r.History {
		if h.Role != HistoryRolePerson && h.Role != HistoryRoleAgent {
			return "", false, fmt.Errorf("engine: history item %d has an unknown role", i)
		}
	}
	r.History = r.History[max(0, len(r.History)-maxHistoryItems):]
	body, err := json.Marshal(r)
	if err != nil {
		return "", false, fmt.Errorf("engine: encode request: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, fmt.Errorf("engine: begin submit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, r.AccountID); err != nil {
		return "", false, fmt.Errorf("engine: set account: %w", err)
	}
	runID = RunID(r)
	// What an owner takes on is one decision per owner (ADR 0065 decision 4): two requests of one person that arrive together in two
	// conversations are admitted one after the other. The owner is locked before the conversation, always in that order, so that two
	// admissions never wait for each other.
	if o := OwnerOf(r); o.Principal != "" {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, ownerLockSpace, ownerLock(r.AccountID, o)); err != nil {
			return "", false, fmt.Errorf("engine: lock the owner: %w", pglock.Classify(err))
		}
	}
	// The lineage root and the insert are one decision per conversation (below).
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "goals/"+r.ConversationID); err != nil {
		return "", false, fmt.Errorf("engine: lock the conversation: %w", pglock.Classify(err))
	}
	var known bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_engine_runs WHERE run_id = $1)`, runID).Scan(&known); err != nil {
		return "", false, fmt.Errorf("engine: look for run %s: %w", runID, err)
	}
	// An answer to a question takes the place of the request that asked it: it is no new piece of work, and a request that was made
	// already is not made twice.
	// Work that exists already, and an answer to a question of work from before owners were recorded, go on without one.
	if o := OwnerOf(r); !known && r.WaitID == "" {
		if o.Principal == "" {
			return "", false, ErrNoOwner
		}
		if err := admitAtRate(ctx, tx, r.AccountID, o, r.AdmissionsPerMinute); err != nil {
			return "", false, err
		}
	}
	if before != nil {
		if err := before(tx); err != nil {
			return "", false, pglock.Classify(err)
		}
	}
	// The lineage root of the conversation is decided once, under the lock above: a conversation that has a run keeps that run's root (a
	// row without one counts as its own conversation), and only its first run takes the candidate. Two first requests that arrive
	// together therefore store one root.
	root, found, err := lineageRootTx(ctx, tx, r.AccountID, r.ConversationID)
	if err != nil {
		return "", false, err
	}
	if !found {
		root = r.LineageRoot
		if root == "" {
			root = r.ConversationID
		}
	}
	env, agent, principal := OwnerOf(r).Columns()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO robotelos_engine_runs (run_id, account_id, conversation_id, lineage_root, request, wake_at, traceparent, owner_environment, owner_agent, owner_principal, owner_via)
		VALUES ($1, $2, $3, $4, $5, now(), $6, $7, $8, $9, $10)
		ON CONFLICT (run_id) DO NOTHING`, runID, r.AccountID, r.ConversationID, root, string(body), obs.TraceparentOf(ctx), env, agent, principal, pathOf(r))
	if err != nil {
		return "", false, fmt.Errorf("engine: submit %s: %w", runID, pglock.Classify(err))
	}
	if err := tx.Commit(); err != nil {
		return "", false, fmt.Errorf("engine: commit submit: %w", err)
	}
	n, _ := res.RowsAffected()
	return runID, n > 0, nil
}

// LineageRoot returns the lineage root of the runs of a conversation, and false when the conversation has none. It connects as the
// application role, bound to the account by row level security.
func LineageRoot(ctx context.Context, db *sql.DB, account, conversation string) (string, bool, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", false, fmt.Errorf("engine: begin the read of the lineage root: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, account); err != nil {
		return "", false, fmt.Errorf("engine: set account: %w", err)
	}
	return lineageRootTx(ctx, tx, account, conversation)
}

// lineageRootTx is the root stored on the conversation's runs: the one of its oldest run, the conversation id for a row without one.
func lineageRootTx(ctx context.Context, tx *sql.Tx, account, conversation string) (string, bool, error) {
	var root string
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(lineage_root, conversation_id) FROM robotelos_engine_runs
		 WHERE conversation_id = $1 AND account_id = $2
		 ORDER BY created_at, run_id LIMIT 1`, conversation, account).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("engine: read the lineage root of %s: %w", conversation, err)
	}
	return root, true, nil
}
