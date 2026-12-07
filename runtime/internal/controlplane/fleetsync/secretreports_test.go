// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"reflect"
	"testing"
)

const (
	repFleet    = "00000000-0000-0000-0000-0000000000f1"
	repFleet2   = "00000000-0000-0000-0000-0000000000f2"
	repAccount  = "00000000-0000-0000-0000-0000000000b1"
	repAccount2 = "00000000-0000-0000-0000-0000000000b2"
	repVersion  = "10000000-0000-0000-0000-000000000001"
	repVersion2 = "10000000-0000-0000-0000-000000000002"
	repVersion3 = "10000000-0000-0000-0000-000000000003"
	repVersion4 = "10000000-0000-0000-0000-000000000004"
)

// The versions delivered to fleets: version 1 of account one to f1, version 2 of account two to f1, version 3 of account
// one to f2 only, and version 4 of account two to f1 (a second account on the shared fleet).
func repGrants() []SecretGrant {
	return []SecretGrant{
		{AccountID: repAccount, FleetID: repFleet, Environment: "dev", SecretRef: "secret://models/m1", VersionID: repVersion},
		{AccountID: repAccount2, FleetID: repFleet, Environment: "dev", SecretRef: "secret://models/m2", VersionID: repVersion2},
		{AccountID: repAccount, FleetID: repFleet2, Environment: "prod", SecretRef: "secret://models/m3", VersionID: repVersion3},
		{AccountID: repAccount2, FleetID: repFleet, Environment: "prod", SecretRef: "secret://mcp-bindings/x", VersionID: repVersion4},
	}
}

func entry(account, fleet, env, ref, version, state string) SecretReportEntry {
	return SecretReportEntry{AccountID: account, FleetID: fleet, Environment: env, SecretRef: ref, VersionID: version, State: state}
}

func TestValidateSecretReport(t *testing.T) {
	good := entry(repAccount, repFleet, "dev", "secret://models/m1", repVersion, SecretStateApplied)
	cases := []struct {
		name    string
		fleet   string
		entries []SecretReportEntry
		accept  int
		reasons []SecretRefusalReason
	}{
		{name: "a delivered version applied", fleet: repFleet, entries: []SecretReportEntry{good}, accept: 1},
		{
			name: "a delivered version unresolved", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount2, repFleet, "dev", "secret://models/m2", repVersion2, SecretStateUnresolved)}, accept: 1,
		},
		{
			name: "the fleet field may be empty: the reporting fleet is the authenticated one", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "", "dev", "secret://models/m1", repVersion, SecretStateApplied)}, accept: 1,
		},
		{
			name: "ids are compared in canonical form", fleet: "00000000-0000-0000-0000-0000000000F1",
			entries: []SecretReportEntry{entry("00000000-0000-0000-0000-0000000000B1", "", "dev", "secret://models/m1", "10000000-0000-0000-0000-000000000001", SecretStateApplied)}, accept: 1,
		},
		{
			name: "a version granted to another fleet only", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "", "prod", "secret://models/m3", repVersion3, SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedForeignFleet},
		},
		{
			name: "an entry that names another fleet", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, repFleet2, "dev", "secret://models/m1", repVersion, SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedForeignFleet},
		},
		{
			name: "a version never granted to anybody", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "", "dev", "secret://models/m1", "10000000-0000-0000-0000-0000000000ff", SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedNotGranted},
		},
		{
			name: "a version of the fleet under a foreign account", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount2, "", "dev", "secret://models/m1", repVersion, SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedForeignAccount},
		},
		{
			name: "another environment than delivered", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "", "prod", "secret://models/m1", repVersion, SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedMismatch},
		},
		{
			name: "another reference than delivered", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "", "dev", "secret://models/other", repVersion, SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedMismatch},
		},
		{
			name: "REQUESTED is the control plane's state, never a fleet's", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "", "dev", "secret://models/m1", repVersion, "REQUESTED")},
			reasons: []SecretRefusalReason{SecretRefusedInvalid},
		},
		{
			name: "an unknown state", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "", "dev", "secret://models/m1", repVersion, "REVOKED")},
			reasons: []SecretRefusalReason{SecretRefusedInvalid},
		},
		{
			name: "a version id that is not an id", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "", "dev", "secret://models/m1", "v1", SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedInvalid},
		},
		{
			name: "an account that is not an id", fleet: repFleet,
			entries: []SecretReportEntry{entry("", "", "dev", "secret://models/m1", repVersion, SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedInvalid},
		},
		{
			name: "a fleet field that is not an id", fleet: repFleet,
			entries: []SecretReportEntry{entry(repAccount, "f1", "dev", "secret://models/m1", repVersion, SecretStateApplied)},
			reasons: []SecretRefusalReason{SecretRefusedInvalid},
		},
		{
			name: "a reporting fleet that is not an id refuses everything", fleet: "",
			entries: []SecretReportEntry{good}, reasons: []SecretRefusalReason{SecretRefusedInvalid},
		},
		{
			name: "a version reported twice keeps the first", fleet: repFleet,
			entries: []SecretReportEntry{good, entry(repAccount, "", "dev", "secret://models/m1", repVersion, SecretStateUnresolved)},
			accept:  1, reasons: []SecretRefusalReason{SecretRefusedDuplicate},
		},
		{
			name: "a mixed report: the good entries pass, each bad one is refused", fleet: repFleet,
			entries: []SecretReportEntry{
				good,
				entry(repAccount2, "", "prod", "secret://mcp-bindings/x", repVersion4, SecretStateUnresolved),
				entry(repAccount, "", "prod", "secret://models/m3", repVersion3, SecretStateApplied),
				entry(repAccount2, "", "dev", "secret://models/m1", repVersion, SecretStateApplied),
			},
			accept: 2, reasons: []SecretRefusalReason{SecretRefusedForeignFleet, SecretRefusedForeignAccount},
		},
		{name: "an empty report", fleet: repFleet},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			accepted, refused := ValidateSecretReport(tc.fleet, repGrants(), tc.entries)
			if len(accepted) != tc.accept {
				t.Fatalf("accepted %d entries (%+v), want %d", len(accepted), accepted, tc.accept)
			}
			var reasons []SecretRefusalReason
			for _, r := range refused {
				reasons = append(reasons, r.Reason)
			}
			if !reflect.DeepEqual(reasons, tc.reasons) {
				t.Fatalf("refusals = %v, want %v", reasons, tc.reasons)
			}
			if len(accepted)+len(refused) != len(tc.entries) {
				t.Fatalf("%d accepted and %d refused of %d entries: every entry is accounted for", len(accepted), len(refused), len(tc.entries))
			}
		})
	}
}

