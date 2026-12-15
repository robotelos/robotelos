// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package deploy

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// RolloutSpec is what is wanted: the published version an environment serves for an agent.
// Version is required. Revoked stops the environment serving Version and keeps it in the spec, so
// a read-back applies unchanged. Strategy says how the version reaches an environment that serves
// another: at once (the default), as a canary or as a blue/green. While a canary or blue/green runs, Version is the candidate, not the stable
// version; applying the stable version again ends it (an abort), and applying the candidate with
// no strategy makes it the stable version. Paused holds a canary or blue/green where it is.
type RolloutSpec struct {
	Version  *int
	Revoked  bool
	Strategy Strategy
	Paused   bool
	// Connections name the binding version of MCP servers of the release (issue 448). A server not named keeps what its
	// generation pins. Naming another version for the release that serves makes one new generation of that release, at
	// once only. A read-back holds what the generation pins for Version.
	Connections []RolloutConnection
}

// RolloutStatus is what is true: the release behind the current generation, the version it
// replaced, and how far the fleets have got. ObservedGeneration is the lowest generation any
// reporting fleet confirmed, and 0 while none has; it is never inferred from delivery.
type RolloutStatus struct {
	State              string // ACTIVE or REVOKED
	Digest             string
	CurrentVersion     int
	PreviousVersion    int // the latest earlier version that differed from the current one; 0 if none
	ObservedGeneration int64
	Phase              Phase
	Message            string
	Observations       []Observation
	// CandidateVersion is the version served next to the stable one, 0 when there is none.
	CandidateVersion int
	// CurrentStep is the step of a canary the rollout is at.
	CurrentStep int
	Paused      bool
	// Split is the share of conversations the candidate should serve now, and which of them. It is
	// what is wanted: that a fleet applies it is reported by the fleet, and not yet by this field.
	Split *Split
	// NextStepAt is when the current step of a canary is due to advance by itself; the zero time
	// when it waits for a person.
	NextStepAt time.Time
	// PendingPromotion is the promotion waiting for approval to change this environment, if any.
	PendingPromotion string
}

// Rollout is the desired state of one agent in one environment (ADR 0018). Generation counts
// every change to Spec; each generation is a revision in the history.
type Rollout struct {
	AgentID     string
	Environment string
	Generation  int64
	Spec        RolloutSpec
	Status      RolloutStatus
}

// RolloutRevision is one generation of a rollout.
type RolloutRevision = Deployment

// ApplyRolloutInput applies a rollout. ExpectedGeneration is the generation the caller based
// the change on; nil means "whatever is current", which is last write wins.
type ApplyRolloutInput struct {
	AgentID            string
	Environment        string
	Spec               RolloutSpec
	ExpectedGeneration *int64
}

// ApplyRollout makes Spec the desired state. Applying what is already desired changes nothing
// and writes nothing, so it is safe to repeat. A different version is a new generation.
// Production is reached only through a promotion. Spec.Version is required; Spec.Revoked stops
// the environment serving that version, needs the approval role and is never a promotion.
func (s *Service) applyRollout(ctx context.Context, actor core.Actor, in ApplyRolloutInput) (Rollout, applyTrace, error) {
	if in.Spec.Version == nil {
		return Rollout{}, applyTrace{}, core.Errorf(core.ErrInvalid, "spec.version is required")
	}
	if *in.Spec.Version < 1 || *in.Spec.Version > math.MaxInt32 {
		return Rollout{}, applyTrace{}, core.Errorf(core.ErrInvalid, "a version number is between 1 and %d", math.MaxInt32)
	}
	if !core.IsUUID(in.AgentID) {
		return Rollout{}, applyTrace{}, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	perm := core.PermAgentsDeploy // applying a version; stopping an environment is a heavier permission
	if in.Spec.Revoked {
		// Tested on the raw spec: normalize would turn an empty strategy into the immediate one.
		st := in.Spec.Strategy
		if (st.Type != "" && st.Type != StrategyImmediate) || len(st.Steps) > 0 || st.Match != "" || st.AutoPromote || in.Spec.Paused {
			return Rollout{}, applyTrace{}, core.Errorf(core.ErrInvalid, "stopping takes no strategy")
		}
		if len(in.Spec.Connections) > 0 {
			return Rollout{}, applyTrace{}, core.Errorf(core.ErrInvalid, "stopping takes no connections")
		}
		perm = core.PermDeploymentsManage
	}
	if err := validateConnections(in.Spec.Connections); err != nil {
		return Rollout{}, applyTrace{}, err
	}
	strategy, err := in.Spec.Strategy.normalize(in.Spec.Paused)
	if err != nil {
		return Rollout{}, applyTrace{}, err
	}
	in.Spec.Strategy = strategy
	var out Rollout
	var tr applyTrace
	err = core.InTx(ctx, s.pool, actor, perm, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, tr, err = s.applyRolloutTx(ctx, tx, actor, in)
		return err
	})
	return out, tr, err
}

