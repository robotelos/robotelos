// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A plan is admitted once, and its steps fire later: after a wait, a watch or a standing schedule, hours or days after the account was
// checked. Before a capability is sent the engine asks again, with what holds now: does the policy still allow the account to use it,
// and is it still the capability that the plan was made for? An Operation that fails either is FAILED with a code of its own and is never
// sent: nothing was done, no alternative is tried, and the person is told why.

// The codes of an Operation that was refused at the moment it was to be sent.
const (
	codeNotAllowed        = "NOT_ALLOWED"        // the policy no longer lets the account use the capability
	codeCapabilityChanged = "CAPABILITY_CHANGED" // the capability is no longer offered, its version is not the one the plan was made for, or it asks for a yes that the plan did not
	codePolicyUnreadable  = "POLICY_UNREADABLE"  // the policy gave no answer for policyPatience, which is no permission (robotelos/robotelos#411)
	codeApprovalWithdrawn = "APPROVAL_WITHDRAWN" // the allowance that approved the step was revoked, is over, or does not cover the input as sent
)

// policyPatience is how long an Operation waits for a policy that gives no answer before it is refused.
const policyPatience = time.Minute

// errNoRuling marks an error of runPolicy that is no refusal: the rules or the release could not be read. Whoever plans tries again later;
// telling the person that they may not would be wrong.
var errNoRuling = errors.New("the policy gave no answer")

// runPolicy asks the policy of the engine for a run: it adds the person the run acts for and the tool that carries the capability out.
// It refuses a tool-carried capability that the release of the run does not pin.
type runPolicy struct {
	e  *Engine
	st *runState
}

// Authorize implements taskplanner.Policy.
func (p runPolicy) Authorize(ctx context.Context, q taskplanner.Question) (taskplanner.Ruling, error) {
	if !p.e.toolCarried(q.Capability) {
		return p.ask(ctx, q, nil)
	}
	carried, err := p.e.carriedFor(ctx, p.st, q.Capability)
	if errors.Is(err, errNotPinned) {
		return taskplanner.Ruling{}, taskplanner.ErrNotAuthorized
	}
	if err != nil {
		return taskplanner.Ruling{}, fmt.Errorf("%w: read the pin of %s: %w", errNoRuling, q.Capability, err)
	}
	return p.ask(ctx, q, carried)
}

// ask is Authorize with the pin that was read already.
func (p runPolicy) ask(ctx context.Context, q taskplanner.Question, carried *Carried) (taskplanner.Ruling, error) {
	q.Account, q.Principal = p.st.Account, p.st.Request.Origin.Principal
	if carried != nil {
		q.Server, q.Tool = carried.Pin.ServerID, carried.Pin.Tool
	}
	ruling, err := p.e.cfg.Policy.Authorize(ctx, q)
	if err != nil && !errors.Is(err, taskplanner.ErrNotAuthorized) {
		err = fmt.Errorf("%w: %w", errNoRuling, err)
	}
	return ruling, err
}

// asksPolicy says whether the policy is asked about the Operation before it is sent: every capability of a plan, and neither what is told
// to the person nor a model call.
func asksPolicy(st *runState, o op) bool {
	return st.Plan != nil && o.Kind == "capability" && o.Capability != ReportCapability && o.Capability != ProgressCapability
}

// fireGate says whether the Operation may be sent now: an empty code when it may, or the code of the refusal, and the rule that said so.
// An error means that the answer could not be had: nothing was sent, and the engine tries again until policyPatience is over. sender is
// what carries the Operation out: the policy is asked about the very pin that is sent, and not at all when there is none to send.
func (e *Engine) fireGate(ctx context.Context, st *runState, o op, sender carrier) (string, taskplanner.Ruling, error) {
	var ruling taskplanner.Ruling
	if !asksPolicy(st, o) {
		return "", ruling, nil
	}
	def, ok := e.cfg.Catalog.Lookup(o.Capability)
	if !ok {
		return codeCapabilityChanged, ruling, nil
	}
	if sender.err == nil {
		var err error
		ruling, err = runPolicy{e: e, st: st}.ask(ctx, taskplanner.Question{Capability: o.Capability, Class: def.Kind}, sender.carried)
		switch {
		case err == nil:
		case errors.Is(err, taskplanner.ErrNotAuthorized):
			return codeNotAllowed, ruling, nil
		case o.Age >= policyPatience:
			e.log.Error("a step was refused because the policy gives no answer", "run", st.ID, "op", o.Key, "capability", o.Capability, "error", err)
			return codePolicyUnreadable, ruling, nil
		default:
			return "", ruling, fmt.Errorf("engine: ask the policy about %s: %w", o.Capability, err)
		}
	}
	for _, pin := range st.Plan.Pins {
		if pin.Capability == o.Capability && pin.Version != def.Version {
			return codeCapabilityChanged, ruling, nil
		}
	}
	if lacksYes(st, o, def) {
		e.log.Warn("an operation without the person's yes was not sent", "run", st.ID, "op", o.Key, "capability", o.Capability)
		return codeCapabilityChanged, ruling, nil
	}
	return "", ruling, nil
}

// carrier is what carries an Operation out: the pin of a tool-carried capability, or why it has none; both empty for compiled-in code.
type carrier struct {
	carried *Carried
	err     error
}

