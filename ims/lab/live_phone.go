//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
)

// phone is one running SIPp. It plays one scenario once.
type phone struct {
	*process
	trace string // the file with its messages
}

// startPhone starts SIPp. name is the start of the names of its files in the directory of the run. Its screen shows only
// statistics and is not kept.
func (l *liveLab) startPhone(ctx context.Context, name, scenarioFile string, port int, more ...string) (*phone, error) {
	trace := l.file(name + "-messages.log")
	arguments := append([]string{
		"-sf", scenarioFile, "-i", l.runnerIP, "-p", strconv.Itoa(port), "-m", "1",
		"-nostdin", "-timeout", "45", "-timeout_error",
		"-trace_msg", "-message_file", trace, "-trace_err", "-error_file", l.file(name + "-errors.log"),
	}, more...)
	stderr, err := os.Create(l.file(name + "-stderr.log"))
	if err != nil {
		return nil, fmt.Errorf("create the log of SIPp: %w", err)
	}
	defer func() { _ = stderr.Close() }() // SIPp has its own handle
	cmd := exec.CommandContext(ctx, "sipp", arguments...)
	cmd.Stderr = stderr
	started, err := startProcess("SIPp", cmd)
	if err != nil {
		return nil, err
	}
	return &phone{started, trace}, nil
}

func (p *phone) messages() ([]message, error) {
	trace, err := os.ReadFile(p.trace)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // SIPp writes the file with its first message
	}
	if err != nil {
		return nil, fmt.Errorf("open the trace of SIPp: %w", err)
	}
	return readTrace(string(trace))
}
