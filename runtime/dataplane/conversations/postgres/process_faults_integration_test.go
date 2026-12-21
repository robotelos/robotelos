//go:build integration && !windows

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proc"
	faultproxy "github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Not built on Windows: SIGSTOP and SIGCONT do not exist there.
//
// Process-level faults (docs/architecture/fault-injection-strategy.md, Tier 2).
// A worker runs as a real operating-system process, re-executing this test
// binary, so it can be killed (SIGKILL) or frozen (SIGSTOP) as a crashed or
// stalled machine would be. Nothing in production code knows about it.

const helperEnv = "ROBOTELOS_FAULT_HELPER_MODE"

// TestHelperFaultWorker is the child process. It does nothing in a normal run.
// Modes: "stuck" (the agent never answers) and "zombie" (the agent answers only
// after a line on stdin, and ignores cancellation, as a frozen process that wakes
// up late would).
func TestHelperFaultWorker(t *testing.T) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		t.Skip("helper process only")
	}
	appDB, err := sql.Open("pgx", os.Getenv("ROBOTELOS_FAULT_APP_URL"))
	if err != nil {
		t.Fatal(err)
	}
	workerDB, err := sql.Open("pgx", os.Getenv("ROBOTELOS_FAULT_WORKER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	st := New(appDB, WithWorkerDB(workerDB), WithPollInterval(25*time.Millisecond))
	var agent server.Agent = &childAgent{mode: mode}
	var wst store.Store = st
	if mode == "zombie" {
		// A worker that cannot learn it lost its lease (a stuck heartbeat): only the
		// owner check at commit time stands between it and a second reply.
		wst = blindHeartbeatStore{st}
	}
	srv, err := server.New(server.Config{
		Store:     wst,
		Agents:    []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: agent}},
		Workers:   1,
		TurnLease: time.Second,
		TurnPoll:  20 * time.Millisecond,
		Logger:    slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	fmt.Println("READY")
	select {} // until the parent kills this process
}

// blindHeartbeatStore reports every lease extension as successful.
type blindHeartbeatStore struct{ store.Store }

func (blindHeartbeatStore) ExtendLease(context.Context, string, string, string, time.Duration) error {
	return nil
}

type childAgent struct {
	mode string
	once sync.Once
}

func (a *childAgent) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	a.once.Do(func() { fmt.Println("STARTED") })
	if a.mode == "zombie" {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n') // ignores ctx on purpose
		fmt.Println("RETURNED")
		return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("from the zombie")}}, nil
	}
	<-ctx.Done()
	return protocol.AgentTurn{}, ctx.Err()
}

func (a *childAgent) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return a.Reply(ctx, h)
}

func startWorker(t *testing.T, sd schemaDB, mode string) *proc.Worker {
	t.Helper()
	return proc.Start(t, proc.Options{
		TestRun: "TestHelperFaultWorker",
		Env:     []string{helperEnv + "=" + mode, "ROBOTELOS_FAULT_APP_URL=" + sd.App, "ROBOTELOS_FAULT_WORKER_URL=" + sd.Worker},
	})
}

func replyCount(t *testing.T, db *sql.DB, conv string) int {
	t.Helper()
	n := 0
	for _, e := range journal(t, db, conv) {
		if e.Type == protocol.TypeMessage && e.Sender != alice.ID {
			n++
		}
	}
	return n
}

// queueOneTurn creates a conversation and sends one message through a server that
// runs no turns, so the only worker that can answer is one the test starts.
func queueOneTurn(t *testing.T, sd schemaDB) string {
	t.Helper()
	front := newServerCfg(t, sd.newStore(t), mockagent.Agent{}, func(c *server.Config) { c.Workers = -1 })
	c := connect(t, front)
	created, err := c.CreateConversation(tctx(t), "create-pf", "mock", "pf")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	if _, err := c.SendText(tctx(t), created.ConversationID, "m1", "hello"); err != nil {
		t.Fatal(err)
	}
	return created.ConversationID
}

// A worker process that is killed with SIGKILL while it holds a turn loses
// everything in memory. Another worker takes the turn after the lease and
// commits exactly one reply. (The in-process variant, TestAgentTurnSurvivesAWorkerCrash,
// closes the server cleanly; this one does not give it the chance.)
func TestTurnSurvivesASigkilledWorkerProcess(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	admin := openDB(t, sd.Admin, 5)
	conv := queueOneTurn(t, sd)
	keepEvidence(t, admin, conv, 0)

	w := startWorker(t, sd, "stuck")
	w.Expect(t, "READY", 30*time.Second)
	w.Expect(t, "STARTED", 30*time.Second)
	if err := w.Kill(); err != nil { // SIGKILL
		t.Fatal(err)
	}

	srv2 := newServerCfg(t, sd.newStore(t), mockagent.Agent{}, func(c *server.Config) { c.TurnLease = 400 * time.Millisecond })
	t.Cleanup(srv2.Close)
	waitFor(t, "the reply after the kill", 20*time.Second, func() bool { return replyCount(t, admin, conv) >= 1 })
	waitFor(t, "the turn to be done", 10*time.Second, func() bool { return undoneTurns(t, admin) == 0 })
	if n := replyCount(t, admin, conv); n != 1 {
		t.Fatalf("%d replies after the kill, want exactly 1", n)
	}
}

