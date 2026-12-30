// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The tests start real child processes without a real server: the test binary copies itself under the release names, and when it
// is started under such a name it behaves as the fake described by the file "<binary>.fake" next to it. A real server binary would need
// PostgreSQL and a build of the whole module; the supervisor does not care what the child does, only how it starts, exits and stops.
func TestMain(m *testing.M) {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if strings.HasPrefix(name, "robotelos-") {
		fakeMain(name)
		return
	}
	// For the children only: this process has read its own GORACE already. A race build sleeps one second at exit, and the tests start
	// hundreds of fake children: measured under -race, the package took 338 s with the sleep and 11 to 15 s without it.
	if err := os.Setenv("GORACE", childGORACE(os.Getenv("GORACE"))); err != nil {
		fmt.Fprintln(os.Stderr, "set GORACE for the fake children:", err)
		os.Exit(1)
	}
	// No test reaches the real Docker by accident: a test that needs it installs the fake, and the opt-in Docker test the real one.
	docker = func(_ context.Context, args ...string) (string, error) {
		return "", fmt.Errorf("docker %v: the tests call no real Docker unless they install it", args)
	}
	dockerInput = func(_ context.Context, _ []byte, args ...string) (string, error) {
		return "", fmt.Errorf("docker %v: the tests call no real Docker unless they install it", args)
	}
	code := m.Run()
	if sharedDir != "" {
		_ = os.RemoveAll(sharedDir)
	}
	os.Exit(code)
}

// childGORACE adds atexit_sleep_ms=0 to a GORACE value, unless the value sets that option already.
func childGORACE(value string) string {
	switch {
	case strings.Contains(value, "atexit_sleep_ms="):
		return value
	case value == "":
		return "atexit_sleep_ms=0"
	default:
		return value + " atexit_sleep_ms=0"
	}
}

func TestChildGORACE(t *testing.T) {
	for _, tc := range []struct{ name, value, want string }{
		{"unset", "", "atexit_sleep_ms=0"},
		{"another option set", "halt_on_error=1", "halt_on_error=1 atexit_sleep_ms=0"},
		{"the option set already", "atexit_sleep_ms=50 halt_on_error=1", "atexit_sleep_ms=50 halt_on_error=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := childGORACE(tc.value); got != tc.want {
				t.Errorf("childGORACE(%q) = %q, want %q", tc.value, got, tc.want)
			}
		})
	}
}

// The value itself is the matter of TestChildGORACE: a run may come with a GORACE of its own.
func TestAFakeChildIsToldNotToSleepAtExit(t *testing.T) {
	dir := t.TempDir()
	record := fakeServer(t, dir)
	s := newSupervisor(testOptions(t, dir), slog.New(slog.DiscardHandler))
	if err := s.runOnce(t.Context(), "migrate", filepath.Join(dir, exeName("robotelos-migrate")), []string{"up"}, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(record + ".robotelos-migrate.env")
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for l := range strings.SplitSeq(string(raw), "\n") {
		if v, ok := strings.CutPrefix(l, "GORACE="); ok {
			got = v
		}
	}
	if !strings.Contains(got, "atexit_sleep_ms=") || got != os.Getenv("GORACE") {
		t.Errorf("the child got GORACE=%q, want the value TestMain set (%q) with atexit_sleep_ms in it", got, os.Getenv("GORACE"))
	}
}

type fakeConfig struct {
	Version     string // the line printed for --version
	Record      string // every start appends "<name> <args>" here, and the environment goes to <Record>.<name>.env
	Exit        int    // a non-zero status to exit with after FailAfterMs
	FailAfterMs int
	Block       bool // run until told to stop
	IgnoreStop  bool // with Block: ignore the stop signal, so that only a kill ends it
}

func fakeMain(name string) {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(70)
	}
	var cfg fakeConfig
	if raw, err := os.ReadFile(exe + ".fake"); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println(cfg.Version)
		return
	}
	// Take the stop signal before the record line is written: a test that
	// cancels as soon as it sees the line must not beat the handler.
	var stop chan os.Signal
	if cfg.Block {
		stop = make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	}
	if cfg.Record != "" {
		// The environment goes out before the record line: a test that sees the line reads the env file at once.
		_ = os.WriteFile(cfg.Record+"."+name+".env", []byte(strings.Join(os.Environ(), "\n")), 0o600)
		f, err := os.OpenFile(cfg.Record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%s %s %d\n", name, strings.Join(args, " "), os.Getpid())
			_ = f.Close()
		}
	}
	if cfg.Exit != 0 {
		time.Sleep(time.Duration(cfg.FailAfterMs) * time.Millisecond)
		os.Exit(cfg.Exit)
	}
	if cfg.Block {
		if cfg.IgnoreStop {
			// Notified but never read: the signal is taken and the process goes on.
			for {
				time.Sleep(time.Hour)
			}
		}
		<-stop
		// A stop signal arrived: the child stopped by itself, it was not killed. The marker names the binary and holds the time, so a
		// test can tell which child stopped gracefully and in which order.
		if cfg.Record != "" {
			_ = os.WriteFile(cfg.Record+"."+name+".graceful", []byte(strconv.FormatInt(time.Now().UnixNano(), 10)), 0o600)
		}
	}
}

