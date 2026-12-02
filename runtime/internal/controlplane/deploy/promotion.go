// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Promotion states. Approval is not success: an approved promotion is applying until the
// fleets observe the release healthy, and can still fail to converge.
const (
	PromotionAwaitingApproval = "awaiting_approval"
	PromotionApplying         = "applying"
	PromotionSucceeded        = "succeeded"
	PromotionFailed           = "failed"
	PromotionRejected         = "rejected"
	PromotionCancelled        = "cancelled"
)

// PromotionInput asks to move the version running in From to To.
type PromotionInput struct {
	AgentID       string
	VersionNumber int
	From, To      string
	// ExpectedTargetGeneration is the generation of the target the requester saw (0: none).
	ExpectedTargetGeneration int64
	// Strategy and Paused say how the version reaches the target once approved; the zero value is
	// immediate. A canary or blue/green runs next to what the target already serves.
	Strategy Strategy
	Paused   bool
}

// Promotion is the workflow object of a promotion.
type Promotion struct {
	ID      string
	AgentID string
	// ReleaseID is the id of the agent release as the API shows it (agent_versions.id).
	ReleaseID                string
	Digest                   string
	VersionNumber            int
	From, To                 string
	ExpectedTargetGeneration int64
	State                    string
	RequiresApproval         bool
	// Approvals is how many people approved so far; ApprovalsNeeded how many the environment asks for
	// now (0 when it asks for none).
	Approvals, ApprovalsNeeded int
	RequestedBy                string
	FailureReason              string
	DeploymentID               string
	CreatedAt                  time.Time
	// Strategy and Paused are how the version reaches the target when approved.
	Strategy Strategy
	Paused   bool
}

// EvaluationInput records gate evidence for a release as it ran in an environment.
type EvaluationInput struct {
	AgentID       string
	VersionNumber int
	Environment   string
	Name          string
	Passed        bool
	Evidence      map[string]any
}

// Evaluation is a stored piece of evidence.
type Evaluation struct{ ID string }

