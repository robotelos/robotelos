// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reportstore_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/reportstore"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/reportstore/reportstoretest"
)

func fileStore(t *testing.T, now func() time.Time) (reportstore.Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := reportstore.NewFile(dir, now)
	if err != nil {
		t.Fatal(err)
	}
	return s, dir
}

func TestTheFileStorePassesTheConformanceSuite(t *testing.T) {
	reportstoretest.Run(t, func(t *testing.T, now func() time.Time) reportstore.Store {
		t.Helper()
		s, _ := fileStore(t, now)
		return s
	})
}

func TestAReportThatWasChangedOnDiskIsRefused(t *testing.T) {
	var dir string
	reportstoretest.Corrupt(t, func(t *testing.T, now func() time.Time) reportstore.Store {
		t.Helper()
		var s reportstore.Store
		s, dir = fileStore(t, now)
		return s
	}, func(t *testing.T, id string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(id)), []byte("tampered"), 0o600); err != nil {
			t.Fatal(err)
		}
	})
}

func TestTheFileStoreLeavesNoTemporaryFilesAndWritesOwnerOnly(t *testing.T) {
	s, dir := fileStore(t, time.Now)
	m, err := s.Put(t.Context(), reportstore.Key{Suite: "s", Profile: "p", Channel: "c"}, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			names = append(names, filepath.ToSlash(p[len(dir)+1:]))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != m.ID {
		t.Fatalf("files: %v, want only %s", names, m.ID)
	}
	t.Run("unix_mode", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Go file modes on Windows do not report ACL permissions")
		}
		info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(m.ID)))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("report grants group or other permissions: %04o", info.Mode().Perm())
		}
	})
}

func TestAFileStoreNeedsADirectory(t *testing.T) {
	if _, err := reportstore.NewFile("", time.Now); err == nil {
		t.Error("an empty directory name must be refused")
	}
}
