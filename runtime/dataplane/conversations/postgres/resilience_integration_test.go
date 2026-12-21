//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	faultproxy "github.com/robotelos/robotelos/faultkit/proxy"
	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// newServerCfg starts a protocol server on a store with a changed configuration.
func newServerCfg(t *testing.T, st *Store, agent server.Agent, mutate func(*server.Config)) *server.Server {
	t.Helper()
	cfg := server.Config{
		Store:    st,
		Agents:   []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: agent}},
		TurnPoll: 20 * time.Millisecond,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// stuckAgent never answers: it waits until it is cancelled, as an agent does when
// its process dies. started is closed when the first turn begins.
type stuckAgent struct {
	once    sync.Once
	started chan struct{}
}

func (a *stuckAgent) Reply(ctx context.Context, _ []protocol.Event) (protocol.AgentTurn, error) {
	a.once.Do(func() { close(a.started) })
	<-ctx.Done()
	return protocol.AgentTurn{}, ctx.Err()
}

func (a *stuckAgent) Resume(ctx context.Context, h []protocol.Event, _ protocol.ApprovalRequest, _ bool) (protocol.AgentTurn, error) {
	return a.Reply(ctx, h)
}

// journal reads a whole conversation as the superuser, bypassing row level
// security: an assertion about the data, not a use of it.
func journal(t *testing.T, db *sql.DB, conv string) []protocol.Event {
	t.Helper()
	rows, err := db.Query(`SELECT seq, event FROM robotelos_conversation_events WHERE conversation_id = $1 ORDER BY seq`, conv)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []protocol.Event
	var want int64 = 1
	for rows.Next() {
		var seq int64
		var raw []byte
		if err := rows.Scan(&seq, &raw); err != nil {
			t.Fatal(err)
		}
		if seq != want {
			t.Fatalf("the journal is not contiguous: found sequence %d where %d was expected", seq, want)
		}
		want++
		var e protocol.Event
		if err := json.Unmarshal(raw, &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

func undoneTurns(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM robotelos_agent_turns WHERE status <> 'DONE'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func waitFor(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	wait.Eventually(t, what, within, ok)
}

// The claim is durable: a worker that dies while it holds a turn loses nothing.
// Its lease expires, another process claims the turn, and the reply is committed
// exactly once.
func TestAgentTurnSurvivesAWorkerCrash(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	admin := openDB(t, sd.Admin, 5)

	stuck := &stuckAgent{started: make(chan struct{})}
	srv1 := newServerCfg(t, sd.newStore(t), stuck, func(c *server.Config) { c.TurnLease = 400 * time.Millisecond; c.Workers = 2 })
	c1 := connect(t, srv1)
	created, err := c1.CreateConversation(tctx(t), "create-crash", "mock", "crash")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	conv := created.ConversationID
	if _, err := c1.SendText(tctx(t), conv, "m1", "hello"); err != nil {
		t.Fatal(err)
	}
	<-stuck.started // the turn is claimed and the agent is working on it
	srv1.Close()    // the process dies: nothing is completed, the lease stays

	if n := undoneTurns(t, admin); n != 1 {
		t.Fatalf("the unfinished turn must still be queued or claimed, found %d undone turns", n)
	}

	srv2 := newServerCfg(t, sd.newStore(t), mockagent.Agent{}, func(c *server.Config) { c.TurnLease = 400 * time.Millisecond })
	t.Cleanup(srv2.Close)

	waitFor(t, "the reply after the crash", 15*time.Second, func() bool {
		for _, e := range journal(t, admin, conv) {
			if e.Type == protocol.TypeMessage && e.Sender != alice.ID {
				return true
			}
		}
		return false
	})
	// The result and the completion of a turn commit in one transaction, so once the
	// turn is done no second reply can follow; no sleep is needed to let a duplicate show.
	waitFor(t, "the turn to be done", 5*time.Second, func() bool { return undoneTurns(t, admin) == 0 })
	replies := 0
	for _, e := range journal(t, admin, conv) {
		if e.Type == protocol.TypeMessage && e.Sender != alice.ID {
			replies++
		}
	}
	if replies != 1 {
		t.Fatalf("the reply was committed %d times, want exactly 1", replies)
	}
}

// Many clients write to one conversation at the same moment; every command lands
// once, in a contiguous sequence, with exactly one reply, and every turn ends done.
func TestConcurrentWritersOnPostgres(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	admin := openDB(t, sd.Admin, 5)
	srv := newServerCfg(t, sd.newStore(t), mockagent.Agent{}, func(c *server.Config) {
		c.Workers = 8
		// This test is about concurrent writers, not throttling: 6 clients of one principal send 60 commands
		// at once, over the default burst. The limit has its own tests (protocol/server/limits_test.go).
		c.CommandRate = -1
	})
	t.Cleanup(srv.Close)

	const writers, each = 6, 10
	first := connect(t, srv)
	created, err := first.CreateConversation(tctx(t), "create-conc", "mock", "conc")
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	conv := created.ConversationID
	clients := []*client.Client{first}
	for i := 1; i < writers; i++ {
		clients = append(clients, connect(t, srv))
	}

	var wg sync.WaitGroup
	type sent struct {
		eventID string
		seq     uint64
	}
	results := make(chan sent, writers*each)
	for w, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < each; i++ {
				r, err := c.SendText(context.Background(), conv, fmt.Sprintf("cw-%d-%d", w, i), "x")
				if err != nil || r.Disposition != protocol.Accepted || len(r.Frames) != 1 {
					t.Errorf("send: %+v %v", r, err)
					return
				}
				results <- sent{r.Events[0], r.Frames[0].Sequence}
			}
		}()
	}
	wg.Wait()
	close(results)

	waitFor(t, "all replies", 30*time.Second, func() bool { return undoneTurns(t, admin) == 0 })
	events := journal(t, admin, conv) // also asserts that the sequence is contiguous
	if want := 3 + 2*writers*each; len(events) != want {
		t.Fatalf("journal has %d events, want %d", len(events), want)
	}
	seqOf := map[string]uint64{}
	replyTo := map[string]int{}
	for i, e := range events {
		seqOf[e.EventID] = uint64(i) + 1
		if e.Type == protocol.TypeMessage && e.Sender != alice.ID {
			for _, r := range e.Relations {
				if r.RelType == protocol.RelReply {
					replyTo[r.EventID]++
				}
			}
		}
	}
	for r := range results {
		if seqOf[r.eventID] != r.seq {
			t.Fatalf("a receipt says event %s is at %d, the journal says %d", r.eventID, r.seq, seqOf[r.eventID])
		}
		if replyTo[r.eventID] != 1 {
			t.Fatalf("message %s has %d replies, want exactly 1", r.eventID, replyTo[r.eventID])
		}
	}
}

// A commit in one process wakes a waiter in another through NOTIFY, not through
// the poll: the poll interval is an hour.
func TestNotifyWakesAWaiterInAnotherProcess(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	a := sd.newStore(t, WithNotify(sd.App), WithPollInterval(time.Hour))
	b := sd.newStore(t, WithNotify(sd.App), WithPollInterval(time.Hour))
	storetest.Seed(t, a, "conv_n")
	time.Sleep(300 * time.Millisecond) // both listeners are in LISTEN

	done := make(chan error, 1)
	go func() { done <- b.Wait(store.AsSystem(context.Background()), "conv_n", 3) }()
	time.Sleep(150 * time.Millisecond)
	start := time.Now()
	if err := a.Update(store.WithAccount(context.Background(), storetest.Account), "conv_n", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{{EventID: "evt_n1", ConversationID: "conv_n", Type: protocol.TypeMessage, Sender: "o", Content: json.RawMessage(`{}`)}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("woken %v after the commit", time.Since(start))
	case <-time.After(3 * time.Second):
		t.Fatal("the other process was not woken by NOTIFY (its poll interval is an hour)")
	}
}

// If the listener's connection dies, notifications are missed. The listener
// reconnects and wakes every waiter, which re-reads the database, so a commit
// made during the gap is still seen.
func TestListenerReconnectWakesWaitersThatMissedANotification(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	admin := openDB(t, sd.Admin, 5)
	a := sd.newStore(t)                                                  // commits, sends nothing: its notifications are not what we test
	b := sd.newStore(t, WithNotify(sd.App), WithPollInterval(time.Hour)) // waits
	storetest.Seed(t, a, "conv_r")
	time.Sleep(300 * time.Millisecond)

	done := make(chan error, 1)
	go func() { done <- b.Wait(store.AsSystem(context.Background()), "conv_r", 3) }()
	time.Sleep(150 * time.Millisecond)

	// Kill the listener's backend, then commit while it is gone. a does not notify,
	// so the only way b can learn is the reconnect.
	if _, err := admin.Exec(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND query LIKE '%LISTEN %' AND pid <> pg_backend_pid()`); err != nil {
		t.Fatal(err)
	}
	if err := a.Update(store.WithAccount(context.Background(), storetest.Account), "conv_r", func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{{EventID: "evt_r1", ConversationID: "conv_r", Type: protocol.TypeMessage, Sender: "o", Content: json.RawMessage(`{}`)}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the reconnected listener did not wake the waiter")
	}
}

// ---- chaos -------------------------------------------------------------------

// through returns the same URL with the host and port of the proxy.
func through(t *testing.T, raw, hostport string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	u.Host = hostport
	return u.String()
}

// The database becomes unreachable again and again while clients write. The
// invariants hold afterwards: every command that was acknowledged is in the
// journal exactly once, the sequence has no gap, every message that is in the
// journal has exactly one reply, and every turn ends done. This is the kind of
// test DBOS runs against a database it keeps restarting.
func TestChaosDatabaseCutsWhileClientsWrite(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	t.Logf("chaos seed %d", seed)

	base := baseURL(t)
	sd := newSchema(t, base)
	admin := openDB(t, sd.Admin, 5) // direct, never cut: the observer

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	proxy := faultproxy.New(t, u.Host)
	viaProxy := schemaDB{pgtest.Schema{
		Name:   sd.Name,
		App:    through(t, sd.App, proxy.Addr()),
		Worker: through(t, sd.Worker, proxy.Addr()),
	}}
	st := viaProxy.newStore(t, WithNotify(viaProxy.App), WithLockTimeout(2*time.Second))
	srv := newServerCfg(t, st, mockagent.Agent{Delay: 15 * time.Millisecond}, func(c *server.Config) {
		c.Workers = 4
		c.TurnLease = time.Second
		// A cut can swallow the answer of a claim or the commit of a result, which costs
		// an attempt without the agent failing. Ending a turn as failed after too many
		// attempts is deliberate (and tested elsewhere); here the budget is generous so a
		// slow runner with many cuts cannot exhaust it.
		c.MaxTurnAttempts = 25
	})
	t.Cleanup(srv.Close)

	dial := func(ctx context.Context) (*client.Client, error) {
		a, b := transport.Pipe()
		go func() { _ = srv.Serve(context.Background(), b, alice) }()
		c := client.New(a)
		if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "chaos"}}); err != nil {
			_ = c.Close()
			return nil, err
		}
		return c, nil
	}
	policy := client.RetryPolicy{MaxAttempts: 15, BaseDelay: 20 * time.Millisecond, MaxDelay: 300 * time.Millisecond, AttemptTimeout: 5 * time.Second}

	setup := client.NewReliable(dial, policy)
	t.Cleanup(func() { _ = setup.Close() })
	createCmd, _ := json.Marshal(protocol.CreateConversationContent{Kind: "direct", Participants: []protocol.ParticipantRef{{AgentID: "mock"}}})
	created, err := setup.Command(tctx(t), protocol.Command{CommandID: "create-chaos", Type: protocol.CmdCreateConversation, Content: createCmd})
	if err != nil || created.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v %v", created, err)
	}
	conv := created.ConversationID
	keepEvidence(t, admin, conv, seed)

	// The monkey.
	stop := make(chan struct{})
	var monkey sync.WaitGroup
	var cuts atomic.Int32
	monkey.Go(func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Duration(250+rng.IntN(450)) * time.Millisecond):
				proxy.Cut(time.Duration(40+rng.IntN(200)) * time.Millisecond)
				cuts.Add(1)
			}
		}
	})

	const writers, each = 4, 40
	var mu sync.Mutex
	acknowledged := map[string]protocol.Receipt{} // command id -> receipt
	attempted := map[string]bool{}
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			wrng := rand.New(rand.NewPCG(seed, uint64(w)+1)) // rand.Rand is not safe for concurrent use
			r := client.NewReliable(dial, policy)
			defer func() { _ = r.Close() }()
			for i := range each {
				id := fmt.Sprintf("chaos-%d-%d", w, i)
				mu.Lock()
				attempted[id] = true
				mu.Unlock()
				rcp, err := r.SendText(context.Background(), conv, id, "x")
				if err == nil && rcp.Disposition == protocol.Accepted {
					mu.Lock()
					acknowledged[id] = rcp
					mu.Unlock()
				}
				time.Sleep(time.Duration(60+wrng.IntN(70)) * time.Millisecond) // spread the writes over several cuts
			}
		})
	}
	wg.Wait()
	close(stop)
	monkey.Wait()
	t.Logf("%d connection cuts, %d of %d commands acknowledged", cuts.Load(), len(acknowledged), writers*each)

	waitFor(t, "every fault to be recovered", 10*time.Second, func() bool { return !proxy.Active() })
	waitFor(t, "every turn to finish", 60*time.Second, func() bool { return undoneTurns(t, admin) == 0 })
	events := journal(t, admin, conv) // fails on a gap in the sequence

	byCommand := map[string][]protocol.Event{}
	replyTo := map[string]int{}
	for _, e := range events {
		if e.Type == protocol.TypeOutcome {
			t.Fatalf("an outcome event appeared (%s), but the agent never fails: an infrastructure error was turned into an agent failure", e.Content)
		}
		if e.Type != protocol.TypeMessage {
			continue
		}
		if e.Sender == alice.ID {
			// The command id is not part of the event; read it from the row.
			continue
		}
		for _, rel := range e.Relations {
			if rel.RelType == protocol.RelReply {
				replyTo[rel.EventID]++
			}
		}
	}
	rows, err := admin.Query(`SELECT command_id, event_id FROM robotelos_conversation_events WHERE conversation_id = $1 AND event_type = 'robotelos.message' AND origin <> ''`, conv)
	if err != nil {
		t.Fatal(err)
	}
	commandOf := map[string]string{}
	for rows.Next() {
		var cmd, ev string
		if err := rows.Scan(&cmd, &ev); err != nil {
			t.Fatal(err)
		}
		commandOf[ev] = cmd
		byCommand[cmd] = append(byCommand[cmd], protocol.Event{EventID: ev})
	}
	_ = rows.Close()

	for id, rcp := range acknowledged {
		if len(byCommand[id]) != 1 {
			t.Fatalf("command %s was acknowledged but is in the journal %d times", id, len(byCommand[id]))
		}
		if byCommand[id][0].EventID != rcp.Events[0] {
			t.Fatalf("command %s: the receipt names %s, the journal has %s", id, rcp.Events[0], byCommand[id][0].EventID)
		}
	}
	for id, evs := range byCommand {
		if !attempted[id] {
			t.Fatalf("an event of an unknown command %s", id)
		}
		if len(evs) > 1 {
			t.Fatalf("command %s was committed %d times", id, len(evs))
		}
	}
	for ev := range commandOf {
		if replyTo[ev] != 1 {
			t.Fatalf("message %s (command %s) has %d replies, want exactly 1", ev, commandOf[ev], replyTo[ev])
		}
	}
	if cuts.Load() < 3 {
		t.Fatalf("only %d cuts happened: the test did not exercise failures", cuts.Load())
	}
}

func TestCommitQueueOverflowWakesJournalReaderOnPostgres(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	writer := sd.newStore(t)
	reader := sd.newStore(t, WithNotify(sd.App), WithPollInterval(time.Hour))
	const id = "conv_overflow"
	storetest.Seed(t, writer, id)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	releaseInterest, err := reader.lis.Add(ctx, reader.commitChannel(id))
	if err != nil {
		t.Fatalf("listen for the overflow conversation: %v", err)
	}
	defer releaseInterest()

	release, err := reader.Watch(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	w := reader.waiterFor(id)
	before, err := reader.head(store.AsSystem(ctx), id)
	if err != nil {
		t.Fatal(err)
	}
	writer.lis = &Listener{} // enable queueing, with the flusher controlled by the test
	for i := range maxQueuedCommitHints {
		writer.queueCommit(fmt.Sprintf("conv_background_%d", i), 1)
	}
	if err := writer.Update(store.WithAccount(ctx, storetest.Account), id, func(tx store.Tx) error {
		_, err := tx.Append("o", "c", []protocol.Event{
			{EventID: "evt_overflow", ConversationID: id, Type: protocol.TypeMessage, Sender: "o", Content: json.RawMessage(`{}`)},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	batch := writer.takeCommitHints()
	if len(batch.reconcile) != 1 || batch.reconcile[0] != writer.commitShard(id) {
		t.Fatalf("overflow batch did not include the committed shard: %v", batch.reconcile)
	}
	if err := writer.sendCommitHints(ctx, batch); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.ch:
		if w.head != 0 {
			t.Fatalf("expected a recheck, got hinted sequence %d", w.head)
		}
	case <-ctx.Done():
		t.Fatal("reader did not receive the shard reconciliation")
	}
	if after, err := reader.head(store.AsSystem(ctx), id); err != nil || after != before+1 {
		t.Fatalf("reader head after reconciliation = %d, want %d (error: %v)", after, before+1, err)
	}
}

func TestCommitHintBatchEscapesPostgresArrayValues(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	writer := sd.newStore(t)
	reader := sd.newStore(t, WithNotify(sd.App), WithPollInterval(time.Hour))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, id := range []string{`conv_quote"`, `conv_back\slash`, "conv_peer"} {
		releaseInterest, err := reader.lis.Add(ctx, reader.commitChannel(id))
		if err != nil {
			t.Fatalf("listen for %q: %v", id, err)
		}
		defer releaseInterest()
	}

	batch := commitHintBatch{}
	waiters := map[string]*waiter{}
	for i, id := range []string{`conv_quote"`, `conv_back\slash`, "conv_peer"} {
		release, err := reader.Watch(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		waiters[id] = reader.waiterFor(id)
		batch.hints = append(batch.hints, commitHint{id: id, head: uint64(i + 10)})
	}
	if err := writer.sendCommitHints(ctx, batch); err != nil {
		t.Fatal(err)
	}
	for _, hint := range batch.hints {
		w := waiters[hint.id]
		select {
		case <-w.ch:
			if w.head != hint.head {
				t.Fatalf("head for %q = %d, want %d", hint.id, w.head, hint.head)
			}
		case <-ctx.Done():
			t.Fatalf("no wake-up for %q", hint.id)
		}
	}
}
