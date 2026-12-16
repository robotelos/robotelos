//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/server/storetest"
	"github.com/robotelos/robotelos/protocol/transport"
)

// The suite memstore passes must pass on PostgreSQL too, with the application connected
// as a role that row level security applies to.
func TestPresenceConformance(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	shared := NewPresence(openDB(t, sd.App, 10))
	storetest.RunPresence(t, func() store.Presence { return shared })
}

func TestBusConformance(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	db := openDB(t, sd.App, 10)
	channel := "robotelos_ephemeral_" + strings.ReplaceAll(sd.Name, "-", "_")
	storetest.RunBus(t, func() store.EphemeralBus { return newTestBus(t, db, sd.App, channel) })
	storetest.RunInterest(t, func() store.InterestBus { return newTestBus(t, db, sd.App, channel) })
}

// The engine reads presence across accounts' policies but cannot write it, and one
// account never sees another account's listeners.
func TestPresenceRolesAndTenants(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	app := NewPresence(openDB(t, sd.App, 4))
	engine := NewPresence(openDB(t, sd.Engine, 4))
	ctx := tctx(t)

	if err := app.Touch(ctx, store.Listener{AccountID: "acct_1", ConversationID: "c1", ConnectionID: "k1", Ephemeral: true}, time.Minute); err != nil {
		t.Fatal(err)
	}
	ls, err := engine.Listeners(ctx, "acct_1", "c1")
	if err != nil || len(ls) != 1 {
		t.Fatalf("the engine cannot read presence: %+v, %v", ls, err)
	}
	if ls, _ := engine.Listeners(ctx, "acct_2", "c1"); len(ls) != 0 {
		t.Errorf("another account sees the listener: %+v", ls)
	}
	if err := engine.Touch(ctx, store.Listener{AccountID: "acct_1", ConversationID: "c1", ConnectionID: "k2"}, time.Minute); err == nil {
		t.Error("the engine role wrote presence")
	}
	// An application connected for another account cannot write a row for this one.
	if err := app.Leave(ctx, "acct_2", "c1", "k1"); err != nil {
		t.Fatal(err)
	}
	if ls, _ := app.Listeners(ctx, "acct_1", "c1"); len(ls) != 1 {
		t.Errorf("another account removed the listener: %+v", ls)
	}
	// The row itself says what it is, without content.
	var kind string
	if err := openDB(t, sd.Admin, 2).QueryRow(`SELECT count(*)::text FROM robotelos_presence`).Scan(&kind); err != nil || kind != "1" {
		t.Errorf("rows: %q, %v", kind, err)
	}
}

