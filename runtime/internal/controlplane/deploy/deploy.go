// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package deploy owns what is active where: it assigns an immutable release to an
// environment (the desired state, with a generation that fleets observe), keeps the
// deployment history, rolls back to a known-good release, and runs promotions between
// environments with their evaluation gate and approval. It never writes observed state;
// fleets report that, and Status reads it.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// Service is the deployment and promotion service, over the restricted application role.
type Service struct {
	pool *pgxpool.Pool
}

// Option configures New.
type Option func(*Service)

// New constructs the service over the restricted application role (robotelos_app).
func New(pool *pgxpool.Pool, opts ...Option) (*Service, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required")
	}
	s := &Service{pool: pool}
	for _, o := range opts {
		o(s)
	}
	return s, nil
}

// Environment is one deployment target of an account.
type Environment struct {
	ID      string
	Name    string
	Type    string
	Label   string
	Enabled bool
	// The promotion policy of this environment: what it takes to move a version in.
	PromotionRequiresEvaluation bool
	PromotionRequiresApproval   bool
	PromotionApproverRoles      []string
	PromotionMinApprovals       int
	// ProgressDeadline is how long a deployment may stay Degraded before it fails; 0 fails at once.
	ProgressDeadline time.Duration
	// Version is the lock of the environment: a change names the version it was built on.
	Version int
}

// PromotionPolicy is what it takes to move a version into an environment.
type PromotionPolicy struct {
	// RequireEvaluation needs a passing evaluation of the release in the previous environment.
	RequireEvaluation bool
	// RequireApproval makes a promotion wait for people to approve it.
	RequireApproval bool
	// ApproverRoles are the roles whose members may approve or reject. A role must also hold promotions.review.
	ApproverRoles []string
	// MinApprovals is how many different people must approve; one rejection ends a waiting promotion.
	MinApprovals int
	// ProgressDeadline is how long a deployment may stay Degraded before it fails, up to a day; 0 fails at once.
	ProgressDeadline time.Duration
}

// Active is what an environment serves for one agent: the desired state.
type Active struct {
	AgentID       string
	Environment   string
	VersionID     string
	VersionNumber int
	ReleaseID     string
	Digest        string
	Generation    int64
	State         string
	UpdatedAt     time.Time
	// Candidate is the version served next to the stable one, if any, and how (ADR 0018, decision 16).
	CandidateVersionNumber int
	CandidateReleaseID     string
	Strategy               Strategy
	CurrentStep            int
	Paused                 bool
	StepStartedAt          time.Time
	// CandidateDigest is the digest of the candidate release, empty without a candidate.
	CandidateDigest string
}

// desiredSplit is the candidate and share a fleet must report having applied.
func (a Active) desiredSplit() DesiredSplit {
	if !a.hasCandidate() || a.State != "ACTIVE" {
		return DesiredSplit{}
	}
	sp := a.Strategy.splitAt(a.CurrentStep)
	if sp == nil {
		return DesiredSplit{}
	}
	return DesiredSplit{CandidateDigest: a.CandidateDigest, Percent: sp.Percent}
}

func (a Active) hasCandidate() bool { return a.CandidateReleaseID != "" }

// Deployment is one entry of the deployment history.
type Deployment struct {
	ID              string
	AgentID         string
	EnvironmentName string
	Kind            string
	Status          string
	VersionNumber   int
	// ReleaseID is the id of the agent release as the API shows it (agent_versions.id), not of the row that holds the
	// artifact (Active.ReleaseID).
	ReleaseID   string
	Digest      string
	Generation  int64
	PromotionID string
	StartedAt   time.Time
}

// DeployInput assigns a version to a non-production environment.
type DeployInput struct {
	AgentID       string
	VersionNumber int
	Environment   string
	// ExpectedGeneration is the generation the caller saw (0 when nothing is active).
	ExpectedGeneration int64
}

// RollbackInput reassigns the last known-good release.
type RollbackInput struct {
	AgentID            string
	Environment        string
	ExpectedGeneration int64
}

