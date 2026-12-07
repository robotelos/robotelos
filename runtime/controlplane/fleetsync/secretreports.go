// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

// Server-side validation of a fleet's secret report (docs/architecture/plan-secrets-3b.md, step 0b, decision D7).
//
// A fleet reports, per secret version, whether it applied a revocation (APPLIED) or could not (UNRESOLVED). The control
// plane believes an entry only when it names a version that was delivered to that very fleet, in that account,
// environment and reference: the grant records of secret_versions. Anything else is refused entry by entry, so one bad
// entry does not hide the good ones and a fleet can never write a state for another fleet's or another account's
// version. The types here are local on purpose: the wire types come with step 0a and are mapped to these in step 0d.
// A report carries references and version ids only, never a value.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/fleet"
)

// The states a fleet may report. REQUESTED is the control plane's own state and is never accepted from a fleet.
const (
	SecretStateApplied    = "APPLIED"
	SecretStateUnresolved = "UNRESOLVED"
)

// SecretGrant is one grant record: a version delivered to a fleet (a row of secret_versions).
type SecretGrant struct {
	AccountID   string
	FleetID     string
	Environment string
	SecretRef   string
	VersionID   string
}

// SecretReportEntry is one entry of a fleet's secret report. FleetID may be empty: the reporting fleet is the
// authenticated one, and an entry that names any other fleet is refused.
type SecretReportEntry struct {
	AccountID   string
	FleetID     string
	Environment string
	SecretRef   string
	VersionID   string
	State       string
}

// SecretRefusalReason says why an entry was refused.
type SecretRefusalReason string

// The reasons an entry is refused.
const (
	// SecretRefusedInvalid: a malformed id, an empty field or a state a fleet may not report.
	SecretRefusedInvalid SecretRefusalReason = "invalid"
	// SecretRefusedForeignFleet: the entry names another fleet, or the version was delivered to another fleet only.
	SecretRefusedForeignFleet SecretRefusalReason = "foreign_fleet"
	// SecretRefusedForeignAccount: the version was delivered to this fleet, but in another account.
	SecretRefusedForeignAccount SecretRefusalReason = "foreign_account"
	// SecretRefusedNotGranted: no grant record of any fleet the caller can see names the version.
	SecretRefusedNotGranted SecretRefusalReason = "not_granted"
	// SecretRefusedMismatch: the version was delivered in this account, but under another environment or reference.
	SecretRefusedMismatch SecretRefusalReason = "mismatch"
	// SecretRefusedDuplicate: the version was already reported earlier in the same report.
	SecretRefusedDuplicate SecretRefusalReason = "duplicate"
	// SecretRefusedAmbiguous: this fleet holds the version under more than one account, so nothing says which account
	// the entry is for (fail closed).
	SecretRefusedAmbiguous SecretRefusalReason = "ambiguous"
)

func (r SecretRefusalReason) String() string { return string(r) }

// SecretRefusal is a refused entry, as it was sent, and the reason.
type SecretRefusal struct {
	Entry  SecretReportEntry
	Reason SecretRefusalReason
}

// canonicalID returns the canonical (lower-case, hyphenated) form of a UUID, or false.
func canonicalID(s string) (string, bool) {
	id, err := uuid.Parse(s)
	if err != nil || len(s) != 36 {
		return "", false
	}
	return id.String(), true
}

// ValidateSecretReport checks a report of fleetID against the grant records. It returns the accepted entries, with
// canonical ids and FleetID set to the reporting fleet, and the refused ones in report order. Grant records of other
// fleets are used only to tell a foreign fleet's version from one never granted; malformed grant records are ignored.
func ValidateSecretReport(fleetID string, granted []SecretGrant, entries []SecretReportEntry) (accepted []SecretReportEntry, refused []SecretRefusal) {
	fleet, fleetOK := canonicalID(fleetID)
	own := map[string][]SecretGrant{} // version id -> grant records of this fleet
	elsewhere := map[string]bool{}    // version ids delivered to other fleets
	for _, g := range granted {
		f, okF := canonicalID(g.FleetID)
		a, okA := canonicalID(g.AccountID)
		v, okV := canonicalID(g.VersionID)
		if !okF || !okA || !okV {
			continue
		}
		g.FleetID, g.AccountID, g.VersionID = f, a, v
		if fleetOK && f == fleet {
			own[v] = append(own[v], g)
		} else {
			elsewhere[v] = true
		}
	}
	seen := map[string]bool{}
	for _, e := range entries {
		out, reason := checkSecretEntry(fleet, fleetOK, own, elsewhere, seen, e)
		if reason != "" {
			refused = append(refused, SecretRefusal{Entry: e, Reason: reason})
			continue
		}
		accepted = append(accepted, out)
	}
	return accepted, refused
}

