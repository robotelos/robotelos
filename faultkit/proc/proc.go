// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package proc runs a worker as a real operating-system process, so a test can
// crash it (SIGKILL), freeze it (SIGSTOP) and wake it (SIGCONT), as a failed or
// stalled machine would be. The worker is the test binary itself, run again
// with -test.run for one helper test; the helper does nothing unless the
// environment names a mode.
//
// In the test:
//
//	w := proc.Start(t, proc.Options{TestRun: "TestHelperWorker", Env: []string{"MY_MODE=stuck"}})
//	w.Expect(t, "READY", 30*time.Second)
//	w.Kill()
//
// and the helper test:
//
//	func TestHelperWorker(t *testing.T) {
//		mode := os.Getenv("MY_MODE")
//		if mode == "" {
//			t.Skip("helper process only")
//		}
//		... start the worker, print "READY" on stdout, block until killed ...
//	}
//
// The worker talks to the test over lines on stdout (Expect) and on stdin (Send).
// Stop and Continue are not available on Windows.
package proc

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Options says how to start the worker.
type Options struct {
	// TestRun is the name of the helper test; it is matched exactly.
	TestRun string
	// Env is extra KEY=VALUE settings for the child, added to the parent's.
	Env []string
	// Stderr receives the child's stderr; os.Stderr if nil.
	Stderr io.Writer
}

// Worker is a started child process.
type Worker struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan string
}

// ErrUnsupported is returned by Stop and Continue where the system has no such signal.
var ErrUnsupported = errors.ErrUnsupported

// Start runs the helper test in a child process. The process is killed when the
// test ends.
func Start(tb testing.TB, o Options) *Worker {
	tb.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+o.TestRun+"$", "-test.v") //nolint:gosec,noctx // the test binary re-runs itself; its lifetime is the test's, ended by Cleanup
	cmd.Env = append(os.Environ(), o.Env...)
	if o.Stderr != nil {
		cmd.Stderr = o.Stderr
	} else {
		cmd.Stderr = os.Stderr
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		tb.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		tb.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		tb.Fatal(err)
	}
	w := &Worker{cmd: cmd, stdin: stdin, lines: make(chan string, 64)}
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			select {
			case w.lines <- strings.TrimSpace(sc.Text()):
			default: // the test is not reading: drop, never block the child
			}
		}
		close(w.lines)
	}()
	tb.Cleanup(func() {
		_ = w.Continue() // a stopped process must run to die cleanly
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return w
}

// Expect waits for the child to print line, and fails the test if it exits or
// does not print it in time. Other lines are skipped.
func (w *Worker) Expect(tb testing.TB, line string, within time.Duration) {
	tb.Helper()
	deadline := time.After(within)
	for {
		select {
		case l, ok := <-w.lines:
			if !ok {
				tb.Fatalf("the worker exited before printing %q", line)
			}
			if l == line {
				return
			}
		case <-deadline:
			tb.Fatalf("the worker did not print %q within %v", line, within)
		}
	}
}

// Send writes a line to the child's stdin.
func (w *Worker) Send(line string) error {
	if _, err := io.WriteString(w.stdin, line+"\n"); err != nil {
		return fmt.Errorf("send to worker: %w", err)
	}
	return nil
}

// Kill ends the child at once (SIGKILL): it gets no chance to clean up.
func (w *Worker) Kill() error {
	if err := w.cmd.Process.Kill(); err != nil {
		return fmt.Errorf("kill worker: %w", err)
	}
	_ = w.cmd.Wait()
	return nil
}

// Pid is the child's process id.
func (w *Worker) Pid() int { return w.cmd.Process.Pid }
