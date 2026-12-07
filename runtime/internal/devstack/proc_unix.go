// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package devstack

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// prepare puts the child in a process group of its own, so that a signal to the group reaches everything it started.
func prepare(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// terminate asks the process group to stop (SIGTERM).
func terminate(pid int) error { return signalGroup(pid, syscall.SIGTERM) }

// forceKill kills the process group (SIGKILL).
func forceKill(pid int) error { return signalGroup(pid, syscall.SIGKILL) }

func signalGroup(pid int, sig syscall.Signal) error {
	err := syscall.Kill(-pid, sig)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("signal process group %d: %w", pid, err)
	}
	return nil
}

// alive reports whether a process with this id exists. Permission denied means it exists.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// job is the Windows job object; on Unix the process group does that work.
type job struct{}

func newJob() (job, error)           { return job{}, nil }
func (job) assign(*os.Process) error { return nil }
func (job) close()                   {}

// processStart returns a value that identifies when the process started, so that a reused process id is told apart from the
// recorded process. Linux reads the start time from /proc; other systems ask ps.
func processStart(pid int) (string, error) {
	if raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		s := string(raw)
		_, rest, found := strings.CutLast(s, ")")
		if !found {
			return "", fmt.Errorf("unexpected /proc stat of %d", pid)
		}
		fields := strings.Fields(rest)
		if len(fields) < 20 {
			return "", fmt.Errorf("unexpected /proc stat of %d", pid)
		}
		return fields[19], nil // field 22, starttime; the first field after the name is field 3
	}
	out, err := exec.CommandContext(context.Background(), "ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", fmt.Errorf("ps for %d: %w", pid, err)
	}
	if s := strings.TrimSpace(string(out)); s != "" {
		return s, nil
	}
	return "", fmt.Errorf("no start time for %d", pid)
}

// killProcess kills one process (not its group), for a supervisor that did not stop.
func killProcess(pid int) error {
	err := syscall.Kill(pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("kill process %d: %w", pid, err)
	}
	return nil
}

// retryableFS is false on Unix: a file operation there does not fail because another process has the file open.
func retryableFS(error) bool { return false }

// hardLinkUnsupported reports whether the file system refuses hard links. darwin's ENOTSUP differs from EOPNOTSUPP.
func hardLinkUnsupported(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EXDEV) ||
		errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOTSUP)
}
