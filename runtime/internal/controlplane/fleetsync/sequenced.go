// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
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
		})
	}
	return c.applySet(ctx, fleetID, epoch, seq, "release", objects, func(tx pgx.Tx) error {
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
	return c.applySet(ctx, fleetID, epoch, seq, "pool", objects, func(tx pgx.Tx) error {
		return reportPoolsTx(ctx, tx, fleetID, reports)
	})
}

// applySet stores the whole set of one kind in the fleet's session, if seq is newer than the last applied in the epoch,
// and runs report in the same transaction, so the status tables follow the session in order. A new epoch begins the
// session; it replaces nothing of the other kind, which the agent reports in a call of its own.
func (c *Coordinator) applySet(ctx context.Context, fleetID, epoch string, seq int64, kind string, objects []fleet.ObservedObject, report func(pgx.Tx) error) (acked int64, err error) {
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
		names := make([]string, 0, len(objects))
		for _, o := range objects {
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
