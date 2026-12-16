// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/internal/pglock"
)

// ErrSuperseded means the stream's epoch is no longer the fleet's: a newer stream began. The old
// stream may not write any more.
var ErrSuperseded = errors.New("a newer observation stream of this fleet has begun")

// ObservedObject is the stored latest state of one observed thing.
type ObservedObject struct {
	Kind          string
	Name          string
	Generation    int64
	Phase         string
	Digest        string
	Message       string
	ReadyReplicas int
	// CandidateDigest and CandidatePercent: for a release, the split the fleet applied.
	CandidateDigest  string
	CandidatePercent int
	// EffectiveRevision and CandidateEffectiveRevision: for a release, the revisions the fleet's runtime confirmed it
	// stored (ADR 0049); empty when it reported none.
	EffectiveRevision          string
	CandidateEffectiveRevision string
	Epoch                      string
	Seq                        int64
	ObservedAt                 time.Time
}

// Session is the fleet's current observation stream: the epoch, the newest sequence applied, and
// when the control plane last heard from it.
type Session struct {
	Epoch        string
	LastSeq      int64
	AgentVersion string
	FirstSeenAt  time.Time
	LastSeenAt   time.Time
}

// Observation is what the control plane knows a fleet observes, with its age.
type Observation struct {
	Session Session
	Objects []ObservedObject
}

// touchEvery limits how often a heartbeat writes: the last seen time is exact to this much.
const touchEvery = time.Second

// Observed returns what the fleet observes. It reads as the control role, across fleets.
func (c *Coordinator) Observed(ctx context.Context, fleetID string) (Observation, error) {
	var out Observation
	err := c.control.QueryRow(ctx, `SELECT epoch, last_seq, agent_version, first_seen_at, last_seen_at FROM fleet_observation_sessions WHERE fleet_id = $1`, fleetID).
		Scan(&out.Session.Epoch, &out.Session.LastSeq, &out.Session.AgentVersion, &out.Session.FirstSeenAt, &out.Session.LastSeenAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, fmt.Errorf("read the observation session: %w", err)
	}
	rows, err := c.control.Query(ctx, `SELECT kind, name, generation, phase, digest, message, ready_replicas, candidate_digest, candidate_percent, effective_revision, candidate_effective_revision, epoch, seq, observed_at
		FROM fleet_observed_objects WHERE fleet_id = $1 ORDER BY kind, name`, fleetID)
	if err != nil {
		return out, fmt.Errorf("read observed objects: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var o ObservedObject
		if err := rows.Scan(&o.Kind, &o.Name, &o.Generation, &o.Phase, &o.Digest, &o.Message, &o.ReadyReplicas, &o.CandidateDigest, &o.CandidatePercent, &o.EffectiveRevision, &o.CandidateEffectiveRevision, &o.Epoch, &o.Seq, &o.ObservedAt); err != nil {
			return out, fmt.Errorf("scan an observed object: %w", err)
		}
		out.Objects = append(out.Objects, o)
	}
	return out, rows.Err() //nolint:wrapcheck // the cursor's own error
}

// inFleetTx runs fn in a transaction scoped to the fleet.
func (c *Coordinator) inFleetTx(ctx context.Context, fleetID string, fn func(pgx.Tx) error) error {
	err := pgx.BeginFunc(ctx, c.fleet, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('robotelos.fleet_id', $1, true)`, fleetID); err != nil {
			return fmt.Errorf("set fleet context: %w", err)
		}
		return fn(tx)
	})
	if err != nil {
		return fmt.Errorf("fleet transaction: %w", pglock.Classify(err))
	}
	return nil
}

// BeginObservation starts or replaces the fleet's session with the epoch. A stream that begins
// supersedes any earlier one.
func (c *Coordinator) BeginObservation(ctx context.Context, fleetID, epoch, agentVersion string) error {
	if epoch == "" {
		return core.Errorf(core.ErrInvalid, "a hello needs an epoch")
	}
	return c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO fleet_observation_sessions (fleet_id, epoch, last_seq, agent_version) VALUES ($1, $2, 0, $3)
			ON CONFLICT (fleet_id) DO UPDATE SET epoch = EXCLUDED.epoch, last_seq = CASE WHEN fleet_observation_sessions.epoch = EXCLUDED.epoch THEN fleet_observation_sessions.last_seq ELSE 0 END, agent_version = EXCLUDED.agent_version,
				first_seen_at = CASE WHEN fleet_observation_sessions.epoch = EXCLUDED.epoch THEN fleet_observation_sessions.first_seen_at ELSE now() END,
				last_seen_at = now()`, fleetID, epoch, agentVersion)
		if err != nil {
			return fmt.Errorf("begin the observation session: %w", err)
		}
		return recordEvent(ctx, tx, fleetEvent{fleetID: fleetID, kind: "fleet.session", message: "an observation stream began (agent " + agentVersion + ", epoch " + epoch + ")"})
	})
}

