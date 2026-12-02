// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package record makes a fault test replayable and leaves evidence when it
// fails. A fault run that cannot be repeated is only an anecdote: the seed says
// how to repeat it, and the evidence says what the system looked like.
package record

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// SeedEnv is the environment variable that fixes the seed, to replay a failure.
const SeedEnv = "FAULTKIT_SEED"

// Seed returns the seed of a randomized test: the value of FAULTKIT_SEED if set,
// otherwise the clock. It logs the seed so that a failing run shows it.
func Seed(tb testing.TB) uint64 {
	tb.Helper()
	seed := uint64(time.Now().UnixNano())
	if v := os.Getenv(SeedEnv); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			tb.Fatalf("%s: %v", SeedEnv, err)
		}
		seed = n
	}
	tb.Logf("seed %d (set %s=%d to replay)", seed, SeedEnv, seed)
	return seed
}

// KeepOnFailure registers evidence for a test. When the test has failed by the
// time it ends, files is called and each returned file (name to content) is
// written to the test's artifact directory, which `go test -artifacts
// -outputdir=DIR` keeps and an ordinary run throws away. files runs after the
// test body, so it sees the state the assertions saw; it should not fail.
func KeepOnFailure(tb testing.TB, files func() map[string][]byte) {
	tb.Helper()
	tb.Cleanup(func() {
		if !tb.Failed() {
			return
		}
		dir := tb.ArtifactDir()
		for name, data := range files() {
			if err := os.WriteFile(filepath.Join(dir, filepath.Base(name)), data, 0o600); err != nil {
				tb.Logf("evidence %s: %v", name, err)
			}
		}
		tb.Logf("evidence kept in %s", dir)
	})
}
