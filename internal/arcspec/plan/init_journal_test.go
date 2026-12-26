// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFileInitializationJournalRoundTripIsRestrictedAndRecoverable(t *testing.T) {
	root := t.TempDir()
	journal := FileInitializationJournal{Root: root}
	intent := PendingInitialization{
		Repository: "robotelos/robotelos", IssueNumber: 794,
		PlanID:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		DraftDigest: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		IssueDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	release, err := journal.Lock(context.Background(), intent.Repository, intent.IssueNumber)
	if err != nil {
		t.Fatal(err)
	}
	path, err := InitializationIntentPath(intent.Repository, intent.IssueNumber)
	if err != nil {
		release()
		t.Fatal(err)
	}
	mixedCasePath, err := InitializationIntentPath("Robotelos/Robotelos", intent.IssueNumber)
	if err != nil || mixedCasePath != path {
		release()
		t.Fatalf("case-insensitive GitHub repository identity produced different journal paths: %q and %q err=%v", path, mixedCasePath, err)
	}
	if err := journal.Save(context.Background(), intent); err != nil {
		release()
		t.Fatal(err)
	}
	loaded, exists, err := journal.Load(context.Background(), intent.Repository, intent.IssueNumber)
	if err != nil || !exists || loaded != intent {
		release()
		t.Fatalf("pending intent round trip = %+v exists=%t err=%v", loaded, exists, err)
	}
	info, err := os.Stat(filepath.Join(root, path))
	if err != nil || info.Mode().Perm() != 0o600 {
		release()
		t.Fatalf("pending intent permissions = %v err=%v, want 0600", info, err)
	}
	release()
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("initialization journal lock was not released: %v", err)
	}
	if err := journal.Delete(context.Background(), intent.Repository, intent.IssueNumber); err != nil {
		t.Fatal(err)
	}
	if _, exists, err := journal.Load(context.Background(), intent.Repository, intent.IssueNumber); err != nil || exists {
		t.Fatalf("deleted pending intent remained visible: exists=%t err=%v", exists, err)
	}
}

func TestFileInitializationJournalRejectsSymlinkIntent(t *testing.T) {
	root := t.TempDir()
	journal := FileInitializationJournal{Root: root}
	path, err := InitializationIntentPath("robotelos/robotelos", 794)
	if err != nil {
		t.Fatal(err)
	}
	absolute := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, absolute); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, _, err := journal.Load(context.Background(), "robotelos/robotelos", 794); err == nil {
		t.Fatal("symlinked pending intent was accepted")
	}
}
