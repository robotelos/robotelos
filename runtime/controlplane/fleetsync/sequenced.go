// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/controlplane/core"
)

// ReportStatusSeq is ReportStatus with the order, freshness and removal that the observation stream gives: the reports
// are the whole set of releases the fleet observes, in an epoch (one run of the agent) and with a sequence number.
// A report whose sequence is not newer than the last applied in that epoch is ignored (a delayed or repeated call
// changes nothing), a release that is no longer in the set is removed from the fleet's observation, and the fleet
// counts as alive. It returns the newest sequence applied. A transport that cannot hold a stream, such as the HTTP/1.1
// endpoint, has the same meaning this way.
func (c *Coordinator) ReportStatusSeq(ctx context.Context, fleetID, epoch string, seq int64, reports []StatusReport) (int64, error) {
	objects := make([]fleet.ObservedObject, 0, len(reports))
	for _, r := range reports {
		objects = append(objects, fleet.ObservedObject{
			Kind: "release", Name: r.AccountID + "/" + r.AgentID + "/" + r.Environment,
			Generation: r.Generation, Phase: r.Phase, Digest: r.Digest, Message: r.Message,
			CandidateDigest: r.CandidateDigest, CandidatePercent: r.CandidatePercent,
			EffectiveRevision: r.EffectiveRevision, CandidateEffectiveRevision: r.CandidateEffectiveRevision,
		})
	}
	return c.applySet(ctx, fleetID, epoch, seq, "release", fixedObjects(objects), func(tx pgx.Tx) error {
		return reportStatusTx(ctx, tx, fleetID, reports)
	})
}

// ReportPoolsSeq is ReportPools with an epoch and a sequence: see ReportStatusSeq.
func (c *Coordinator) ReportPoolsSeq(ctx context.Context, fleetID, epoch string, seq int64, reports []PoolStatus) (int64, error) {
	objects := make([]fleet.ObservedObject, 0, len(reports))
	for _, r := range reports {
		objects = append(objects, fleet.ObservedObject{
			Kind: "pool", Name: r.PoolID, Generation: r.ObservedGeneration, Digest: r.SourceDigest,
			ReadyReplicas: r.ReadyReplicas, Conditions: r.Conditions,
		})
	}
	return c.applySet(ctx, fleetID, epoch, seq, "pool", fixedObjects(objects), func(tx pgx.Tx) error {
		return reportPoolsTx(ctx, tx, fleetID, reports)
	})
}

// ReportSecretsSeq applies a fleet's whole set of secret reports (plan-secrets-3b.md, step 0d): what it did with each
// secret revocation it received. Like ReportPoolsSeq it is a set of its own: it replaces only the fleet's secret
// observations and never touches a release or a pool. In the one fleet transaction, after the session lock and the
// sequence check, the version ids are canonicalized (an id that is not a UUID is refused before any query), the fleet's
// own grant records of the reported versions are loaded and each entry is validated against them. A refused entry is
// logged and skipped, never an error, so it cannot stop the sequence or roll back anything else. An accepted entry is
// stored as an observation and, when its version is revoked, as the state of the revocation on this fleet; a state only
// moves forward, is never deleted, and an event is recorded only when it changed.
func (c *Coordinator) ReportSecretsSeq(ctx context.Context, fleetID, epoch string, seq int64, entries []SecretReportEntry) (int64, error) {
	var accepted []SecretReportEntry
	return c.applySet(ctx, fleetID, epoch, seq, "secret", func(tx pgx.Tx) ([]fleet.ObservedObject, error) {
		var err error
		if accepted, err = acceptSecretEntries(ctx, tx, fleetID, entries); err != nil {
			return nil, err
		}
		objects := make([]fleet.ObservedObject, 0, len(accepted))
		for _, e := range accepted {
			objects = append(objects, secretObservation(e))
		}
		return objects, nil
	}, func(tx pgx.Tx) error {
		return writeSecretStates(ctx, tx, fleetID, accepted)
	})
}

