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
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

func checkSecretEntry(fleet string, fleetOK bool, own map[string][]SecretGrant, elsewhere, seen map[string]bool, e SecretReportEntry) (SecretReportEntry, SecretRefusalReason) {
	account, okA := canonicalID(e.AccountID)
	version, okV := canonicalID(e.VersionID)
	if !fleetOK || !okA || !okV || e.Environment == "" || e.SecretRef == "" ||
		(e.State != SecretStateApplied && e.State != SecretStateUnresolved) {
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
	var match *SecretGrant
	for i := range grants {
		if grants[i].AccountID == account {
			match = &grants[i]
			break
		}
	}
	if match == nil {
		return SecretReportEntry{}, SecretRefusedForeignAccount
	}
	if match.Environment != e.Environment || match.SecretRef != e.SecretRef {
		return SecretReportEntry{}, SecretRefusedMismatch
	}
	if seen[version] {
		return SecretReportEntry{}, SecretRefusedDuplicate
	}
	seen[version] = true
	return SecretReportEntry{AccountID: account, FleetID: fleet, Environment: match.Environment, SecretRef: match.SecretRef, VersionID: version, State: e.State}, ""
}

// secretGrantQuerier is what LoadSecretGrants needs: a transaction or a pool.
type secretGrantQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// LoadSecretGrants reads the grant records of a fleet. Run it in a transaction of the fleet role scoped to the fleet
// (robotelos.fleet_id): row level security then returns only the fleet's own records of accounts still granted to it.
func LoadSecretGrants(ctx context.Context, q secretGrantQuerier, fleetID string) ([]SecretGrant, error) {
	rows, err := q.Query(ctx, `SELECT account_id::text, fleet_id::text, environment, secret_ref, version_id::text
		FROM secret_versions WHERE fleet_id = $1 ORDER BY account_id, environment, version_id`, fleetID)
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
