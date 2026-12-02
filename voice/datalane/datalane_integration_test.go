// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package datalane_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/livekit/protocol/auth"
	lksdk "github.com/livekit/server-sdk-go/v2"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/voice/bridge"
	"github.com/robotelos/robotelos/voice/datalane"
	"github.com/robotelos/robotelos/voice/lktest"
)

// These tests run the protocol over the data packets of a real LiveKit room: a customer whose
// only connection is the room, the voice gateway that bridges them to the Robotelos server, and a
// third participant who tries to get in the way. They need a container engine.
//
//	go test -tags=integration -count=1 ./datalane

func wsURL(httpURL string) string { return "ws" + httpURL[len("http"):] }

func token(room, identity string) string {
	yes := true
	tok, err := auth.NewAccessToken(lktest.Key, lktest.Secret).
		SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: room, CanPublishData: &yes, CanSubscribe: &yes}).SetIdentity(identity).ToJWT()
	if err != nil {
		panic(err)
	}
	return tok
}

// participant joins the room and returns its router, already attached.
func participant(t *testing.T, url, room, identity string) (*lksdk.Room, *datalane.Router) {
	t.Helper()
	r := datalane.NewRouter()
	rm, err := lksdk.ConnectToRoomWithToken(wsURL(url), token(room, identity), &lksdk.RoomCallback{
		ParticipantCallback:       lksdk.ParticipantCallback{OnDataPacket: r.OnDataPacket},
		OnParticipantDisconnected: r.OnParticipantDisconnected,
	}, lksdk.WithAutoSubscribe(false))
	if err != nil {
		t.Fatalf("%s could not join (ICE through the port mapping?): %v", identity, err)
	}
	r.Attach(datalane.Participant(rm.LocalParticipant))
	t.Cleanup(rm.Disconnect)
	return rm, r
}

func TestACustomerInARoomUsesTheProtocolOverDataPacketsAndSeesTheWidget(t *testing.T) {
	url := lktest.Start(t)
	room := "lane-room"
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")

	// The gateway: the customer's lane, bridged to a connection to the server as the person.
	_, gwRouter := participant(t, url, room, "gateway")
	gwLane := lane.New(gwRouter.Expect("customer"), lane.Options{KeepAlive: 200 * time.Millisecond, IdleTimeout: 5 * time.Second})
	up, serverSide := transport.Pipe()
	go func() { _ = env.Server().Serve(env.Context(), serverSide, person) }()
	bridged := make(chan error, 1)
	go func() { bridged <- bridge.Run(env.Context(), gwLane, up) }()

	// A third participant sends packets to the gateway on the lane's topic. The gateway expects only
	// the customer, so none of it may reach the customer's lane.
	mallory, _ := participant(t, url, room, "mallory")

	// The customer.
	cust, custRouter := participant(t, url, room, "customer")
	c := client.New(lane.New(custRouter.Expect("gateway"), lane.Options{KeepAlive: 200 * time.Millisecond, IdleTimeout: 5 * time.Second}))
	t.Cleanup(func() { _ = c.Close() })

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "room", Kind: "web"}}); err != nil {
		t.Fatalf("initialize over the room: %v", err)
	}
	for range 5 {
		_ = mallory.LocalParticipant.PublishDataPacket(lksdk.UserData([]byte("\x01\x00\x00\x00\x00\x03{\"type\":\"request\"}")),
			lksdk.WithDataPublishReliable(true), lksdk.WithDataPublishTopic(datalane.Topic), lksdk.WithDataPublishDestination([]string{"gateway"}))
	}
	r, err := c.CreateConversation(ctx, "make", "mock", "Room")
	if err != nil || r.Disposition != protocol.Accepted {
		t.Fatalf("create over the room: %+v, %v", r, err)
	}
	sub, err := c.Subscribe(ctx, r.ConversationID, nil)
	if err != nil {
		t.Fatal(err)
	}

	// A widget: the choice and its surface arrive through the room, and a tap answers it.
	if _, err := c.SendText(ctx, r.ConversationID, "ask", "pick tea,coffee,water"); err != nil {
		t.Fatal(err)
	}
	var obl string
	var surface bool
	for obl == "" || !surface {
		f, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for the widget: %v", err)
		}
		switch f.Event.Type {
		case protocol.TypeObligation:
			obl = *f.Event.StateKey
		case protocol.TypeSurface:
			surface = true
		}
	}
	if rc, err := c.SelectOption(ctx, sub, obl, "coffee"); err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("a tap over the room: %+v, %v", rc, err)
	}

	// A message far above one packet (a reliable packet is about 15 KiB) goes there and back whole.
	big := strings.Repeat("0123456789", 3000) // 30 KB
	if _, err := c.SendText(ctx, r.ConversationID, "big", big); err != nil {
		t.Fatal(err)
	}
	for {
		f, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for the echo of a large message: %v", err)
		}
		if f.Event.Type == protocol.TypeMessage && f.Event.Sender != person.ID && strings.Contains(string(f.Event.Content), big[:200]) {
			break
		}
	}

	// The customer leaves: the bridge ends, and the conversation (the work) is still there.
	_ = c.Close()
	cust.Disconnect()
	select {
	case <-bridged:
	case <-time.After(15 * time.Second):
		t.Fatal("the bridge did not end when the customer left the room")
	}
	again := env.Connect(person)
	if _, err := again.Open(ctx, r.ConversationID); err != nil {
		t.Errorf("the conversation is gone after the customer left: %v", err)
	}
	_ = fmt.Sprint()
}