// applyRolloutTx is the body of an apply, in the caller's transaction. A revoke with no version
// revokes the stable version it finds after the lock; RevokeRollout relies on that.
func (s *Service) applyRolloutTx(ctx context.Context, tx pgx.Tx, actor core.Actor, in ApplyRolloutInput) (Rollout, applyTrace, error) {
	env, err := loadEnv(ctx, tx, in.Environment)
	if err != nil {
		return Rollout{}, applyTrace{}, err
	}
	if !env.enabled {
		return Rollout{}, applyTrace{}, core.Errorf(core.ErrFailedPrecondition, "%s is not enabled for this account", env.name)
	}
	if err := lockTarget(ctx, tx, in.AgentID, env.id); err != nil {
		return Rollout{}, applyTrace{}, err
	}
	cur, exists, err := currentActive(ctx, tx, in.AgentID, env.id)
	if err != nil {
		return Rollout{}, applyTrace{}, fmt.Errorf("read active version: %w", err)
	}
	tr := applyTrace{environment: env.name}
	expected := int64(0)
	if exists {
		expected = cur.Generation
		tr.before = cur.Generation
	}
	if in.ExpectedGeneration != nil {
		expected = *in.ExpectedGeneration
		if exists && expected != cur.Generation || !exists && expected != 0 {
			// Even a request that would change nothing is refused when it was based on a stale view.
			return Rollout{}, tr, core.NewVersionConflict("environment "+env.name, cur.Generation, expected, "%s is at generation %d, not %d: reload and try again", env.name, cur.Generation, expected)
		}
	}

	if in.Spec.Revoked {
		if !exists {
			return Rollout{}, tr, core.Errorf(core.ErrNotFound, "nothing is deployed to %s", env.name)
		}
		if in.Spec.Version != nil && *in.Spec.Version != cur.VersionNumber {
			return Rollout{}, tr, core.Errorf(core.ErrFailedPrecondition, "%s serves version %d: revoke the version that is deployed, or apply the new version first", env.name, cur.VersionNumber)
		}
		if cur.State != "REVOKED" {
			v := versionRow{versionID: cur.VersionID, releaseID: cur.ReleaseID, digest: cur.Digest, number: cur.VersionNumber}
			if _, err := activate(ctx, tx, actor, activation{agentID: in.AgentID, env: env, version: v, kind: "revoke", expected: expected, state: "REVOKED"}); err != nil {
				return Rollout{}, tr, err
			}
		}
		out, err := readRollout(ctx, tx, in.AgentID, env)
		return out, tr, err
	}

	if env.live {
		// A gated environment is changed through a promotion that this apply derives (ADR 0018, decision 3).
		if err := refuseGatedRebind(ctx, tx, actor, in, env, cur, exists); err != nil {
			return Rollout{}, tr, err
		}
		pending, d, err := s.deriveProductionChange(ctx, tx, actor, in, env, cur, exists, expected)
		if err != nil {
			return Rollout{}, tr, err
		}
		out, err := readRollout(ctx, tx, in.AgentID, env)
		if err != nil && !errors.Is(err, core.ErrNotFound) {
			return Rollout{}, tr, err
		}
		out.AgentID, out.Environment, out.Status.PendingPromotion = in.AgentID, env.name, pending
		tr.requested, tr.superseded = d.requested, d.superseded
		return out, tr, nil
	}
	v, err := loadVersion(ctx, tx, in.AgentID, *in.Spec.Version)
	if err != nil {
		return Rollout{}, tr, err
	}
	plan, err := planConnections(ctx, tx, actor, in, env, cur, exists, v)
	if err != nil {
		return Rollout{}, tr, err
	}
	if a, ok, err := planActivation(in, cur, exists, v, plan); err != nil {
		return Rollout{}, tr, err
	} else if ok {
		a.agentID, a.env, a.expected = in.AgentID, env, expected
		if _, err := activate(ctx, tx, actor, a); err != nil {
			return Rollout{}, tr, err
		}
	}
	out, err := readRollout(ctx, tx, in.AgentID, env)
	return out, tr, err
}

