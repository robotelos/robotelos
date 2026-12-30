// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package fleetsync is the control plane's side of the fleet protocol. A fleet agent
// authenticates with its enrollment credential, learns that its desired state changed by
// reading a revision, fetches one consistent, content-addressed snapshot of what its fleet
// must serve, and reports what it observed. The snapshot is built only from the accounts the
// fleet was granted, by a database role that cannot see anything else; the reports are
// validated against the desired state, so a fleet cannot claim what was never asked of it.
// Nothing here writes desired state.
package fleetsync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/deploy"
	"github.com/robotelos/robotelos/runtime/controlplane/internal/reconcile"
)

// RevocationSnapshotRetention is the age, counted from the revocation's requested_at, after which a revocation leaves a
// fleet's snapshot, and only if that fleet's own state for it is APPLIED (plan-secrets-3b.md D10, owner decision:
// retention per fleet). The entry is dropped when both hold: this fleet's state is APPLIED AND requested_at is older than
// the retention. An entry this fleet has not applied is never dropped, whatever its age.
const RevocationSnapshotRetention = 30 * 24 * time.Hour

// ErrUnauthenticated means the credential is unknown or revoked.
var ErrUnauthenticated = errors.New("unauthenticated fleet")

// Coordinator serves fleets. It holds two pools: control, to look up enrollment credentials
// before a fleet is known, and fleet, scoped to one fleet per transaction by row level security.
type Coordinator struct {
	control *pgxpool.Pool
	fleet   *pgxpool.Pool
	poll    time.Duration
	// hub, when notifications are started, wakes waiting fleets; safety is how often a waiting
	// fleet reads its revision anyway.
	hub      atomic.Pointer[hub]
	safety   time.Duration
	bookmark time.Duration
	// bindCertificate makes a client certificate part of authentication: see RequireFleetCertificate.
	bindCertificate bool
}

// New constructs the coordinator over the robotelos_control and robotelos_fleet roles.
func New(control, fleet *pgxpool.Pool) (*Coordinator, error) {
	if control == nil || fleet == nil {
		return nil, errors.New("both PostgreSQL pools are required")
	}
	return &Coordinator{control: control, fleet: fleet, poll: 200 * time.Millisecond, safety: defaultSafetyInterval, bookmark: defaultBookmarkInterval}, nil
}

// SetPollInterval changes how often WaitRevision looks for a change (default 200 ms).
func (c *Coordinator) SetPollInterval(d time.Duration) { c.poll = d }

// RequireFleetCertificate makes every call present a verified TLS client certificate that names
// the same fleet as the enrollment credential (fleet.IDFromCertificate). A stolen credential is
// then useless without the fleet's private key, and a certificate is useless for another
// fleet's credential. A connection without client certificates, such as plain text, is refused,
// so the rule fails closed. Call it before the server starts; the server's TLS configuration
// must also verify client certificates against the fleet CA.
func (c *Coordinator) RequireFleetCertificate() { c.bindCertificate = true }

// SetSafetyInterval sets how often a waiting fleet reads its revision although no notification woke
// it (default 15 s); it matters only once StartNotifications was called.
func (c *Coordinator) SetSafetyInterval(d time.Duration) { c.safety = d }

// Identity is an authenticated fleet.
type Identity struct {
	ID    string
	Name  string
	Class string
}

// Authenticate resolves an enrollment credential to its fleet.
func (c *Coordinator) Authenticate(ctx context.Context, token string) (Identity, error) {
	var id Identity
	if token == "" {
		return id, ErrUnauthenticated
	}
	sum := sha256.Sum256([]byte(token))
	err := c.control.QueryRow(ctx, `SELECT f.id::text, f.name, f.fleet_class FROM fleet_registrations r JOIN fleets f ON f.id = r.fleet_id
		WHERE r.credential_hash = $1 AND r.revoked_at IS NULL AND f.status = 'active'`, hex.EncodeToString(sum[:])).Scan(&id.ID, &id.Name, &id.Class)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, ErrUnauthenticated
	}
	if err != nil {
		return id, fmt.Errorf("look up fleet credential: %w", err)
	}
	return id, nil
}

