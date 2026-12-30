// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFileIssueRequestLedgerPersistsPendingReceiptAcrossInstances(t *testing.T) {
	root := t.TempDir()
	first, err := newFileIssueRequestLedger(root, "Acme/Repo", "story-88")
	if err != nil {
		t.Fatal(err)
	}
	receipt := issueRequestReceipt{SchemaVersion: 1, Repository: "acme/repo", RequestID: "story-88", RequestDigest: strings.Repeat("a", 64), State: issueRequestPending}
	if err := first.Save(receipt); err != nil {
		t.Fatal(err)
	}
	second, err := newFileIssueRequestLedger(root, "acme/repo", "story-88")
	if err != nil {
		t.Fatal(err)
	}
	got, exists, err := second.Load()
	if err != nil || !exists || got != receipt {
		t.Fatalf("loaded receipt = %+v, exists=%v, error=%v", got, exists, err)
	}
	path := first.Path()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("receipt permissions = %o, want 600", info.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(root, "issue-request.json")); !os.IsNotExist(err) {
		t.Fatalf("receipt escaped workspace cache: %v", err)
	}
}

func TestIssueRequestReceiptPathsEncodeRepositoryAndRequestAsOneIdentity(t *testing.T) {
	one, err := newFileIssueRequestLedger(t.TempDir(), "acme/foo--bar", "x")
	if err != nil {
		t.Fatal(err)
	}
	two, err := newFileIssueRequestLedger(t.TempDir(), "acme/foo", "bar--x")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(one.Path()) == filepath.Base(two.Path()) {
		t.Fatalf("distinct identities collide at %s", filepath.Base(one.Path()))
	}
}

func TestFileIssueRequestLedgerRejectsSymlinkAndChangedIdentity(t *testing.T) {
	root := t.TempDir()
	ledger, err := newFileIssueRequestLedger(root, "acme/repo", "story-1")
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.Save(issueRequestReceipt{SchemaVersion: 1, Repository: "acme/repo", RequestID: "story-2", RequestDigest: strings.Repeat("b", 64), State: issueRequestPending}); err == nil {
		t.Fatal("mismatched receipt identity was accepted")
	}
	if err := os.MkdirAll(filepath.Dir(ledger.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside.json")
	if err := os.WriteFile(outside, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ledger.Path()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, ledger.Path()); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if _, _, err := ledger.Load(); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink receipt load error = %v", err)
	}
}
