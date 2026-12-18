// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"fmt"
	"os"
	"path/filepath"
)

// WriteFileAtomic writes data to path so that a reader, or a crash, sees the old file or the whole
// new one and never half of it: the data goes to a temporary file in the same directory (its name
// ends in .tmp, which a reader of the job directory skips), is flushed to disk, and is renamed over
// path; the rename is flushed too (the directory on Unix, write-through on Windows).
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create a temporary file for %s: %w", path, err)
	}
	tmp := f.Name()
	fail := func(op string, err error) error {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("%s %s: %w", op, tmp, err)
	}
	if _, err := f.Write(data); err != nil {
		return fail("write", err)
	}
	if err := f.Sync(); err != nil {
		return fail("flush", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("close %s: %w", tmp, err)
	}
	if err := replaceFile(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace %s: %w", path, err)
	}
	if err := syncDirectory(dir); err != nil {
		return fmt.Errorf("flush the directory of %s: %w", path, err)
	}
	return nil
}

// syncDirectory is syncDir; a test replaces it to see which directories are flushed.
var syncDirectory = syncDir

// mkdirDurable makes dir and flushes it and every parent up to root and root's own parent, so that
// the entries that lead to a file written later (the intent) survive a loss of power.
func mkdirDurable(dir, root string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	for p := dir; ; p = filepath.Dir(p) {
		if err := syncDirectory(p); err != nil {
			return fmt.Errorf("flush %s: %w", p, err)
		}
		if p == root || p == filepath.Dir(p) {
			break
		}
	}
	if err := syncDirectory(filepath.Dir(root)); err != nil {
		return fmt.Errorf("flush the parent of %s: %w", root, err)
	}
	return nil
}