// Two protocol servers on one database, with presence and the notification bus, and a
// producer that is not a server: the frame is written once and every client gets it once.
func TestEphemeralFramesAcrossTwoServersOnPostgres(t *testing.T) {
	sd := newSchema(t, baseURL(t))
	channel := "robotelos_ephemeral_" + strings.ReplaceAll(sd.Name, "-", "_")
	mk := func() *server.Server {
		srv, err := server.New(server.Config{
			Store:         sd.newStore(t),
			Presence:      NewPresence(openDB(t, sd.App, 10)),
			Bus:           newTestBus(t, openDB(t, sd.App, 4), sd.App, channel), // closed when the test ends: the server does not own it
			PresenceLease: 4 * time.Second,
			Agents:        []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		return srv
	}
	a, b := mk(), mk()
	connectE := func(srv *server.Server) *client.Client {
		x, y := transport.Pipe()
		go func() { _ = srv.Serve(context.Background(), y, alice) }()
		c := client.New(x)
		t.Cleanup(func() { _ = c.Close() })
		if _, err := c.Initialize(tctx(t), protocol.InitializeRequest{
			Client: protocol.ClientInfo{Name: "it", Kind: "voice"}, Capabilities: protocol.EphemeralCapabilities(),
		}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	onA, onB := connectE(a), connectE(b)
	rcp, err := onA.CreateConversation(tctx(t), "create-mock", "mock", "test")
	if err != nil || rcp.ConversationID == "" {
		t.Fatalf("%+v, %v", rcp, err)
	}
	conv := rcp.ConversationID
	subA, err := onA.Subscribe(tctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	subB, err := onB.Subscribe(tctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}

	// The producer is the engine: its own role, its own pool, no protocol server.
	busDB := openDB(t, sd.Engine, 4)
	// The frame under test is published once, and the bus drops a batch it cannot send in two
	// seconds. So the connection is opened here and not by that frame.
	if err := busDB.PingContext(tctx(t)); err != nil {
		t.Fatalf("connect the producer's bus to the database: %v", err)
	}
	pub := server.EphemeralPublisher{
		Presence: NewPresence(openDB(t, sd.Engine, 4)),
		Bus:      newTestBus(t, busDB, "", channel),
		Origin:   "engine",
	}
	// A server records its listener only after its LISTEN is confirmed. So once both
	// listeners are in the presence, both servers can receive, and no test frame is needed
	// to find that out.
	deadline := time.Now().Add(30 * time.Second)
	for {
		ls, err := pub.Presence.Listeners(tctx(t), alice.Account, conv)
		if err != nil {
			t.Fatal(err)
		}
		if len(ls) == 2 && ls[0].Ephemeral && ls[1].Ephemeral && ls[0].ConnectionID != ls[1].ConnectionID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the engine never saw one ephemeral listener per server: %+v", ls)
		}
		time.Sleep(25 * time.Millisecond)
	}

	// Both clients are read from before the publish to the end, so no frame is missed.
	readCtx, stopReading := context.WithCancel(t.Context())
	defer stopReading()
	readers := []*frameReader{readFrames(readCtx, "server A", subA), readFrames(readCtx, "server B", subB)}
	bothHeard := func(keyPrefix string) bool {
		return readers[0].heard(keyPrefix) && readers[1].heard(keyPrefix)
	}

	published := map[string]protocol.EphemeralFrame{}
	publish := func(key, text string) error {
		data, err := json.Marshal(protocol.ProgressData{Text: text})
		if err != nil {
			return fmt.Errorf("encode the frame data: %w", err)
		}
		f := protocol.EphemeralFrame{ConversationID: conv, Kind: protocol.EphemeralProgress, Key: key, Data: data}
		published[key] = f
		return pub.Publish(tctx(t), f)
	}

	// The real frame is published once and never again: a lost frame must fail the test.
	const realKey = "run-1/plan"
	if err := publish(realKey, "Found a table."); err != nil {
		t.Fatalf("publish the real frame: %v", err)
	}
	for deadline = time.Now().Add(10 * time.Second); !bothHeard(realKey) && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	inTime := bothHeard(realKey)
	// A second copy may come late, so keep reading for a while.
	time.Sleep(time.Second)
	// The end frames show that both clients could still receive up to here. One of them may
	// be lost, so more follow, each with its own key, until both clients heard one.
	var endErr error
	deadline = time.Now().Add(10 * time.Second)
	for i := 1; endErr == nil && !bothHeard("end-") && time.Now().Before(deadline); i++ {
		endErr = publish(fmt.Sprintf("end-%d", i), "end")
		time.Sleep(50 * time.Millisecond)
	}

	// Stop the readers before looking at what they read, and before Unsubscribe, which
	// closes the channels they read from.
	stopReading()
	for _, r := range readers {
		<-r.done
	}
	if endErr != nil {
		t.Fatalf("publish an end frame: %v", endErr)
	}
	if !inTime {
		t.Errorf("the frame %s did not reach both clients within 10 s", realKey)
	}
	for _, r := range readers {
		if r.closedEarly {
			t.Errorf("%s's client: the channel of live frames closed before the test ended", r.name)
		}
		count := map[string]int{}
		heardEnd := false
		for _, f := range r.frames {
			count[f.Key]++
			heardEnd = heardEnd || strings.HasPrefix(f.Key, "end-")
			want, ok := published[f.Key]
			if !ok {
				t.Errorf("%s's client got a frame that was never published: %+v", r.name, f)
			} else if f.ConversationID != want.ConversationID || f.Kind != want.Kind || string(f.Data) != string(want.Data) {
				t.Errorf("%s's client got a changed frame: %+v, published: %+v", r.name, f, want)
			}
		}
		if count[realKey] == 0 {
			t.Errorf("%s's client never got the frame %s", r.name, realKey)
		}
		for key, n := range count {
			if n > 1 {
				t.Errorf("%s's client got the frame %s %d times, want once", r.name, key, n)
			}
		}
		if !heardEnd {
			t.Errorf("%s's client heard none of the end frames", r.name)
		}
	}

	// A client that leaves is no longer a listener, so the engine knows to write nothing.
	_ = onA.Unsubscribe(tctx(t), conv)
	_ = onB.Unsubscribe(tctx(t), conv)
	deadline = time.Now().Add(10 * time.Second)
	for {
		on, _ := pub.Listening(tctx(t), alice.Account, conv)
		if !on {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the listeners never left the presence")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// frameReader collects every live frame one client gets. Read frames and closedEarly only
// after done is closed.
type frameReader struct {
	name string
	done chan struct{}

	mu          sync.Mutex
	frames      []protocol.EphemeralFrame
	closedEarly bool
}

// readFrames reads the subscription's live frames in the background until ctx ends.
func readFrames(ctx context.Context, name string, sub *client.Subscription) *frameReader {
	r := &frameReader{name: name, done: make(chan struct{})}
	go func() {
		defer close(r.done)
		for {
			select {
			case <-ctx.Done():
				return
			case f, ok := <-sub.Ephemeral():
				r.mu.Lock()
				if ok {
					r.frames = append(r.frames, f)
				} else {
					r.closedEarly = true
				}
				r.mu.Unlock()
				if !ok {
					return
				}
			}
		}
	}()
	return r
}

// heard reports whether a frame whose key starts with keyPrefix has arrived.
func (r *frameReader) heard(keyPrefix string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.ContainsFunc(r.frames, func(f protocol.EphemeralFrame) bool {
		return strings.HasPrefix(f.Key, keyPrefix)
	})
}

// busFor is a bus on the application role that is closed when the test ends.
func busFor(t *testing.T, sd schemaDB, prefix string) *Bus {
	b := NewBus(openDB(t, sd.App, 4), sd.App, WithBusChannel(prefix))
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func newTestBus(t *testing.T, db *sql.DB, listenURL, prefix string) *Bus {
	b := NewBus(db, listenURL, WithBusChannel(prefix))
	t.Cleanup(func() { _ = b.Close() })
	return b
}
