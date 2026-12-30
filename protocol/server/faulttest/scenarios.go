// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package faulttest

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/record"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

var principal = server.Principal{ID: "par_faulttest", Account: "acct_faulttest", Display: "Fault test", Via: server.ViaDirect}

// Run runs every scenario on stores made by newStore. Each scenario gets a fresh
// store.
func Run(t *testing.T, newStore func() store.Store) {
	t.Helper()
	for _, sc := range []struct {
		name string
		run  func(*testing.T, func() store.Store)
	}{
		{"a command whose commit is applied but not acknowledged is applied once", ambiguousCommand},
		{"a turn result whose commit is applied but not acknowledged is answered once", ambiguousTurnResult},
		{"a store that refuses a command before it is applied leaves nothing behind", refusedCommand},
		{"random faults on the store never duplicate or lose an acknowledged command", randomFaults},
	} {
		t.Run(sc.name, func(t *testing.T) { sc.run(t, newStore) })
	}
}

type env struct {
	t      *testing.T
	fs     *Store
	srv    *server.Server
	reli   *client.Reliable
	policy client.RetryPolicy
	lease  time.Duration
}

func start(t *testing.T, newStore func() store.Store, agent server.Agent) *env {
	t.Helper()
	fs := New(newStore())
	cfg := server.Config{
		Store:     fs,
		Agents:    []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: agent}},
		TurnLease: 300 * time.Millisecond,
		TurnPoll:  10 * time.Millisecond,
	}
	srv, err := server.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	dial := func(ctx context.Context) (*client.Client, error) {
		a, b := transport.Pipe()
		go func() { _ = srv.Serve(context.Background(), b, principal) }()
		c := client.New(a)
		if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "faulttest"}}); err != nil {
			_ = c.Close()
			return nil, err
		}
		return c, nil
	}
	policy := client.RetryPolicy{MaxAttempts: 6, BaseDelay: time.Millisecond, MaxDelay: 20 * time.Millisecond, AttemptTimeout: 5 * time.Second}
	r := client.NewReliable(dial, policy)
	t.Cleanup(func() { _ = r.Close() })
	return &env{t: t, fs: fs, srv: srv, reli: r, policy: policy, lease: cfg.TurnLease}
}

func (e *env) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	e.t.Cleanup(cancel)
	return ctx
}

func (e *env) create() string {
	e.t.Helper()
	content, _ := json.Marshal(protocol.CreateConversationContent{Kind: "direct", Participants: []protocol.ParticipantRef{{AgentID: "mock"}}})
	rcp, err := e.reli.Command(e.ctx(), protocol.Command{CommandID: "create-1", Type: protocol.CmdCreateConversation, Content: content})
	if err != nil || rcp.Disposition != protocol.Accepted {
		e.t.Fatalf("create: %+v %v", rcp, err)
	}
	return rcp.ConversationID
}