// The protocol types live in package fleet, which the agent shares; the coordinator uses them as they are.
type (
	Item         = fleet.Item
	Pool         = fleet.Pool
	Snapshot     = fleet.Snapshot
	StatusReport = fleet.StatusReport
	PoolStatus   = fleet.PoolStatus
)

// Revision returns the fleet's current desired-state revision.
func (c *Coordinator) Revision(ctx context.Context, fleetID string) (int64, error) {
	var rev int64
	err := pgx.BeginFunc(ctx, c.fleet, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.fleet_id', $1, true)`, fleetID); err != nil {
			return fmt.Errorf("set fleet context: %w", err)
		}
		err := tx.QueryRow(ctx, `SELECT revision FROM fleet_revisions WHERE fleet_id = $1`, fleetID).Scan(&rev)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("read revision: %w", err)
	}
	return rev, nil
}

// WaitRevision returns when the fleet's revision exceeds after, or after maxWait with the
// current revision. A fleet that is told nothing changed simply asks again.
//
// With notifications started (StartNotifications) a waiting fleet costs nothing while nothing
// changes: it is woken by the notification of its own fleet, and reads its revision only on the
// slow safety interval. Without them, or while the listener is down, it reads the revision every
// poll interval, as before.
func (c *Coordinator) WaitRevision(ctx context.Context, fleetID string, after int64, maxWait time.Duration) (int64, error) {
	c.touchFleet(ctx, fleetID) // a fleet that waits is alive
	deadline := time.NewTimer(maxWait)
	defer deadline.Stop()
	var w *waiter
	if h := c.hub.Load(); h != nil {
		// Register before reading, so that a change between the read and the wait is not lost.
		w = h.register(fleetID)
		defer h.unregister(fleetID, w)
	}
	for {
		rev, err := c.Revision(ctx, fleetID)
		if err != nil {
			return 0, err
		}
		if rev > after {
			return rev, nil
		}
		delay := c.poll
		var woken <-chan int64
		if w != nil && c.hub.Load().connected.Load() {
			delay, woken = c.safety, w.ch
		}
		pause := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			pause.Stop()
			return rev, ctx.Err()
		case <-deadline.C:
			pause.Stop()
			return rev, nil
		case got := <-woken:
			pause.Stop()
			if got > after {
				return got, nil
			}
		case <-pause.C:
		}
	}
}