// carrierOf reads the pin once for the question to the policy and for the call, so that what was admitted is what is sent.
func (e *Engine) carrierOf(ctx context.Context, st *runState, o op) carrier {
	if o.Kind != "capability" || !e.toolCarried(o.Capability) {
		return carrier{}
	}
	carried, err := e.carriedFor(ctx, st, o.Capability)
	return carrier{carried: carried, err: err}
}

// lacksYes says whether the Operation of a plan needs a yes that nobody gave.
func lacksYes(st *runState, o op, def taskplanner.CapabilityDef) bool {
	return st.Plan != nil && o.Kind == "capability" && o.Capability != ReportCapability && o.Capability != ProgressCapability &&
		def.AsksFirst(st.Request.unattended()) && !approvedToSend(st, o)
}

// approvedToSend says whether a yes that still holds was given for exactly this Operation, by the person or by an allowance. The behavior
// tree asks before it lets a step run; this is the check that does not depend on the plan: a plan that was stored before its capability
// asked for a yes, or that lost the mark on the way, sends nothing (robotelos/robotelos#874).
func approvedToSend(st *runState, o op) bool {
	for _, a := range st.Approvals {
		if a.state() == taskplanner.ApprovalApproved && a.authorizedOpKey() == strings.TrimSuffix(baseKey(o.Key), againSuffix) { // a cancel sent again is under its yes (again.go)
			return true
		}
	}
	return false
}

// refusal is a refusal of the gate that was found inside a commit.
type refusal struct{ code string }

func (r *refusal) Error() string { return "engine: refused at fire: " + r.code }

// lastGate is the check that is made inside the commit that marks the Operation DISPATCHING: the allowance that approved the step is
// locked there, so that a revoke that commits first is seen and one that comes after waits for this commit. What the policy and the
// catalogue say is read before; a change of those that commits between the read and the send is the window that is left (documented in
// the plan).
func (e *Engine) lastGate(st *runState, o op) func(tx *sql.Tx) (string, error) {
	if !asksPolicy(st, o) {
		return nil
	}
	node := nodeOfOp(st, o)
	if node == "" {
		return nil
	}
	if _, asked := st.Approvals["await:"+strings.TrimPrefix(node, "cap:")]; !asked {
		return nil // no approval was asked for the step, so none was given by an allowance
	}
	return func(tx *sql.Tx) (string, error) {
		covers, err := e.allowanceStillCovers(context.Background(), tx, st, o, "await:"+strings.TrimPrefix(node, "cap:"), true)
		if err != nil {
			return "", err
		}
		if !covers {
			return codeApprovalWithdrawn, nil
		}
		return "", nil
	}
}

// nodeOfOp is the node of the plan that an Operation belongs to, empty when it belongs to none.
func nodeOfOp(st *runState, o op) string {
	base := strings.TrimSuffix(baseKey(o.Key), againSuffix)
	for _, s := range st.Plan.Steps {
		if opKeyFor(st.Plan, "cap:"+s.Key) == base {
			return "cap:" + s.Key
		}
	}
	return ""
}

// refuseUnsent settles an AUTHORIZED Operation that the gate refused as FAILED with the code, in a commit fenced by the epoch, and wakes
// the run. The error text is the code: the person is told by the narrator, not by this word.
// Without a ruling the rule of the last send stays recorded, as in markDispatchingGated.
func (e *Engine) refuseUnsent(ctx context.Context, st *runState, o op, code string, ruling taskplanner.Ruling) error {
	err := e.fenceOnly(ctx, st, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			UPDATE robotelos_engine_operations SET state = 'FAILED', error = $4, outcome_code = $4,
			       policy_rule = CASE WHEN $5 = '' THEN policy_rule ELSE $5 END, policy_version = CASE WHEN $5 = '' THEN policy_version ELSE $6 END, updated_at = now()
			 WHERE run_id = $1 AND op_key = $2 AND state = 'AUTHORIZED' AND attempt = $3`, st.ID, o.Key, o.Attempt, code, ruling.Rule, ruling.Version)
		if err != nil {
			return fmt.Errorf("refuse the operation: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("refuse the operation: %w", err)
		} else if n == 0 {
			return errStale
		}
		if _, err := tx.ExecContext(ctx, `UPDATE robotelos_engine_runs SET fact_seq = fact_seq + 1, wake_at = now(), updated_at = now() WHERE run_id = $1`, st.ID); err != nil {
			return fmt.Errorf("engine: wake %s: %w", st.ID, err)
		}
		return nil
	})
	if err == nil {
		e.tel.operation(ctx, o.Capability, "refused_at_fire")
	}
	return err
}

// refusedAtFire is the code of the first Operation of the run that the gate refused, empty when none was. A reading that belongs to a
// step (whether a request was confirmed, whether a cancel was refused) counts as its step does.
func refusedAtFire(st *runState) string {
	for _, k := range sortedOpKeys(st.Ops) {
		o := st.Ops[k]
		if o.State != steps.StateFailed || !refusedCode(o.OutcomeCode) {
			continue
		}
		step := op{Key: strings.TrimSuffix(stepOpKey(o.Key), earlySuffix)}
		if st.Plan == nil || nodeOfOp(st, step) != "" {
			return o.OutcomeCode
		}
	}
	return ""
}

// refusedCode says whether the code is one of the gate.
func refusedCode(code string) bool {
	return code == codeNotAllowed || code == codePolicyUnreadable || code == codeCapabilityChanged || code == codeApprovalWithdrawn
}

func sortedOpKeys(ops map[string]op) []string {
	keys := make([]string, 0, len(ops))
	for k := range ops {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}
