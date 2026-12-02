//go:build !windows

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package proc

import (
	"fmt"
	"syscall"
)

// Stop freezes the child (SIGSTOP): it keeps its memory and its connections but
// runs nothing, so it cannot heartbeat. Continue wakes it.
func (w *Worker) Stop() error {
	if err := w.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		return fmt.Errorf("stop worker: %w", err)
	}
	return nil
}

// Continue wakes a stopped child (SIGCONT).
func (w *Worker) Continue() error {
	if err := w.cmd.Process.Signal(syscall.SIGCONT); err != nil {
		return fmt.Errorf("continue worker: %w", err)
	}
	return nil
}