// ListEnvironments returns the account's environments in promotion order.
func (s *Service) ListEnvironments(ctx context.Context, actor core.Actor) ([]Environment, error) {
	var out []Environment
	err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsRead, func(ctx context.Context, tx pgx.Tx) error {
		out = nil
		rows, err := tx.Query(ctx, `SELECT id::text, environment_name, type, label, enabled, promotion_requires_evaluation, promotion_requires_approval,
				promotion_approver_roles, promotion_min_approvals, progress_deadline_seconds, version FROM environments ORDER BY sort_order`)
		if err != nil {
			return fmt.Errorf("list environments: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var e Environment
			var deadline int
			if err := rows.Scan(&e.ID, &e.Name, &e.Type, &e.Label, &e.Enabled, &e.PromotionRequiresEvaluation, &e.PromotionRequiresApproval, &e.PromotionApproverRoles, &e.PromotionMinApprovals, &deadline, &e.Version); err != nil {
				return err
			}
			e.ProgressDeadline = time.Duration(deadline) * time.Second
			out = append(out, e)
		}
		return rows.Err()
	})
	return out, err
}

// EnvOption changes how a change of an environment treats a version that has moved on.
type EnvOption func(*envOptions)

// envOptions is the lock of core.VersionCheck: one rule for every resource changed in place.
type envOptions struct{ core.VersionCheck }

// ExpectVersion states the version of the environment the change was built on. Without it, and without ForceUpdate,
// a caller inside the service changes the environment as it is now; the API requires one or the other.
func ExpectVersion(version int) EnvOption {
	return func(o *envOptions) { v := int64(version); o.Expected = &v }
}

// ForceUpdate stores the change on top of the environment as it is now, whatever version it was built on. It is the
// answer of a user who has seen a VERSION_CONFLICT and chooses to overwrite.
func ForceUpdate() EnvOption { return func(o *envOptions) { o.Force = true } }

