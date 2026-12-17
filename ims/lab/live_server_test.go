//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const serverProgram = "/usr/local/bin/robotelos-ims-as"

// server is the running Application Server, the product under test.
type server struct{ *process }

// startServer starts the server under this name and waits until it is ready. A new server has counted nothing.
func (l *liveLab) startServer(ctx context.Context, host string) (*server, error) {
	log, err := os.OpenFile(l.file("robotelos-ims-as.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open the log of the Application Server: %w", err)
	}
	defer func() { _ = log.Close() }() // the server has its own handle
	cmd := exec.CommandContext(ctx, serverProgram)
	cmd.Env = append(os.Environ(), serverSettings(host, l.runnerIP, l.scscfIP, l.domain)...)
	cmd.Stdout, cmd.Stderr = log, log
	started, err := startProcess("the Application Server", cmd)
	if err != nil {
		return nil, err
	}
	s := &server{started}
	if err := s.becomesReady(ctx); err != nil {
		s.kill()
		return nil, err
	}
	return s, nil
}

func (s *server) becomesReady(ctx context.Context) error {
	const limit = 5 * time.Second
	for start := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		_, err := askServer(ctx, "/readyz")
		if ended := s.exited(); ended != nil {
			return problem(serverFailed, "%v before it was ready", ended)
		}
		if err == nil {
			break
		}
		if time.Since(start) >= limit {
			return problem(serverFailed, "the Application Server was not ready within %v: %v", limit, err)
		}
	}
	counted, err := readCounters(ctx)
	if err != nil {
		return err
	}
	if len(counted) > 0 {
		return problem(wrongCounters, "the Application Server counted messages before the first call: %v", counted)
	}
	return nil
}

// stop needs a server that still runs, and that ends with status 0 after SIGTERM.
func (s *server) stop() error {
	if err := s.exited(); err != nil {
		return problem(serverFailed, "%v before the lab stopped it", err)
	}
	if err := s.terminate(); err != nil {
		return problem(serverFailed, "%v", err)
	}
	if err := s.wait(10 * time.Second); err != nil {
		return problem(serverFailed, "after SIGTERM: %v", err)
	}
	return nil
}

// withServer runs a server of its own for one case. The case passes only when that server also stops without an error.
func (c caseRun) withServer(host string, place func() error) error {
	s, err := live.startServer(c.ctx, host)
	if err != nil {
		return err
	}
	defer s.kill()
	if err := place(); err != nil {
		return err
	}
	return s.stop()
}

// pause stops the process and keeps its port open. It returns the state that must stay until the end of the call.
func (s *server) pause() (processState, error) {
	if err := s.cmd.Process.Signal(syscall.SIGSTOP); err != nil {
		return processState{}, problem(serverFailed, "pause the Application Server: %v", err)
	}
	err := waitUntil("the Application Server was not paused", 5*time.Second, func() (bool, error) { return s.state().state == pausedState, nil })
	return s.state(), err
}

func (s *server) state() processState {
	stat, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", s.cmd.Process.Pid)) // without the file the state is empty
	return readProcessState(string(stat))
}

func readCounters(ctx context.Context) (counters, error) {
	page, err := askServer(ctx, "/metrics")
	if err != nil {
		return nil, problem(serverFailed, "the Application Server does not show its counters: %v", err)
	}
	return parseCounters(page)
}

// askServer gets a page from the health address of the server.
func askServer(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+healthAddress+path, http.NoBody)
	if err != nil {
		return "", fmt.Errorf("ask for %s: %w", path, err)
	}
	return send(request)
}

// send returns the body of an answer with status 200.
func send(request *http.Request) (string, error) {
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("no answer: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", fmt.Errorf("read the answer of %s: %w", request.URL, err)
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s %s answered %s: %s", request.Method, request.URL, response.Status, body)
	}
	return string(body), nil
}