// checkSecretEntry checks one entry. An empty account, environment or reference is taken from this fleet's own grant of
// the version (a report on the wire names no account, the stream names only the version); a value that is given must
// match that grant.
func checkSecretEntry(fleet string, fleetOK bool, own map[string][]SecretGrant, elsewhere, seen map[string]bool, e SecretReportEntry) (SecretReportEntry, SecretRefusalReason) {
	account, okA := "", true
	if e.AccountID != "" {
		account, okA = canonicalID(e.AccountID)
	}
	version, okV := canonicalID(e.VersionID)
	if !fleetOK || !okA || !okV || (e.State != SecretStateApplied && e.State != SecretStateUnresolved) {
		return SecretReportEntry{}, SecretRefusedInvalid
	}
	if e.FleetID != "" {
		f, ok := canonicalID(e.FleetID)
		if !ok {
			return SecretReportEntry{}, SecretRefusedInvalid
		}
		if f != fleet {
			return SecretReportEntry{}, SecretRefusedForeignFleet
		}
	}
	grants, delivered := own[version]
	if !delivered {
		if elsewhere[version] {
			return SecretReportEntry{}, SecretRefusedForeignFleet
		}
		return SecretReportEntry{}, SecretRefusedNotGranted
	}
	// The trigger on secret_versions keeps a version id to one environment and reference per account, so more than one
	// grant of a version on this fleet means two accounts hold it: nothing says which one the entry is for.
	if len(grants) != 1 {
		return SecretReportEntry{}, SecretRefusedAmbiguous
	}
	match := grants[0]
	if account != "" && match.AccountID != account {
		return SecretReportEntry{}, SecretRefusedForeignAccount
	}
	if (e.Environment != "" && match.Environment != e.Environment) || (e.SecretRef != "" && match.SecretRef != e.SecretRef) {
		return SecretReportEntry{}, SecretRefusedMismatch
	}
	if seen[version] {
		return SecretReportEntry{}, SecretRefusedDuplicate
	}
	seen[version] = true
	return SecretReportEntry{AccountID: match.AccountID, FleetID: fleet, Environment: match.Environment, SecretRef: match.SecretRef, VersionID: version, State: e.State}, ""
}

// secretGrantQuerier is what LoadSecretGrants needs: a transaction or a pool.
type secretGrantQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// LoadSecretGrants reads the grant records of a fleet for the given version ids, the ones a report names. Run it in a
// transaction of the fleet role scoped to the fleet (robotelos.fleet_id): row level security then returns only the
// fleet's own records of accounts still granted to it. Only ids in canonical UUID form reach the query (a malformed id
// would raise an error that aborts the caller's transaction); without one, nothing is read.
func LoadSecretGrants(ctx context.Context, q secretGrantQuerier, fleetID string, versionIDs []string) ([]SecretGrant, error) {
	ids := make([]string, 0, len(versionIDs))
	for _, v := range versionIDs {
		if id, ok := canonicalID(v); ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := q.Query(ctx, `SELECT account_id::text, fleet_id::text, environment, secret_ref, version_id::text
		FROM secret_versions WHERE fleet_id = $1 AND version_id = ANY($2::uuid[]) ORDER BY account_id, environment, version_id`, fleetID, ids)
	if err != nil {
		return nil, fmt.Errorf("read the secret grant records of a fleet: %w", err)
	}
	grants, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SecretGrant, error) {
		var g SecretGrant
		err := r.Scan(&g.AccountID, &g.FleetID, &g.Environment, &g.SecretRef, &g.VersionID)
		return g, err //nolint:wrapcheck // wrapped below with the operation
	})
	if err != nil {
		return nil, fmt.Errorf("scan the secret grant records of a fleet: %w", err)
	}
	return grants, nil
}