// planActivation decides what applying a version to an environment writes, if anything. It never
// touches the database. ok is false when what is asked is already what is desired.
//
// Named connections (issue 448) follow one rule: a release that starts to serve is pinned with what is named, and a
// release that already serves keeps its pins unless an immediate apply of the stable release alone names another binding
// version, which is a rebind. Anything else that names another version than the slot pins is refused.
func planActivation(in ApplyRolloutInput, cur Active, exists bool, v versionRow, conns connectionPlan) (activation, bool, error) {
	strategy, paused := in.Spec.Strategy, in.Spec.Paused
	switch {
	case !exists || cur.State != "ACTIVE":
		if strategy.progressive() {
			return activation{}, false, core.Errorf(core.ErrFailedPrecondition, "nothing is serving here to run release %d next to: apply it without a strategy first", v.number)
		}
		return activation{version: v, kind: "deploy", named: conns.named}, true, nil
	case cur.ReleaseID == v.releaseID:
		changed := conns.differs(conns.stable)
		if !cur.hasCandidate() {
			if !changed {
				return activation{}, false, nil
			}
			if strategy.progressive() {
				return activation{}, false, core.Errorf(core.ErrFailedPrecondition, "a binding change of release %d runs at once: apply it without a strategy", v.number)
			}
			return activation{version: v, kind: "rebind", named: conns.rebindOverrides(), changes: conns.changes()}, true, nil
		}
		if changed {
			return activation{}, false, core.Errorf(core.ErrFailedPrecondition, "release %d runs next to a candidate: end or complete it before changing a binding", v.number)
		}
		// The stable version again: the candidate ends and the stable version keeps serving.
		return activation{version: v, kind: "abort"}, true, nil
	case !strategy.progressive():
		if cur.CandidateReleaseID == v.releaseID && conns.differs(conns.candidate) {
			return activation{}, false, core.Errorf(core.ErrFailedPrecondition, "release %d keeps the connections it runs with as the candidate: make it stable first, then change a binding", v.number)
		}
		return activation{version: v, kind: "deploy", named: conns.named}, true, nil
	}
	if cur.CandidateReleaseID == v.releaseID {
		if conns.differs(conns.candidate) {
			return activation{}, false, core.Errorf(core.ErrFailedPrecondition, "release %d keeps the connections it runs with as the candidate", v.number)
		}
	} else if conns.differsFromCurrent() {
		return activation{}, false, core.Errorf(core.ErrFailedPrecondition, "a new candidate is pinned with the current binding versions: name those, or deploy release %d at once", v.number)
	}
	if cur.CandidateReleaseID == v.releaseID && sameStrategy(cur.Strategy, cur.Paused, strategy, paused) {
		return activation{}, false, nil
	}
	step := 0
	if cur.CandidateReleaseID == v.releaseID && strategy.Type == StrategyCanary {
		step = min(cur.CurrentStep, len(strategy.Steps)-1)
	}
	return activation{version: v, kind: strategy.kind(), candidate: true, strategy: strategy, paused: paused, step: step, named: conns.named}, true, nil
}

