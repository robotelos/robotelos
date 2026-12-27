// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package inspect lets a test, or an operator, ask how much of what a conversation set in motion
// exists: goals, runs, reminders, questions and commands, as counts. It is read-only, it connects
// as the application role, so row level security binds it to one account, it answers only a joined
// member of the conversation, and it answers with
// numbers and nothing else: no text, no identifiers, no values (docs/architecture/observability.md,
// principle 3). It is the source of truth that a trace or a metric cannot be: those say what
// happened, this says what is.
package inspect

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/metric"

	"github.com/robotelos/robotelos/runtime/internal/obs"
)

// Counts are the numbers of one conversation. Every key is always present, so that a criterion
// such as "no goal was abandoned" can be judged and not only "not found".
type Counts map[string]int

// Reader reads the counts. DB connects as robotelos_app.
type Reader struct {
	DB *sql.DB
	// Capabilities are the ids of the capabilities whose operations are always reported, a count of
	// zero included: "the taxi was never sent" can only be judged when the count is there. A
	// capability that is not named is reported when the conversation has operations of it.
	Capabilities []string
	// Telemetry is where the requests of Handler are counted; the zero value selects the process-wide
	// providers, which do nothing without an SDK.
	Telemetry obs.Providers
}

// groupings are the questions asked of the tables: a prefix, a count by status, and the statuses
// that are always reported (a missing status counts as zero).
type grouping struct {
	prefix, table, column string
	total                 bool // also report the number of all rows, under the prefix itself
	statuses              []string
	filter                string // an extra condition, for example the kind of a wait
}

var groupings = []grouping{
	{"runs", "robotelos_engine_runs", "status", true, []string{"RUNNING", "COMPLETED", "PAUSED", "CANCELLED"}, ""},
	{"goals", "robotelos_goals", "status", true, []string{"PROPOSED", "ACTIVE", "BLOCKED", "SUSPENDED", "ACHIEVED", "ABANDONED"}, ""},
	{"waits", "robotelos_engine_waits", "status", false, []string{"OPEN", "RESOLVED", "CANCELLED"}, ""},
	// The number of all of them counts the questions asked so far: a scenario with two bookings says its second yes to the second question.
	{"waits_approval", "robotelos_engine_waits", "status", true, []string{"OPEN", "RESOLVED", "CANCELLED"}, "kind = 'APPROVAL'"},
	// A question the assistant has asked the person (kind INPUT), counted apart so that a scenario can wait for "a question is open".
	{"waits_input", "robotelos_engine_waits", "status", false, []string{"OPEN", "RESOLVED", "CANCELLED"}, "kind = 'INPUT'"},
	{"commands", "robotelos_engine_commands", "status", false, []string{"APPLIED", "REJECTED"}, ""},
}

func (g grouping) where() string {
	if g.filter == "" {
		return ""
	}
	return " AND " + g.filter
}

// Caller is who asks: the account and the participant id of their credentials, never of the request.
type Caller struct {
	Account, Participant string
}

// ErrNotFound is the answer for a conversation the caller may not count: one that does not exist,
// one of another account, and one the caller has not joined (never invited, only invited, or left)
// are told apart by nobody.
var ErrNotFound = errors.New("inspect: conversation not found")

// Conversation counts what the conversation has set in motion, for a caller who has joined it: the
// same rule as every other read of a conversation (protocol/server, requireMember). Another
// account's conversation is not there for the database (row level security); a conversation of the
// account that the caller has not joined is refused here. Both are ErrNotFound, and nothing is
// counted for them.
func (r Reader) Conversation(ctx context.Context, c Caller, conversation string) (Counts, error) {
	if c.Account == "" || c.Participant == "" {
		return nil, ErrNotFound
	}
	tx, err := r.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("inspect: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('robotelos.account_id', $1, true)`, c.Account); err != nil {
		return nil, fmt.Errorf("inspect: set account: %w", err)
	}
	var member bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM robotelos_conversation_members
		WHERE conversation_id = $1 AND participant_id = $2 AND membership = 'join')`, conversation, c.Participant).Scan(&member); err != nil {
		return nil, fmt.Errorf("inspect: check membership: %w", err)
	}
	if !member {
		return nil, ErrNotFound
	}
	out := Counts{}
	for _, g := range groupings {
		for _, s := range g.statuses {
			out[g.prefix+"_"+lower(s)] = 0
		}
		rows, err := tx.QueryContext(ctx, `SELECT `+g.column+`, count(*) FROM `+g.table+` WHERE conversation_id = $1`+g.where()+` GROUP BY 1`, conversation)
		if err != nil {
			return nil, fmt.Errorf("inspect: count %s: %w", g.table, err)
		}
		total := 0
		for rows.Next() {
			var status string
			var n int
			if err := rows.Scan(&status, &n); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("inspect: scan %s: %w", g.table, err)
			}
			total += n
			if _, reported := out[g.prefix+"_"+lower(status)]; reported {
				out[g.prefix+"_"+lower(status)] = n
			}
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("inspect: close %s: %w", g.table, err)
		}
		if g.total {
			out[g.prefix] = total
		}
	}
	if err := countWorking(ctx, tx, conversation, out); err != nil {
		return nil, err
	}
	if err := countRevisions(ctx, tx, conversation, out); err != nil {
		return nil, err
	}
	if err := countGoalsByRef(ctx, tx, conversation, out); err != nil {
		return nil, err
	}
	if err := r.countOperations(ctx, tx, conversation, out); err != nil {
		return nil, err
	}
	// A reminder belongs to the conversation of the run that made it: its idempotency key starts with the run id (a step of a capability: with
	// the id of the conversation, so that the same request in a later run is one reminder).
	var reminders int
	if err := tx.QueryRowContext(ctx, `
		SELECT count(*) FROM robotelos_reminders m
		 WHERE starts_with(m.idempotency_key, $1 || '/')
		    OR EXISTS (SELECT 1 FROM robotelos_engine_runs r WHERE r.conversation_id = $1 AND m.idempotency_key LIKE r.run_id || '/%')`, conversation).
		Scan(&reminders); err != nil {
		return nil, fmt.Errorf("inspect: count reminders: %w", err)
	}
	out["reminders"] = reminders
	return out, nil
}

// operationStates are the states of an operation that are always reported for a named capability.
var operationStates = []string{"AUTHORIZED", "DISPATCHING", "SUCCEEDED", "FAILED", "UNKNOWN", "CANCELLED"}

// countRevisions reports how often the plans of the conversation's runs were revised. A run starts
// at revision 1, so the revisions are what lies above it.
func countRevisions(ctx context.Context, tx *sql.Tx, conversation string, out Counts) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(sum(plan_revision - 1), 0) FROM robotelos_engine_runs WHERE conversation_id = $1`, conversation).Scan(&n); err != nil {
		return fmt.Errorf("inspect: count plan revisions: %w", err)
	}
	out["plan_revisions"] = n
	return nil
}