// Snapshot builds the fleet's complete desired state in one repeatable-read transaction, so
// it never mixes two moments, as the fleet role: only granted accounts are visible.
func (c *Coordinator) Snapshot(ctx context.Context, fleetID string) (Snapshot, error) {
	snap := Snapshot{FleetID: fleetID, Items: []Item{}, Pools: []Pool{}}
	tx, err := c.fleet.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return snap, fmt.Errorf("begin snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.fleet_id', $1, true)`, fleetID); err != nil {
		return snap, fmt.Errorf("set fleet context: %w", err)
	}
	var class string
	if err := tx.QueryRow(ctx, `SELECT fleet_class FROM fleets WHERE id = $1`, fleetID).Scan(&class); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return snap, ErrUnauthenticated
		}
		return snap, fmt.Errorf("read fleet: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT epoch::text FROM control_epoch`).Scan(&snap.ControlEpoch); err != nil {
		return snap, fmt.Errorf("read the control epoch: %w", err)
	}
	if err := tx.QueryRow(ctx, `SELECT revision FROM fleet_revisions WHERE fleet_id = $1`, fleetID).Scan(&snap.Revision); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return snap, fmt.Errorf("read revision: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT a.account_id::text, a.agent_id::text, a.environment_name, a.generation, a.state, r.id::text, r.digest, r.schema_version, r.artifact,
			c.id::text, c.digest, c.schema_version, c.artifact, `+deploy.SplitPercentSQL+`, `+deploy.SplitMatchSQL+`, a.allowed_subject
		FROM agent_rollouts a JOIN agent_releases r ON r.id = a.release_id
		LEFT JOIN agent_releases c ON c.id = a.candidate_release_id AND a.state = 'ACTIVE'
		WHERE fleet_class_of(a.environment_name) = $1 ORDER BY a.account_id, a.agent_id, a.environment_name`, class)
	if err != nil {
		return snap, fmt.Errorf("read desired releases: %w", err)
	}
	for rows.Next() {
		var it Item
		var cID, cDigest, cArtifact *string
		var cSchema, cPercent *int
		var cMatch *string
		if err := rows.Scan(&it.AccountID, &it.AgentID, &it.Environment, &it.Generation, &it.State, &it.ReleaseID, &it.Digest, &it.SchemaVersion, &it.Artifact,
			&cID, &cDigest, &cSchema, &cArtifact, &cPercent, &cMatch, &it.AllowedPrincipal); err != nil {
			rows.Close()
			return snap, err
		}
		if cID != nil && cDigest != nil && cSchema != nil && cArtifact != nil {
			it.Candidate = &fleet.Candidate{ReleaseID: *cID, Digest: *cDigest, SchemaVersion: *cSchema, Artifact: *cArtifact}
			if cPercent != nil {
				it.Candidate.Percent = *cPercent
			}
			if cMatch != nil {
				it.Candidate.Match = *cMatch
			}
		}
		snap.Items = append(snap.Items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return snap, err
	}
	// The connections the current generation of each item pins, by slot: what the fleet needs to reach each MCP server.
	crows, err := tx.Query(ctx, `SELECT a.account_id::text, a.agent_id::text, a.environment_name, c.slot, c.server_id::text, c.server_name,
			c.server_version_id::text, c.binding_version_id::text, c.transport_type, c.auth_type, c.url, c.secret_ref
		FROM agent_rollout_connections c
		JOIN agent_rollouts a ON a.account_id = c.account_id AND a.agent_id = c.agent_id
			AND a.environment_id = c.environment_id AND a.generation = c.generation
		WHERE fleet_class_of(a.environment_name) = $1
		ORDER BY a.account_id, a.agent_id, a.environment_name, c.slot, c.server_name`, class)
	if err != nil {
		return snap, fmt.Errorf("read pinned connections: %w", err)
	}
	pinned := map[string][]fleet.Connection{}
	for crows.Next() {
		var key, slot string
		var c fleet.Connection
		var accountID, agentID, environment string
		if err := crows.Scan(&accountID, &agentID, &environment, &slot, &c.ServerID, &c.ServerName, &c.ServerVersionID,
			&c.BindingVersionID, &c.TransportType, &c.AuthType, &c.URL, &c.SecretRef); err != nil {
			crows.Close()
			return snap, fmt.Errorf("scan pinned connection: %w", err)
		}
		c.Slot = slot
		key = accountID + "/" + agentID + "/" + environment + "/" + slot
		pinned[key] = append(pinned[key], c)
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return snap, err
	}
	for i := range snap.Items {
		it := &snap.Items[i]
		it.Connections = pinned[it.Key()+"/stable"]
		if it.Candidate != nil {
			it.Candidate.Connections = pinned[it.Key()+"/candidate"]
		}
		// The effective revision of each slot is computed before the digest. An item whose revision cannot be computed
		// is sent without one and logged; it never fails the snapshot of the whole fleet (ADR 0049).
		if err := it.SetEffectiveRevisions(); err != nil {
			slog.WarnContext(ctx, "an item is sent without an effective revision", "fleet", fleetID, "key", it.Key(), "error", err)
		}
	}
	prow, err := tx.Query(ctx, `SELECT id::text, name, generation, digest, state, replicas_min, replicas_max, profile, placement FROM runtime_pool_intents ORDER BY name`)
	if err != nil {
		return snap, fmt.Errorf("read pool intents: %w", err)
	}
	for prow.Next() {
		var p Pool
		if err := prow.Scan(&p.ID, &p.Name, &p.Generation, &p.Digest, &p.State, &p.ReplicasMin, &p.ReplicasMax, &p.Profile, &p.Placement); err != nil {
			prow.Close()
			return snap, err
		}
		snap.Pools = append(snap.Pools, p)
	}
	prow.Close()
	if err := prow.Err(); err != nil {
		return snap, err
	}
	if snap.SecretRevocations, err = readSecretRevocations(ctx, tx, fleetID); err != nil {
		return snap, err
	}
	sort.Slice(snap.Items, func(i, j int) bool { return snap.Items[i].Key() < snap.Items[j].Key() })
	snap.Digest = snap.ComputeDigest()
	return snap, nil
}

// readSecretRevocations reads the revocations of the versions this fleet holds (its own grant records), in a stable order,
// in the snapshot's transaction as the fleet role: row level security shows the fleet only its own grant records and the
// revocations of the accounts granted to it. An entry is left out only when this fleet reported it APPLIED and it was
// requested more than RevocationSnapshotRetention ago (the snapshot's now()); an entry this fleet has not applied is never
// left out. Nil when there is none, so the digest of a fleet without revocations stays that of items and pools.
func readSecretRevocations(ctx context.Context, tx pgx.Tx, fleetID string) ([]fleet.SecretRevocation, error) {
	rows, err := tx.Query(ctx, `SELECT r.account_id::text, r.environment, r.secret_ref, r.version_id::text
		FROM secret_revocations r
		JOIN secret_versions v ON v.account_id = r.account_id AND v.environment = r.environment
			AND v.secret_ref = r.secret_ref AND v.version_id = r.version_id AND v.fleet_id = $1
		LEFT JOIN secret_version_states st ON st.account_id = r.account_id AND st.fleet_id = $1
			AND st.environment = r.environment AND st.version_id = r.version_id
		WHERE NOT (COALESCE(st.state, '') = 'APPLIED' AND r.requested_at < now() - make_interval(secs => $2))
		ORDER BY r.account_id, r.environment COLLATE "C", r.secret_ref COLLATE "C", r.version_id`, fleetID, RevocationSnapshotRetention.Seconds())
	if err != nil {
		return nil, fmt.Errorf("read secret revocations: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (fleet.SecretRevocation, error) {
		var r fleet.SecretRevocation
		err := row.Scan(&r.AccountID, &r.Environment, &r.SecretRef, &r.VersionID)
		return r, err //nolint:wrapcheck // wrapped below with the operation
	})
	if err != nil {
		return nil, fmt.Errorf("scan secret revocations: %w", err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// ReportStatus stores a fleet's observations. Each report must concern something this fleet
// was asked to serve and must not claim a generation that was never desired. An older report
// never replaces a newer one, so a delayed or duplicated message is harmless.
func (c *Coordinator) ReportStatus(ctx context.Context, fleetID string, reports []StatusReport) error {
	if len(reports) == 0 {
		return nil
	}
	tx, err := c.fleet.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin report: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.fleet_id', $1, true)`, fleetID); err != nil {
		return fmt.Errorf("set fleet context: %w", err)
	}
	if err := reportStatusTx(ctx, tx, fleetID, reports); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit report: %w", err)
	}
	return nil
}