// RecordEvaluation stores the result of an evaluation of the exact release digest.
func (s *Service) RecordEvaluation(ctx context.Context, actor core.Actor, in EvaluationInput) (Evaluation, error) {
	if in.Name == "" {
		return Evaluation{}, core.Errorf(core.ErrInvalid, "an evaluation needs a name")
	}
	var out Evaluation
	err := core.InTx(ctx, s.pool, actor, core.PermEvaluationsRecord, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, in.Environment)
		if err != nil {
			return err
		}
		v, err := loadVersion(ctx, tx, in.AgentID, in.VersionNumber)
		if err != nil {
			return err
		}
		evidence, _ := json.Marshal(in.Evidence)
		if in.Evidence == nil {
			evidence = []byte("{}")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO evaluation_results (account_id, release_id, environment_id, name, passed, release_digest, evidence, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id::text`, actor.AccountID, v.releaseID, env.id, in.Name, in.Passed, v.digest, evidence, actor.UserID).Scan(&out.ID); err != nil {
			return fmt.Errorf("record evaluation: %w", err)
		}
		return core.Audit(ctx, tx, actor, "evaluation.record", "agent", in.AgentID, map[string]any{"name": in.Name, "passed": in.Passed, "digest": v.digest})
	})
	return out, err
}

// allowedNext reports whether a promotion from one environment to another follows the path:
// dev to stg when stg is enabled, dev straight to prod when it is not, stg to prod.
func allowedNext(from, to string, stgEnabled bool) bool {
	switch {
	case from == "dev" && to == "stg":
		return stgEnabled
	case from == "dev" && to == "prod":
		return !stgEnabled
	case from == "stg" && to == "prod":
		return stgEnabled
	}
	return false
}

// requestPromotion asks to move the version that runs in From to To. The version must be
// what From serves now, the gates of the target must be met, and the target must still be at
// the generation the requester saw. A target without an approval gate is changed at once.
func (s *Service) requestPromotion(ctx context.Context, actor core.Actor, in PromotionInput) (Promotion, error) {
	var out Promotion
	err := core.InTx(ctx, s.pool, actor, core.PermPromotionsRequest, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, err = s.requestPromotionTx(ctx, tx, actor, in)
		return err
	})
	return out, err
}

// requestPromotionTx is RequestPromotion inside the caller's transaction, so that applying a
// rollout to a gated environment can derive its promotion atomically.
func (s *Service) requestPromotionTx(ctx context.Context, tx pgx.Tx, actor core.Actor, in PromotionInput) (Promotion, error) {
	strategy, err := in.Strategy.normalize(in.Paused)
	if err != nil {
		return Promotion{}, err
	}
	in.Strategy = strategy
	from, err := loadEnv(ctx, tx, in.From)
	if err != nil {
		return Promotion{}, err
	}
	to, err := loadEnv(ctx, tx, in.To)
	if err != nil {
		return Promotion{}, err
	}
	var stgEnabled bool
	if err := tx.QueryRow(ctx, `SELECT enabled FROM environments WHERE environment_name = 'stg'`).Scan(&stgEnabled); err != nil {
		return Promotion{}, fmt.Errorf("read staging state: %w", err)
	}
	if !allowedNext(from.name, to.name, stgEnabled) {
		return Promotion{}, core.Errorf(core.ErrFailedPrecondition, "a promotion from %s to %s does not follow the promotion path of this account", from.name, to.name)
	}
	if !to.enabled {
		return Promotion{}, core.Errorf(core.ErrFailedPrecondition, "%s is not enabled for this account", to.name)
	}
	v, err := loadVersion(ctx, tx, in.AgentID, in.VersionNumber)
	if err != nil {
		return Promotion{}, err
	}
	if v.preview {
		return Promotion{}, core.Errorf(core.ErrFailedPrecondition, "release %d is a preview, a test build of a draft, and cannot be promoted: publish it first", v.number)
	}
	src, ok, err := currentActive(ctx, tx, in.AgentID, from.id)
	if err != nil {
		return Promotion{}, fmt.Errorf("read source: %w", err)
	}
	if !ok || src.State != "ACTIVE" || src.ReleaseID != v.releaseID {
		return Promotion{}, core.Errorf(core.ErrFailedPrecondition, "release %d is not what %s serves now; only what runs in the source can be promoted", v.number, from.name)
	}
	if to.requiresEvaluation {
		var passed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM evaluation_results WHERE release_id = $1 AND release_digest = $2 AND passed AND environment_id = $3)
			AND NOT EXISTS (SELECT 1 FROM evaluation_results e WHERE e.release_id = $1 AND e.release_digest = $2 AND e.environment_id = $3 AND NOT e.passed
				AND e.created_at >= COALESCE((SELECT max(created_at) FROM evaluation_results WHERE release_id = $1 AND release_digest = $2 AND environment_id = $3 AND passed), 'epoch'))`,
			v.releaseID, v.digest, from.id).Scan(&passed); err != nil {
			return Promotion{}, fmt.Errorf("check evaluations: %w", err)
		}
		if !passed {
			return Promotion{}, core.Errorf(core.ErrFailedPrecondition, "promotion to %s needs a passing evaluation of this release in %s", to.name, from.name)
		}
	}
	if err := lockTarget(ctx, tx, in.AgentID, to.id); err != nil {
		return Promotion{}, err
	}
	cur, exists, err := currentActive(ctx, tx, in.AgentID, to.id)
	if err != nil {
		return Promotion{}, fmt.Errorf("read target: %w", err)
	}
	var generation int64
	if exists {
		generation = cur.Generation
	}
	if generation != in.ExpectedTargetGeneration {
		return Promotion{}, core.NewVersionConflict("environment "+to.name, generation, in.ExpectedTargetGeneration, "%s is at generation %d, not %d: reload and request again", to.name, generation, in.ExpectedTargetGeneration)
	}
	if in.Strategy.progressive() && (!exists || cur.State != "ACTIVE" || cur.ReleaseID == v.releaseID) {
		return Promotion{}, core.Errorf(core.ErrFailedPrecondition, "%s has no other stable release to run release %d next to: promote it without a strategy first", to.name, v.number)
	}
	needsApproval := to.requiresApproval
	state := PromotionApplying
	if needsApproval {
		state = PromotionAwaitingApproval
	}
	p := Promotion{
		AgentID: in.AgentID, ReleaseID: v.versionID, Digest: v.digest, VersionNumber: v.number, From: from.name, To: to.name,
		ExpectedTargetGeneration: generation, State: state, RequiresApproval: needsApproval, RequestedBy: actor.UserID,
		Strategy: in.Strategy, Paused: in.Paused,
	}
	if err := tx.QueryRow(ctx, `INSERT INTO promotion_requests (account_id, agent_id, release_id, source_environment_id, target_environment_id,
			expected_target_generation, state, requires_approval, requested_by, strategy) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb) RETURNING id::text, created_at`,
		actor.AccountID, in.AgentID, v.releaseID, from.id, to.id, generation, state, needsApproval, actor.UserID, encodeStrategy(in.Strategy, in.Paused)).Scan(&p.ID, &p.CreatedAt); err != nil {
		return Promotion{}, fmt.Errorf("record promotion: %w", err)
	}
	if err := core.AppendOutbox(ctx, tx, actor.AccountID, "promotion.requested", map[string]any{"promotionId": p.ID, "agentId": in.AgentID, "from": from.name, "to": to.name, "digest": v.digest}); err != nil {
		return Promotion{}, err
	}
	if err := core.Audit(ctx, tx, actor, "promotion.request", "promotion", p.ID, map[string]any{"agentId": in.AgentID, "from": from.name, "to": to.name, "digest": v.digest}); err != nil {
		return Promotion{}, err
	}
	if !needsApproval {
		d, err := activate(ctx, tx, actor, promotionActivation(p, to, v, generation))
		if err != nil {
			return Promotion{}, err
		}
		p.DeploymentID = d.ID
		if _, err := tx.Exec(ctx, `UPDATE promotion_requests SET deployment_id = $2, updated_at = now() WHERE id = $1`, p.ID, d.ID); err != nil {
			return Promotion{}, fmt.Errorf("link deployment: %w", err)
		}
	}
	return p, nil
}

