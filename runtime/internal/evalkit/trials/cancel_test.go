// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// cancelledJob is a job cancelled in the middle of its first trial; with k above 1, one at a time, the next trial waits for its turn.
func cancelledJob(t *testing.T, k int) (string, trials.Config) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "job")
	specs := loadSpecs(t, writeSpecs(t, effSpec))
	f := newFeed(t)
	f.hangOn.Store(2)
	c := config(dir, specs, startTarget(t), f, k, "sandbox")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { f.waitArrived(t); cancel() }()
	if _, err := trials.Start(ctx, c); err != nil {
		t.Fatal(err)
	}
	return dir, c
}

func TestATrialThatWaitedForItsTurnIsNotStartedAfterACancel(t *testing.T) {
	dir, _ := cancelledJob(t, 2)
	if got := attemptDirs(t, dir); len(got) != 1 {
		t.Fatalf("no intent after the cancel: %v", got)
	}
}

func TestACancelBeforeARetryStartsNoNewAttempt(t *testing.T) {
	dir, c := cancelledJob(t, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c.Now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	c.CloseConversation = func(context.Context, e2e.Target, string) error { cancel(); return nil }
	rep, err := trials.Resume(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if got := attemptDirs(t, dir); len(got) != 1 || !rep.Cancelled {
		t.Fatalf("cancelled %v, attempts %v", rep.Cancelled, got)
	}
}

func TestACancelledJobStaysMarkedThroughARegradeAndIsNotComparedUntilResumed(t *testing.T) {
	whole, _, _ := finishedJob(t, 2, effSpec)
	dir, c := cancelledJob(t, 2)
	marked := func() bool {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, "result.json"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(raw), `"cancelled": true`)
	}
	if !marked() {
		t.Fatal("result.json does not say that the job was cancelled")
	}
	if _, err := regrade(t, dir, c.Specs); err != nil {
		t.Fatal(err)
	}
	if !marked() {
		t.Fatal("a regrade removed the mark")
	}
	for _, pair := range [][2]string{{whole, dir}, {dir, whole}} {
		if _, err := diff(pair[0], pair[1], 0); !isRefusal(err) || !strings.Contains(err.Error(), "test resume") {
			t.Errorf("want a refusal naming test resume, got %v", err)
		}
	}
	if _, err := trials.Resume(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if marked() {
		t.Fatal("a completed resume leaves the mark")
	}
}