// reportStatusTx stores the reports in a transaction that is scoped to the fleet. The observation calls run it inside
// the transaction that holds the fleet's session, so the status tables never get a report of a stream that was
// superseded in the meantime.
func reportStatusTx(ctx context.Context, tx pgx.Tx, fleetID string, reports []StatusReport) error {
	var class string
	if err := tx.QueryRow(ctx, `SELECT fleet_class FROM fleets WHERE id = $1`, fleetID).Scan(&class); err != nil {
		return ErrUnauthenticated
	}
	for _, r := range reports {
		if reconcile.FleetClass(r.Environment) != class {
			return core.Errorf(core.ErrForbidden, "a %s fleet does not serve %s", class, r.Environment)
		}
		var desired int64
		var envID string
		err := tx.QueryRow(ctx, `SELECT a.generation, a.environment_id::text FROM agent_rollouts a
			WHERE a.account_id = $1 AND a.agent_id = $2 AND a.environment_name = $3`, r.AccountID, r.AgentID, r.Environment).Scan(&desired, &envID)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Errorf(core.ErrForbidden, "this fleet was not asked to serve that agent")
		}
		if err != nil {
			return fmt.Errorf("read desired generation: %w", err)
		}
		if r.Generation > desired {
			return core.Errorf(core.ErrInvalid, "generation %d was never desired (current is %d)", r.Generation, desired)
		}
		if r.CandidatePercent < 0 || r.CandidatePercent > 100 || (r.CandidateDigest == "" && r.CandidatePercent != 0) {
			return core.Errorf(core.ErrInvalid, "a split is a candidate digest with a share of 0 to 100 percent")
		}
		before, err := previousObservation(ctx, tx, r.AccountID, r.AgentID, envID, fleetID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO agent_rollout_observations (account_id, agent_id, environment_id, fleet_id, observed_generation, observed_release_digest, phase, message, reported_at,
				observed_candidate_digest, observed_candidate_percent, observed_effective_revision, observed_candidate_effective_revision)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now(), $9, $10, $11, $12)
			ON CONFLICT (account_id, agent_id, environment_id, fleet_id) DO UPDATE SET
				observed_generation = EXCLUDED.observed_generation, observed_release_digest = EXCLUDED.observed_release_digest,
				phase = EXCLUDED.phase, message = EXCLUDED.message, reported_at = now(),
				observed_candidate_digest = EXCLUDED.observed_candidate_digest, observed_candidate_percent = EXCLUDED.observed_candidate_percent,
				observed_effective_revision = EXCLUDED.observed_effective_revision, observed_candidate_effective_revision = EXCLUDED.observed_candidate_effective_revision
			WHERE agent_rollout_observations.observed_generation <= EXCLUDED.observed_generation`,
			r.AccountID, r.AgentID, envID, fleetID, r.Generation, r.Digest, r.Phase, r.Message, r.CandidateDigest, r.CandidatePercent,
			r.EffectiveRevision, r.CandidateEffectiveRevision); err != nil {
			if core.PgCode(err) == "23514" {
				return core.Errorf(core.ErrInvalid, "unknown phase %q", r.Phase)
			}
			if core.PgCode(err) == "42501" {
				return core.Errorf(core.ErrForbidden, "this fleet may not report for that account")
			}
			return fmt.Errorf("store status: %w", err)
		}
		if before.changedBy(r) {
			if err := recordEvent(ctx, tx, fleetEvent{
				fleetID: fleetID, accountID: r.AccountID, kind: "release.phase", agentID: r.AgentID, environment: r.Environment,
				generation: r.Generation, phase: r.Phase, digest: r.Digest, candidateDigest: r.CandidateDigest, candidatePercent: r.CandidatePercent, message: r.Message,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// ReportPools stores a fleet's observations of its pools, never regressing a generation and
// never claiming one that was not desired.
func (c *Coordinator) ReportPools(ctx context.Context, fleetID string, reports []PoolStatus) error {
	if len(reports) == 0 {
		return nil
	}
	tx, err := c.fleet.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin pool report: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.fleet_id', $1, true)`, fleetID); err != nil {
		return fmt.Errorf("set fleet context: %w", err)
	}
	if err := reportPoolsTx(ctx, tx, fleetID, reports); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit pool report: %w", err)
	}
	return nil
}