// logSecretRefusal logs a refused entry: the fleet, the reason and the version id when it is one. A report carries no
// value; a malformed id is still not logged, because it is a string the agent chose.
func logSecretRefusal(ctx context.Context, fleetID string, reason SecretRefusalReason, versionID string) {
	version, ok := canonicalID(versionID)
	if !ok {
		version = "(not an id)"
	}
	slog.Default().WarnContext(ctx, "a secret report entry was refused", "fleet", fleetID, "reason", reason.String(), "version", version)
}

// acceptSecretEntries validates a fleet's secret entries in its fleet transaction. Version ids are canonicalized first:
// an entry whose id is not a UUID is refused before any query, so it can never make the query fail and abort the
// transaction. Then the fleet's own grant records of the reported versions are loaded and each entry is checked against
// them. Every refusal is logged and dropped; only a failure of the database is an error.
func acceptSecretEntries(ctx context.Context, tx pgx.Tx, fleetID string, entries []SecretReportEntry) ([]SecretReportEntry, error) {
	valid := make([]SecretReportEntry, 0, len(entries))
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		id, ok := canonicalID(e.VersionID)
		if !ok {
			logSecretRefusal(ctx, fleetID, SecretRefusedInvalid, e.VersionID)
			continue
		}
		valid, ids = append(valid, e), append(ids, id)
	}
	grants, err := LoadSecretGrants(ctx, tx, fleetID, ids)
	if err != nil {
		return nil, err
	}
	accepted, refused := ValidateSecretReport(fleetID, grants, valid)
	for _, r := range refused {
		logSecretRefusal(ctx, fleetID, r.Reason, r.Entry.VersionID)
	}
	return accepted, nil
}

// secretObservation is the observation stored for an accepted entry: the canonical version id and the state, nothing
// the agent wrote.
func secretObservation(e SecretReportEntry) fleet.ObservedObject {
	return fleet.ObservedObject{Kind: "secret", Name: e.VersionID, Phase: e.State}
}

// writeSecretStates stores the state of each accepted entry whose version is revoked, as the fleet role. A state only
// moves forward: APPLIED is never left, and a state equal to the stored one is not written, so a repeated report changes
// neither the row nor its updated_at and records no event. A version that is granted but not revoked has no row to
// write (the INSERT selects nothing), and never reaches the foreign key. An event is recorded only for a row that changed.
func writeSecretStates(ctx context.Context, tx pgx.Tx, fleetID string, accepted []SecretReportEntry) error {
	for _, e := range accepted {
		var state string
		err := tx.QueryRow(ctx, `INSERT INTO secret_version_states (account_id, fleet_id, environment, secret_ref, version_id, state)
			SELECT $1::uuid, $2::uuid, $3, $4, $5::uuid, $6
			WHERE EXISTS (SELECT 1 FROM secret_revocations r
				WHERE r.account_id = $1::uuid AND r.environment = $3 AND r.secret_ref = $4 AND r.version_id = $5::uuid)
			ON CONFLICT (account_id, fleet_id, environment, version_id) DO UPDATE SET state = EXCLUDED.state
				WHERE secret_version_states.state <> 'APPLIED' AND secret_version_states.state IS DISTINCT FROM EXCLUDED.state
			RETURNING state`, e.AccountID, fleetID, e.Environment, e.SecretRef, e.VersionID, e.State).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			continue // unchanged, or not revoked
		}
		if err != nil {
			return fmt.Errorf("store the state of a secret revocation: %w", err)
		}
		kind, text := "secret.revoked", "a secret revocation was applied (version "
		if state == SecretStateUnresolved {
			kind, text = "secret.unresolved", "a secret revocation could not be applied (version "
		}
		if err := recordEvent(ctx, tx, fleetEvent{fleetID: fleetID, kind: kind, message: text + e.VersionID + ")"}); err != nil {
			return err
		}
	}
	return nil
}
