// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package version_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const stampCommit = "0123456789abcdef0123456789abcdef01234567"

// stampTarget is one binary for buildAndCheckStamp. tags is passed to go build -tags when not empty.
type stampTarget struct {
	name string
	pkg  string
	tags string
}

// buildAndCheckStamp builds target with the -X stamps, checks its exact --version line under a
// minimal environment, and returns the path of the binary.
func buildAndCheckStamp(t *testing.T, target stampTarget) string {
	t.Helper()
	const pkg = "github.com/robotelos/robotelos/internal/version."
	ldflags := strings.Join([]string{
		"-X " + pkg + "Version=9.9.9-test",
		"-X " + pkg + "Commit=" + stampCommit,
		"-X " + pkg + "TreeState=dirty",
		"-X " + pkg + "Date=2026-01-02T03:04:05Z",
	}, " ")
	bin := filepath.Join(t.TempDir(), target.name)
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	args := []string{"build", "-buildvcs=false"}
	if target.tags != "" {
		args = append(args, "-tags", target.tags)
	}
	args = append(args, "-ldflags", ldflags, "-o", bin, target.pkg)
	build := exec.CommandContext(t.Context(), "go", args...)
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	run := exec.CommandContext(t.Context(), bin, "--version")
	run.Env = minimalEnv()
	out, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("--version: %v\n%s", err, out)
	}
	want := target.name + " 9.9.9-test (commit 0123456, dirty, built 2026-01-02T03:04:05Z, " + runtime.Version() + ")\n"
	if string(out) != want {
		t.Fatalf("--version output %q, want %q", out, want)
	}
	return bin
}

// TestLinkerStampReachesEveryBinary builds the real cmd/* binaries with -X flags and reads the values
// back. A typo in the package path of a -X flag is ignored silently by the linker, and a main in a
// temporary directory could not import internal packages, so only the real binaries prove the path.
// It also proves that --version needs no configuration (the environment is minimal).
// voice-gateway needs the voice_native tag and native libraries: TestVoiceGatewayStamp covers it.
func TestLinkerStampReachesEveryBinary(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	packages := map[string]string{
		"robotelos":               "./cmd/robotelos",
		"robotelos-control-plane": "./cmd/robotelos-control-plane",
		"robotelos-data-plane":    "./cmd/robotelos-data-plane",
		"robotelos-fleet-agent":   "./cmd/robotelos-fleet-agent",
		"robotelos-operator":      "./cmd/robotelos-operator",
		"robotelos-mcp-server":    "./cmd/robotelos-mcp-server",
		"robotelos-migrate":       "./cmd/robotelos-migrate",
		"robotelos-arc":           "./cmd/robotelos-arc",
		"robotelos-chat":          "./cmd/robotelos-chat",
		"robotelos-participation": "./cmd/robotelos-participation",
		"robotelos-ims-as":        "./cmd/robotelos-ims-as",
	}
	for name, pkgPath := range packages {
		t.Run(name, func(t *testing.T) {
			bin := buildAndCheckStamp(t, stampTarget{name: name, pkg: pkgPath})
			if name != "robotelos" {
				return
			}
			run := exec.CommandContext(t.Context(), bin, "version", "-o", "json")
			run.Env = minimalEnv()
			out, err := run.Output()
			if err != nil {
				t.Fatalf("version -o json: %v", err)
			}
			var info map[string]string
			if err := json.Unmarshal(out, &info); err != nil {
				t.Fatalf("json: %v\n%s", err, out)
			}
			if info["version"] != "9.9.9-test" || info["commit"] != stampCommit || info["treeState"] != "dirty" || info["buildDate"] != "2026-01-02T03:04:05Z" {
				t.Fatalf("json info: %v", info)
			}
		})
	}
}

// minimalEnv keeps only what a Windows process needs to start.
func minimalEnv() []string {
	if runtime.GOOS == "windows" {
		return []string{"SystemRoot=" + os.Getenv("SystemRoot")}
	}
	return []string{"PATH=/usr/bin:/bin"}
}
