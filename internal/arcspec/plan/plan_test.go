// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"strings"
	"testing"
)

func validPayload() Payload {
	return Payload{
		Marker: Marker, SchemaVersion: compactFormatVersion, PlanID: strings.Repeat("a", 64), DraftDigest: strings.Repeat("c", 64), Revision: 1,
		Repository: "robotelos/robotelos", IssueNumber: 794, IssueDigest: strings.Repeat("b", 64),
		Objective:  "Consolidate the architecture repository.",
		Acceptance: []Criterion{{ID: "AC-01", Text: "Preserve the complete source.", IssueText: "Preserve the complete source.", State: CriterionNotVerified, TaskIDs: []string{"T-001"}, Checks: []string{"verify-import"}}},
		Tasks:      []Task{{ID: "T-001", Title: "Import the source corpus", State: TaskPending, AcceptanceIDs: []string{"AC-01"}}},
	}
}

func TestRenderAndParseManagedCommentRoundTripDeterministically(t *testing.T) {
	payload := validPayload()
	first, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("rendered comment is not deterministic")
	}
	got, err := ParseComment(first)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlanID != payload.PlanID || got.IssueDigest != payload.IssueDigest || got.Tasks[0].ID != "T-001" {
		t.Fatalf("round trip payload = %+v", got)
	}
}

func TestLegacyVersionOnePlanRemainsReadableAndCompactionUpgradesFormat(t *testing.T) {
	payload := validPayload()
	payload.SchemaVersion = legacyVersion
	payload.Revision = 2
	payload.Operations = []Operation{{ID: "legacy-operation", Digest: strings.Repeat("d", 64), Revision: 2, AppliedAt: "2026-12-19T12:00:00Z"}}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseComment(body)
	if err != nil || parsed.SchemaVersion != legacyVersion {
		t.Fatalf("legacy v1 plan read failed: version=%d error=%v", parsed.SchemaVersion, err)
	}
	if err := applyMutation(&parsed, Mutation{OperationID: "upgrade-format", Kind: "operations.compact"}); err != nil {
		t.Fatal(err)
	}
	if parsed.SchemaVersion != auditCompactionVersion || !parsed.Operations[0].MetadataCompacted {
		t.Fatalf("compaction did not explicitly upgrade to v%d: %+v", auditCompactionVersion, parsed)
	}
	upgraded, err := Render(parsed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseComment(upgraded); err != nil {
		t.Fatalf("upgraded v2 plan read failed: %v", err)
	}
}

func TestCompactedOperationMetadataRequiresSchemaV2AndEmptyAuditFields(t *testing.T) {
	for _, test := range []struct {
		name    string
		version int
		rev     int
		at      string
	}{
		{name: "v1 rejects compact marker", version: legacyVersion},
		{name: "v2 rejects retained audit fields", version: auditCompactionVersion, rev: 2, at: "2026-12-19T12:00:00Z"},
		{name: "v3 rejects retained audit fields", version: compactFormatVersion, rev: 2, at: "2026-12-19T12:00:00Z"},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := validPayload()
			payload.SchemaVersion = test.version
			payload.Revision = 2
			payload.Operations = []Operation{{ID: "compacted", Digest: strings.Repeat("d", 64), Revision: test.rev, AppliedAt: test.at, MetadataCompacted: true}}
			if err := Validate(payload); err == nil {
				t.Fatal("malformed compacted operation metadata was accepted")
			}
		})
	}
}

func TestManagedCommentLimitKeepsGitHubCapacityReserve(t *testing.T) {
	if MaxCommentBytes != 63*1024 || MaxCommentBytes >= 64*1024 {
		t.Fatalf("managed comment limit = %d bytes; want 63 KiB below 64 KiB", MaxCommentBytes)
	}
}

func TestManagedPlanOperationHistoryLimitsBySchema(t *testing.T) {
	if operationLimit(legacyVersion) != 128 || operationLimit(auditCompactionVersion) != 128 || operationLimit(compactFormatVersion) != 256 {
		t.Fatal("unexpected operation history limits for v1, v2 or v3")
	}
}