// planConnections reads what the rollout names and what the current generation pins, in the apply's transaction.
func planConnections(ctx context.Context, tx pgx.Tx, actor core.Actor, in ApplyRolloutInput, env envRow, cur Active, exists bool, v versionRow) (connectionPlan, error) {
	var p connectionPlan
	if len(in.Spec.Connections) == 0 {
		return p, nil
	}
	var err error
	if p.named, err = resolveNamed(ctx, tx, actor.AccountID, env, v, in.Spec.Connections); err != nil {
		return p, err
	}
	if !exists || cur.State != "ACTIVE" {
		return p, nil
	}
	if p.stable, _, err = readPins(ctx, tx, in.AgentID, env.id, cur.Generation, "stable"); err != nil {
		return p, err
	}
	if cur.hasCandidate() {
		if p.candidate, _, err = readPins(ctx, tx, in.AgentID, env.id, cur.Generation, "candidate"); err != nil {
			return p, err
		}
	}
	return p, nil
}

// refuseGatedRebind refuses named connections in a gated environment unless they are what the release named already
// runs with there: a binding change there needs an approval, which is not built yet (issue 448, step two).
func refuseGatedRebind(ctx context.Context, tx pgx.Tx, actor core.Actor, in ApplyRolloutInput, env envRow, cur Active, exists bool) error {
	if len(in.Spec.Connections) == 0 {
		return nil
	}
	refused := core.Errorf(core.ErrFailedPrecondition, "%s is gated: a binding change there needs an approval, which is not built yet; name only the connections it runs with", env.name)
	if !exists || cur.State != "ACTIVE" {
		return refused
	}
	v, err := loadVersion(ctx, tx, in.AgentID, *in.Spec.Version)
	if err != nil {
		return err
	}
	p, err := planConnections(ctx, tx, actor, in, env, cur, exists, v)
	if err != nil {
		return err
	}
	switch {
	case v.releaseID == cur.ReleaseID && !p.differs(p.stable):
		return nil
	case cur.hasCandidate() && v.releaseID == cur.CandidateReleaseID && !p.differs(p.candidate):
		return nil
	}
	return refused
}

// GetRollout returns the desired state of an agent in an environment with its status.
func (s *Service) GetRollout(ctx context.Context, actor core.Actor, agentID, environment string) (Rollout, error) {
	if !core.IsUUID(agentID) {
		return Rollout{}, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	var out Rollout
	err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsRead, func(ctx context.Context, tx pgx.Tx) error {
		env, err := loadEnv(ctx, tx, environment)
		if err != nil {
			return err
		}
		out, err = readRollout(ctx, tx, agentID, env)
		return err
	})
	return out, err
}

