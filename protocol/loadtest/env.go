// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"os"
	"runtime"
	"runtime/debug"
)

// CurrentEnv describes the machine and build the generator runs on. The CPU name is the best
// the platform offers without a dependency, and the commit is empty for a build outside a
// version-controlled tree; a result that lacks either says so rather than inventing it.
func CurrentEnv() Env {
	e := Env{GoVersion: runtime.Version(), OS: runtime.GOOS, GOMAXPROCS: runtime.GOMAXPROCS(0), CPU: os.Getenv("PROCESSOR_IDENTIFIER")}
	if e.CPU == "" {
		e.CPU = runtime.GOARCH
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		e.Commit = commitFrom(bi.Settings)
	}
	return e
}

// commitFrom reads the commit a binary was built from out of its build settings. A build from a
// working tree with uncommitted changes gets "-dirty": its numbers cannot be attributed to the
// commit alone.
func commitFrom(settings []debug.BuildSetting) string {
	var rev string
	var modified bool
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if rev != "" && modified {
		return rev + "-dirty"
	}
	return rev
}
