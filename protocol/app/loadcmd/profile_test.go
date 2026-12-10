// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"path/filepath"
	"runtime"
	"testing"
)

// Mutex contention is sampled only while a profile is wanted, and sampling is off again after it:
// the fraction is a process-wide setting that a library must not leave behind.
func TestMutexSamplingIsOnlyForTheProfile(t *testing.T) {
	if got := runtime.SetMutexProfileFraction(-1); got != 0 {
		t.Skipf("mutex sampling already on (%d) in this process", got)
	}
	p, err := startProfiles("", filepath.Join(t.TempDir(), "m.pprof"), "")
	if err != nil {
		t.Fatal(err)
	}
	if got := runtime.SetMutexProfileFraction(-1); got != 5 {
		t.Fatalf("fraction %d while profiling, want 5", got)
	}
	if err := p.stop(); err != nil {
		t.Fatal(err)
	}
	if got := runtime.SetMutexProfileFraction(-1); got != 0 {
		t.Fatalf("fraction %d after the profile, want 0", got)
	}
}

func TestNoProfilesWantedDoesNothing(t *testing.T) {
	p, err := startProfiles("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.stop(); err != nil {
		t.Fatal(err)
	}
	if got := runtime.SetMutexProfileFraction(-1); got != 0 {
		t.Fatalf("sampling turned on without a request: %d", got)
	}
}
