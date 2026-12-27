// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const deliveryHistoryPage = "---\nid: FR-1\ntype: functional-requirement\ntitle: Deliver work\nstereotype: agile\nlevel: story\ndelivery: implemented\ndelivery-checked: 2026-10-28T10:00:00Z\n---\n\n# Deliver work\n\nThe system delivers work.\n"

func TestCheckDeliveryHistoryDetectsDriftAtExplicitRefWithoutWriting(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage)
	baselineCommit := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	drifted := []byte(strings.ReplaceAll(string(baseline), "delivers work.", "delivers work safely."))
	head := writeDeliveryHistoryCommit(t, root, path, drifted)
	beforeStatus := fixtureDeliveryGit(t, root, "status", "--porcelain")

	result, err := CheckDeliveryHistory(context.Background(), root, path, drifted, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift || result.HeadCommit != head || result.BaselineCommit != baselineCommit || result.BaselinePath != path {
		t.Fatalf("delivery check = %+v, want drift at pinned head with baseline path %s", result, path)
	}
	if result.HistoryAuthority != root {
		t.Fatalf("history authority = %q, want %q", result.HistoryAuthority, root)
	}
	if after := fixtureDeliveryGit(t, root, "status", "--porcelain"); after != beforeStatus {
		t.Fatalf("delivery check modified git status: before=%q after=%q", beforeStatus, after)
	}
	if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path))); err != nil || !bytes.Equal(got, drifted) {
		t.Fatalf("delivery check changed page bytes: err=%v", err)
	}
	repeated, err := CheckDeliveryHistory(context.Background(), root, path, drifted, head)
	if err != nil {
		t.Fatal(err)
	}
	if repeated != result {
		t.Fatalf("repeated delivery check = %+v, want deterministic result %+v", repeated, result)
	}
}

func TestCheckDeliveryHistoryDetectsUncommittedBodyDeliveryText(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage + "\ndelivery: next-day\n")
	head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	current := []byte(strings.ReplaceAll(string(baseline), "delivery: next-day", "delivery: same-day"))
	fullPath := filepath.Join(root, filepath.FromSlash(path))
	if err := os.WriteFile(fullPath, current, 0o600); err != nil {
		t.Fatal(err)
	}
	beforeStatus := fixtureDeliveryGit(t, root, "status", "--porcelain")
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift || result.BaselineCommit != head {
		t.Fatalf("body delivery text = %+v, want drift from %s", result, head)
	}
	if after := fixtureDeliveryGit(t, root, "status", "--porcelain"); after != beforeStatus {
		t.Fatalf("delivery check changed index/worktree status: before=%q after=%q", beforeStatus, after)
	}
}

func TestCheckDeliveryHistoryPreservesNestedDeliveryMetadata(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(strings.Replace(deliveryHistoryPage, "delivery-checked: 2026-10-28T10:00:00Z\n---", "delivery-checked: 2026-10-28T10:00:00Z\nmetadata:\n  delivery: approved\n  delivery-checked: by owner\n---", 1))
	head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	current := []byte(strings.ReplaceAll(string(baseline), "delivery: approved", "delivery: reconsider"))
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift {
		t.Fatalf("nested delivery metadata change = %+v, want drift", result)
	}
}

func TestStripDeliveryFrontmatterRejectsSharedFlowMappingLine(t *testing.T) {
	baseline := []byte("---\n{id: FR-1, type: functional-requirement, title: Before, stereotype: agile, level: story, delivery: implemented, delivery-checked: 2026-10-28T10:00:00Z}\n---\n\n# Deliver work\n")
	if _, err := stripDeliveryFrontmatter(baseline); err == nil {
		t.Fatal("flow mapping with non-delivery fields on the delivery line was accepted")
	}
}

func TestCheckDeliveryHistoryRequiresCommittedCheckTimestamp(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	undelivered := []byte(strings.ReplaceAll(strings.ReplaceAll(deliveryHistoryPage, "delivery: implemented", "delivery: null"), "delivery-checked: 2026-10-28T10:00:00Z", "delivery-checked: null"))
	writeDeliveryHistoryCommit(t, root, path, undelivered)
	committed := []byte(strings.ReplaceAll(string(undelivered), "delivery: null", "delivery: implemented"))
	head := writeDeliveryHistoryCommit(t, root, path, committed)
	current := []byte(strings.ReplaceAll(string(committed), "delivery-checked: null", "delivery-checked: 2026-10-29T10:00:00Z"))
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("unpaired committed delivery record = %+v, want baseline-unavailable", result)
	}
}

