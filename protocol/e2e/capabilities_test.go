// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server"
)

// initWith opens a connection that reports what it can render (capabilities.ui.surfaces).
func initWith(t *testing.T, c *client.Client, caps protocol.ClientCapabilities) protocol.InitializeResult {
	t.Helper()
	res, err := c.Initialize(ctx(t), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "caps", Kind: "web"}, Capabilities: caps.Raw()})
	if err != nil {
		t.Fatalf("initialize: %v", err)
	}
	return res
}

func surfaceOf(t *testing.T, e protocol.Event) protocol.SurfaceContent {
	t.Helper()
	var sc protocol.SurfaceContent
	if err := json.Unmarshal(e.Content, &sc); err != nil {
		t.Fatalf("surface content: %v", err)
	}
	return sc
}

// collect reads frames until the obligation's surface and the obligation have both come.
func collectChoice(t *testing.T, sub *client.Subscription) (surface, obligation protocol.Event, cursors []uint64) {
	t.Helper()
	var haveS, haveO bool
	for !haveS || !haveO {
		f, err := sub.Next(ctx(t))
		if err != nil {
			t.Fatalf("waiting for the choice: %v", err)
		}
		cursors = append(cursors, f.Cursor.Sequence)
		switch f.Event.Type {
		case protocol.TypeSurface:
			surface, haveS = f.Event, true
		case protocol.TypeObligation:
			obligation, haveO = f.Event, true
		}
	}
	return surface, obligation, cursors
}

// A client that cannot render a widget is sent its text and nothing else of it. The A2UI messages
// are the bulk of a surface; a client that reported it cannot use them never receives them, and the
// event is still there, so the sequence of the conversation is the same for everybody.
func TestAClientThatCannotRenderSurfacesIsSentTheFallbackOnly(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		writer := dial(t, alice)
		start(t, writer)
		conv := newConversation(t, writer, "mock")

		plain, rich := dial(t, alice), dial(t, alice)
		initWith(t, plain, protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{}}})
		initWith(t, rich, protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{protocol.A2UI10}}})
		plainSub, err := plain.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		richSub, err := rich.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.SendText(ctx(t), conv, "pick", "pick tea,coffee,water"); err != nil {
			t.Fatal(err)
		}

		ps, po, pc := collectChoice(t, plainSub)
		rs, ro, rc := collectChoice(t, richSub)

		p, r := surfaceOf(t, ps), surfaceOf(t, rs)
		if len(r.Messages) == 0 || r.Format != "a2ui/1.0" {
			t.Fatalf("the capable client got no widget: %+v", r)
		}
		if len(p.Messages) != 0 || p.Format != protocol.SurfaceFormatText || len(p.Fallback) == 0 || p.ObligationID != r.ObligationID || p.Revision != r.Revision {
			t.Errorf("the client that cannot render got %+v, want the fallback of the same surface without messages", p)
		}
		if len(ps.Content) >= len(rs.Content) {
			t.Errorf("no saving: %d bytes for the client that cannot render, %d for the one that can", len(ps.Content), len(rs.Content))
		}
		// Everything else is the same fact for everybody: the obligation event and the sequence.
		if string(po.Content) != string(ro.Content) {
			t.Errorf("the obligation differs between the two clients")
		}
		if len(pc) != len(rc) {
			t.Fatalf("the two clients saw %d and %d frames", len(pc), len(rc))
		}
		for i := range pc {
			if pc[i] != rc[i] {
				t.Errorf("frame %d has cursor %d for one client and %d for the other", i, pc[i], rc[i])
			}
		}

		// The same holds for a client that arrives later and reads the state, and for a read of the past.
		late := dial(t, alice)
		initWith(t, late, protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{}}})
		lateSub, err := late.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for k, e := range lateSub.View().State {
			if k.Type == protocol.TypeSurface {
				found = true
				if sc := surfaceOf(t, e); len(sc.Messages) != 0 || len(sc.Fallback) == 0 {
					t.Errorf("snapshot state for a client that cannot render: %+v", sc)
				}
			}
		}
		if !found {
			t.Error("the snapshot has no surface")
		}
		ra, err := late.ReadAfter(ctx(t), conv, protocol.Cursor{ProjectionID: pcFirst(t, plainSub), Epoch: protocol.DefaultEpoch, Sequence: 0}, 50)
		if err == nil {
			for _, f := range ra.Frames {
				if f.Event.Type == protocol.TypeSurface && len(surfaceOf(t, f.Event).Messages) != 0 {
					t.Error("read_after delivered the widget to a client that cannot render")
				}
			}
		}
	})
}

func pcFirst(t *testing.T, sub *client.Subscription) string {
	t.Helper()
	return sub.View().Cursor.ProjectionID
}