// messages returns the senders of the conversation's messages, in order.
func (e *env) messages(conv string) (fromUser, fromAgent int) {
	e.t.Helper()
	err := e.fs.View(store.WithAccount(e.ctx(), principal.Account), conv, func(r store.Reader) error {
		for _, m := range r.Messages(r.Head()) {
			if m.Sender == principal.ID {
				fromUser++
			} else {
				fromAgent++
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return fromUser, fromAgent
}

func (e *env) eventually(what string, within time.Duration, ok func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	e.t.Fatalf("timed out waiting for %s", what)
}

// The server commits a command, the store reports an error although the commit
// is durable, and the client retries with the same command id.
func ambiguousCommand(t *testing.T, newStore func() store.Store) { //nolint:thelper // a scenario body: a failure should point at its assertion, not at Run
	e := start(t, newStore, mockagent.Agent{Delay: time.Hour})
	conv := e.create()

	e.fs.Arm(Fault{Op: "update", Mode: After})
	rcp, err := e.reli.SendText(e.ctx(), conv, "m1", "hello")
	if e.fs.Fired() != 1 {
		t.Fatalf("the fault fired %d times, want 1: the scenario did not exercise an ambiguous commit", e.fs.Fired())
	}
	if err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("the retry after a lost acknowledgement must end Accepted, got %+v, %v", rcp, err)
	}
	if user, _ := e.messages(conv); user != 1 {
		t.Fatalf("the command is in the journal %d times, want exactly 1", user)
	}
	CheckJournal(t, e.fs.Store, principal.Account, conv, 0)
}

// The agent's reply is committed together with the completion of its turn. The
// store reports an error although that commit is durable. The turn must not run
// again: one reply, and nothing left to claim.
func ambiguousTurnResult(t *testing.T, newStore func() store.Store) { //nolint:thelper // a scenario body: a failure should point at its assertion, not at Run
	e := start(t, newStore, mockagent.Agent{Delay: 200 * time.Millisecond})
	conv := e.create()
	if rcp, err := e.reli.SendText(e.ctx(), conv, "m1", "hello"); err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("send: %+v %v", rcp, err)
	}
	// The next update is the one that commits the reply (the agent is still thinking).
	e.fs.Arm(Fault{Op: "update", Mode: After})
	e.eventually("the reply to be committed", 15*time.Second, func() bool { _, a := e.messages(conv); return a >= 1 })
	if e.fs.Fired() != 1 {
		t.Fatalf("the fault fired %d times, want 1", e.fs.Fired())
	}
	// The reply and the turn's completion are one commit, so nothing can be
	// claimed any more. If the completion were lost, the lease would expire and
	// the turn would run again: watch for two lease periods, then try to claim.
	deadline := time.Now().Add(2 * e.lease)
	for time.Now().Before(deadline) {
		if _, agent := e.messages(conv); agent != 1 {
			t.Fatalf("%d replies, want exactly 1", agent)
		}
		time.Sleep(10 * time.Millisecond)
	}
	claimed, err := e.fs.Store.ClaimTurn(context.Background(), "probe", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed != nil {
		t.Fatalf("the turn is claimable again after its result was committed: %+v", claimed)
	}
	if _, agent := e.messages(conv); agent != 1 {
		t.Fatalf("%d replies, want exactly 1", agent)
	}
	CheckJournal(t, e.fs.Store, principal.Account, conv, 0)
}

// The store refuses the command before applying it. Nothing remains, and the
// same command id, retried, is applied once.
func refusedCommand(t *testing.T, newStore func() store.Store) { //nolint:thelper // a scenario body: a failure should point at its assertion, not at Run
	e := start(t, newStore, mockagent.Agent{Delay: time.Hour})
	conv := e.create()

	e.fs.Arm(Fault{Op: "update", Mode: Before, Times: 2})
	rcp, err := e.reli.SendText(e.ctx(), conv, "m1", "hello")
	if e.fs.Fired() != 2 {
		t.Fatalf("the fault fired %d times, want 2", e.fs.Fired())
	}
	if err != nil || rcp.Disposition != protocol.Accepted {
		t.Fatalf("the command must be accepted once the store works again, got %+v, %v", rcp, err)
	}
	if user, _ := e.messages(conv); user != 1 {
		t.Fatalf("the command is in the journal %d times, want exactly 1", user)
	}
}

// Writers send commands while the store fails at random: before the call, after
// it (applied but not acknowledged), or not at all. The seed is logged, so a
// failure can be replayed with FAULTKIT_SEED. Every acknowledged command is in
// the journal exactly once, the journal is contiguous, no outcome appears, and
// snapshots taken meanwhile keep every acknowledged command and never go back.
func randomFaults(t *testing.T, newStore func() store.Store) { //nolint:thelper // a scenario body: a failure should point at its assertion, not at Run
	seed := record.Seed(t)
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	e := start(t, newStore, mockagent.Agent{Delay: time.Hour})
	conv := e.create()

	const writers, each = 3, 20
	for range writers * each {
		switch rng.IntN(4) {
		case 0:
			e.fs.Arm(Fault{Op: "update", Mode: Before, Skip: rng.IntN(3)})
		case 1:
			e.fs.Arm(Fault{Op: "update", Mode: After, Skip: rng.IntN(3)})
		}
	}
	var mu sync.Mutex
	acked := map[string]bool{}

	// A reader takes snapshots while the writers work. Two things must hold for
	// every snapshot: it holds every command that was acknowledged before it was
	// taken (an acknowledgement is a promise), and the head never goes back.
	var violation atomic.Value
	stopReader, readerDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(readerDone)
		var lastHead uint64
		for {
			select {
			case <-stopReader:
				return
			default:
			}
			mu.Lock()
			before := make([]string, 0, len(acked))
			for id := range acked {
				before = append(before, id)
			}
			mu.Unlock()
			err := e.fs.View(store.WithAccount(context.Background(), principal.Account), conv, func(r store.Reader) error {
				head := r.Head()
				if head < lastHead {
					violation.CompareAndSwap(nil, fmt.Sprintf("the head went back from %d to %d", lastHead, head))
				}
				lastHead = head
				held := map[string]bool{}
				for _, ev := range r.Range(0, 1000) {
					held[ev.CommandID] = true
				}
				for _, id := range before {
					if !held[id] {
						violation.CompareAndSwap(nil, fmt.Sprintf("command %s was acknowledged before this snapshot (head %d) but is not in it", id, head))
					}
				}
				return nil
			})
			if err != nil {
				violation.CompareAndSwap(nil, fmt.Sprintf("snapshot: %v", err))
			}
			time.Sleep(time.Millisecond)
		}
	}()

	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range each {
				id := fmt.Sprintf("rnd-%d-%d", w, i)
				rcp, err := e.reli.SendText(context.Background(), conv, id, "x")
				if err == nil && rcp.Disposition == protocol.Accepted {
					mu.Lock()
					acked[id] = true
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	close(stopReader)
	<-readerDone
	if v := violation.Load(); v != nil {
		t.Fatalf("a snapshot broke the read guarantees: %v", v)
	}
	if e.fs.Fired() == 0 {
		t.Fatal("no fault fired: the scenario tested nothing")
	}
	events := CheckJournal(t, e.fs.Store, principal.Account, conv, 0)
	seen := map[string]int{}
	for _, ev := range events {
		if ev.CommandID != "" && ev.Event.Type == protocol.TypeMessage {
			seen[ev.CommandID]++
		}
	}
	for id := range acked {
		if seen[id] != 1 {
			t.Fatalf("command %s was acknowledged but is in the journal %d times", id, seen[id])
		}
	}
	t.Logf("%d faults fired, %d of %d commands acknowledged", e.fs.Fired(), len(acked), writers*each)
}
