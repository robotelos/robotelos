//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/dataplane/compose"
	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// Horizontal scale: several gateways and several engines on one database, none knowing of the others. Whatever an observation does,
// it does once, whichever engine reads it and whichever gateway the person is connected to.

// gateway builds one more protocol server on the same database, as one more replica of the gateway would be: its own agent, its own
// connections and its own bus and presence; nothing is shared with the other gateways but the database.
func (w *world) gateway() *server.Server {
	w.t.Helper()
	return w.gatewayWith(nil)
}

// gatewayWith is gateway with a change to the configuration of its protocol server.
func (w *world) gatewayWith(change func(*server.Config)) *server.Server {
	w.t.Helper()
	agent, _, err := compose.Agent(compose.AgentConfig{
		Conversations: w.conv, DB: pgtest.OpenDB(w.t, w.sch.App, 4), AgentID: "concierge", Environment: "test", Models: w.modelSet(),
		Capabilities: []string{"restaurant.reserve"},
	})
	if err != nil {
		w.t.Fatal(err)
	}
	channel := "robotelos_eph_" + strings.ReplaceAll(w.sch.Name, "-", "_")
	bus := postgres.NewBus(pgtest.OpenDB(w.t, w.sch.App, 4), w.sch.App, postgres.WithBusChannel(channel))
	w.t.Cleanup(func() { _ = bus.Close() })
	cfg := server.Config{
		Store: w.conv, Workers: 2, TurnPoll: 20 * time.Millisecond, Presence: postgres.NewPresence(pgtest.OpenDB(w.t, w.sch.App, 6)), Bus: bus, PresenceLease: 4 * time.Second,
		Agents: []server.AgentSpec{{ID: "concierge", Version: "1", Display: "Concierge", Agent: agent}},
	}
	if change != nil {
		change(&cfg)
	}
	srv, err := server.New(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(srv.Close)
	return srv
}

// connect is a client of the given gateway.
func (w *world) connect(srv *server.Server, principal server.Principal) *robotelos.Client {
	w.t.Helper()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(w.ctx, b, principal) }()
	c, err := robotelos.FromConn(w.ctx, a, "scenario", robotelos.WithEphemeral(), robotelos.WithKind("text"))
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = c.Close() })
	return c
}

// perConversation gives each conversation a source of its own, made by mk, and notes which engine read for which conversation.
type perConversation struct {
	mk      func() *Source
	mu      sync.Mutex
	sources map[string]*Source
	owners  map[string]map[string]bool
}

func (p *perConversation) source(conv string) *Source {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sources == nil {
		p.sources, p.owners = map[string]*Source{}, map[string]map[string]bool{}
	}
	if p.sources[conv] == nil {
		p.sources[conv] = p.mk()
	}
	return p.sources[conv]
}

func (p *perConversation) note(conv, owner string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.owners[conv] == nil {
		p.owners[conv] = map[string]bool{}
	}
	p.owners[conv][owner] = true
}

// viaEngine is what one engine process calls: the shared sources, and a note of who read.
type viaEngine struct {
	owner string
	p     *perConversation
}

func (v viaEngine) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	s := v.p.source(c.ConversationID)
	v.p.note(c.ConversationID, v.owner)
	return s.Invoke(ctx, c)
}

func (viaEngine) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