const promotionSelect = `SELECT p.id::text, p.agent_id::text, v.id::text, r.digest, v.version, se.environment_name, te.environment_name,
		p.expected_target_generation, p.state, p.requires_approval, p.requested_by::text, COALESCE(p.failure_reason, ''), COALESCE(p.deployment_id::text, ''), p.created_at,
		(SELECT count(*) FROM promotion_approvals a WHERE a.promotion_id = p.id AND a.decision = 'approved')::int,
		CASE WHEN p.requires_approval THEN te.promotion_min_approvals ELSE 0 END, p.strategy
	FROM promotion_requests p JOIN agent_releases r ON r.id = p.release_id JOIN agent_versions v ON v.id = r.agent_version_id
	JOIN environments se ON se.id = p.source_environment_id JOIN environments te ON te.id = p.target_environment_id`

func scanPromotion(row pgx.Row) (Promotion, error) {
	var p Promotion
	var strategy []byte
	err := row.Scan(&p.ID, &p.AgentID, &p.ReleaseID, &p.Digest, &p.VersionNumber, &p.From, &p.To, &p.ExpectedTargetGeneration, &p.State,
		&p.RequiresApproval, &p.RequestedBy, &p.FailureReason, &p.DeploymentID, &p.CreatedAt, &p.Approvals, &p.ApprovalsNeeded, &strategy)
	if err != nil {
		return p, err
	}
	p.Strategy, p.Paused, err = decodeStrategy(strategy)
	return p, err
}

// promotionActivation is what an approved promotion writes: the version as the stable release of
// the target, or as its candidate when the promotion carries a canary or blue/green.
func promotionActivation(p Promotion, to envRow, v versionRow, expected int64) activation {
	a := activation{agentID: p.AgentID, env: to, version: v, kind: "promotion", expected: expected, promotionID: p.ID}
	if p.Strategy.progressive() {
		a.candidate, a.strategy, a.paused = true, p.Strategy, p.Paused
	}
	return a
}

func loadPromotion(ctx context.Context, tx pgx.Tx, id string, lock bool) (Promotion, error) {
	if !core.IsUUID(id) {
		return Promotion{}, core.Errorf(core.ErrNotFound, "promotion does not exist")
	}
	q := promotionSelect + ` WHERE p.id = $1`
	if lock {
		q += ` FOR UPDATE OF p`
	}
	p, err := scanPromotion(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Promotion{}, core.Errorf(core.ErrNotFound, "promotion does not exist")
	}
	if err != nil {
		return Promotion{}, fmt.Errorf("load promotion: %w", err)
	}
	return p, nil
}