// session locks the fleet's session row and returns its last sequence, or ErrSuperseded when the
// stream's epoch is not the current one.
func session(ctx context.Context, tx pgx.Tx, fleetID, epoch string) (int64, error) {
	var current string
	var last int64
	err := tx.QueryRow(ctx, `SELECT epoch, last_seq FROM fleet_observation_sessions WHERE fleet_id = $1 FOR UPDATE`, fleetID).Scan(&current, &last)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && current != epoch) {
		return 0, ErrSuperseded
	}
	if err != nil {
		return 0, fmt.Errorf("lock the observation session: %w", err)
	}
	return last, nil
}

func conditionsOrNull(c json.RawMessage) any {
	if len(c) == 0 || !json.Valid(c) {
		return nil
	}
	return []byte(c)
}

func upsertObject(ctx context.Context, tx pgx.Tx, fleetID, epoch string, seq int64, o fleet.ObservedObject) error {
	if o.Kind != "release" && o.Kind != "pool" && o.Kind != "secret" {
		return core.Errorf(core.ErrInvalid, "an observed object is a release, a pool or a secret, not %q", o.Kind)
	}
	if o.Name == "" {
		return core.Errorf(core.ErrInvalid, "an observed object needs a name")
	}
	if o.Kind == "secret" {
		// A secret observation is its version id and its state; nothing else the agent sent is stored.
		o = fleet.ObservedObject{Kind: o.Kind, Name: o.Name, Phase: o.Phase}
	}
	_, err := tx.Exec(ctx, `INSERT INTO fleet_observed_objects (fleet_id, kind, name, generation, phase, digest, message, ready_replicas, conditions, epoch, seq, observed_at, candidate_digest, candidate_percent,
			effective_revision, candidate_effective_revision)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, now(), $12, $13, $14, $15)
		ON CONFLICT (fleet_id, kind, name) DO UPDATE SET generation = EXCLUDED.generation, phase = EXCLUDED.phase, digest = EXCLUDED.digest,
			message = EXCLUDED.message, ready_replicas = EXCLUDED.ready_replicas, conditions = EXCLUDED.conditions, epoch = EXCLUDED.epoch,
			seq = EXCLUDED.seq, observed_at = now(),
			candidate_digest = EXCLUDED.candidate_digest, candidate_percent = EXCLUDED.candidate_percent,
			effective_revision = EXCLUDED.effective_revision, candidate_effective_revision = EXCLUDED.candidate_effective_revision`,
		fleetID, o.Kind, o.Name, o.Generation, o.Phase, o.Digest, o.Message, o.ReadyReplicas, conditionsOrNull(o.Conditions), epoch, seq,
		o.CandidateDigest, o.CandidatePercent, o.EffectiveRevision, o.CandidateEffectiveRevision)
	if err != nil {
		return fmt.Errorf("store an observed object: %w", err)
	}
	return nil
}

// releaseNames are the names (account/agent/environment) of the releases among the objects.
func releaseNames(objects []fleet.ObservedObject) []string {
	names := make([]string, 0, len(objects))
	for _, o := range objects {
		if o.Kind == "release" {
			names = append(names, o.Name)
		}
	}
	return names
}

// releaseObservationName is the name of an observation row as the stream says it: account/agent/environment.
const releaseObservationName = `(o.account_id::text || '/' || o.agent_id::text || '/' || e.environment_name)`