// ListRolloutRevisions lists the generations of a rollout, newest first.
func (s *Service) ListRolloutRevisions(ctx context.Context, actor core.Actor, agentID, environment string, limit int) ([]RolloutRevision, error) {
	if !core.IsUUID(agentID) {
		return nil, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	var known bool
	if err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsRead, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM agents WHERE id = $1)`, agentID).Scan(&known)
	}); err != nil {
		return nil, err
	}
	if !known {
		return nil, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	return s.History(ctx, actor, agentID, environment, limit)
}

func readRollout(ctx context.Context, tx pgx.Tx, agentID string, env envRow) (Rollout, error) {
	cur, ok, err := currentActive(ctx, tx, agentID, env.id)
	if err != nil {
		return Rollout{}, fmt.Errorf("read active version: %w", err)
	}
	if !ok {
		// Nothing runs yet. A promotion that waits for approval is still part of the picture.
		pending, err := pendingPromotion(ctx, tx, agentID, env.id)
		if err != nil {
			return Rollout{}, err
		}
		if pending == "" {
			return Rollout{}, core.Errorf(core.ErrNotFound, "nothing is deployed to %s", env.name)
		}
		return Rollout{AgentID: agentID, Environment: env.name, Status: RolloutStatus{State: "PENDING", Phase: PhaseAccepted, Message: "waiting for a promotion to be approved", PendingPromotion: pending}}, nil
	}
	r := Rollout{AgentID: agentID, Environment: env.name, Generation: cur.Generation}
	r.Spec.Strategy = cur.Strategy
	if r.Spec.Strategy.Type == "" {
		r.Spec.Strategy.Type = StrategyImmediate
	}
	r.Spec.Paused = cur.Paused
	switch {
	case cur.State == "REVOKED":
		n := cur.VersionNumber
		r.Spec.Version, r.Spec.Revoked = &n, true
	case cur.hasCandidate():
		n := cur.CandidateVersionNumber
		r.Spec.Version = &n
	default:
		n := cur.VersionNumber
		r.Spec.Version = &n
	}
	if cur.State == "ACTIVE" {
		// The connections of the release Version names: what the slot it serves in pins.
		slot := "stable"
		if cur.hasCandidate() {
			slot = "candidate"
		}
		_, pins, err := readPins(ctx, tx, agentID, env.id, cur.Generation, slot)
		if err != nil {
			return Rollout{}, err
		}
		for _, p := range pins {
			r.Spec.Connections = append(r.Spec.Connections, RolloutConnection{Server: p.server, BindingVersion: p.bindingVersion, Scope: p.scope})
		}
	}
	r.Status = RolloutStatus{
		State: cur.State, Digest: cur.Digest, CurrentVersion: cur.VersionNumber,
		CandidateVersion: cur.CandidateVersionNumber, CurrentStep: cur.CurrentStep, Paused: cur.Paused,
	}
	if cur.hasCandidate() {
		r.Status.Split = cur.Strategy.splitAt(cur.CurrentStep)
		if cur.Strategy.Type == StrategyCanary && !cur.Paused && cur.CurrentStep < len(cur.Strategy.Steps) && cur.Strategy.Steps[cur.CurrentStep].Pause > 0 {
			r.Status.NextStepAt = cur.StepStartedAt.Add(cur.Strategy.Steps[cur.CurrentStep].Pause)
		}
	}
	err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT v.version FROM agent_rollout_revisions d JOIN agent_versions v ON v.id = d.agent_version_id
			WHERE d.agent_id = $1 AND d.environment_id = $2 AND d.release_id <> $3 AND d.kind NOT IN ('canary', 'blue-green') ORDER BY d.generation DESC LIMIT 1), 0)`,
		agentID, env.id, cur.ReleaseID).Scan(&r.Status.PreviousVersion)
	if err != nil {
		return Rollout{}, fmt.Errorf("read previous version: %w", err)
	}
	r.Status.Observations, err = readObservations(ctx, tx, agentID, env.id)
	if err != nil {
		return Rollout{}, err
	}
	if r.Status.PendingPromotion, err = pendingPromotion(ctx, tx, agentID, env.id); err != nil {
		return Rollout{}, err
	}
	r.Status.Phase, r.Status.Message = Aggregate(cur.Generation, cur.Digest, cur.desiredSplit(), r.Status.Observations)
	for i, o := range r.Status.Observations {
		if i == 0 || o.Generation < r.Status.ObservedGeneration {
			r.Status.ObservedGeneration = o.Generation
		}
	}
	return r, nil
}

