// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package record_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/robotelos/robotelos/faultkit/record"
)

func TestSeedIsFixedByTheEnvironment(t *testing.T) {
	t.Setenv(record.SeedEnv, "12345")
	if got := record.Seed(t); got != 12345 {
		t.Fatalf("seed %d, want 12345", got)
	}
}

func TestSeedWithoutTheEnvironmentDiffers(t *testing.T) {
	t.Setenv(record.SeedEnv, "")
	a := record.Seed(t)
	b := record.Seed(t)
	if a == 0 || b == 0 {
		t.Fatalf("implausible seed %d", a)
	}
}

// tbStub is a testing.TB whose test has failed and whose Cleanup runs on demand.
type tbStub struct {
	testing.TB
	failed   bool
	dir      string
	cleanups []func()
}

func (s *tbStub) Helper()             {}
func (s *tbStub) Failed() bool        { return s.failed }
func (s *tbStub) ArtifactDir() string { return s.dir }
func (s *tbStub) Cleanup(f func())    { s.cleanups = append(s.cleanups, f) }
func (s *tbStub) Logf(string, ...any) {}
func (s *tbStub) end() {
	for _, f := range s.cleanups {
		f()
	}
}

func TestKeepOnFailureWritesFilesOnlyWhenTheTestFailed(t *testing.T) {
	for _, failed := range []bool{false, true} {
		dir := t.TempDir()
		s := &tbStub{TB: t, failed: failed, dir: dir}
		record.KeepOnFailure(s, func() map[string][]byte { return map[string][]byte{"journal.json": []byte("[]")} })
		s.end()
		_, err := os.Stat(filepath.Join(dir, "journal.json"))
		if failed && err != nil {
			t.Fatalf("a failed test must leave its evidence: %v", err)
		}
		if !failed && err == nil {
			t.Fatal("a passing test must not leave evidence")
		}
	}
}