func envOptionsOf(opts []EnvOption) envOptions {
	var o envOptions
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

// check refuses a change built on a version the environment has left.
func (o envOptions) check(name string, current int) error {
	return o.Check("environment "+name, int64(current))
}

// SetEnvironmentEnabled turns the optional staging environment on or off. Development and
// production are always on, and a target that serves a version cannot be turned off.
func (s *Service) SetEnvironmentEnabled(ctx context.Context, actor core.Actor, name string, enabled bool, opts ...EnvOption) error {
	if name != "stg" {
		return core.Errorf(core.ErrInvalid, "only the staging environment can be turned on or off")
	}
	options := envOptionsOf(opts)
	return core.InTx(ctx, s.pool, actor, core.PermEnvironmentsManage, func(ctx context.Context, tx pgx.Tx) error {
		var version int
		if err := tx.QueryRow(ctx, `SELECT version FROM environments WHERE environment_name = $1 FOR UPDATE`, name).Scan(&version); err != nil {
			return fmt.Errorf("lock environment: %w", err)
		}
		if err := options.check(name, version); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE environments SET enabled = $1, updated_at = now(), version = version + 1 WHERE environment_name = $2 AND enabled <> $1`, enabled, name)
		if core.PgCode(err) == "55000" {
			return core.Errorf(core.ErrFailedPrecondition, "staging has active releases; move them before turning it off")
		}
		if err != nil {
			return fmt.Errorf("update environment: %w", err)
		}
		return core.Audit(ctx, tx, actor, "environment.enable", "environment", name, map[string]any{"enabled": enabled})
	})
}

type envRow struct {
	id      string
	name    string
	live    bool
	enabled bool
	// the promotion policy
	requiresEvaluation, requiresApproval bool
	approverRoles                        []string
	minApprovals                         int
	version                              int
}

// validName is a text the database can hold and a name can be: valid UTF-8, no NUL byte, short.
func validName(name string) bool {
	return len(name) <= 64 && utf8.ValidString(name) && !strings.ContainsRune(name, 0)
}

func loadEnv(ctx context.Context, tx pgx.Tx, name string) (envRow, error) {
	var e envRow
	if !validName(name) {
		return e, core.Errorf(core.ErrInvalid, "unknown environment (dev, stg or prod)")
	}
	var typ string
	err := tx.QueryRow(ctx, `SELECT id::text, environment_name, type, enabled, promotion_requires_evaluation, promotion_requires_approval, promotion_approver_roles, promotion_min_approvals, version
		FROM environments WHERE environment_name = $1`, name).Scan(&e.id, &e.name, &typ, &e.enabled, &e.requiresEvaluation, &e.requiresApproval, &e.approverRoles, &e.minApprovals, &e.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, core.Errorf(core.ErrInvalid, "unknown environment %q (dev, stg or prod)", name)
	}
	if err != nil {
		return e, fmt.Errorf("load environment: %w", err)
	}
	e.live = typ == "live"
	return e, nil
}

type versionRow struct {
	versionID, releaseID, digest string
	number                       int
	// scope and ownerUserID are the agent's; ownerSubject is the subject a personal agent's deployment allows.
	scope, ownerUserID, ownerSubject string
	// preview marks a test build of a draft: it runs in dev and is never promoted.
	preview bool
}

func loadVersion(ctx context.Context, tx pgx.Tx, agentID string, number int) (versionRow, error) {
	var v versionRow
	if !core.IsUUID(agentID) {
		return v, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	if number < 1 || number > math.MaxInt32 {
		return v, core.Errorf(core.ErrNotFound, "release %d of this agent does not exist or is retired", number)
	}
	err := tx.QueryRow(ctx, `SELECT v.id::text, r.id::text, r.digest, v.version, v.status = 'preview', ag.scope, COALESCE(ag.owner_user_id::text, '')
		FROM agent_versions v JOIN agent_releases r ON r.agent_version_id = v.id JOIN agents ag ON ag.id = v.agent_id
		WHERE v.agent_id = $1 AND v.version = $2 AND v.status IN ('published', 'preview') AND NOT v.is_working_draft`, agentID, number).Scan(&v.versionID, &v.releaseID, &v.digest, &v.number, &v.preview, &v.scope, &v.ownerUserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, core.Errorf(core.ErrNotFound, "release %d of this agent does not exist or is retired", number)
	}
	if err != nil {
		return v, fmt.Errorf("load version: %w", err)
	}
	// A personal agent is its owner's: the owner deploys it, and the deployment allows only the owner's subject.
	// The version is visible to the owner alone, so another member gets not found before this check runs.
	if v.scope == "personal" {
		v.ownerSubject = "par_" + v.ownerUserID
	}
	return v, nil
}

// currentActive returns the active row of an agent in an environment, or ok=false.
func currentActive(ctx context.Context, tx pgx.Tx, agentID, envID string) (a Active, ok bool, err error) {
	var stepsRaw []byte
	var candVersion *int
	var candRelease *string
	err = tx.QueryRow(ctx, `SELECT a.agent_id::text, a.environment_name, a.agent_version_id::text, v.version, a.release_id::text, r.digest, a.generation, a.state, a.updated_at,
			cv.version, a.candidate_release_id::text, COALESCE(cr.digest, ''), a.strategy, a.steps, a.match, a.auto_promote, a.current_step, a.paused, a.step_started_at
		FROM agent_rollouts a JOIN agent_versions v ON v.id = a.agent_version_id JOIN agent_releases r ON r.id = a.release_id
		LEFT JOIN agent_versions cv ON cv.id = a.candidate_version_id
		LEFT JOIN agent_releases cr ON cr.id = a.candidate_release_id
		WHERE a.agent_id = $1 AND a.environment_id = $2`, agentID, envID).
		Scan(&a.AgentID, &a.Environment, &a.VersionID, &a.VersionNumber, &a.ReleaseID, &a.Digest, &a.Generation, &a.State, &a.UpdatedAt,
			&candVersion, &candRelease, &a.CandidateDigest, &a.Strategy.Type, &stepsRaw, &a.Strategy.Match, &a.Strategy.AutoPromote, &a.CurrentStep, &a.Paused, &a.StepStartedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, err
	}
	if candVersion != nil && candRelease != nil {
		a.CandidateVersionNumber, a.CandidateReleaseID = *candVersion, *candRelease
	}
	if a.Strategy.Steps, err = stepsFromJSON(stepsRaw); err != nil {
		return a, false, err
	}
	return a, true, nil
}

func lockTarget(ctx context.Context, tx pgx.Tx, agentID, envID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, agentID, envID); err != nil {
		return fmt.Errorf("lock deployment target: %w", err)
	}
	return nil
}

type activation struct {
	agentID     string
	env         envRow
	version     versionRow
	kind        string
	expected    int64
	state       string
	promotionID string
	// candidate makes version the candidate of the environment next to its stable release, served
	// under strategy (already normalized) from step; without it the version becomes the stable
	// release and any candidate ends.
	candidate bool
	strategy  Strategy
	paused    bool
	step      int
}

// activate writes the desired state for one agent in one environment: the active row with its
// next generation, the history entry, the outbox event and the audit entry, in the caller's
// transaction. The generation the caller saw must still be current.
func activate(ctx context.Context, tx pgx.Tx, actor core.Actor, in activation) (Deployment, error) {
	if in.version.scope == "personal" && actor.UserID != in.version.ownerUserID {
		return Deployment{}, core.Errorf(core.ErrForbidden, "only the owner deploys a personal agent")
	}
	if in.version.preview && in.env.name != "dev" {
		return Deployment{}, core.Errorf(core.ErrFailedPrecondition, "release %d is a preview, a test build of a draft, and runs in dev only: publish it to take it further", in.version.number)
	}
	if err := lockTarget(ctx, tx, in.agentID, in.env.id); err != nil {
		return Deployment{}, err
	}
	cur, exists, err := currentActive(ctx, tx, in.agentID, in.env.id)
	if err != nil {
		return Deployment{}, fmt.Errorf("read active version: %w", err)
	}
	var generation int64
	if exists {
		generation = cur.Generation
	}
	if generation != in.expected {
		return Deployment{}, core.NewVersionConflict("environment "+in.env.name, generation, in.expected, "%s is at generation %d, not %d: reload and try again", in.env.name, generation, in.expected)
	}
	state := in.state
	if state == "" {
		state = "ACTIVE"
	}
	switch {
	case in.candidate:
		if !exists || cur.State != "ACTIVE" || cur.ReleaseID == in.version.releaseID {
			return Deployment{}, core.Errorf(core.ErrFailedPrecondition, "%s has no other stable release to run release %d next to", in.env.name, in.version.number)
		}
		err = tx.QueryRow(ctx, `UPDATE agent_rollouts SET candidate_version_id = $3, candidate_release_id = $4, strategy = $5, steps = $6::jsonb, match = $7,
				auto_promote = $8, current_step = $9, paused = $10, updated_by = NULLIF($11, '')::uuid
			WHERE agent_id = $1 AND environment_id = $2 RETURNING generation`, in.agentID, in.env.id, in.version.versionID, in.version.releaseID,
			in.strategy.Type, stepsJSON(in.strategy.Steps), in.strategy.Match, in.strategy.AutoPromote, in.step, in.paused, actor.UserID).Scan(&generation)
	case exists:
		err = tx.QueryRow(ctx, `UPDATE agent_rollouts SET agent_version_id = $3, release_id = $4, state = $5, updated_by = NULLIF($6, '')::uuid,
				candidate_version_id = NULL, candidate_release_id = NULL, strategy = 'immediate', steps = '[]'::jsonb, match = '', auto_promote = false, current_step = 0, paused = false
			WHERE agent_id = $1 AND environment_id = $2 RETURNING generation`, in.agentID, in.env.id, in.version.versionID, in.version.releaseID, state, actor.UserID).Scan(&generation)
	default:
		err = tx.QueryRow(ctx, `INSERT INTO agent_rollouts (account_id, agent_id, agent_version_id, release_id, environment_id, environment_name, state, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::uuid, NULLIF($8, '')::uuid) RETURNING generation`,
			actor.AccountID, in.agentID, in.version.versionID, in.version.releaseID, in.env.id, in.env.name, state, actor.UserID).Scan(&generation)
	}
	if err != nil {
		if core.PgCode(err) == "55000" {
			return Deployment{}, core.Errorf(core.ErrFailedPrecondition, "%v", err)
		}
		return Deployment{}, fmt.Errorf("write active version: %w", err)
	}
	// The generation allows the owner's subject when the agent is personal, and no subject otherwise.
	if _, err := tx.Exec(ctx, `UPDATE agent_rollouts SET allowed_subject = $3 WHERE agent_id = $1 AND environment_id = $2`,
		in.agentID, in.env.id, in.version.ownerSubject); err != nil {
		return Deployment{}, fmt.Errorf("record the subject the deployment allows: %w", err)
	}
	if state == "ACTIVE" {
		if in.candidate {
			// The stable release does not change: its connections carry over, the candidate's are pinned now.
			if exists {
				if err := carryStableConnections(ctx, tx, actor.AccountID, in.agentID, in.env, cur.Generation, generation); err != nil {
					return Deployment{}, err
				}
			}
			if err := pinConnections(ctx, tx, actor.AccountID, in.agentID, in.env, generation, "candidate", in.version.versionID); err != nil {
				return Deployment{}, err
			}
		} else {
			if err := pinConnections(ctx, tx, actor.AccountID, in.agentID, in.env, generation, "stable", in.version.versionID); err != nil {
				return Deployment{}, err
			}
		}
	}
	d := Deployment{
		AgentID: in.agentID, EnvironmentName: in.env.name, Kind: in.kind, Status: "applying", VersionNumber: in.version.number,
		ReleaseID: in.version.versionID, Digest: in.version.digest, Generation: generation, PromotionID: in.promotionID,
	}
	var prev any
	if exists {
		prev = cur.VersionID
	}
	err = tx.QueryRow(ctx, `INSERT INTO agent_rollout_revisions (account_id, agent_id, agent_version_id, release_id, environment_id, environment_name, kind, generation,
			previous_agent_version_id, promotion_id, status, initiated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, '')::uuid, 'applying', NULLIF($11, '')::uuid) RETURNING id::text, started_at`,
		actor.AccountID, in.agentID, in.version.versionID, in.version.releaseID, in.env.id, in.env.name, in.kind, generation, prev, in.promotionID, actor.UserID).Scan(&d.ID, &d.StartedAt)
	if err != nil {
		return Deployment{}, fmt.Errorf("record deployment: %w", err)
	}
	if err := core.AppendOutbox(ctx, tx, actor.AccountID, "deployment.changed", map[string]any{
		"agentId": in.agentID, "environment": in.env.name, "generation": generation, "releaseId": in.version.releaseID, "digest": in.version.digest, "state": state, "kind": in.kind,
	}); err != nil {
		return Deployment{}, err
	}
	details := map[string]any{"environment": in.env.name, "generation": generation, "digest": in.version.digest}
	if in.candidate {
		details["strategy"], details["steps"], details["paused"] = in.strategy.Type, len(in.strategy.Steps), in.paused
	}
	if err := core.Audit(ctx, tx, actor, "deployment."+in.kind, "agent", in.agentID, details); err != nil {
		return Deployment{}, err
	}
	return d, nil
}

// Deploy assigns a published version to development or staging. Production is reached only
// through a promotion, which carries the evidence.
func (s *Service) Deploy(ctx context.Context, actor core.Actor, in DeployInput) (Deployment, error) {
	var out Deployment
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsDeploy, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, in.Environment)
		if err != nil {
			return err
		}
		if env.live {
			return core.Errorf(core.ErrFailedPrecondition, "%s is reached by promotion, not by a direct deploy", env.name)
		}
		if !env.enabled {
			return core.Errorf(core.ErrFailedPrecondition, "%s is not enabled for this account", env.name)
		}
		v, err := loadVersion(ctx, tx, in.AgentID, in.VersionNumber)
		if err != nil {
			return err
		}
		if err := lockTarget(ctx, tx, in.AgentID, env.id); err != nil {
			return err
		}
		if cur, ok, err := currentActive(ctx, tx, in.AgentID, env.id); err != nil {
			return fmt.Errorf("read active version: %w", err)
		} else if ok && cur.ReleaseID == v.releaseID && cur.State == "ACTIVE" {
			// Already assigned: the same request again changes nothing.
			out, err = latestDeployment(ctx, tx, in.AgentID, env.id)
			return err
		}
		out, err = activate(ctx, tx, actor, activation{agentID: in.AgentID, env: env, version: v, kind: "deploy", expected: in.ExpectedGeneration})
		return err
	})
	return out, err
}

// Rollback assigns the last known-good release again, as a new generation. A release is
// known-good when a deployment of it completed, observed healthy by the fleets.
func (s *Service) Rollback(ctx context.Context, actor core.Actor, in RollbackInput) (Deployment, error) {
	var out Deployment
	err := core.InTx(ctx, s.pool, actor, core.PermAgentsDeploy, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, in.Environment)
		if err != nil {
			return err
		}
		if env.live {
			if err := core.Require(ctx, tx, actor, core.PermDeploymentsManage); err != nil {
				return err
			}
		}
		if err := lockTarget(ctx, tx, in.AgentID, env.id); err != nil {
			return err
		}
		cur, ok, err := currentActive(ctx, tx, in.AgentID, env.id)
		if err != nil {
			return fmt.Errorf("read active version: %w", err)
		}
		if !ok {
			return core.Errorf(core.ErrFailedPrecondition, "nothing is deployed to %s", env.name)
		}
		var v versionRow
		err = tx.QueryRow(ctx, `SELECT v.id::text, r.id::text, r.digest, v.version FROM agent_rollout_revisions d
			JOIN agent_versions v ON v.id = d.agent_version_id JOIN agent_releases r ON r.id = d.release_id
			WHERE d.agent_id = $1 AND d.environment_id = $2 AND d.status = 'completed' AND d.release_id <> $3 AND v.status = 'published'
			ORDER BY d.generation DESC LIMIT 1`, in.AgentID, env.id, cur.ReleaseID).Scan(&v.versionID, &v.releaseID, &v.digest, &v.number)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Errorf(core.ErrFailedPrecondition, "there is no earlier known-good release of this agent in %s", env.name)
		}
		if err != nil {
			return fmt.Errorf("find known-good release: %w", err)
		}
		out, err = activate(ctx, tx, actor, activation{agentID: in.AgentID, env: env, version: v, kind: "rollback", expected: in.ExpectedGeneration})
		return err
	})
	return out, err
}

// Revoke stops an environment from serving an agent, as a new generation, keeping the history.
func (s *Service) Revoke(ctx context.Context, actor core.Actor, agentID, environment string, expectedGeneration int64) (Deployment, error) {
	var out Deployment
	err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsManage, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, environment)
		if err != nil {
			return err
		}
		if err := lockTarget(ctx, tx, agentID, env.id); err != nil {
			return err
		}
		cur, ok, err := currentActive(ctx, tx, agentID, env.id)
		if err != nil {
			return fmt.Errorf("read active version: %w", err)
		}
		if !ok {
			return core.Errorf(core.ErrFailedPrecondition, "nothing is deployed to %s", env.name)
		}
		v := versionRow{versionID: cur.VersionID, releaseID: cur.ReleaseID, digest: cur.Digest, number: cur.VersionNumber}
		out, err = activate(ctx, tx, actor, activation{agentID: agentID, env: env, version: v, kind: "revoke", expected: expectedGeneration, state: "REVOKED"})
		return err
	})
	return out, err
}

// GetActive returns what an environment serves for an agent.
func (s *Service) GetActive(ctx context.Context, actor core.Actor, agentID, environment string) (Active, error) {
	var a Active
	err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsRead, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, environment)
		if err != nil {
			return err
		}
		cur, ok, err := currentActive(ctx, tx, agentID, env.id)
		if err != nil {
			return fmt.Errorf("read active version: %w", err)
		}
		if !ok {
			return core.Errorf(core.ErrNotFound, "nothing is deployed to %s", environment)
		}
		a = cur
		return nil
	})
	return a, err
}

func latestDeployment(ctx context.Context, tx pgx.Tx, agentID, envID string) (Deployment, error) {
	rows, err := tx.Query(ctx, deploymentSelect+` WHERE d.agent_id = $1 AND d.environment_id = $2 ORDER BY d.generation DESC LIMIT 1`, agentID, envID)
	if err != nil {
		return Deployment{}, fmt.Errorf("read deployment: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return Deployment{}, core.Errorf(core.ErrNotFound, "no deployment")
	}
	return scanDeployment(rows)
}

const deploymentSelect = `SELECT d.id::text, d.agent_id::text, d.environment_name, d.kind, d.status, v.version, d.agent_version_id::text, r.digest, d.generation,
		COALESCE(d.promotion_id::text, ''), d.started_at
	FROM agent_rollout_revisions d JOIN agent_versions v ON v.id = d.agent_version_id JOIN agent_releases r ON r.id = d.release_id`

func scanDeployment(row pgx.Rows) (Deployment, error) {
	var d Deployment
	err := row.Scan(&d.ID, &d.AgentID, &d.EnvironmentName, &d.Kind, &d.Status, &d.VersionNumber, &d.ReleaseID, &d.Digest, &d.Generation, &d.PromotionID, &d.StartedAt)
	return d, err
}

// History lists an agent's deployments in one environment, newest first.
func (s *Service) History(ctx context.Context, actor core.Actor, agentID, environment string, limit int) ([]Deployment, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []Deployment
	err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsRead, func(ctx context.Context, tx pgx.Tx) error {
		out = nil
		env, err := loadEnv(ctx, tx, environment)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, deploymentSelect+` WHERE d.agent_id = $1 AND d.environment_id = $2 ORDER BY d.generation DESC LIMIT $3`, agentID, env.id, limit)
		if err != nil {
			return fmt.Errorf("list deployments: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			d, err := scanDeployment(rows)
			if err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

// SetPromotionPolicy changes what it takes to move a version into stg or prod. It needs
// environments.manage, and the change is audited; saving the stored policy again changes nothing. A promotion that is already waiting is decided
// under the policy as it stands when it is decided.
func (s *Service) SetPromotionPolicy(ctx context.Context, actor core.Actor, environment string, p PromotionPolicy, opts ...EnvOption) error {
	options := envOptionsOf(opts)
	known := []string{"owner", "maintainer", "developer", "reporter", "operator"}
	if p.MinApprovals < 1 || p.MinApprovals > 5 {
		return core.Errorf(core.ErrInvalid, "the number of approvals is between 1 and 5")
	}
	if p.ProgressDeadline < 0 || p.ProgressDeadline > 24*time.Hour || p.ProgressDeadline%time.Second != 0 {
		return core.Errorf(core.ErrInvalid, "the progress deadline is a whole number of seconds, 0 to 24 hours")
	}
	if len(p.ApproverRoles) < 1 || len(p.ApproverRoles) > len(known) {
		return core.Errorf(core.ErrInvalid, "name at least one approver role")
	}
	seen := map[string]bool{}
	for _, r := range p.ApproverRoles {
		if !slices.Contains(known, r) {
			return core.Errorf(core.ErrInvalid, "%q is not a role (%s)", r, strings.Join(known, ", "))
		}
		if seen[r] {
			return core.Errorf(core.ErrInvalid, "the role %s is named twice", r)
		}
		seen[r] = true
	}
	return core.InTx(ctx, s.pool, actor, core.PermEnvironmentsManage, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, environment)
		if err != nil {
			return err
		}
		if env.name == "dev" {
			return core.Errorf(core.ErrInvalid, "nothing is promoted into dev, so it has no promotion policy")
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM environments WHERE id = $1 FOR UPDATE`, env.id); err != nil {
			return fmt.Errorf("lock environment: %w", err)
		}
		// The stored policy is read under the lock: what loadEnv saw may have been changed since.
		var (
			locked, minApprovals, deadlineSeconds int
			requiresEvaluation, requiresApproval  bool
			approverRoles                         []string
		)
		if err := tx.QueryRow(ctx, `SELECT version, promotion_requires_evaluation, promotion_requires_approval, promotion_approver_roles,
			promotion_min_approvals, progress_deadline_seconds FROM environments WHERE id = $1`, env.id).
			Scan(&locked, &requiresEvaluation, &requiresApproval, &approverRoles, &minApprovals, &deadlineSeconds); err != nil {
			return fmt.Errorf("read the promotion policy: %w", err)
		}
		if err := options.check(env.name, locked); err != nil {
			return err
		}
		// A save that changes nothing creates no version and no audit entry. The order of the roles means nothing.
		if requiresEvaluation == p.RequireEvaluation && requiresApproval == p.RequireApproval && minApprovals == p.MinApprovals &&
			deadlineSeconds == int(p.ProgressDeadline/time.Second) &&
			slices.Equal(slices.Sorted(slices.Values(approverRoles)), slices.Sorted(slices.Values(p.ApproverRoles))) {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE environments SET promotion_requires_evaluation = $2, promotion_requires_approval = $3, promotion_approver_roles = $4,
			promotion_min_approvals = $5, progress_deadline_seconds = $6, updated_at = now(), version = version + 1 WHERE id = $1`,
			env.id, p.RequireEvaluation, p.RequireApproval, p.ApproverRoles, p.MinApprovals, int(p.ProgressDeadline/time.Second)); err != nil {
			return fmt.Errorf("update the promotion policy: %w", err)
		}
		return core.Audit(ctx, tx, actor, "environment.promotion_policy", "environment", env.name, map[string]any{
			"requireEvaluation": p.RequireEvaluation, "requireApproval": p.RequireApproval, "approverRoles": p.ApproverRoles, "minApprovals": p.MinApprovals, "progressDeadlineSeconds": int(p.ProgressDeadline / time.Second),
		})
	})
}
