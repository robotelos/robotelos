// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agentinit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallDryRunAndIdempotencyAcrossProfiles(t *testing.T) {
	root := t.TempDir()
	profiles := []Profile{ProfileCodex, ProfileClaudeCode, ProfileCopilot}
	preview, err := PreviewInstall(root, profiles, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Changed == 0 || preview.Conflicts != 0 {
		t.Fatalf("initial dry-run=%+v", preview)
	}
	if _, err := os.Stat(filepath.Join(root, manifestPath)); !os.IsNotExist(err) {
		t.Fatalf("dry-run wrote manifest: %v", err)
	}
	if _, err := Install(root, profiles, false); err != nil {
		t.Fatal(err)
	}
	repeat, err := PreviewInstall(root, profiles, false, false)
	if err != nil || repeat.Changed != 0 || repeat.Conflicts != 0 {
		t.Fatalf("repeat install is not a no-op: report=%+v err=%v", repeat, err)
	}
	for _, profile := range profiles {
		path := filepath.Join(root, skillPath(profile))
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("skill for %s missing: %v", profile, err)
		}
	}
}

func TestInstallPreservesUserFilesAndRejectsManagedDrift(t *testing.T) {
	root := t.TempDir()
	userText := "# User instructions\nKeep this text.\n"
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(userText), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, []Profile{ProfileCodex}, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil || !strings.HasPrefix(string(data), userText) {
		t.Fatalf("user instructions were not preserved: err=%v content=%q", err, data)
	}
	if err := os.WriteFile(filepath.Join(root, skillPath(ProfileCodex)), []byte("user edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewInstall(root, []Profile{ProfileCodex}, false, false)
	if err != nil || preview.Conflicts == 0 {
		t.Fatalf("locally modified managed skill was not reported: report=%+v err=%v", preview, err)
	}
	if _, err := Install(root, []Profile{ProfileCodex}, false); err == nil {
		t.Fatal("install overwrote a locally modified managed file")
	}
}

func TestPreviewOmitUnownedAndMalformedContent(t *testing.T) {
	root := t.TempDir()
	path := skillPath(ProfileCodex)
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		path:        "unowned skill content",
		"AGENTS.md": beginMarker + "\nmalformed block without ending",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	report, err := PreviewInstall(root, []Profile{ProfileCodex}, false, true)
	if err != nil || report.Conflicts != 2 || len(report.Changes) != 2 {
		t.Fatalf("preview = %+v, %v", report, err)
	}
	for _, change := range report.Changes {
		if change.Action != "conflict" || change.Diff == nil || change.Diff.Before != nil || change.Diff.After == "" {
			t.Fatalf("unexpected preview for %s: %+v", change.Path, change)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(beginMarker+"private block"+endMarker), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err = PreviewInstall(root, []Profile{ProfileCodex}, true, true)
	if err != nil || report.Conflicts != 2 || len(report.Changes) != 2 {
		t.Fatalf("preview = %+v, %v", report, err)
	}
	for _, change := range report.Changes {
		if change.Diff == nil || change.Diff.Before != nil {
			t.Fatalf("preview included unowned content for %s: %+v", change.Path, change)
		}
	}
}

func TestPreviewAdoptionShowsManifestChange(t *testing.T) {
	root := t.TempDir()
	profiles := []Profile{ProfileCodex}
	if _, err := Install(root, profiles, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, manifestPath)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	report, err := PreviewInstall(root, profiles, true, true)
	if err != nil || report.Changed != 1 || report.Conflicts != 0 {
		t.Fatalf("preview = %+v, %v", report, err)
	}
	change := report.Changes[len(report.Changes)-1]
	if change.Path != manifestPath || change.Action != "create" || change.Diff == nil || change.Diff.Before != nil {
		t.Fatalf("manifest preview = %+v", change)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview wrote the manifest: %v", err)
	}
	if _, err := Install(root, profiles, true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != change.Diff.After {
		t.Fatalf("installed manifest differs from preview: %v", err)
	}
	report, err = PreviewUpdate(root, false, true)
	if err != nil || report.Changed != 0 || report.Conflicts != 0 {
		t.Fatalf("repeat preview = %+v, %v", report, err)
	}
}

func TestManifestPreviewHidesUnrecognizedBundleVersion(t *testing.T) {
	root := t.TempDir()
	if _, err := Install(root, []Profile{ProfileCodex}, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, manifestPath)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const localText = "locally stored text"
	if err := os.WriteFile(path, bytes.Replace(data, []byte(BundleVersion), []byte(localText), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := PreviewUpdate(root, false, true)
	if err != nil || report.Changed != 1 || report.Conflicts != 0 {
		t.Fatalf("preview = %+v, %v", report, err)
	}
	change := report.Changes[len(report.Changes)-1]
	if change.Path != manifestPath || change.Diff == nil || change.Diff.Before != nil || strings.Contains(change.Diff.After, localText) {
		t.Fatalf("preview exposed an unrecognized manifest: %+v", change)
	}
}

func TestManifestPreviewReportsPermissionRepair(t *testing.T) {
	root := t.TempDir()
	if _, err := Install(root, []Profile{ProfileCodex}, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, manifestPath)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Skip("filesystem does not preserve POSIX permissions")
	}
	report, err := PreviewUpdate(root, false, true)
	if err != nil || report.Changed != 1 || report.Conflicts != 0 {
		t.Fatalf("preview = %+v, %v", report, err)
	}
	change := report.Changes[len(report.Changes)-1]
	if change.Path != manifestPath || change.Action != "update" || !strings.Contains(change.Reason, "0600") {
		t.Fatalf("unexpected permission preview: %+v", change)
	}
	if _, err := Update(root, false); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("update did not restore manifest permissions: %v", info.Mode())
	}
}

func TestInstallRejectsSymlinkEscape(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, ".agents")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Install(root, []Profile{ProfileCodex}, false); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlinked install path error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "skills", skillName, "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("installer wrote outside root: %v", err)
	}
}

func TestRemoveDeletesOnlyUnmodifiedOwnedFiles(t *testing.T) {
	root := t.TempDir()
	if _, err := Install(root, []Profile{ProfileCodex, ProfileClaudeCode}, false); err != nil {
		t.Fatal(err)
	}
	userPath := filepath.Join(root, ".claude", "skills", "my-skill", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(userPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userPath, []byte("user skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(userPath); err != nil {
		t.Fatalf("unowned skill was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, skillPath(ProfileCodex))); !os.IsNotExist(err) {
		t.Fatalf("owned skill remains after remove: %v", err)
	}
}

func TestRemoveDoesNotDeleteInstallerCreatedInstructionFileWithUserText(t *testing.T) {
	root := t.TempDir()
	if _, err := Install(root, []Profile{ProfileCodex}, false); err != nil {
		t.Fatal(err)
	}
	instructions := filepath.Join(root, "AGENTS.md")
	original, err := os.ReadFile(instructions)
	if err != nil {
		t.Fatal(err)
	}
	userText := []byte("\nUser added this after install.\n")
	if err := os.WriteFile(instructions, append(original, userText...), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Remove(root); err == nil || !strings.Contains(err.Error(), "contains user text") {
		t.Fatalf("remove did not protect user-added text: %v", err)
	}
	actual, err := os.ReadFile(instructions)
	if err != nil || !bytes.Equal(actual, append(original, userText...)) {
		t.Fatalf("remove changed user-authored text: err=%v content=%q", err, actual)
	}
}

func TestAdoptClaimsOnlyExactPreexistingManagedContent(t *testing.T) {
	root := t.TempDir()
	profile := ProfileCodex
	skill, err := renderSkill()
	if err != nil {
		t.Fatal(err)
	}
	skillFile := filepath.Join(root, skillPath(profile))
	if err := os.MkdirAll(filepath.Dir(skillFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skillFile, skill, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, []Profile{profile}, false); err == nil {
		t.Fatal("pre-existing skill was claimed without explicit adoption")
	}
	if _, err := Install(root, []Profile{profile}, true); err != nil {
		t.Fatalf("exact pre-existing skill adoption failed: %v", err)
	}
	status, err := Status(root)
	if err != nil || !status.Installed || len(status.Drifted) != 0 {
		t.Fatalf("adopted installation status=%+v err=%v", status, err)
	}
}

func TestNewProfileRequiresExactExplicitAdoptionWithExistingManifest(t *testing.T) {
	root := t.TempDir()
	if _, err := Install(root, []Profile{ProfileCodex}, false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, instructionPath(ProfileCopilot))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(beginMarker+"\nuser managed content\n"+endMarker), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := PreviewInstall(root, []Profile{ProfileCopilot}, true, false)
	conflictReason := ""
	for _, change := range report.Changes {
		if change.Path == instructionPath(ProfileCopilot) {
			conflictReason = change.Reason
		}
	}
	if err != nil || report.Conflicts == 0 || !strings.Contains(conflictReason, "differs from the canonical bundle") {
		t.Fatalf("noncanonical existing block was not reported for adoption: report=%+v err=%v", report, err)
	}
	content, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(content), "user managed content") {
		t.Fatalf("existing block changed during rejected adoption: err=%v content=%q", err, content)
	}
}

func TestInstallLockSerializesRepositoryMutators(t *testing.T) {
	root := t.TempDir()
	release, err := acquireInstallLock(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, []Profile{ProfileCodex}, false); err == nil || !strings.Contains(err.Error(), "another skill init") {
		t.Fatalf("concurrent installer did not observe the checkout lock: %v", err)
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, []Profile{ProfileCodex}, false); err != nil {
		t.Fatalf("installer did not recover after lock release: %v", err)
	}
}

func TestWindowsStyleRepositoryRelativePathsRemainCanonical(t *testing.T) {
	if err := rejectSymlinkPath(t.TempDir(), skillPath(ProfileCodex)); err != nil {
		t.Fatalf("canonical slash path rejected: %v", err)
	}
	if err := rejectSymlinkPath(t.TempDir(), `.agents\\skills\\escape`); err == nil {
		t.Fatal("backslash path was accepted as repository-relative")
	}
}

func TestUpdateReplacesOnlyUnmodifiedFilesFromPreviousBundleVersion(t *testing.T) {
	root := t.TempDir()
	profiles := []Profile{ProfileCodex}
	skillFile := skillPath(ProfileCodex)
	instructionFile := instructionPath(ProfileCodex)
	oldSkill := []byte("old bundle")
	oldBlock := []byte(beginMarker + "\nold instruction\n" + endMarker)
	oldInstructions := appendUserBlock([]byte("# User text\n"), oldBlock)
	for path, data := range map[string][]byte{skillFile: oldSkill, instructionFile: oldInstructions} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := manifest{Version: manifestVersion, BundleVersion: "0.9.0", Profiles: profiles, Files: []fileRecord{
		{Path: skillFile, Kind: "skill", Hash: hashBytes(oldSkill)},
		{Path: instructionFile, Kind: "instruction-block", Hash: hashBytes(oldBlock)},
	}}
	manifestData, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	manifestFull := filepath.Join(root, manifestPath)
	if err := os.MkdirAll(filepath.Dir(manifestFull), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestFull, manifestData, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(root, false); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(root, instructionFile))
	if err != nil || !strings.HasPrefix(string(content), "# User text\n") || !strings.Contains(string(content), "follow the `"+skillFile+"` skill") {
		t.Fatalf("bundle update overwrote user instructions or missed managed block: err=%v content=%q", err, content)
	}
}

func TestPartialInstallFailureRollsBackAndCanBeRetried(t *testing.T) {
	root := t.TempDir()
	// An incompatible directory at a later target is detected before any write.
	blocked := filepath.Join(root, ".github", "copilot-instructions.md")
	if err := os.MkdirAll(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, []Profile{ProfileCodex, ProfileCopilot}, false); err == nil {
		t.Fatal("install accepted a directory where an instruction file is required")
	}
	if _, err := os.Stat(filepath.Join(root, skillPath(ProfileCodex))); !os.IsNotExist(err) {
		t.Fatalf("preflight wrote before detecting later conflict: %v", err)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, []Profile{ProfileCodex, ProfileCopilot}, false); err != nil {
		t.Fatalf("install could not recover after conflict removal: %v", err)
	}
}

func TestWriteFailureRollsBackFilesAlreadyWritten(t *testing.T) {
	root := t.TempDir()
	states := []fileState{
		{path: "one.txt", new: []byte("one"), mode: 0o644},
		{path: "two.txt", new: []byte("two"), mode: 0o644},
	}
	writer := func(root, path string, data []byte, mode os.FileMode) (os.FileMode, error) {
		if path == "two.txt" {
			return 0, errors.New("injected write failure")
		}
		return atomicWriteManaged(root, path, data, mode)
	}
	if _, err := writeStatesWith(root, states, writer); err == nil {
		t.Fatal("injected write failure was ignored")
	}
	if _, err := os.Stat(filepath.Join(root, "one.txt")); !os.IsNotExist(err) {
		t.Fatalf("partially installed file was not rolled back: %v", err)
	}
}

func TestRollbackPreservesFileChangedAfterInstallerWrite(t *testing.T) {
	root := t.TempDir()
	states := []fileState{
		{path: "one.txt", new: []byte("installer content"), mode: 0o644},
		{path: "two.txt", new: []byte("two"), mode: 0o644},
	}
	writer := func(root, path string, data []byte, mode os.FileMode) (os.FileMode, error) {
		if path == "two.txt" {
			if err := os.WriteFile(filepath.Join(root, "one.txt"), []byte("editor content"), 0o644); err != nil {
				return 0, fmt.Errorf("simulate editor update: %w", err)
			}
			return 0, errors.New("injected write failure")
		}
		return atomicWriteManaged(root, path, data, mode)
	}
	_, err := writeStatesWith(root, states, writer)
	if err == nil || !strings.Contains(err.Error(), "target changed after installer write") {
		t.Fatalf("expected rollback conflict, got %v", err)
	}
	actual, readErr := os.ReadFile(filepath.Join(root, "one.txt"))
	if readErr != nil || string(actual) != "editor content" {
		t.Fatalf("rollback overwrote newer content: err=%v content=%q", readErr, actual)
	}
}

func TestInstallRejectsInstructionOutputOverManagedFileLimit(t *testing.T) {
	root := t.TempDir()
	// This input is individually within the read limit, but appending the
	// managed block would push the generated result over the same limit.
	if err := os.WriteFile(filepath.Join(root, instructionPath(ProfileCodex)), bytes.Repeat([]byte("x"), maxManagedFileBytes), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, []Profile{ProfileCodex}, false); err == nil || !strings.Contains(err.Error(), "planned managed file") {
		t.Fatalf("oversized planned instruction file was accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, skillPath(ProfileCodex))); !os.IsNotExist(err) {
		t.Fatalf("install wrote the skill before rejecting oversized output: %v", err)
	}
}

func TestInstallAcceptsInstructionOutputAtManagedFileLimit(t *testing.T) {
	root := t.TempDir()
	block := renderInstructionBlock(ProfileCodex)
	inputSize := maxManagedFileBytes - int64(len(block)) - 2
	input := append(bytes.Repeat([]byte("x"), int(inputSize-1)), '\n')
	if err := os.WriteFile(filepath.Join(root, instructionPath(ProfileCodex)), input, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(root, []Profile{ProfileCodex}, false); err != nil {
		t.Fatalf("install at exact managed file limit failed: %v", err)
	}
	status, err := Status(root)
	if err != nil || len(status.Drifted) != 0 {
		t.Fatalf("exact-boundary install immediately drifted: status=%+v err=%v", status, err)
	}
}
