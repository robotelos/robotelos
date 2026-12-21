// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package devstack

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRunLockExcludesAnotherHandleInTheSameProcessAndWorksAfterRelease(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	old := runLockWait
	t.Cleanup(func() { runLockWait = old })
	runLockWait = 100 * time.Millisecond

	first, err := lockRun(t.Context(), o, "another robotelos dev up is starting")
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lockRun(t.Context(), o, "another robotelos dev up is starting"); err == nil {
		_ = second.Release()
		t.Fatal("a second handle must not get the lock while the first holds it")
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	third, err := lockRun(t.Context(), o, "another robotelos dev up is starting")
	if err != nil {
		t.Fatalf("the lock must be free after release: %v", err)
	}
	_ = third.Release()
}

func TestRunLockTimeoutNamesWhatTheCallerWaitedFor(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	old := runLockWait
	t.Cleanup(func() { runLockWait = old })
	runLockWait = 50 * time.Millisecond
	held, err := lockRun(t.Context(), o, "x")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	_, err = lockRun(t.Context(), o, "another robotelos dev up is starting")
	if err == nil || !strings.Contains(err.Error(), "another robotelos dev up is starting") {
		t.Fatalf("claim's timeout text: %v", err)
	}
	_, err = lockRun(t.Context(), o, "a robotelos dev command is busy with the run directory")
	if err == nil || !strings.Contains(err.Error(), "busy with the run directory") || strings.Contains(err.Error(), "dev up is starting") {
		t.Fatalf("dev down's timeout text: %v", err)
	}
}

func TestRunLockStopsWaitingWhenTheContextEnds(t *testing.T) {
	o := testOptions(t, t.TempDir()).withDefaults()
	held, err := lockRun(t.Context(), o, "x")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := lockRun(ctx, o, "y"); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}
