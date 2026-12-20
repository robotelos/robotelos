// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var errBusy = errors.New("busy")

func TestRetryFSRetriesWhatThePredicateAllowsUntilItSucceeds(t *testing.T) {
	calls := 0
	err := retryFSIf(func(err error) bool { return errors.Is(err, errBusy) }, func() error {
		calls++
		if calls < 4 {
			return errBusy
		}
		return nil
	})
	if err != nil || calls != 4 {
		t.Fatalf("err=%v calls=%d, want success on the 4th call", err, calls)
	}
}

func TestRetryFSGivesUpAfterAboutOneHundredMilliseconds(t *testing.T) {
	start := time.Now()
	calls := 0
	err := retryFSIf(func(error) bool { return true }, func() error { calls++; return errBusy })
	took := time.Since(start)
	if !errors.Is(err, errBusy) || calls < 2 {
		t.Fatalf("err=%v calls=%d: want the last error after several tries", err, calls)
	}
	if took < 50*time.Millisecond || took > 2*time.Second {
		t.Fatalf("gave up after %v, want about 100ms", took)
	}
}

func TestRetryFSDoesNotRetryOtherErrorsOrExistingFiles(t *testing.T) {
	for name, e := range map[string]error{"other": errors.New("other"), "exists": os.ErrExist} {
		calls := 0
		// The predicate says yes to anything that is not "other"; an existing file is final even then.
		err := retryFSIf(func(err error) bool { return err.Error() != "other" }, func() error { calls++; return e })
		if !errors.Is(err, e) || calls != 1 {
			t.Fatalf("%s: err=%v calls=%d, want one call", name, err, calls)
		}
	}
}

func TestCreatePidFileSaysTheRunDirectoryMustSupportHardLinks(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	old := linkFile
	t.Cleanup(func() { linkFile = old })
	linkFile = func(string, string) error { return unsupportedLinkErr() }
	err := createPidFile(o.pidFile(), pidState{Supervisor: 1})
	if err == nil || !strings.Contains(err.Error(), "hard links") {
		t.Fatalf("want an error about hard links, got %v", err)
	}
	if !errors.Is(err, unsupportedLinkErr()) {
		t.Fatalf("the cause must stay wrapped: %v", err)
	}
}

func TestCreatePidFileWrapsAnyOtherLinkErrorUnchanged(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	old := linkFile
	t.Cleanup(func() { linkFile = old })
	boom := errors.New("boom")
	linkFile = func(string, string) error { return boom }
	err := createPidFile(o.pidFile(), pidState{Supervisor: 1})
	if !errors.Is(err, boom) || strings.Contains(err.Error(), "hard links") {
		t.Fatalf("want the plain wrapped error, got %v", err)
	}
}

func TestTheStopMarkerIsWrittenWithoutLeavingTemporaryFiles(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	self := pidState{Supervisor: 7, SupervisorStart: "s", Claim: "c"}
	if err := writeStopMarker(o.stopFile(), self); err != nil {
		t.Fatal(err)
	}
	if err := writeStopMarker(o.stopFile(), self); err != nil {
		t.Fatalf("a second write replaces the first: %v", err)
	}
	if got := stopNames(o.stopFile(), self); got != markerOurs {
		t.Fatalf("marker state %v, want ours", got)
	}
	entries, err := os.ReadDir(o.runDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("run directory holds %d entries, want only the marker", len(entries))
	}
}

func TestStopNamesTellsAbsentUnreadableCorruptOtherAndOurs(t *testing.T) {
	dir := t.TempDir()
	self := pidState{Supervisor: 7, SupervisorStart: "s", Claim: "c"}
	p := filepath.Join(dir, "stop")
	if got := stopNames(p, self); got != markerAbsent {
		t.Fatalf("absent: %v", got)
	}
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := stopNames(p, self); got != markerCorrupt {
		t.Fatalf("corrupt: %v", got)
	}
	if err := writeStopMarker(p, pidState{Supervisor: 8}); err != nil {
		t.Fatal(err)
	}
	if got := stopNames(p, self); got != markerOther {
		t.Fatalf("other: %v", got)
	}
	_ = os.Remove(p)
	if err := os.Mkdir(p, 0o700); err != nil { // a directory cannot be read as a file
		t.Fatal(err)
	}
	if got := stopNames(p, self); got != markerUnreadable {
		t.Fatalf("unreadable: %v", got)
	}
}