func TestCheckDeliveryHistoryRejectsRenameAndRewriteAsAmbiguousAdd(t *testing.T) {
	root, oldPath := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage)
	writeDeliveryHistoryActiveBaseline(t, root, oldPath, baseline)
	newPath := "architecture/arc/wiki/functional-requirements/FR-1-completely-rewritten-title.md"
	current := []byte(strings.ReplaceAll(string(baseline), "The system delivers work.", strings.Repeat("Changed delivery outcome. ", 40)))
	fullPath := filepath.Join(root, filepath.FromSlash(oldPath))
	if err := os.Remove(fullPath); err != nil {
		t.Fatal(err)
	}
	newFullPath := filepath.Join(root, filepath.FromSlash(newPath))
	if err := os.MkdirAll(filepath.Dir(newFullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFullPath, current, 0o600); err != nil {
		t.Fatal(err)
	}
	head := commitDeliveryHistory(t, root, "rename and rewrite requirement")
	result, err := CheckDeliveryHistory(context.Background(), root, newPath, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("rename with rewrite = %+v, want baseline-unavailable", result)
	}
}

func TestCheckDeliveryHistoryFailsClosedOnMalformedHistoricalSnapshot(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	valid := []byte(deliveryHistoryPage)
	writeDeliveryHistoryActiveBaseline(t, root, path, valid)
	malformed := []byte("---\nid: FR-1\ntype: functional-requirement\ndelivery: implemented\ndelivery-checked: [invalid\n---\n\n# Broken history\n")
	head := writeDeliveryHistoryCommit(t, root, path, malformed)
	result, err := CheckDeliveryHistory(context.Background(), root, path, valid, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("malformed history = %+v, want baseline-unavailable", result)
	}
}

func TestParseDeliveryHistoryLogPreservesNULSeparatedPaths(t *testing.T) {
	first := strings.Repeat("a", 40)
	second := strings.Repeat("b", 40)
	output := []byte("commit " + first + "\x00\nR100\x00old\tname.md\x00new\né.md\x00\ncommit " + second + "\x00\nA\x00new\né.md\x00")
	commits, err := parseDeliveryHistoryLog(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].status != "R" || commits[0].before != "old\tname.md" || commits[0].after != "new\né.md" ||
		commits[1].status != "A" || commits[1].after != "new\né.md" {
		t.Fatalf("parsed delivery history = %+v, want exact NUL-separated paths", commits)
	}
}

func TestDeliveryGitEnvironmentDisablesLazyFetchAndOptionalLocks(t *testing.T) {
	environment := deliveryGitEnvironment([]string{"PATH=/bin", "GIT_NO_LAZY_FETCH=0", "GIT_OPTIONAL_LOCKS=1", "GIT_DIR=/tmp/other.git", "GIT_WORK_TREE=/tmp/other", "GIT_INDEX_FILE=/tmp/other.index", "GIT_OBJECT_DIRECTORY=/tmp/objects"})
	joined := strings.Join(environment, "\n")
	if strings.Count(joined, "GIT_NO_LAZY_FETCH=") != 1 || !strings.Contains(joined, "GIT_NO_LAZY_FETCH=1") ||
		strings.Count(joined, "GIT_OPTIONAL_LOCKS=") != 1 || !strings.Contains(joined, "GIT_OPTIONAL_LOCKS=0") {
		t.Fatalf("safe delivery Git environment = %q", joined)
	}
	for _, forbidden := range []string{"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=", "GIT_OBJECT_DIRECTORY="} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("Git authority routing variable %q survived sanitization: %q", forbidden, joined)
		}
	}
}

func TestCheckDeliveryHistoryDoesNotTreatEquivalentTimestampSpellingAsNewBaseline(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage)
	writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	changedBodyAndEquivalentTimestamp := []byte(strings.ReplaceAll(string(baseline), "2026-10-28T10:00:00Z", "2026-10-28T11:00:00+01:00"))
	changedBodyAndEquivalentTimestamp = []byte(strings.ReplaceAll(string(changedBodyAndEquivalentTimestamp), "The system delivers work.", "The system delivers work safely."))
	head := writeDeliveryHistoryCommit(t, root, path, changedBodyAndEquivalentTimestamp)
	result, err := CheckDeliveryHistory(context.Background(), root, path, changedBodyAndEquivalentTimestamp, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift {
		t.Fatalf("equivalent timestamp spelling manufactured a baseline: %+v, want drift", result)
	}
}

