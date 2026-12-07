// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetsync

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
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
			entries: []SecretReportEntry{entry("b1", "", "dev", "secret://models/m1", repVersion, SecretStateApplied)},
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

// A report on the wire names no account, and the stream names only the version: an empty account, environment or
// reference is taken from this fleet's own grant of the version. A value that is given must still match.
func TestValidateSecretReportFillsEmptyFieldsFromTheFleetsOwnGrant(t *testing.T) {
	cases := []struct {
		name   string
		in     SecretReportEntry
		reason SecretRefusalReason
	}{
		{name: "only the version and the state", in: entry("", "", "", "", repVersion4, SecretStateUnresolved)},
		{name: "no account, matching environment and reference", in: entry("", "", "prod", "secret://mcp-bindings/x", repVersion4, SecretStateApplied)},
		{name: "no account, another environment", in: entry("", "", "dev", "", repVersion4, SecretStateApplied), reason: SecretRefusedMismatch},
		{name: "no account, another reference", in: entry("", "", "", "secret://mcp-bindings/y", repVersion4, SecretStateApplied), reason: SecretRefusedMismatch},
		{name: "a given account must still match", in: entry(repAccount, "", "", "", repVersion4, SecretStateApplied), reason: SecretRefusedForeignAccount},
		{name: "a given account that is not an id", in: entry("b2", "", "", "", repVersion4, SecretStateApplied), reason: SecretRefusedInvalid},
		{name: "no account for a version of another fleet", in: entry("", "", "", "", repVersion3, SecretStateApplied), reason: SecretRefusedForeignFleet},
		{name: "no state", in: entry("", "", "", "", repVersion4, ""), reason: SecretRefusedInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			accepted, refused := ValidateSecretReport(repFleet, repGrants(), []SecretReportEntry{tc.in})
			if tc.reason != "" {
				if len(accepted) != 0 || len(refused) != 1 || refused[0].Reason != tc.reason {
					t.Fatalf("accepted %+v, refused %+v, want refused as %s", accepted, refused, tc.reason)
				}
				return
			}
			want := entry(repAccount2, repFleet, "prod", "secret://mcp-bindings/x", repVersion4, tc.in.State)
			if len(refused) != 0 || len(accepted) != 1 || accepted[0] != want {
				t.Fatalf("accepted %+v, refused %+v, want %+v", accepted, refused, want)
			}
		})
	}
}

// Two of this fleet's own grants name one version under two accounts: nothing says which account the report is for,
// so the entry is refused, with or without an account in it (fail closed).
func TestValidateSecretReportRefusesAVersionHeldUnderTwoAccounts(t *testing.T) {
	grants := append(repGrants(), SecretGrant{AccountID: repAccount, FleetID: repFleet, Environment: "prod", SecretRef: "secret://mcp-bindings/x", VersionID: repVersion4})
	for _, e := range []SecretReportEntry{
		entry("", "", "", "", repVersion4, SecretStateApplied),
		entry(repAccount2, "", "prod", "secret://mcp-bindings/x", repVersion4, SecretStateApplied),
	} {
		accepted, refused := ValidateSecretReport(repFleet, grants, []SecretReportEntry{e})
		if len(accepted) != 0 || len(refused) != 1 || refused[0].Reason != SecretRefusedAmbiguous || refused[0].Reason.String() != "ambiguous" {
			t.Fatalf("%+v: accepted %+v, refused %+v, want ambiguous", e, accepted, refused)
		}
	}
	// The other versions of the fleet are not affected.
	if accepted, _ := ValidateSecretReport(repFleet, grants, []SecretReportEntry{entry("", "", "", "", repVersion, SecretStateApplied)}); len(accepted) != 1 {
		t.Fatalf("accepted %+v, want the unambiguous version", accepted)
	}
}

// recordingQuerier is a secretGrantQuerier that records the calls and fails them: the tests below check what reaches
// the database, not what comes back.
type recordingQuerier struct {
	calls [][]any
}

func (q *recordingQuerier) Query(_ context.Context, _ string, args ...any) (pgx.Rows, error) {
	q.calls = append(q.calls, args)
	return nil, errors.New("recorded")
}

// Without a reported version the grant records are not read at all.
func TestLoadSecretGrantsSkipsTheQueryWithoutVersions(t *testing.T) {
	q := &recordingQuerier{}
	for _, ids := range [][]string{nil, {}, {"v1", "not-a-uuid", ""}} {
		grants, err := LoadSecretGrants(context.Background(), q, repFleet, ids)
		if err != nil || grants != nil {
			t.Fatalf("LoadSecretGrants(%q) = %+v, %v, want nothing and no query", ids, grants, err)
		}
	}
	if len(q.calls) != 0 {
		t.Fatalf("%d queries ran, want none", len(q.calls))
	}
}

// Only canonical UUIDs reach the query: a malformed id would raise 22P02 on $2::uuid[] and abort the fleet transaction.
func TestLoadSecretGrantsSendsOnlyCanonicalIDs(t *testing.T) {
	q := &recordingQuerier{}
	_, err := LoadSecretGrants(context.Background(), q, repFleet, []string{"10000000-0000-0000-0000-0000000000AA", "x", repVersion})
	if err == nil || len(q.calls) != 1 {
		t.Fatalf("err %v, %d calls, want the recorded failure of one query", err, len(q.calls))
	}
	ids, ok := q.calls[0][1].([]string)
	if !ok || !reflect.DeepEqual(ids, []string{"10000000-0000-0000-0000-0000000000aa", repVersion}) || q.calls[0][0] != repFleet {
		t.Fatalf("query arguments %+v, want the fleet and the two canonical ids", q.calls[0])
	}
}