func TestManagedCommentRendersAtLimitAndRejectsOneByteOver(t *testing.T) {
	payload := validPayload()
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "x", Result: "passed", ObservedAt: "2026-12-19T12:00:00Z"}}
	base, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	payload.Evidence[0].Reference = strings.Repeat("x", 1+(MaxCommentBytes-len(base))/2)
	if (MaxCommentBytes-len(base))%2 != 0 {
		// An asterisk adds an escape only to the Markdown projection.
		payload.Evidence[0].Reference = "*" + payload.Evidence[0].Reference[1:]
	}
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != MaxCommentBytes {
		t.Fatalf("rendered comment = %d bytes, want exactly %d", len(body), MaxCommentBytes)
	}
	if _, err := ParseComment(body); err != nil {
		t.Fatalf("parse exact-limit comment: %v", err)
	}
	if _, err := ParseComment(body + " "); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("comment one byte above the configured limit error = %v", err)
	}
}

func TestProjectionFlattensNewlinesToPreventChecklistInjection(t *testing.T) {
	payload := validPayload()
	payload.Objective = "Review architecture\n- [x] fake acceptance passed"
	payload.Tasks[0].Title = "Import data\n## Fake heading"
	body, err := Render(payload)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "Review architecture\n- [x] fake") || strings.Contains(body, "Import data\n## Fake") {
		t.Fatalf("untrusted newline changed projection structure:\n%s", body)
	}
	if _, err := ParseComment(body); err != nil {
		t.Fatalf("safe flattened projection rejected: %v", err)
	}
}

func TestParseManagedCommentDetectsEditedProjectionAndDuplicateMarkers(t *testing.T) {
	body, err := Render(validPayload())
	if err != nil {
		t.Fatal(err)
	}
	manualEdit := strings.Replace(body, "Import the source corpus", "Overwrite the source", 1)
	if _, err := ParseComment(manualEdit); err == nil || !strings.Contains(err.Error(), "managed projection was edited") {
		t.Fatalf("edited projection error = %v", err)
	}
	duplicate := body + "\n" + MarkerBegin + "\n"
	if _, err := ParseComment(duplicate); err == nil || !strings.Contains(err.Error(), "duplicate or missing") {
		t.Fatalf("duplicate marker error = %v", err)
	}
}

func TestValidateCoverageRejectsUncoveredCriteriaAndValidateRejectsDependencyCycles(t *testing.T) {
	payload := validPayload()
	payload.Acceptance = append(payload.Acceptance, Criterion{ID: "AC-02", Text: "Preserve publishing compatibility.", State: CriterionNotVerified})
	if err := Validate(payload); err != nil {
		t.Fatalf("structurally valid partial plan rejected: %v", err)
	}
	if err := ValidateCoverage(payload); err == nil || !strings.Contains(err.Error(), "uncovered acceptance criterion AC-02") {
		t.Fatalf("uncovered criterion error = %v", err)
	}
	payload = validPayload()
	payload.Tasks = append(payload.Tasks, Task{ID: "T-002", Title: "Verify it", State: TaskPending, DependsOn: []string{"T-001"}, AcceptanceIDs: []string{"AC-01"}})
	payload.Tasks[0].DependsOn = []string{"T-002"}
	payload.Acceptance[0].TaskIDs = []string{"T-001", "T-002"}
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "task dependency cycle") {
		t.Fatalf("dependency cycle error = %v", err)
	}
}

func TestValidateRejectsBlankAndDuplicateCheckIDs(t *testing.T) {
	payload := validPayload()
	payload.Acceptance[0].Checks = []string{" "}
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "empty check") {
		t.Fatalf("blank check ID error = %v", err)
	}
	payload.Acceptance[0].Checks = []string{"verify-import", "verify-import"}
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "duplicate check") {
		t.Fatalf("duplicate check ID error = %v", err)
	}
	payload.Acceptance[0].Checks = []string{" verify-import"}
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "surrounding whitespace") {
		t.Fatalf("whitespace check ID error = %v", err)
	}
}

func TestValidateSeparatesTaskCompletionFromAcceptanceEvidence(t *testing.T) {
	payload := validPayload()
	payload.Tasks[0].State = TaskDone
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "requires evidence or completion proof") {
		t.Fatalf("done task without evidence error = %v", err)
	}
	payload.Tasks[0].CompletionProof = "Implemented by a documentation change."
	if err := Validate(payload); err != nil {
		t.Fatalf("valid task completion proof rejected: %v", err)
	}
	if payload.Acceptance[0].State != CriterionNotVerified {
		t.Fatalf("task completion implicitly changed AC state to %q", payload.Acceptance[0].State)
	}
}