// reportPoolsTx is reportStatusTx for pools.
func reportPoolsTx(ctx context.Context, tx pgx.Tx, fleetID string, reports []PoolStatus) error {
	for _, r := range reports {
		var desired int64
		var poolName string
		err := tx.QueryRow(ctx, `SELECT generation, name FROM runtime_pool_intents WHERE id = $1`, r.PoolID).Scan(&desired, &poolName)
		if errors.Is(err, pgx.ErrNoRows) {
			return core.Errorf(core.ErrForbidden, "this fleet has no such pool")
		}
		if err != nil {
			return fmt.Errorf("read pool: %w", err)
		}
		if r.ObservedGeneration > desired {
			return core.Errorf(core.ErrInvalid, "pool generation %d was never desired (current is %d)", r.ObservedGeneration, desired)
		}
		conditions := r.Conditions
		if len(conditions) == 0 {
			conditions = json.RawMessage("[]")
		}
		var prevGen int64 = -1
		var prevReady int
		if err := tx.QueryRow(ctx, `SELECT observed_generation, ready_replicas FROM runtime_pool_status WHERE pool_id = $1`, r.PoolID).Scan(&prevGen, &prevReady); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read the previous pool status: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO runtime_pool_status (pool_id, fleet_id, observed_generation, source_digest, ready_replicas, conditions, reported_at)
			VALUES ($1, $2, $3, $4, $5, $6, now())
			ON CONFLICT (pool_id) DO UPDATE SET observed_generation = EXCLUDED.observed_generation, source_digest = EXCLUDED.source_digest,
				ready_replicas = EXCLUDED.ready_replicas, conditions = EXCLUDED.conditions, reported_at = now()
			WHERE runtime_pool_status.observed_generation <= EXCLUDED.observed_generation`,
			r.PoolID, fleetID, r.ObservedGeneration, r.SourceDigest, r.ReadyReplicas, conditions); err != nil {
			return fmt.Errorf("store pool status: %w", err)
		}
		if r.ObservedGeneration >= prevGen && (prevGen != r.ObservedGeneration || prevReady != r.ReadyReplicas) {
			if err := recordEvent(ctx, tx, fleetEvent{
				fleetID: fleetID, kind: "pool.status", generation: r.ObservedGeneration,
				message: fmt.Sprintf("pool %s: generation %d observed, %d ready replicas", poolName, r.ObservedGeneration, r.ReadyReplicas),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// RotateEpoch starts a new incarnation of the control plane's desired state and makes every fleet read it.
// An operator calls it after restoring the control database to an earlier point: the revisions and
// generations of the restored database are lower than what fleets accepted, and the new epoch is what lets them
// take it. It returns the new epoch. Revisions are advanced as well, so that waiting fleets wake up.
func (c *Coordinator) RotateEpoch(ctx context.Context) (string, error) {
	return RotateEpoch(ctx, c.control)
}

// RotateEpoch is Coordinator.RotateEpoch for a caller that has a connection and no coordinator, such as the
// operator command. db is a *pgx.Conn or a *pgxpool.Pool of a role that may update the epoch and the revisions.
func RotateEpoch(ctx context.Context, db interface {
	Begin(context.Context) (pgx.Tx, error)
},
) (string, error) {
	var epoch string
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Row level security shows the fleets only to robotelos_control. A login that is not a member would see none and
		// update none, which the count below cannot tell from a control plane without fleets: say what is missing.
		var member bool
		if err := tx.QueryRow(ctx, `SELECT pg_has_role(current_user, 'robotelos_control', 'USAGE')`).Scan(&member); err != nil {
			return fmt.Errorf("check the role: %w", err)
		}
		if !member {
			return errors.New("the database login must be a member of the robotelos_control role (ROBOTELOS_CONTROL_DATABASE_URL)")
		}
		if err := tx.QueryRow(ctx, `UPDATE control_epoch SET epoch = gen_random_uuid(), rotated_at = now() RETURNING epoch::text`).Scan(&epoch); err != nil {
			return fmt.Errorf("rotate the epoch: %w", err)
		}
		// One statement, so the update and the count see the same snapshot: a fleet created meanwhile cannot fail a correct rotation.
		var woken, fleets int64
		if err := tx.QueryRow(ctx, `WITH woken AS (UPDATE fleet_revisions SET revision = revision + 1, updated_at = now() RETURNING 1)
			SELECT (SELECT count(*) FROM woken), (SELECT count(*) FROM fleets)`).Scan(&woken, &fleets); err != nil {
			return fmt.Errorf("wake the fleets: %w", err)
		}
		// Row level security hides rows from a role that is not robotelos_control: updating fewer revisions than
		// there are fleets must never be reported as success, and the rollback keeps the epoch as it was.
		if woken != fleets {
			return fmt.Errorf("wake the fleets: updated %d fleet revisions but %d fleets exist (is this the robotelos_control role?)", woken, fleets)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("rotate the control epoch: %w", err)
	}
	return epoch, nil
}