func TestCheckDeliveryHistoryUsesTimestampOnlyRecheckAsBaselineAndKeepsItForOutdated(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	initial := []byte(deliveryHistoryPage)
	writeDeliveryHistoryActiveBaseline(t, root, path, initial)
	rechecked := []byte(strings.ReplaceAll(string(initial), "10:00:00Z", "11:00:00Z"))
	recheckCommit := writeDeliveryHistoryCommit(t, root, path, rechecked)
	clean, err := CheckDeliveryHistory(context.Background(), root, path, rechecked, recheckCommit)
	if err != nil {
		t.Fatal(err)
	}
	if clean.State != DeliveryCheckClean || clean.BaselineCommit != recheckCommit {
		t.Fatalf("recheck = %+v, want clean baseline %s", clean, recheckCommit)
	}
	drifted := []byte(strings.ReplaceAll(string(rechecked), "delivers work.", "delivers work safely."))
	outdated := []byte(strings.ReplaceAll(string(drifted), "delivery: implemented", "delivery: outdated"))
	head := writeDeliveryHistoryCommit(t, root, path, outdated)
	result, err := CheckDeliveryHistory(context.Background(), root, path, outdated, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift || result.BaselineCommit != recheckCommit {
		t.Fatalf("outdated record = %+v, want drift from prior active baseline %s", result, recheckCommit)
	}
}

func TestCheckDeliveryHistoryFollowsRenameToOriginalBaselinePath(t *testing.T) {
	root, oldPath := deliveryHistoryRepo(t)
	data := []byte(deliveryHistoryPage)
	baseline := writeDeliveryHistoryActiveBaseline(t, root, oldPath, data)
	newPath := "architecture/arc/wiki/functional-requirements/FR-1-deliver-work-renamed.md"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, filepath.FromSlash(newPath))), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(oldPath)), filepath.Join(root, filepath.FromSlash(newPath))); err != nil {
		t.Fatal(err)
	}
	head := commitDeliveryHistory(t, root, "rename requirement")
	result, err := CheckDeliveryHistory(context.Background(), root, newPath, data, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckClean || result.BaselineCommit != baseline || result.BaselinePath != oldPath {
		t.Fatalf("renamed record = %+v, want baseline %s at old path %s", result, baseline, oldPath)
	}
}

func TestCheckDeliveryHistoryDoesNotTreatAddedPathAsDeliveryEvidence(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	data := []byte(deliveryHistoryPage)
	head := writeDeliveryHistoryCommit(t, root, path, data)
	result, err := CheckDeliveryHistory(context.Background(), root, path, data, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckBaselineUnavailable || result.HeadCommit != head || result.BaselineCommit != "" {
		t.Fatalf("import-only history = %+v, want baseline-unavailable at %s", result, head)
	}
}

func TestCheckDeliveryHistorySkipsUndeliveredRecordsBeforeGitAccess(t *testing.T) {
	root := t.TempDir()
	page := []byte(strings.ReplaceAll(deliveryHistoryPage, "delivery: implemented", "delivery: null"))
	result, err := CheckDeliveryHistory(context.Background(), root, "wiki/FR-1.md", page, "not-a-ref")
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckSkipped {
		t.Fatalf("undelivered record = %+v, want skipped", result)
	}
}

func deliveryHistoryRepo(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	fixtureDeliveryGit(t, root, "init", "-q")
	fixtureDeliveryGit(t, root, "config", "user.name", "Robotelos test")
	fixtureDeliveryGit(t, root, "config", "user.email", "robotelos-test@example.invalid")
	return root, "architecture/arc/wiki/functional-requirements/FR-1-deliver-work.md"
}

func writeDeliveryHistoryCommit(t *testing.T, root, path string, contents []byte) string {
	t.Helper()
	fullPath := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	return commitDeliveryHistory(t, root, "update requirement")
}

func writeDeliveryHistoryActiveBaseline(t *testing.T, root, path string, active []byte) string {
	t.Helper()
	undelivered := []byte(strings.ReplaceAll(strings.ReplaceAll(string(active), "delivery: implemented", "delivery: null"), "delivery-checked: 2026-10-28T10:00:00Z", "delivery-checked: null"))
	writeDeliveryHistoryCommit(t, root, path, undelivered)
	return writeDeliveryHistoryCommit(t, root, path, active)
}

func commitDeliveryHistory(t *testing.T, root, message string) string {
	t.Helper()
	fixtureDeliveryGit(t, root, "add", "-A")
	fixtureDeliveryGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", message)
	return strings.TrimSpace(fixtureDeliveryGit(t, root, "rev-parse", "HEAD"))
}

func fixtureDeliveryGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(context.Background(), "git", append([]string{"-C", root}, args...)...)
	command.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-12-20T10:00:00Z", "GIT_COMMITTER_DATE=2026-12-20T10:00:00Z")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
	return string(output)
}