func TestWhatTheServerAgreedAndGaveUpIsReported(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		capable := initWith(t, dial(t, alice), protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{protocol.A2UI10}}})
		if capable.Agreed["surface_format"] != "a2ui/1.0" || len(capable.Downgrades) != 0 {
			t.Errorf("capable: agreed %v, downgrades %v", capable.Agreed, capable.Downgrades)
		}
		plain := initWith(t, dial(t, alice), protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{}}})
		if plain.Agreed["surface_format"] != "none" || len(plain.Downgrades) != 1 || plain.Downgrades[0] != protocol.DowngradeSurfacesAsText {
			t.Errorf("incapable: agreed %v, downgrades %v (no silent downgrade)", plain.Agreed, plain.Downgrades)
		}
		// A widget format or version the server does not produce is no support either.
		other := initWith(t, dial(t, alice), protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{{Format: "a2ui", Versions: []string{"2.0"}}, {Format: "html", Versions: []string{"1.0"}}}}})
		if other.Agreed["surface_format"] != "none" {
			t.Errorf("a client that renders other formats only: agreed %v", other.Agreed)
		}
		if !server.SurfaceFormatOffered("a2ui/1.0") {
			t.Error("the server does not offer the format it produces")
		}
		// A client that says nothing about widgets is as before: everything is sent.
		legacy, err := dial(t, alice).Initialize(ctx(t), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "old", Kind: "adapter"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, set := legacy.Agreed["surface_format"]; set || len(legacy.Downgrades) != 0 {
			t.Errorf("legacy: agreed %v, downgrades %v", legacy.Agreed, legacy.Downgrades)
		}
	})
}

// A server may follow the proposal to the letter: what a client does not report it cannot do.
func TestAStrictServerTreatsAClientThatSaysNothingAsUnableToRender(t *testing.T) {
	for _, b := range bindings {
		t.Run(b.name, func(t *testing.T) {
			srv, err := server.New(server.Config{
				MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, StrictCapabilities: true,
				Agents: nil,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(srv.Close)
			dial := b.setup(t, srv)
			silent := dial(t, alice)
			res, err := silent.Initialize(ctx(t), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "silent", Kind: "web"}})
			if err != nil {
				t.Fatal(err)
			}
			if res.Agreed["surface_format"] != "none" {
				t.Errorf("a client that reported nothing: agreed %v", res.Agreed)
			}
		})
	}
}

// A client changes what it can render while it is connected: a widget view that is mounted or
// closed. What it is sent follows, and a client that can render now is told to read the surfaces
// again, because the ones it holds were sent without their widgets.
func TestUpdatingCapabilitiesChangesWhatIsDeliveredAndAsksForAFreshSnapshot(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		writer := dial(t, alice)
		start(t, writer)
		conv := newConversation(t, writer, "mock")
		c := dial(t, alice)
		initWith(t, c, protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{}}})
		sub, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.SendText(ctx(t), conv, "pick", "pick tea,coffee"); err != nil {
			t.Fatal(err)
		}
		s, _, _ := collectChoice(t, sub)
		if len(surfaceOf(t, s).Messages) != 0 {
			t.Fatal("the widget reached a client that cannot render")
		}

		res, err := c.UpdateCapabilities(ctx(t), protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{protocol.A2UI10}}})
		if err != nil {
			t.Fatalf("update_capabilities: %v", err)
		}
		if res.Agreed["surface_format"] != "a2ui/1.0" || len(res.Downgrades) != 0 {
			t.Errorf("after the update: agreed %v, downgrades %v", res.Agreed, res.Downgrades)
		}
		if _, err := sub.Next(ctx(t)); !errors.Is(err, client.ErrResnapshot) {
			t.Fatalf("the client that can now render got %v, want a demand for a new snapshot", err)
		}
		sub2, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		var full bool
		for k, e := range sub2.View().State {
			if k.Type == protocol.TypeSurface && len(surfaceOf(t, e).Messages) > 0 {
				full = true
			}
		}
		if !full {
			t.Error("after the update and a new snapshot the widget is still missing")
		}

		// And back: the next revision of the surface is a fallback again.
		if _, err := c.UpdateCapabilities(ctx(t), protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{}}}); err != nil {
			t.Fatal(err)
		}
		cs := sub2.View()
		var oblID string
		for k := range cs.State {
			if k.Type == protocol.TypeObligation {
				oblID = k.Key
			}
		}
		if _, err := writer.SelectOption(ctx(t), mustSub(t, writer, conv), oblID, "tea"); err != nil {
			t.Fatal(err)
		}
		for {
			f, err := sub2.Next(ctx(t))
			if err != nil {
				t.Fatalf("waiting for the revised surface: %v", err)
			}
			if f.Event.Type == protocol.TypeSurface {
				if len(surfaceOf(t, f.Event).Messages) != 0 {
					t.Error("the revised surface carried its widget to a client that can no longer render")
				}
				return
			}
		}
	})
}

func mustSub(t *testing.T, c *client.Client, conv string) *client.Subscription {
	t.Helper()
	sub, err := c.Subscribe(ctx(t), conv, nil)
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

var _ = context.Background