// pendingPromotion returns the id of the promotion that waits for approval to change an agent in
// an environment, or "". There is at most one.
func pendingPromotion(ctx context.Context, tx pgx.Tx, agentID, envID string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT id::text FROM promotion_requests
		WHERE agent_id = $1 AND target_environment_id = $2 AND state = 'awaiting_approval' ORDER BY created_at DESC LIMIT 1), '')`, agentID, envID).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("read pending promotion: %w", err)
	}
	return id, nil
}

// deriveProductionChange handles applying a version to a gated environment. What already runs there
// is left alone. A pending promotion for the same release is returned again. Otherwise the server
// requests a promotion from the previous environment on the path, which checks the evidence and the
// gate; a pending promotion for another release is then superseded, because the latest declared
// intent wins. It returns the id of the promotion that now waits for approval, or "" when the
// environment has no gate and the change took effect at once.
func (s *Service) deriveProductionChange(ctx context.Context, tx pgx.Tx, actor core.Actor, in ApplyRolloutInput, env envRow, cur Active, exists bool, expected int64) (string, derived, error) {
	v, err := loadVersion(ctx, tx, in.AgentID, *in.Spec.Version)
	if err != nil {
		return "", derived{}, err
	}
	strategy, paused := in.Spec.Strategy, in.Spec.Paused
	if exists && cur.ReleaseID == v.releaseID && cur.State == "ACTIVE" {
		if cur.hasCandidate() {
			// The stable version again ends a candidate. It only reduces what is exposed to a release
			// that was already approved, so it needs no approval.
			if _, err := activate(ctx, tx, actor, activation{agentID: in.AgentID, env: env, version: v, kind: "abort", expected: expected}); err != nil {
				return "", derived{}, err
			}
		}
		return "", derived{}, nil // already what is desired
	}
	if strategy.progressive() && exists && cur.State == "ACTIVE" && cur.CandidateReleaseID == v.releaseID && sameStrategy(cur.Strategy, cur.Paused, strategy, paused) {
		return "", derived{}, nil // the same canary is already running
	}
	var stgEnabled bool
	if err := tx.QueryRow(ctx, `SELECT enabled FROM environments WHERE environment_name = 'stg'`).Scan(&stgEnabled); err != nil {
		return "", derived{}, fmt.Errorf("read staging state: %w", err)
	}
	from := "dev"
	if stgEnabled {
		from = "stg"
	}
	var oldID, oldRelease string
	var oldStrategy []byte
	err = tx.QueryRow(ctx, `SELECT id::text, release_id::text, strategy FROM promotion_requests
		WHERE agent_id = $1 AND target_environment_id = $2 AND state = 'awaiting_approval' ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, in.AgentID, env.id).Scan(&oldID, &oldRelease, &oldStrategy)
	switch {
	case err == nil && oldRelease == v.releaseID:
		if os, op, derr := decodeStrategy(oldStrategy); derr == nil && sameStrategy(os, op, strategy, paused) {
			return oldID, derived{}, nil
		}
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return "", derived{}, fmt.Errorf("read pending promotion: %w", err)
	}
	p, err := s.requestPromotionTx(ctx, tx, actor, PromotionInput{AgentID: in.AgentID, VersionNumber: v.number, From: from, To: env.name, ExpectedTargetGeneration: expected, Strategy: strategy, Paused: paused})
	if err != nil {
		return "", derived{}, err
	}
	if oldID != "" {
		if _, err := tx.Exec(ctx, `UPDATE promotion_requests SET state = 'cancelled', failure_reason = $2, updated_at = now() WHERE id = $1`, oldID, "superseded by promotion "+p.ID); err != nil {
			return "", derived{}, fmt.Errorf("supersede promotion: %w", err)
		}
		if err := core.Audit(ctx, tx, actor, "promotion.supersede", "promotion", oldID, map[string]any{"agentId": in.AgentID, "by": p.ID}); err != nil {
			return "", derived{}, err
		}
	}
	d := derived{requested: true, superseded: oldID != ""}
	if p.State == PromotionAwaitingApproval {
		return p.ID, d, nil
	}
	return "", d, nil
}

// applyTrace is what one apply did, for its span and its counters.
type applyTrace struct {
	environment string
	before      int64
	requested   bool
	superseded  bool
}

// derived says what deriving a production change did.
type derived struct{ requested, superseded bool }

// RevokeRollout stops an environment serving an agent: it sets revoked on the current spec, with
// the stable version read in the same transaction. Revoking a revoked rollout changes nothing.
func (s *Service) RevokeRollout(ctx context.Context, actor core.Actor, agentID, environment string, expectedGeneration *int64) (Rollout, error) {
	if !core.IsUUID(agentID) {
		return Rollout{}, core.Errorf(core.ErrNotFound, "agent does not exist")
	}
	in := ApplyRolloutInput{AgentID: agentID, Environment: environment, Spec: RolloutSpec{Revoked: true, Strategy: Strategy{Type: StrategyImmediate}}, ExpectedGeneration: expectedGeneration}
	var out Rollout
	err := core.InTx(ctx, s.pool, actor, core.PermDeploymentsManage, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		out, _, err = s.applyRolloutTx(ctx, tx, actor, in)
		return err
	})
	return out, err
}
