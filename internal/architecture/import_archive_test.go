// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// These exact source archives came from robotelos-arc@e764f6de. Pinning the
// path and bytes keeps the repository rules active for any new or edited file.
const (
	importedIssueArchive       = "architecture/arc/raw/ingested/robotelos-open-issues-2026-12-08.md"
	importedIssueArchiveDigest = "c9b5ac1d83fafe255829ad682dc091f40a252c08423d0abb5f35ae53fd9b8267"
	importedADRArchive         = "architecture/arc/raw/ingested/robotelos-adrs-2026-12-08.md"
	importedADRArchiveDigest   = "3d19df1398ce7cda939307afe52ac0d057d017086b6af6a468c128e87f877405"
)

func matchesPinnedArchive(path string, data []byte, expectedPath, expectedDigest string) bool {
	if path != expectedPath {
		return false
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]) == expectedDigest
}

func TestImportedArchiveExceptionRequiresExactPathAndBytes(t *testing.T) {
	root := repoRoot(t)
	for _, archive := range []struct{ path, digest string }{
		{path: importedIssueArchive, digest: importedIssueArchiveDigest},
		{path: importedADRArchive, digest: importedADRArchiveDigest},
	} {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(archive.path)))
		if err != nil {
			t.Fatal(err)
		}
		if !matchesPinnedArchive(archive.path, data, archive.path, archive.digest) {
			t.Fatalf("pinned historical archive changed: %s", archive.path)
		}
		if matchesPinnedArchive(archive.path+".copy", data, archive.path, archive.digest) ||
			matchesPinnedArchive(archive.path, append(data, '\n'), archive.path, archive.digest) {
			t.Fatalf("modified or copied file escaped the repository rules: %s", archive.path)
		}
	}
}
