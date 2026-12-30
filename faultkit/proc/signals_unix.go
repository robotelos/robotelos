//go:build !windows

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package proc

import (
	"errors"
	"fmt"
	"syscall"
)

// Stop freezes the child (SIGSTOP): it keeps its memory and its connections but
// runs nothing, so it cannot heartbeat. It returns when the child is stopped as a
// whole: kill only sends the signal, and a thread that is running keeps running
// for a moment and can finish what the test meant to freeze. Continue wakes it.
func (w *Worker) Stop() error {
	if err := w.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		return fmt.Errorf("stop worker: %w", err)
	}
	return awaitStopped(w.cmd.Process.Pid)
}

// Continue wakes a stopped child (SIGCONT).
func (w *Worker) Continue() error {
	if err := w.cmd.Process.Signal(syscall.SIGCONT); err != nil {
		return fmt.Errorf("continue worker: %w", err)
	}
	return nil
}

// awaitStopped returns when the system reports the child as stopped.
func awaitStopped(pid int) error {
	var status syscall.WaitStatus
	for {
		_, err := syscall.Wait4(pid, &status, syscall.WUNTRACED, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
		case err != nil:
			return fmt.Errorf("await the stopped worker: %w", err)
		case !status.Stopped():
			return fmt.Errorf("await the stopped worker: it ended with status %d", status.ExitStatus())
		default:
			return nil
		}
	}
}