// GetPromotion returns one promotion of the account.
func (s *Service) GetPromotion(ctx context.Context, actor core.Actor, id string) (Promotion, error) {
	var p Promotion
	err := core.InTx(ctx, s.pool, actor, core.PermPromotionsRead, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		p, err = loadPromotion(ctx, tx, id, false)
		return err
	})
	return p, err
}

// ListPromotions lists an agent's promotions, newest first.
func (s *Service) ListPromotions(ctx context.Context, actor core.Actor, agentID string, limit int) ([]Promotion, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	// An empty agent lists the promotions of every agent the account can read (row level security
	// limits the rows to the account); a given agent must be a well-formed id.
	if agentID != "" && !core.IsUUID(agentID) {
		return nil, core.Errorf(core.ErrInvalid, "%q is not an agent id", agentID)
	}
	var out []Promotion
	err := core.InTx(ctx, s.pool, actor, core.PermPromotionsRead, func(ctx context.Context, tx pgx.Tx) error {
		out = nil
		rows, err := tx.Query(ctx, promotionSelect+` WHERE ($1 = '' OR p.agent_id = NULLIF($1, '')::uuid) ORDER BY p.created_at DESC LIMIT $2`, agentID, limit)
		if err != nil {
			return fmt.Errorf("list promotions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			p, err := scanPromotion(rows)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// approvePromotion records an approval of the exact release digest and applies the promotion.
// The requester cannot approve their own request. If the target changed since the request,
// the promotion fails and the target is left alone.
func (s *Service) approvePromotion(ctx context.Context, actor core.Actor, id, comment string) (Promotion, error) {
	var out Promotion
	var failure error
	err := core.InTx(ctx, s.pool, actor, core.PermPromotionsReview, func(ctx context.Context, tx pgx.Tx) error {
		failure = nil
		p, err := loadPromotion(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if p.State != PromotionAwaitingApproval {
			return core.Errorf(core.ErrFailedPrecondition, "the promotion is %s, not awaiting approval", p.State)
		}
		if p.RequestedBy == actor.UserID {
			return core.Errorf(core.ErrForbidden, "the requester cannot approve their own promotion")
		}
		to, err := loadEnv(ctx, tx, p.To)
		if err != nil {
			return err
		}
		if err := requireApproverRole(ctx, tx, actor, to); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO promotion_approvals (promotion_id, account_id, approver_id, decision, release_digest, comment)
			VALUES ($1, $2, $3, 'approved', $4, NULLIF($5, ''))`, p.ID, actor.AccountID, actor.UserID, p.Digest, comment); err != nil {
			if core.PgCode(err) == "23505" {
				return core.Errorf(core.ErrFailedPrecondition, "this approver has already decided")
			}
			return fmt.Errorf("record approval: %w", err)
		}
		var approved int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM promotion_approvals WHERE promotion_id = $1 AND decision = 'approved'`, p.ID).Scan(&approved); err != nil {
			return fmt.Errorf("count approvals: %w", err)
		}
		p.Approvals, p.ApprovalsNeeded = approved, to.minApprovals
		if approved < to.minApprovals {
			// Not enough people yet: the promotion keeps waiting and nothing changes.
			out = p
			return core.Audit(ctx, tx, actor, "promotion.approve", "promotion", p.ID, map[string]any{"agentId": p.AgentID, "digest": p.Digest, "approvals": approved, "needed": to.minApprovals})
		}
		v := versionRow{versionID: p.ReleaseID, digest: p.Digest, number: p.VersionNumber}
		if err := tx.QueryRow(ctx, `SELECT id::text FROM agent_releases WHERE agent_version_id = $1`, p.ReleaseID).Scan(&v.releaseID); err != nil {
			return fmt.Errorf("read release: %w", err)
		}
		d, err := activate(ctx, tx, actor, promotionActivation(p, to, v, p.ExpectedTargetGeneration))
		if errors.Is(err, core.ErrConflict) {
			// The target moved while the request waited. Record why and leave the target alone.
			failure = err
			p.State, p.FailureReason = PromotionFailed, "the target changed after the request was made"
			_, uerr := tx.Exec(ctx, `UPDATE promotion_requests SET state = 'failed', failure_reason = $2, updated_at = now() WHERE id = $1`, p.ID, p.FailureReason)
			out = p
			if uerr != nil {
				return fmt.Errorf("record the failed promotion: %w", uerr)
			}
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE promotion_requests SET state = 'applying', deployment_id = $2, updated_at = now() WHERE id = $1`, p.ID, d.ID); err != nil {
			return fmt.Errorf("update promotion: %w", err)
		}
		p.State, p.DeploymentID = PromotionApplying, d.ID
		out = p
		return core.Audit(ctx, tx, actor, "promotion.approve", "promotion", p.ID, map[string]any{"agentId": p.AgentID, "digest": p.Digest, "approvals": approved, "needed": to.minApprovals})
	})
	if err != nil {
		return Promotion{}, err
	}
	if failure != nil {
		return out, failure
	}
	return out, nil
}

// RejectPromotion records a rejection; the target is not changed.
func (s *Service) rejectPromotion(ctx context.Context, actor core.Actor, id, comment string) (Promotion, error) {
	var out Promotion
	err := core.InTx(ctx, s.pool, actor, core.PermPromotionsReview, func(ctx context.Context, tx pgx.Tx) error {
		p, err := loadPromotion(ctx, tx, id, true)
		if err != nil {
			return err
		}
		to, err := loadEnv(ctx, tx, p.To)
		if err != nil {
			return err
		}
		if err := requireApproverRole(ctx, tx, actor, to); err != nil {
			return err
		}
		if p.State != PromotionAwaitingApproval {
			return core.Errorf(core.ErrFailedPrecondition, "the promotion is %s, not awaiting approval", p.State)
		}
		if p.RequestedBy == actor.UserID {
			return core.Errorf(core.ErrForbidden, "the requester cannot decide their own promotion")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO promotion_approvals (promotion_id, account_id, approver_id, decision, release_digest, comment)
			VALUES ($1, $2, $3, 'rejected', $4, NULLIF($5, ''))`, p.ID, actor.AccountID, actor.UserID, p.Digest, comment); err != nil {
			return fmt.Errorf("record rejection: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE promotion_requests SET state = 'rejected', updated_at = now() WHERE id = $1`, p.ID); err != nil {
			return fmt.Errorf("update promotion: %w", err)
		}
		p.State = PromotionRejected
		out = p
		return core.Audit(ctx, tx, actor, "promotion.reject", "promotion", p.ID, map[string]any{"agentId": p.AgentID, "digest": p.Digest})
	})
	return out, err
}

// CancelPromotion lets the requester withdraw a promotion that is still waiting.
func (s *Service) cancelPromotion(ctx context.Context, actor core.Actor, id string) (Promotion, error) {
	var out Promotion
	err := core.InTx(ctx, s.pool, actor, core.PermPromotionsRequest, func(ctx context.Context, tx pgx.Tx) error {
		p, err := loadPromotion(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if p.RequestedBy != actor.UserID {
			return core.Errorf(core.ErrForbidden, "only the requester can cancel a promotion")
		}
		if p.State != PromotionAwaitingApproval {
			return core.Errorf(core.ErrFailedPrecondition, "the promotion is %s and cannot be cancelled", p.State)
		}
		if _, err := tx.Exec(ctx, `UPDATE promotion_requests SET state = 'cancelled', updated_at = now() WHERE id = $1`, p.ID); err != nil {
			return fmt.Errorf("update promotion: %w", err)
		}
		p.State = PromotionCancelled
		out = p
		return core.Audit(ctx, tx, actor, "promotion.cancel", "promotion", p.ID, map[string]any{"agentId": p.AgentID})
	})
	return out, err
}

// requireApproverRole checks that the actor's role is one the environment names as an approver. The
// permission promotions.review is necessary and not sufficient: an environment can be stricter.
func requireApproverRole(ctx context.Context, tx pgx.Tx, actor core.Actor, env envRow) error {
	var role string
	if actor.ClaimedRole != "" {
		role = actor.ClaimedRole
	} else if err := tx.QueryRow(ctx, `SELECT account_role FROM accounts_memberships WHERE user_id = $1 AND account_id = $2`, actor.UserID, actor.AccountID).Scan(&role); err != nil {
		return core.Errorf(core.ErrForbidden, "the caller is not a member of this account")
	}
	if !slices.Contains(env.approverRoles, role) {
		return core.Errorf(core.ErrForbidden, "the role %s may not decide promotions to %s: the approver roles are %s", role, env.name, strings.Join(env.approverRoles, ", "))
	}
	return nil
}