// versionLine is what a release binary prints for --version.
func versionLine(name, version string) string {
	return fmt.Sprintf("%s %s (commit 0123456, built 2026-01-02T03:04:05Z, %s)", name, version, runtime.Version())
}

// fakeVersion answers for a fake binary without starting it. Up asks three binaries, and to start them took most of the time of the tests
// that are not about them. The tests of resolveBinaries set Options.runVersion to nil and start them.
func fakeVersion(_ context.Context, path string) ([]byte, error) {
	raw, err := os.ReadFile(path + ".fake")
	if err != nil {
		return nil, err //nolint:wrapcheck // a test double
	}
	var cfg fakeConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, err //nolint:wrapcheck // a test double
	}
	return []byte(cfg.Version + "\n"), nil
}

// sharedDir holds one copy of the test binary for the whole package; TestMain removes it.
var sharedDir string

// sharedCopy is a copy of the test binary that no process runs, so that links to it can be deleted on Windows too.
func sharedCopy(t *testing.T) string {
	t.Helper()
	if sharedDir != "" {
		return filepath.Join(sharedDir, "copy.exe")
	}
	dir, err := os.MkdirTemp("", "robotelos-devstack-test-") //nolint:usetesting // outlives the test: shared by the package
	if err != nil {
		t.Fatal(err)
	}
	sharedDir = dir
	dst := filepath.Join(dir, "copy.exe")
	copyBinary(t, os.Args[0], dst)
	return dst
}

func copyBinary(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, src); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// fakeBinary installs the test binary as dir/<name>, as a link to the shared copy where the file system has links, and its behavior next
// to it.
func fakeBinary(t *testing.T, dir, name string, cfg fakeConfig) {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dst := filepath.Join(dir, name)
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Link(sharedCopy(t), dst); err != nil {
		copyBinary(t, sharedCopy(t), dst)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst+".fake", raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// fakeServer installs the three binaries dev up needs, all at version 1.2.3, and returns the record file.
func fakeServer(t *testing.T, dir string) (record string) {
	t.Helper()
	record = filepath.Join(dir, "record.txt")
	fakeBinary(t, dir, "robotelos-migrate", fakeConfig{Version: versionLine("robotelos-migrate", "1.2.3"), Record: record})
	fakeBinary(t, dir, "robotelos-data-plane", fakeConfig{Version: versionLine("robotelos-data-plane", "1.2.3"), Record: record, Block: true})
	fakeBinary(t, dir, "robotelos-control-plane", fakeConfig{Version: versionLine("robotelos-control-plane", "1.2.3"), Record: record, Block: true})
	return record
}

// killStrays ends a fake process that a failed test left behind.
func killStrays(t *testing.T, pids ...int) {
	t.Helper()
	t.Cleanup(func() {
		for _, pid := range pids {
			if pid > 0 && alive(pid) {
				_ = forceKill(pid)
			}
		}
	})
}

func startFake(t *testing.T, path string) (pid int, exited <-chan struct{}) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), path)
	prepare(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	killStrays(t, cmd.Process.Pid)
	return cmd.Process.Pid, done
}