// unreadableMarker makes run/stop a directory: it exists, but reading it fails with an error that is not "does not exist".
func unreadableMarker(t *testing.T, o Options) {
	t.Helper()
	if err := os.MkdirAll(o.stopFile(), 0o700); err != nil {
		t.Fatal(err)
	}
}

func assertMarkerKept(t *testing.T, o Options) {
	t.Helper()
	if fi, err := os.Stat(o.stopFile()); err != nil || !fi.IsDir() {
		t.Fatalf("an unreadable stop marker must be kept: %v", err)
	}
}

func TestClaimKeepsAnUnreadableStopMarkerAndDeletesACorruptOne(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	unreadableMarker(t, o)
	s := newSupervisor(o, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.claim(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	assertMarkerKept(t, o)
	s.release()

	o2 := testOptions(t, t.TempDir()).withDefaults()
	if err := os.MkdirAll(o2.runDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(o2.stopFile(), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	s2 := newSupervisor(o2, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s2.claim(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	defer s2.release()
	if _, err := os.Stat(o2.stopFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a corrupt marker is a leftover and is removed: %v", err)
	}
}

func TestReleaseKeepsAnUnreadableStopMarker(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	s := newSupervisor(o, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.claim(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	unreadableMarker(t, o)
	s.release()
	assertMarkerKept(t, o)
	if _, err := os.Stat(o.pidFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the pid file is still released: %v", err)
	}
}

func TestDownCleanupKeepsAnUnreadableStopMarker(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	if err := writePidFile(o.pidFile(), pidState{Supervisor: 2147483000, Claim: "gone"}); err != nil {
		t.Fatal(err)
	}
	unreadableMarker(t, o)
	if err := stopFromPidFile(context.Background(), o, io.Discard); err != nil {
		t.Fatal(err)
	}
	assertMarkerKept(t, o)
	if _, err := os.Stat(o.pidFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the stale pid file is removed: %v", err)
	}
}

func TestWatchStopTreatsAnUnreadableMarkerAsNotYetAndKeepsWatching(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	s := newSupervisor(o, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.claimed = pidState{Supervisor: 7, SupervisorStart: "s", Claim: "c"}
	unreadableMarker(t, o)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.watchStop(ctx, cancel)
	select {
	case <-ctx.Done():
		t.Fatal("an unreadable marker must not stop the stack")
	case <-time.After(350 * time.Millisecond):
	}
	if err := os.Remove(o.stopFile()); err != nil {
		t.Fatal(err)
	}
	if err := writeStopMarker(o.stopFile(), s.claimed); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the watcher gave up: it must keep watching and see the marker once it is readable")
	}
	if !s.stopSeen.Load() {
		t.Fatal("stopSeen must be set")
	}
}

// A new dev up takes the name between dev down's look at the stale pid file and its delete: the new file must survive.
func TestDownKeepsTheNewFileOfAClaimerThatReplacedTheStaleOne(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	if err := writePidFile(o.pidFile(), pidState{Supervisor: 2147483000, Claim: "stale"}); err != nil {
		t.Fatal(err)
	}
	claimer := newSupervisor(o, slog.New(slog.NewTextHandler(io.Discard, nil)))
	claimed := make(chan error, 1)
	old := beforeDownRemove
	t.Cleanup(func() { beforeDownRemove = old })
	// The seam runs inside the window between dev down's re-read and its remove. A real claim starts there. With the run lock it waits
	// until dev down is done; without the lock it would replace the stale file at once and dev down would then delete the new one.
	beforeDownRemove = func() {
		beforeDownRemove = func() {}
		go func() { claimed <- claimer.claim(context.Background(), false) }()
		time.Sleep(400 * time.Millisecond)
	}
	if err := stopFromPidFile(context.Background(), o, io.Discard); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-claimed:
		if err != nil {
			t.Fatalf("the claim must succeed once dev down is done: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the claim never finished")
	}
	got, ok, err := readPidFile(o.pidFile())
	if err != nil || !ok || got.Claim != claimer.claimed.Claim || claimer.claimed.Claim == "" {
		t.Fatalf("the new claim's file must survive: %+v ok=%v err=%v", got, ok, err)
	}
}