func TestValidateRequiresCurrentEvidenceForPassedAcceptanceAndRemoteCheckpoint(t *testing.T) {
	payload := validPayload()
	payload.Acceptance[0].State = CriterionPassed
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "passed acceptance criterion AC-01 requires verified evidence") {
		t.Fatalf("passed criterion without evidence error = %v", err)
	}
	payload.Checkpoint.Commit = strings.Repeat("d", 40)
	payload.Checkpoint.ObservedAt = "2026-12-19T12:00:00Z"
	payload.Evidence = []Evidence{{ID: "E-01", Kind: "test", Reference: "CI run 42", Result: "passed", CheckID: "verify-import", AcceptanceIDs: []string{"AC-01"}, CodeRevision: payload.Checkpoint.Commit, ObservedAt: "2026-12-19T12:00:00Z"}}
	payload.Acceptance[0].EvidenceIDs = []string{"E-01"}
	if err := Validate(payload); err != nil {
		t.Fatalf("passed criterion with evidence rejected: %v", err)
	}
	payload.Checkpoint.CommitRemotelyAccessible = true
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "requires remote access evidence") {
		t.Fatalf("remote checkpoint without evidence error = %v", err)
	}
	payload.Evidence = append(payload.Evidence, Evidence{ID: "E-REMOTE", Kind: "remote_commit_access", Reference: "origin/feature#" + payload.Checkpoint.Commit, Result: "verified", CodeRevision: payload.Checkpoint.Commit, ObservedAt: "2026-12-19T12:00:00Z"})
	payload.Checkpoint.RemoteAccessEvidenceID = "E-REMOTE"
	if err := Validate(payload); err != nil {
		t.Fatalf("remote checkpoint with evidence rejected: %v", err)
	}
	payload.Acceptance[0].Checks = append(payload.Acceptance[0].Checks, "site-build")
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "missing current passing evidence for check site-build") {
		t.Fatalf("partial passing evidence was accepted: %v", err)
	}
}

func TestValidateRequiresSymmetricTaskAcceptanceMappingsAndUniqueEvidence(t *testing.T) {
	payload := validPayload()
	payload.Tasks = append(payload.Tasks, Task{ID: "T-002", Title: "Another mapped task", State: TaskPending})
	payload.Acceptance[0].TaskIDs = []string{"T-002"}
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "task/acceptance mappings disagree") {
		t.Fatalf("asymmetric task mapping error = %v", err)
	}
	payload = validPayload()
	payload.Evidence = []Evidence{
		{ID: "E-01", Kind: "test", Reference: "run 1", Result: "passed", ObservedAt: "2026-12-19T12:00:00Z"},
		{ID: "E-01", Kind: "test", Reference: "run 2", Result: "passed", ObservedAt: "2026-12-19T12:00:00Z"},
	}
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "duplicate evidence ID") {
		t.Fatalf("duplicate evidence error = %v", err)
	}
}

func TestValidateRejectsMalformedOpenDecisionIDsBeforeProjection(t *testing.T) {
	payload := validPayload()
	payload.OpenDecisions = []Decision{{ID: "D-01\n- [x] forged", State: "open", Text: "A decision"}}
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "valid ID") {
		t.Fatalf("malformed decision ID error = %v", err)
	}
}

func TestValidateRejectsInProgressTaskWithUnfinishedDependency(t *testing.T) {
	payload := validPayload()
	payload.Tasks = append(payload.Tasks, Task{ID: "T-002", Title: "Dependent", State: TaskInProgress, DependsOn: []string{"T-001"}, AcceptanceIDs: []string{"AC-01"}})
	payload.Acceptance[0].TaskIDs = []string{"T-001", "T-002"}
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "cannot be active before dependency T-001 is started") {
		t.Fatalf("active task dependency error = %v", err)
	}
}

func TestValidateRejectsDotSegmentsInRepositoryIdentity(t *testing.T) {
	payload := validPayload()
	payload.Repository = "owner/.."
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "owner/name") {
		t.Fatalf("dot-segment repository error = %v", err)
	}
}

func TestValidateRequiresRotatedReceiptEpochForSchemaV5(t *testing.T) {
	payload := validPayload()
	payload.SchemaVersion = receiptEpochVersion
	if err := Validate(payload); err == nil || !strings.Contains(err.Error(), "receipt epoch") {
		t.Fatalf("schema v5 payload with epoch zero error = %v", err)
	}
	payload.ReceiptEpoch = 1
	if err := Validate(payload); err != nil {
		t.Fatalf("schema v5 payload with positive epoch rejected: %v", err)
	}
}
