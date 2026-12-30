// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devupjourney

package journey

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

// envCLI names the snapshot CLI to test: a robotelos binary the person downloaded and verified (see README.md).
const envCLI = "ROBOTELOS_JOURNEY_CLI"

// startDeadline bounds step 1.
const startDeadline = 5 * time.Minute

// TestTheDocumentedJourney walks the journey of the parent issue 1018 in order and stops at the first step that fails or
// has no check. It starts the CLI under a bare environment: no docker and no server binary can be found, and no
// Docker resource is touched or removed. See README.md before running it.
func TestTheDocumentedJourney(t *testing.T) {
	src := os.Getenv(envCLI)
	if src == "" {
		t.Skipf("%s is not set: give the path of a downloaded and verified snapshot robotelos binary (see cli/journey/README.md)", envCLI)
	}
	root := t.TempDir()
	cliPath := copyAlone(t, src, filepath.Join(root, "bin"))
	for _, d := range []string{"emptypath", "work", "state", "home", "tmp"} {
		mustMkdir(t, filepath.Join(root, d))
	}
	env := childEnv(os.Getenv, root)

	out, errOut, err := run(t.Context(), cliPath, filepath.Join(root, "work"), env, "version", "-o", "json")
	if err != nil {
		t.Fatalf("version -o json: %v\nstdout: %s\nstderr: %s", err, out, errOut)
	}
	if err := checkSnapshot(out); err != nil {
		t.Fatalf("refusing to test %s: %v", src, err)
	}

	ports := freePorts(t, 8)
	web := net.JoinHostPort("127.0.0.1", strconv.Itoa(ports[0]))
	args := []string{
		"dev", "up",
		"--postgres-port", strconv.Itoa(ports[1]),
		"--http", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports[2])),
		"--grpc", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports[3])),
		"--web", web,
		"--fleet-grpc", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports[4])),
		"--control-api", net.JoinHostPort("127.0.0.1", strconv.Itoa(ports[5])),
		"--control-postgres-port", strconv.Itoa(ports[6]),
		"--keycloak-port", strconv.Itoa(ports[7]),
	}

	steps := []step{
		{"start dev up and wait for the control plane /healthz", func(ctx context.Context) error {
			ctx, cancel := context.WithTimeout(ctx, startDeadline)
			defer cancel()
			return startDevUp(ctx, t, cliPath, filepath.Join(root, "work"), env, args, "http://"+web+"/healthz")
		}},
		{"sign in as the administrator", nil},
		{"find the second user", nil},
		{"take an agent from draft to a dev release", nil},
		{"take the agent to a prod release with the second user's approval", nil},
		{"chat with the agent", nil},
	}
	if err := runSteps(context.Background(), steps); err != nil {
		t.Fatal(err)
	}
}

// startDevUp starts "robotelos dev up" and returns when url answers 200. The process keeps running until the test ends;
// the cleanup kills this one process and waits for it. It never runs "dev down".
func startDevUp(ctx context.Context, t *testing.T, cliPath, dir string, env, args []string, url string) error {
	t.Helper()
	var buf syncBuffer
	// t.Context ends just before the cleanup, which kills the process anyway.
	cmd := exec.CommandContext(t.Context(), cliPath, args...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, env, &buf, &buf
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", cliPath, err)
	}
	exited := make(chan error, 1)
	done := make(chan struct{})
	go func() { exited <- cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill() // fails harmlessly when the process has already ended
		<-done
	})
	return waitHealthy(ctx, url, exited, buf.String, 500*time.Millisecond)
}

func run(ctx context.Context, cliPath, dir string, env []string, args ...string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, cliPath, args...)
	cmd.Dir, cmd.Env = dir, env
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &outBuf, &errBuf
	err = cmd.Run()
	return outBuf.Bytes(), errBuf.Bytes(), err
}

// copyAlone copies the CLI, and nothing else, into its own new directory. dev up looks for the server binaries next to
// its executable first, so the copy must have no neighbours.
func copyAlone(t *testing.T, src, dir string) string {
	t.Helper()
	mustMkdir(t, dir)
	in, err := os.Open(src)
	if err != nil {
		t.Fatalf("open %s: %v", src, err)
	}
	defer func() { _ = in.Close() }()
	dst := filepath.Join(dir, filepath.Base(src))
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o700)
	if err != nil {
		t.Fatalf("create %s: %v", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		t.Fatalf("copy %s: %v", src, err)
	}
	if err := out.Close(); err != nil {
		t.Fatalf("close %s: %v", dst, err)
	}
	return dst
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("create %s: %v", dir, err)
	}
}

// freePorts asks the system for n distinct free loopback ports. Another process can take one before dev up does; a run
// then fails at step 1 with the output of dev up.
func freePorts(t *testing.T, n int) []int {
	t.Helper()
	var ports []int
	var held []net.Listener
	defer func() {
		for _, l := range held {
			_ = l.Close()
		}
	}()
	for range n {
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("find a free port: %v", err)
		}
		held = append(held, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return ports
}

// syncBuffer collects the output of the process while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
