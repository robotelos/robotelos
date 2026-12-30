//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

// process is a program that the lab started: the Application Server or a phone.
type process struct {
	name  string
	cmd   *exec.Cmd
	ended chan struct{} // closed when the program has ended
}

func startProcess(name string, cmd *exec.Cmd) (*process, error) {
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	p := &process{name: name, cmd: cmd, ended: make(chan struct{})}
	go func() {
		_ = cmd.Wait() // ProcessState has the result
		close(p.ended)
	}()
	return p, nil
}

// exited returns an error when the program has ended, also when it ended well.
func (p *process) exited() error {
	select {
	case <-p.ended:
		return fmt.Errorf("%s ended with %v", p.name, p.cmd.ProcessState)
	default:
		return nil
	}
}

// wait returns nil when the program ends with status 0 within the limit.
func (p *process) wait(limit time.Duration) error {
	select {
	case <-p.ended:
	case <-time.After(limit):
		return fmt.Errorf("%s did not end within %v", p.name, limit)
	}
	if !p.cmd.ProcessState.Success() {
		return p.exited()
	}
	return nil
}

// terminate asks the program to end.
func (p *process) terminate() error {
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return fmt.Errorf("stop %s: %w", p.name, err)
	}
	return nil
}

// kill ends a program that still runs. Afterwards it does not write to its files any more.
func (p *process) kill() {
	_ = p.cmd.Process.Kill() // it may have ended already
	<-p.ended
}

// endNow gives the program two seconds to finish its files, and then kills it.
func (p *process) endNow() {
	if p.exited() == nil && errors.Join(p.terminate(), p.wait(2*time.Second)) == nil {
		return
	}
	p.kill()
}