// pruneReleaseObservations removes the fleet's observations of releases that are not in keep. The stream's set is
// the whole truth of what the fleet observes, so a release it no longer reports must not stay "observed" in the
// table that status and the settle step read. It runs in the transaction that records the sequence.
func pruneReleaseObservations(ctx context.Context, tx pgx.Tx, fleetID string, keep []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agent_rollout_observations o USING environments e
		WHERE o.fleet_id = $1 AND e.id = o.environment_id AND NOT (`+releaseObservationName+` = ANY($2::text[]))`, fleetID, keep); err != nil {
		return fmt.Errorf("remove observations of releases that vanished: %w", err)
	}
	return nil
}

// dropReleaseObservation removes the fleet's observation of one release.
func dropReleaseObservation(ctx context.Context, tx pgx.Tx, fleetID, name string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM agent_rollout_observations o USING environments e
		WHERE o.fleet_id = $1 AND e.id = o.environment_id AND `+releaseObservationName+` = $2`, fleetID, name); err != nil {
		return fmt.Errorf("remove the observation of a release: %w", err)
	}
	return nil
}

// ApplyState replaces the fleet's whole set with the objects, if seq is newer than the last
// applied in this epoch, and returns the newest sequence applied.
func (c *Coordinator) ApplyState(ctx context.Context, fleetID, epoch string, seq int64, objects []fleet.ObservedObject) (int64, error) {
	var acked int64
	err := c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		last, err := session(ctx, tx, fleetID, epoch)
		if err != nil {
			return err
		}
		acked = last
		if seq <= last {
			return nil // an old or repeated message: nothing changes
		}
		objects, secrets, err := acceptObserved(ctx, tx, fleetID, objects)
		if err != nil {
			return err
		}
		kinds, names := make([]string, 0, len(objects)), make([]string, 0, len(objects))
		for _, o := range objects {
			if err := upsertObject(ctx, tx, fleetID, epoch, seq, o); err != nil {
				return err
			}
			kinds, names = append(kinds, o.Kind), append(names, o.Name)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fleet_observed_objects WHERE fleet_id = $1
			AND (kind, name) NOT IN (SELECT * FROM unnest($2::text[], $3::text[]))`, fleetID, kinds, names); err != nil {
			return fmt.Errorf("remove what vanished: %w", err)
		}
		if err := pruneReleaseObservations(ctx, tx, fleetID, releaseNames(objects)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE fleet_observation_sessions SET last_seq = $2, last_seen_at = now() WHERE fleet_id = $1`, fleetID, seq); err != nil {
			return fmt.Errorf("record the sequence: %w", err)
		}
		// The status tables are written in this transaction, under the lock on the session: a stream that was
		// superseded cannot land its report after the newer stream's.
		if err := applyTx(ctx, tx, fleetID, objects, secrets); err != nil {
			acked = last
			return err
		}
		acked = seq
		return nil
	})
	if err != nil {
		return 0, err
	}
	return acked, nil
}