// Two customers of one person are in the room, each with its own bridge to the server. One reports
// that it cannot render widgets (a voice-only app), the other that it can (a web page). The first is
// sent the text of the choice and none of the widget; the second gets the widget. This is what keeps
// the data lane free of data nobody will draw.
func TestAClientInTheRoomThatCannotRenderIsSentNoWidgetOverTheLane(t *testing.T) {
	url := lktest.Start(t)
	room := "caps-room"
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")

	_, gwRouter := participant(t, url, room, "gateway")
	connect := func(identity string, caps protocol.ClientCapabilities) *client.Client {
		gwLane := lane.New(gwRouter.Expect(identity), lane.Options{KeepAlive: 200 * time.Millisecond, IdleTimeout: 5 * time.Second})
		up, serverSide := transport.Pipe()
		go func() { _ = env.Server().Serve(env.Context(), serverSide, person) }()
		go func() { _ = bridge.Run(env.Context(), gwLane, up) }()
		_, r := participant(t, url, room, identity)
		c := client.New(lane.New(r.Expect("gateway"), lane.Options{KeepAlive: 200 * time.Millisecond, IdleTimeout: 5 * time.Second}))
		t.Cleanup(func() { _ = c.Close() })
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		res, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: identity, Kind: "web"}, Capabilities: caps.Raw()})
		if err != nil {
			t.Fatalf("initialize %s over the room: %v", identity, err)
		}
		t.Logf("%s: agreed %v, downgrades %v", identity, res.Agreed, res.Downgrades)
		return c
	}
	plain := connect("voice-app", protocol.ClientCapabilities{UI: &protocol.UICapabilities{}})
	rich := connect("web-page", protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{protocol.A2UI10}}})

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	r, err := rich.CreateConversation(ctx, "make", "mock", "Caps")
	if err != nil || r.Disposition != protocol.Accepted {
		t.Fatalf("create: %+v, %v", r, err)
	}
	plainSub, err := plain.Subscribe(ctx, r.ConversationID, nil)
	if err != nil {
		t.Fatal(err)
	}
	richSub, err := rich.Subscribe(ctx, r.ConversationID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rich.SendText(ctx, r.ConversationID, "ask", "pick tea,coffee,water"); err != nil {
		t.Fatal(err)
	}
	surfaceOf := func(sub *client.Subscription) protocol.SurfaceContent {
		for {
			f, err := sub.Next(ctx)
			if err != nil {
				t.Fatalf("waiting for the surface: %v", err)
			}
			if f.Event.Type == protocol.TypeSurface {
				var sc protocol.SurfaceContent
				if err := json.Unmarshal(f.Event.Content, &sc); err != nil {
					t.Fatal(err)
				}
				return sc
			}
		}
	}
	p, w := surfaceOf(plainSub), surfaceOf(richSub)
	if len(w.Messages) == 0 {
		t.Fatalf("the web page got no widget: %+v", w)
	}
	if len(p.Messages) != 0 || len(p.Fallback) == 0 || p.Format != protocol.SurfaceFormatText {
		t.Errorf("the voice-only app was sent %+v: want the text of the choice and no widget", p)
	}
}
