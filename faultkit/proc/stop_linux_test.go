// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package proc_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proc"
)

// TestHelperBusyWorker is a child with a thread at work on every processor.
func TestHelperBusyWorker(t *testing.T) {
	if os.Getenv(modeEnv) != "busy" {
		t.Skip("helper process only")
	}
	var spins atomic.Uint64
	for range runtime.NumCPU() {
		go func() {
			for {
				spins.Add(1)
			}
		}()
	}
	fmt.Println("READY")
	select {}
}

func TestStopReturnsWhenEveryThreadOfTheWorkerIsStopped(t *testing.T) {
	w := proc.Start(t, proc.Options{TestRun: "TestHelperBusyWorker", Env: []string{modeEnv + "=busy"}})
	w.Expect(t, "READY", 30*time.Second)
	for i := range 100 {
		if err := w.Stop(); err != nil {
			t.Fatal(err)
		}
		if running := runningThreads(t, w.Pid()); running != 0 {
			t.Fatalf("round %d: %d threads still run after Stop", i, running)
		}
		if err := w.Continue(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStopOfAWorkerThatHasEndedFails(t *testing.T) {
	w := proc.Start(t, proc.Options{TestRun: "TestHelperWorker", Env: []string{modeEnv + "=echo"}})
	w.Expect(t, "READY", 30*time.Second)
	process, err := os.FindProcess(w.Pid())
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // the kill is on its way; nothing has waited for the child yet
	if err := w.Stop(); err == nil {
		t.Fatal("Stop of an ended worker succeeded")
	}
}

func runningThreads(t *testing.T, pid int) (running int) {
	t.Helper()
	stats, err := filepath.Glob(fmt.Sprintf("/proc/%d/task/*/stat", pid))
	if err != nil || len(stats) == 0 {
		t.Fatalf("no threads of %d: %v", pid, err)
	}
	for _, path := range stats {
		stat, err := os.ReadFile(path) //nolint:gosec // a file of /proc for a child of this test
		if err != nil {
			continue // the thread has ended
		}
		// The state follows the command name, which is in parentheses and may hold spaces.
		if after := stat[bytes.LastIndexByte(stat, ')')+1:]; len(after) < 2 || after[1] != 'T' {
			running++
		}
	}
	return running
}
