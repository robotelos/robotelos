//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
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
	pub := server.EphemeralPublisher{
		Presence: NewPresence(openDB(t, sd.Engine, 4)),
		Bus:      newTestBus(t, openDB(t, sd.Engine, 4), "", channel),
		Origin:   "engine",
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		on, err := pub.Listening(tctx(t), alice.Account, conv)
		if err != nil {
			t.Fatal(err)
		}
		if on {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the engine never saw the listeners")
		}
		time.Sleep(25 * time.Millisecond)
	}

	text := func(f protocol.EphemeralFrame) string { p, _ := f.Progress(); return p.Text }
	data := func(s string) []byte { b, _ := json.Marshal(protocol.ProgressData{Text: s}); return b }
	// The LISTEN connections may still be coming up: probe until both clients hear something.
	heard := func(sub *client.Subscription, key string) (protocol.EphemeralFrame, bool) {
		select {
		case f, ok := <-sub.Ephemeral():
			return f, ok && f.Key == key
		case <-time.After(100 * time.Millisecond):
			return protocol.EphemeralFrame{}, false
		}
	}
	for i := 0; ; i++ {
		_ = pub.Publish(tctx(t), protocol.EphemeralFrame{ConversationID: conv, Kind: protocol.EphemeralProgress, Key: "probe", Data: data("probe")})
		_, okA := heard(subA, "probe")
		_, okB := heard(subB, "probe")
		if okA && okB {
			break
		}
		if i > 100 {
			t.Fatal("the notification bus never reached both servers")
		}
	}
	for len(subA.Ephemeral()) > 0 {
		<-subA.Ephemeral()
	}
	for len(subB.Ephemeral()) > 0 {
		<-subB.Ephemeral()
	}

	if err := pub.Publish(tctx(t), protocol.EphemeralFrame{ConversationID: conv, Kind: protocol.EphemeralProgress, Key: "run-1/plan", Data: data("Found a table.")}); err != nil {
		t.Fatal(err)
	}
	for name, sub := range map[string]*client.Subscription{"server A": subA, "server B": subB} {
		f, ok := heard(sub, "run-1/plan")
		if !ok || text(f) != "Found a table." {
			t.Fatalf("%s's client got %+v", name, f)
		}
		if extra, ok := heard(sub, "run-1/plan"); ok {
			t.Errorf("%s's client got the frame twice: %+v", name, extra)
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
