// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"path/filepath"
	"slices"
	"testing"
)

// The loss of power cannot be observed here, so the call is: after the directories of an attempt are
// made, the directory itself and every parent up to the job directory are flushed.
func TestMakingAnAttemptDirectoryFlushesItAndEveryParentUpToTheJobDirectory(t *testing.T) {
	var flushed []string
	old := syncDirectory
	syncDirectory = func(dir string) error { flushed = append(flushed, dir); return old(dir) }
	t.Cleanup(func() { syncDirectory = old })

	job := filepath.Join(t.TempDir(), "job")
	attempt := filepath.Join(job, "trials", "cell-r1", "attempt-1")
	if err := mkdirDurable(attempt, job); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{attempt, filepath.Dir(attempt), filepath.Join(job, "trials"), job, filepath.Dir(job)} {
		if !slices.Contains(flushed, want) {
			t.Errorf("%s was not flushed: %v", want, flushed)
		}
	}
}