// countOperations reports the operations on capabilities by capability and state, as
// operations_<capability with dots as underscores>_<state>. It counts; it never reads an input or a result.
func (r Reader) countOperations(ctx context.Context, tx *sql.Tx, conversation string, out Counts) error {
	for _, c := range r.Capabilities {
		for _, s := range operationStates {
			out[operationKey(c, s)] = 0
		}
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT o.capability, o.state, count(*) FROM robotelos_engine_operations o
		  JOIN robotelos_engine_runs r ON r.run_id = o.run_id
		 WHERE r.conversation_id = $1 AND o.kind = 'capability' GROUP BY 1, 2`, conversation)
	if err != nil {
		return fmt.Errorf("inspect: count operations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var capability, state string
		var n int
		if err := rows.Scan(&capability, &state, &n); err != nil {
			return fmt.Errorf("inspect: scan operations: %w", err)
		}
		out[operationKey(capability, state)] = n
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("inspect: read operations: %w", err)
	}
	return nil
}

func operationKey(capability, state string) string {
	return "operations_" + strings.NewReplacer(".", "_", "-", "_").Replace(capability) + "_" + lower(state)
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// Handler serves GET requests for one conversation as JSON: {"conversation": id, "counts": {...}}.
// authenticate says who the caller is, account and participant, from their credentials (and false
// when they have none that is valid): neither is ever taken from the request. The caller counts only
// a conversation of their account that they have joined; any other answers 404 exactly like one that
// does not exist, never with zeros, so that the id of someone else's conversation cannot be probed
// and a test cannot mistake a refusal for "nothing happened". Mount it where the id is the path
// value "id".
func Handler(r Reader, authenticate func(*http.Request) (Caller, bool)) http.Handler {
	requests, _ := r.Telemetry.MeterOf(obs.ScopeGate).Int64Counter("robotelos.inspect.requests",
		metric.WithDescription("Requests to the inspection of a conversation, by result"), metric.WithUnit("{request}"))
	count := func(req *http.Request, result string) {
		requests.Add(req.Context(), 1, metric.WithAttributes(obs.KeyResult.String(result)))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		caller, ok := authenticate(req)
		if !ok || caller.Account == "" || caller.Participant == "" {
			count(req, "unauthorized")
			w.Header().Set("WWW-Authenticate", `Bearer realm="robotelos"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		id := req.PathValue("id")
		counts, err := r.Conversation(req.Context(), caller, id)
		if errors.Is(err, ErrNotFound) {
			count(req, "not_found")
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if err != nil {
			count(req, "error")
			http.Error(w, "the conversation could not be counted", http.StatusInternalServerError)
			return
		}
		count(req, "ok")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{"conversation": id, "counts": counts})
	})
}

// countGoalsByRef says which goal is in which state, for the goals of the conversation: goal_g<n>_<status> is 1, where g<n> is the ref of the
// run that works for the goal (the n-th run of the conversation, the same label as engine.OpenWorkItems gives). A conversation that holds
// several goals is judged goal by goal this way; nothing but the ref and the state is reported.
func countGoalsByRef(ctx context.Context, tx *sql.Tx, conversation string, out Counts) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT n.rank, g.status
		  FROM (SELECT goal_id, row_number() OVER (ORDER BY created_at, run_id) AS rank FROM robotelos_engine_runs WHERE conversation_id = $1) n
		  JOIN robotelos_goals g ON g.goal_id = n.goal_id
		 ORDER BY n.rank`, conversation)
	if err != nil {
		return fmt.Errorf("inspect: count the goals by ref: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rank int
		var status string
		if err := rows.Scan(&rank, &status); err != nil {
			return fmt.Errorf("inspect: scan a goal: %w", err)
		}
		out["goal_g"+strconv.Itoa(rank)+"_"+lower(status)] = 1
	}
	return rows.Err()
}