// H1: three engines and two gateways, six people who each ask to be told when a price falls. Every goal is achieved once, every person
// is told once on the gateway they are connected to, no source is read more often than its cycles need, and the work is shared.
func TestH1_ManyEnginesAndGatewaysShareManyWatches(t *testing.T) {
	const people, enginesN = 6, 3
	src := &perConversation{mk: func() *Source { return &Source{Answers: prices(900, 850, 790)} }}
	w := watchWorld(t, priceWatch(inSeconds(120)), &Source{})
	w.interp.On("Tell me when the camera costs less than 800", InterpretWork)
	for i := 0; i < enginesN; i++ {
		owner := fmt.Sprintf("engine-%d", i+1)
		w.providers = map[string]engine.Provider{"restaurant.reserve": w.rest, "taxi.book": w.taxi, "shop.price.get": viaEngine{owner, src}}
		w.start(w.engine(owner, engine.Hooks{}))
	}
	gateways := []*server.Server{w.srv, w.gateway()}
	convs := make([]*robotelos.Conversation, people)
	for i := range convs {
		client := w.connect(gateways[i%len(gateways)], alice)
		c, err := client.Start(w.ctx, "concierge", fmt.Sprintf("Camera %d", i))
		if err != nil {
			t.Fatal(err)
		}
		convs[i] = c
		if err := c.Send(w.ctx, "Tell me when the camera costs less than 800"); err != nil {
			t.Fatal(err)
		}
	}
	w.eventually("every goal to be achieved", func() bool {
		return w.count(`SELECT count(*) FROM robotelos_goals WHERE status = 'ACHIEVED'`) == people
	})
	time.Sleep(time.Second) // a second, unwanted report would show now
	for i, c := range convs {
		// Each person's phone reconnects through the other gateway and reads what was stored.
		phone := w.connect(gateways[(i+1)%len(gateways)], alice)
		stored, err := phone.Open(w.ctx, c.ID())
		if err != nil {
			t.Fatal(err)
		}
		done := 0
		for _, text := range w.said(stored) {
			if strings.Contains(text, "Done:") {
				done++
			}
		}
		if done != 1 {
			t.Errorf("person %d was told %d times, want 1", i, done)
		}
	}
	if n := w.count(`SELECT count(*) FROM robotelos_engine_runs WHERE status = 'COMPLETED'`); n != people {
		t.Errorf("%d runs completed, want %d", n, people)
	}
	workers := map[string]bool{}
	src.mu.Lock()
	defer src.mu.Unlock()
	if len(src.sources) != people {
		t.Errorf("%d conversations were read, want %d", len(src.sources), people)
	}
	for conv, s := range src.sources {
		cycles := w.count(`SELECT count(*) FROM robotelos_engine_operations WHERE capability = 'shop.price.get' AND state = 'SUCCEEDED' AND run_id IN (SELECT run_id FROM robotelos_engine_runs WHERE conversation_id = $1)`, conv)
		if cycles != 3 || s.Reads() < cycles || s.Reads() > cycles+1 {
			t.Errorf("conversation %s: %d cycles and %d reads, want 3 cycles and at most one repeated read", conv, cycles, s.Reads())
		}
		for o := range src.owners[conv] {
			workers[o] = true
		}
	}
	var names []string
	for o := range workers {
		names = append(names, o)
	}
	sort.Strings(names)
	t.Logf("the reads were made by %v", names)
	if len(workers) < 2 {
		t.Errorf("only %v did the work: the watches are not shared among engines", names)
	}
}

// H2: the person starts the watch on one gateway and leaves; an engine they never met reads the source; the report reaches a client
// that is connected to another gateway, both live and by reading what was stored.
func TestH2_AnObservationReachesAPersonOnAnotherGateway(t *testing.T) {
	shop := &Source{Answers: prices(900, 850, 790)}
	w := watchWorld(t, priceWatch(inSeconds(60)), shop)
	w.start(w.engine("engine-1", engine.Hooks{}))
	w.start(w.engine("engine-2", engine.Hooks{}))
	other := w.gateway()
	conv, err := w.client.Start(w.ctx, "concierge", "Camera")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Send(w.ctx, "Tell me when the camera costs less than 800"); err != nil {
		t.Fatal(err)
	}
	w.eventually("the first read", func() bool { return shop.Reads() >= 1 })
	// The person's phone is on the other gateway and listens while the watch runs.
	phone := w.connect(other, alice)
	live, err := phone.Open(w.ctx, conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 8)
	go func() {
		for {
			m, err := live.Next(w.ctx)
			if err != nil {
				return
			}
			if !m.Mine {
				got <- m.Text
			}
		}
	}()
	deadline := time.After(30 * time.Second)
	for told := false; !told; {
		select {
		case text := <-got:
			told = strings.Contains(text, "Done:")
		case <-deadline:
			t.Fatal("the client on the other gateway was not told")
		}
	}
	// A client that comes later reads the same report from what was stored, once.
	late := w.said(w.attach(alice, conv.ID()))
	done := 0
	for _, text := range late {
		if strings.Contains(text, "Done:") {
			done++
		}
	}
	if done != 1 {
		t.Errorf("a late client read the report %d times, want 1", done)
	}
}