// An accepted entry carries the reporting fleet and canonical ids, whatever the agent sent, so a writer stores what was
// delivered and never a string the agent chose.
func TestValidateSecretReportCanonicalizesAcceptedEntries(t *testing.T) {
	accepted, refused := ValidateSecretReport(repFleet, repGrants(), []SecretReportEntry{
		entry("00000000-0000-0000-0000-0000000000B1", "", "dev", "secret://models/m1", repVersion, SecretStateApplied),
	})
	if len(refused) != 0 || len(accepted) != 1 {
		t.Fatalf("accepted %v, refused %v", accepted, refused)
	}
	want := entry(repAccount, repFleet, "dev", "secret://models/m1", repVersion, SecretStateApplied)
	if accepted[0] != want {
		t.Fatalf("accepted %+v, want %+v", accepted[0], want)
	}
}

// A refusal keeps the entry as it was sent, for the log; it names no value because a report has none.
func TestValidateSecretReportRefusalKeepsTheEntry(t *testing.T) {
	bad := entry(repAccount2, "", "dev", "secret://models/m1", repVersion, SecretStateApplied)
	_, refused := ValidateSecretReport(repFleet, repGrants(), []SecretReportEntry{bad})
	if len(refused) != 1 || refused[0].Entry != bad {
		t.Fatalf("refused %+v, want the entry %+v", refused, bad)
	}
	if refused[0].Reason.String() != "foreign_account" {
		t.Fatalf("reason %q", refused[0].Reason.String())
	}
}

// Grants of other fleets never make an entry acceptable, and malformed grant rows are ignored rather than trusted.
func TestValidateSecretReportIgnoresMalformedGrants(t *testing.T) {
	grants := []SecretGrant{{AccountID: "x", FleetID: repFleet, Environment: "dev", SecretRef: "secret://models/m1", VersionID: repVersion}}
	_, refused := ValidateSecretReport(repFleet, grants, []SecretReportEntry{entry(repAccount, "", "dev", "secret://models/m1", repVersion, SecretStateApplied)})
	if len(refused) != 1 || refused[0].Reason != SecretRefusedNotGranted {
		t.Fatalf("refused %+v, want not_granted", refused)
	}
}