// A worker that is frozen (SIGSTOP) past its lease, replaced by another worker,
// and then resumed (SIGCONT) must not commit its late result: the lease check
// rejects it, and the conversation keeps exactly one reply. This is the fencing
// property of the turn queue, tested with a real frozen process.
func TestFrozenWorkerCannotCommitAfterItsLeaseIsTaken(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	admin := openDB(t, sd.Admin, 5)
	conv := queueOneTurn(t, sd)
	keepEvidence(t, admin, conv, 0)

	w := startWorker(t, sd, "zombie")
	w.Expect(t, "READY", 30*time.Second)
	w.Expect(t, "STARTED", 30*time.Second)
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}

	srv2 := newServerCfg(t, sd.newStore(t), mockagent.Agent{}, func(c *server.Config) { c.TurnLease = 400 * time.Millisecond })
	t.Cleanup(srv2.Close)
	waitFor(t, "the replacement worker's reply", 20*time.Second, func() bool { return replyCount(t, admin, conv) >= 1 })
	waitFor(t, "the turn to be done", 10*time.Second, func() bool { return undoneTurns(t, admin) == 0 })

	if err := w.Continue(); err != nil {
		t.Fatal(err)
	}
	if err := w.Send("go"); err != nil {
		t.Fatal(err)
	}
	w.Expect(t, "RETURNED", 15*time.Second) // the zombie's agent has produced its late answer

	// The commit attempt follows the return. Watch for a bounded window that no
	// second reply ever appears.
	wait.Consistently(t, "a single reply after the frozen worker woke up", 2*time.Second, func() bool { return replyCount(t, admin, conv) == 1 })
	for _, e := range journal(t, admin, conv) {
		if strings.Contains(string(e.Content), "from the zombie") {
			t.Fatal("the frozen worker's late reply was committed")
		}
	}
}

// The connection to Postgres breaks right after the client sent COMMIT: the
// commit is applied, the caller sees a broken connection. The client's retry with
// the same command id must end accepted with exactly one message, and the
// store must report the lost commit as an error to retry, not as a rejection.
func TestCommitLostOnTheWireDoesNotDuplicateTheCommand(t *testing.T) {
	base := baseURL(t)
	sd := newSchema(t, base)
	admin := openDB(t, sd.Admin, 5)
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	proxy := faultproxy.New(t, u.Host)
	viaProxy := schemaDB{pgtest.Schema{Name: sd.Name, App: through(t, sd.App, proxy.Addr()), Worker: through(t, sd.Worker, proxy.Addr())}}
	srv := newServerCfg(t, viaProxy.newStore(t, WithLockTimeout(2*time.Second)), mockagent.Agent{Delay: time.Hour}, nil)
	t.Cleanup(srv.Close)
	c := connect(t, srv)
	created, err := c.CreateConversation(tctx(t), "create-wire", "mock", "wire")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	conv := created.ConversationID
	keepEvidence(t, admin, conv, 0)

	proxy.CutAfterClientBytes("commit", 100*time.Millisecond)
	first, ferr := c.SendText(tctx(t), conv, "m-wire", "hello")
	if proxy.Triggered() != 1 {
		t.Fatalf("the fault fired %d times, want 1: the test did not exercise a lost commit", proxy.Triggered())
	}
	if ferr == nil && first.Disposition == protocol.Rejected {
		t.Fatalf("a lost commit was reported as a rejection: %+v", first)
	}
	// Retry with the same command id on a fresh connection.
	var retry protocol.Receipt
	waitFor(t, "the retry to be accepted once the cut has ended", 15*time.Second, func() bool {
		var rerr error
		retry, rerr = connect(t, srv).SendText(tctx(t), conv, "m-wire", "hello")
		return rerr == nil
	})
	if retry.Disposition != protocol.Accepted {
		t.Fatalf("retry: %+v", retry)
	}
	waitFor(t, "the fault to be recovered", 5*time.Second, func() bool { return !proxy.Active() })
	n := 0
	for _, e := range journal(t, admin, conv) {
		if e.Type == protocol.TypeMessage && e.Sender == alice.ID {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the command is in the journal %d times, want exactly 1", n)
	}
}