// ApplyUpsert stores one changed object, if seq is newer than the last applied in this epoch.
func (c *Coordinator) ApplyUpsert(ctx context.Context, fleetID, epoch string, seq int64, o fleet.ObservedObject) (int64, error) {
	var acked int64
	err := c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		last, err := session(ctx, tx, fleetID, epoch)
		if err != nil {
			return err
		}
		acked = last
		if seq <= last {
			return nil
		}
		// A refused secret leaves nothing to store, and the sequence still advances.
		objects, secrets, err := acceptObserved(ctx, tx, fleetID, []fleet.ObservedObject{o})
		if err != nil {
			return err
		}
		for _, o := range objects {
			if err := upsertObject(ctx, tx, fleetID, epoch, seq, o); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE fleet_observation_sessions SET last_seq = $2, last_seen_at = now() WHERE fleet_id = $1`, fleetID, seq); err != nil {
			return fmt.Errorf("record the sequence: %w", err)
		}
		if err := applyTx(ctx, tx, fleetID, objects, secrets); err != nil {
			acked = last
			return err
		}
		acked = seq
		return nil
	})
	if err != nil {
		return 0, err
	}
	return acked, nil
}

// ApplyDelete removes one object, if seq is newer than the last applied in this epoch.
func (c *Coordinator) ApplyDelete(ctx context.Context, fleetID, epoch string, seq int64, kind, name string) (int64, error) {
	var acked int64
	err := c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		last, err := session(ctx, tx, fleetID, epoch)
		if err != nil {
			return err
		}
		acked = last
		if seq <= last {
			return nil
		}
		if id, ok := canonicalID(name); ok && kind == "secret" {
			name = id // a secret observation is stored under its canonical version id; its state is never deleted
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fleet_observed_objects WHERE fleet_id = $1 AND kind = $2 AND name = $3`, fleetID, kind, name); err != nil {
			return fmt.Errorf("delete an observed object: %w", err)
		}
		if kind == "release" {
			if err := dropReleaseObservation(ctx, tx, fleetID, name); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE fleet_observation_sessions SET last_seq = $2, last_seen_at = now() WHERE fleet_id = $1`, fleetID, seq); err != nil {
			return fmt.Errorf("record the sequence: %w", err)
		}
		acked = seq
		return nil
	})
	return acked, err
}

// Touch records that the fleet is alive. It writes at most once a second.
func (c *Coordinator) Touch(ctx context.Context, fleetID, epoch string) (int64, error) {
	var acked int64
	err := c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		last, err := session(ctx, tx, fleetID, epoch)
		if err != nil {
			return err
		}
		acked = last
		_, err = tx.Exec(ctx, `UPDATE fleet_observation_sessions SET last_seen_at = now() WHERE fleet_id = $1 AND last_seen_at < now() - $2::interval`,
			fleetID, fmt.Sprintf("%d milliseconds", touchEvery.Milliseconds()))
		if err != nil {
			return fmt.Errorf("touch the session: %w", err)
		}
		return nil
	})
	return acked, err
}

// acceptObserved returns what a stream message stores: every object that is not a secret as it came, and of the
// secrets only the accepted ones (acceptSecretEntries: name = canonical version id, phase = APPLIED or UNRESOLVED,
// every other field ignored), with the accepted entries by version id for applyTx. A refused secret is logged and
// dropped; it never fails the message.
func acceptObserved(ctx context.Context, tx pgx.Tx, fleetID string, objects []fleet.ObservedObject) ([]fleet.ObservedObject, map[string]SecretReportEntry, error) {
	stored := make([]fleet.ObservedObject, 0, len(objects))
	var entries []SecretReportEntry
	for _, o := range objects {
		if o.Kind == "secret" {
			entries = append(entries, SecretReportEntry{VersionID: o.Name, State: o.Phase})
			continue
		}
		stored = append(stored, o)
	}
	if len(entries) == 0 {
		return stored, nil, nil
	}
	accepted, err := acceptSecretEntries(ctx, tx, fleetID, entries)
	if err != nil {
		return nil, nil, err
	}
	secrets := make(map[string]SecretReportEntry, len(accepted))
	for _, e := range accepted {
		stored = append(stored, secretObservation(e))
		secrets[e.VersionID] = e
	}
	return stored, secrets, nil
}

// apply hands what the stream observed to the tables that status, pool status and secret states are read from,
// so that nothing downstream needs to know which way a report arrived. secrets are the accepted secret entries by
// version id (acceptObserved); a secret object without one writes no state.
func applyTx(ctx context.Context, tx pgx.Tx, fleetID string, objects []fleet.ObservedObject, secrets map[string]SecretReportEntry) error {
	var statuses []fleet.StatusReport
	var pools []fleet.PoolStatus
	var accepted []SecretReportEntry
	for _, o := range objects {
		switch o.Kind {
		case "release":
			parts := strings.Split(o.Name, "/")
			if len(parts) != 3 {
				return core.Errorf(core.ErrInvalid, "a release is named account/agent/environment, not %q", o.Name)
			}
			statuses = append(statuses, fleet.StatusReport{
				AccountID: parts[0], AgentID: parts[1], Environment: parts[2],
				Generation: o.Generation, Phase: o.Phase, Digest: o.Digest, Message: o.Message,
				CandidateDigest: o.CandidateDigest, CandidatePercent: o.CandidatePercent,
				EffectiveRevision: o.EffectiveRevision, CandidateEffectiveRevision: o.CandidateEffectiveRevision,
			})
		case "pool":
			pools = append(pools, fleet.PoolStatus{
				PoolID: o.Name, ObservedGeneration: o.Generation, SourceDigest: o.Digest,
				ReadyReplicas: o.ReadyReplicas, Conditions: o.Conditions,
			})
		case "secret":
			if e, ok := secrets[o.Name]; ok {
				accepted = append(accepted, e)
			}
		}
	}
	if err := reportStatusTx(ctx, tx, fleetID, statuses); err != nil {
		return err
	}
	if err := reportPoolsTx(ctx, tx, fleetID, pools); err != nil {
		return err
	}
	return writeSecretStates(ctx, tx, fleetID, accepted)
}

type observeService struct {
	fleetv1.UnimplementedFleetObserveServer
	c   *Coordinator
	svc *grpcService
}

func objectFromProto(o *fleetv1.ObservedObject) fleet.ObservedObject {
	return fleet.ObservedObject{
		Kind: o.GetKind(), Name: o.GetName(), Generation: o.GetGeneration(), Phase: o.GetPhase(), Digest: o.GetDigest(),
		Message: o.GetMessage(), ReadyReplicas: int(o.GetReadyReplicas()), Conditions: o.GetConditionsJson(),
		CandidateDigest: o.GetCandidateDigest(), CandidatePercent: int(o.GetCandidatePercent()),
		EffectiveRevision: o.GetEffectiveRevision(), CandidateEffectiveRevision: o.GetCandidateEffectiveRevision(),
	}
}

// Observe serves one observation stream of a fleet.
func (s *observeService) Observe(stream grpc.BidiStreamingServer[fleetv1.ObserveRequest, fleetv1.ObserveResponse]) error {
	ctx := stream.Context()
	fleetID := identityOf(ctx).ID
	first, err := stream.Recv()
	if err != nil {
		return nil //nolint:nilerr // the client left before it said anything
	}
	hello := first.GetHello()
	if hello == nil || hello.GetEpoch() == "" {
		return status.Error(codes.InvalidArgument, "the first message must be a hello with an epoch")
	}
	epoch := hello.GetEpoch()
	if err := s.c.BeginObservation(ctx, fleetID, epoch, hello.GetAgentVersion()); err != nil {
		return s.svc.fail(ctx, "Observe", err)
	}
	for {
		msg, err := stream.Recv()
		if errors.Is(err, io.EOF) || ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return fmt.Errorf("receive an observation: %w", err)
		}
		var acked int64
		switch m := msg.GetMessage().(type) {
		case *fleetv1.ObserveRequest_StateOfWorld:
			objects := make([]fleet.ObservedObject, 0, len(m.StateOfWorld.GetObjects()))
			for _, o := range m.StateOfWorld.GetObjects() {
				objects = append(objects, objectFromProto(o))
			}
			acked, err = s.c.ApplyState(ctx, fleetID, epoch, m.StateOfWorld.GetSeq(), objects)
		case *fleetv1.ObserveRequest_Upsert:
			acked, err = s.c.ApplyUpsert(ctx, fleetID, epoch, m.Upsert.GetSeq(), objectFromProto(m.Upsert.GetObject()))
		case *fleetv1.ObserveRequest_Delete:
			acked, err = s.c.ApplyDelete(ctx, fleetID, epoch, m.Delete.GetSeq(), m.Delete.GetKind(), m.Delete.GetName())
		case *fleetv1.ObserveRequest_Heartbeat:
			acked, err = s.c.Touch(ctx, fleetID, epoch)
		default:
			return status.Error(codes.InvalidArgument, "a hello is sent once, first")
		}
		if errors.Is(err, ErrSuperseded) {
			return status.Error(codes.FailedPrecondition, ErrSuperseded.Error())
		}
		if err != nil {
			return s.svc.fail(ctx, "Observe", err)
		}
		if err := stream.Send(&fleetv1.ObserveResponse{AckedSeq: acked}); err != nil {
			return fmt.Errorf("acknowledge an observation: %w", err)
		}
	}
}
