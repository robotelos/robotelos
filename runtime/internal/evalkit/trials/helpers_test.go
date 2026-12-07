// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials_test

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

const token = "tok-secret-value"

// okSpec needs nothing of the provider. effSpec reads the provider's record first: its first contact
// with the target is the effect read, before any conversation exists.
const (
	okSpec = `{"id":"a-ok","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_messages_at_least","n":1}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	effSpec = `{"id":"b-eff","version":1,"use_case":"u","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_messages_at_least","n":1}],
	  "expected_effects":[{"capability":"restaurant.reserve","max":1}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
)

func writeSpecs(t *testing.T, specs ...string) string {
	t.Helper()
	dir := t.TempDir()
	for i, s := range specs {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("s%d.json", i)), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func loadSpecs(t *testing.T, dir string) []evals.Spec {
	t.Helper()
	specs, err := e2e.LoadSpecs(dir)
	if err != nil {
		t.Fatal(err)
	}
	return specs
}

// startTarget is a real protocol server over a real WebSocket, as the e2e tests use.
func startTarget(t *testing.T) e2e.Target {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	auth := func(r *http.Request) (server.Principal, bool) {
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != token {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}
	ts := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(ts.Close)
	return e2e.Target{Transport: "ws", URL: "ws" + strings.TrimPrefix(ts.URL, "http"), Token: token, Agent: "mock"}
}

// feed is the provider's record (GET /v1/effects). It counts requests, can hold one request until
// the test ends (the runner is then killed in the middle of its work) and can tell what is on disk
// when a request arrives.
type feed struct {
	srv       *httptest.Server
	reqs      atomic.Int32
	hangOn    atomic.Int32 // the number of the request to hold; 0: none
	arrived   chan struct{}
	release   chan struct{}
	mu        sync.Mutex
	body      string
	onRequest atomic.Pointer[func(n int32)] // set with setOnRequest: a request may still be in flight when a test changes it
}

func newFeed(t *testing.T) *feed {
	t.Helper()
	f := &feed{arrived: make(chan struct{}, 8), release: make(chan struct{}), body: `[]`}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := f.reqs.Add(1)
		if cb := f.onRequest.Load(); cb != nil {
			(*cb)(n)
		}
		if n == f.hangOn.Load() {
			f.arrived <- struct{}{}
			select {
			case <-f.release:
			case <-r.Context().Done():
			}
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		_, _ = w.Write([]byte(f.body))
	}))
	t.Cleanup(f.srv.Close)
	t.Cleanup(func() { close(f.release) }) // runs before the server is closed
	return f
}

func (f *feed) setBody(b string) { f.mu.Lock(); f.body = b; f.mu.Unlock() }

func (f *feed) waitArrived(t *testing.T) {
	t.Helper()
	select {
	case <-f.arrived:
	case <-time.After(60 * time.Second):
		t.Fatal("the runner never reached the provider")
	}
}

// attemptDirs are the attempt directories of the job, with and without their files.
func attemptDirs(t *testing.T, dir string) []string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(dir, "trials", "*", "attempt-*"))
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// unfinished lists the attempt directories that have an intent and no attempt.json.
func unfinished(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	for _, d := range attemptDirs(t, dir) {
		if exists(filepath.Join(d, "intent.json")) && !exists(filepath.Join(d, "attempt.json")) {
			out = append(out, d)
		}
	}
	return out
}

// snapshot is the digest of every file below dir, by relative path.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("read %s: %w", p, err)
		}
		sum := sha256.Sum256(raw)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func baseJob(tg e2e.Target, k int, effects string) trials.Job {
	return trials.Job{
		K: k, Channel: "text",
		Target:    trials.JobTarget{URL: tg.URL, Agent: tg.Agent, TokenEnv: "TRIALS_TEST_TOKEN"},
		Statement: trials.Statement{Environment: "local", Effects: effects},
	}
}

// config is a run of the job in dir against tg and the provider's record f (nil: none).
func config(dir string, specs []evals.Spec, tg e2e.Target, f *feed, k int, effects string) trials.Config {
	if f != nil {
		tg.EffectURL = f.srv.URL
	}
	return trials.Config{
		Dir: dir, Job: baseJob(tg, k, effects), Specs: specs, Target: tg,
		Options: e2e.Options{K: k, Quiet: 150 * time.Millisecond, EffectSettle: 20 * time.Millisecond},
		Fresh:   trials.Statement{Environment: "local", Effects: effects},
	}
}

func runOf(t *testing.T, r e2e.Report, spec string) e2e.RunResult {
	t.Helper()
	for _, s := range r.Specs {
		if s.ID == spec && len(s.Runs) > 0 {
			return s.Runs[0]
		}
	}
	t.Fatalf("no run of %s in %+v", spec, r.Specs)
	return e2e.RunResult{}
}

// The child process is this test binary run again: the parent kills it for real, so no deferred
// function of the runner runs and nothing but the disk survives.
const childEnv = "TRIALS_CHILD_MODE"

func TestMain(m *testing.M) {
	switch os.Getenv(childEnv) {
	case "":
		os.Exit(m.Run())
	case "run":
		childRun()
	case "lock":
		childLock()
	}
	os.Exit(3)
}

func childRun() {
	specs, err := e2e.LoadSpecs(os.Getenv("TRIALS_CHILD_SPECS"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(4)
	}
	tg := e2e.Target{Transport: "ws", URL: os.Getenv("TRIALS_CHILD_URL"), Token: token, Agent: "mock", EffectURL: os.Getenv("TRIALS_CHILD_FEED")}
	c := trials.Config{
		Dir: os.Getenv("TRIALS_CHILD_DIR"), Job: baseJob(tg, 1, os.Getenv("TRIALS_CHILD_EFFECTS")), Specs: specs, Target: tg,
		Options: e2e.Options{K: 1, Quiet: 150 * time.Millisecond, EffectSettle: 20 * time.Millisecond},
		Fresh:   trials.Statement{Environment: "local", Effects: os.Getenv("TRIALS_CHILD_EFFECTS")},
	}
	_, err = trials.Start(context.Background(), c)
	fmt.Fprintln(os.Stderr, "the child finished although it should have been killed:", err)
	os.Exit(5)
}

func childLock() {
	l, err := trials.Lock(os.Getenv("TRIALS_CHILD_DIR"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(4)
	}
	_ = l
	fmt.Println("locked")
	select {} // until it is killed
}

func startChild(t *testing.T, mode string, env ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), append([]string{childEnv + "=" + mode}, env...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if mode == "lock" {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		if err != nil || strings.TrimSpace(line) != "locked" {
			t.Fatalf("the child did not take the lock: %q %v %s", line, err, stderr.String())
		}
	}
	return cmd
}

func kill(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait() // "signal: killed" or "exit status 1" is the point
}

// openConversation opens a conversation the way a client of the target would, for what the test
// reads back.
func openConversation(t *testing.T, tg e2e.Target, id string) *robotelos.Conversation {
	t.Helper()
	cl, err := robotelos.Connect(t.Context(), robotelos.Options{Transport: tg.Transport, URL: tg.URL, Token: tg.Token, ClientName: "trials-test", Reconnect: robotelos.Reconnect{Disabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	conv, err := cl.Open(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return conv
}

// setOnRequest sets the hook run on every request; nil removes it.
func (f *feed) setOnRequest(fn func(n int32)) {
	if fn == nil {
		f.onRequest.Store(nil)
		return
	}
	f.onRequest.Store(&fn)
}