// fixedObjects is the set of a report whose objects do not depend on what the database holds.
func fixedObjects(objects []fleet.ObservedObject) func(pgx.Tx) ([]fleet.ObservedObject, error) {
	return func(pgx.Tx) ([]fleet.ObservedObject, error) { return objects, nil }
}

// applySet stores the whole set of one kind in the fleet's session, if seq is newer than the last applied in the epoch,
// and runs report in the same transaction, so the status tables follow the session in order. objects gives the set; it
// runs in the transaction after the sequence check, so a stale report reads nothing. A new epoch begins the session; it
// replaces nothing of the other kinds, which the agent reports in calls of their own.
func (c *Coordinator) applySet(ctx context.Context, fleetID, epoch string, seq int64, kind string, objects func(pgx.Tx) ([]fleet.ObservedObject, error), report func(pgx.Tx) error) (acked int64, err error) {
	if epoch == "" || seq < 1 {
		return 0, core.Errorf(core.ErrInvalid, "a sequenced report needs an epoch and a sequence of 1 or more")
	}
	err = c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		last, began, err := joinSession(ctx, tx, fleetID, epoch)
		if err != nil {
			return err
		}
		if began {
			if err := recordEvent(ctx, tx, fleetEvent{fleetID: fleetID, kind: "fleet.session", message: "an observation session began (reports, epoch " + epoch + ")"}); err != nil {
				return err
			}
		}
		acked = last
		if seq <= last {
			return nil // a delayed or repeated report: nothing changes
		}
		set, err := objects(tx)
		if err != nil {
			return err
		}
		names := make([]string, 0, len(set))
		for _, o := range set {
			if err := upsertObject(ctx, tx, fleetID, epoch, seq, o); err != nil {
				return err
			}
			names = append(names, o.Name)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fleet_observed_objects WHERE fleet_id = $1 AND kind = $2 AND NOT (name = ANY($3::text[]))`, fleetID, kind, names); err != nil {
			return fmt.Errorf("remove what vanished: %w", err)
		}
		if kind == "release" {
			if err := pruneReleaseObservations(ctx, tx, fleetID, names); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE fleet_observation_sessions SET last_seq = $2, last_seen_at = now() WHERE fleet_id = $1`, fleetID, seq); err != nil {
			return fmt.Errorf("record the sequence: %w", err)
		}
		if err := report(tx); err != nil {
			acked = last
			return err
		}
		acked = seq
		return nil
	})
	return acked, err
}

// joinSession returns the last sequence applied in the epoch, beginning the session when the fleet has none or has
// another epoch: a run of the agent that reports unary joins the session as it goes, where a stream says hello.
func joinSession(ctx context.Context, tx pgx.Tx, fleetID, epoch string) (last int64, began bool, err error) {
	var current string
	err = tx.QueryRow(ctx, `SELECT epoch, last_seq FROM fleet_observation_sessions WHERE fleet_id = $1 FOR UPDATE`, fleetID).Scan(&current, &last)
	if err == nil && current == epoch {
		return last, false, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, fmt.Errorf("read the observation session: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO fleet_observation_sessions (fleet_id, epoch, last_seq) VALUES ($1, $2, 0)
		ON CONFLICT (fleet_id) DO UPDATE SET epoch = EXCLUDED.epoch, last_seq = 0, first_seen_at = now(), last_seen_at = now()`, fleetID, epoch); err != nil {
		return 0, false, fmt.Errorf("begin the observation session: %w", err)
	}
	return 0, true, nil
}

// touchFleet records that the fleet is alive, from a call that proves it (a wait for a revision). It writes at most
// once a second and does nothing for a fleet that has not reported yet.
func (c *Coordinator) touchFleet(ctx context.Context, fleetID string) {
	_ = c.inFleetTx(ctx, fleetID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE fleet_observation_sessions SET last_seen_at = now() WHERE fleet_id = $1 AND last_seen_at < now() - $2::interval`,
			fleetID, fmt.Sprintf("%d milliseconds", touchEvery.Milliseconds()))
		return err //nolint:wrapcheck // best effort: liveness is a hint
	})
}
