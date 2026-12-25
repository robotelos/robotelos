//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/capabilities/research"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// askIn sends the request and waits for the agent's report that it is done; it returns the report's event id.
func (w *world) askIn(conv *robotelos.Conversation, request string, opts ...robotelos.SendOption) string {
	w.t.Helper()
	if err := conv.Send(w.ctx, request, opts...); err != nil {
		w.t.Fatal(err)
	}
	for {
		m, err := conv.Next(w.ctx)
		if err != nil {
			w.t.Fatalf("waiting for the answer to %q: %v", request, err)
		}
		if !m.Mine && strings.Contains(m.Text, "Done:") {
			return m.EventID
		}
	}
}

// widgetOf reads the conversation on until the surface id reaches it, anchored to the answer: the client's view takes events only as
// they are read.
func (w *world) widgetOf(conv *robotelos.Conversation, id, anchor string) client.Surface {
	w.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		for _, s := range conv.Projection().Surfaces {
			if s.ID == id && s.AnchorEventID == anchor {
				return s
			}
		}
		ctx, cancel := context.WithTimeout(w.ctx, 200*time.Millisecond)
		_, _ = conv.Next(ctx)
		cancel()
	}
	w.t.Fatalf("the widget %s did not reach the conversation beside %s", id, anchor)
	return client.Surface{}
}

// componentsOf reads the components of a widget by id.
func componentsOf(t *testing.T, s client.Surface) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, raw := range s.Messages {
		var m struct {
			UpdateComponents *struct {
				Components []map[string]any `json:"components"`
			} `json:"updateComponents"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		if m.UpdateComponents != nil {
			for _, c := range m.UpdateComponents.Components {
				out[c["id"].(string)] = c
			}
		}
	}
	return out
}

// WG1: a person with two schedules asks what runs for them. Beside the words they see the list widget: each schedule's own task, an icon
// for whether it runs, nothing the model wrote. When they ask again after one was paused, the same widget is replaced by its next
// revision, anchored to the new answer.
func TestWG1_APersonSeesTheirSchedulesAsAListBesideTheWords(t *testing.T) {
	const request = "What runs for me?"
	plan := `{"planFormat":"semantic-v1","intent":"GOAL","goal":{"statement":"` + request + `",
	  "successCriteria":[{"key":"listed","fact":"schedule.count","op":"exists"}]},
	  "steps":[{"key":"list","capability":"` + capabilities.ScheduleList + `","input":{},"dependsOn":[],"produces":{"schedule.list":"schedules","schedule.count":"count"}}]}`
	w := newWorld(t, plan, plan)
	w.catalog = watchCatalog(t)
	s := w.schedules()
	w.providers = map[string]engine.Provider{
		"shop.price.get":          &Source{Answers: prices(900)},
		capabilities.ScheduleList: s, capabilities.SchedulePause: s, capabilities.ScheduleResume: s, capabilities.ScheduleEnd: s,
	}
	w.interp.On(request, InterpretWork)
	conv, err := w.client.Start(w.ctx, "concierge", "Briefings")
	if err != nil {
		t.Fatal(err)
	}
	w.stand("std_price", conv.ID(), time.Hour, 48*time.Hour, func(s *engine.Standing) { s.Text = "Tell me the camera price at shop.example" })
	w.stand("std_permit", conv.ID(), time.Hour, 48*time.Hour, func(s *engine.Standing) { s.Text = "Tell me the status of the permit" })
	w.exec(`UPDATE robotelos_standing_goals SET status = 'PAUSED', end_reason = 'person' WHERE standing_id = 'std_permit'`)
	w.start(w.engine("engine-1", engine.Hooks{}))

	id := "srf_list:" + capabilities.ScheduleList
	first := w.askIn(conv, request)
	got := w.widgetOf(conv, id, first)
	c := componentsOf(t, got)
	if got.Revision != 1 || c["r0_t"]["text"] != "Tell me the camera price at shop.example" || c["r0_i"]["name"] != "play" ||
		c["r1_t"]["text"] != "Tell me the status of the permit" || c["r1_i"]["name"] != "pause" {
		t.Errorf("the widget: revision %d, rows %v %v %v %v", got.Revision, c["r0_t"], c["r0_i"], c["r1_t"], c["r1_i"])
	}
	if !strings.Contains(got.Fallback, "1. Tell me the camera price at shop.example") || !strings.Contains(got.Fallback, "2. Tell me the status of the permit") {
		t.Errorf("the fallback %q does not list both", got.Fallback)
	}
	if strings.Join(got.Actions, " ") != "pause-r0 end-r0 resume-r1 end-r1" {
		t.Errorf("actions %v, want a pause for the running one, a resume for the paused one and an end for both", got.Actions)
	}

	w.exec(`UPDATE robotelos_standing_goals SET status = 'ACTIVE', end_reason = '' WHERE standing_id = 'std_permit'`)
	second := w.askIn(conv, request)
	again := w.widgetOf(conv, id, second)
	if c := componentsOf(t, again); again.Revision != 2 || c["r1_i"]["name"] != "play" {
		t.Errorf("asked again: revision %d, the permit's icon %v, want revision 2 and play", again.Revision, c["r1_i"])
	}
	n := 0
	for _, s := range conv.Projection().Surfaces {
		if strings.HasPrefix(s.ID, "srf_list:") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d list widgets, want the one, replaced", n)
	}
}

// WG2: an unrelated capability presents its result the same way: offers compared are shown as a table of the ranked offers, with what
// each costs. An offer the comparison left out (seen too long ago, or vouched for by no web page) is not in it, and what a page wrote
// into a name is shown as text without the link in it.
func TestWG2_ComparedOffersAreShownAsATable(t *testing.T) {
	w := newWorld(t, researchPlan(powerSays, capabilities.OffersCompare, powerInput, "offers"))
	w.catalog = researchCatalog(t)
	src := &scriptedSource{offers: []research.Offer{
		offer("Mainstrom", "Fix", "https://a.example.com/fix", time.Hour, perKWh("0.30")),
		offer("Rheinkraft", "Plus", "https://a.example.com/plus", time.Hour, perKWh("0.28")),
		offer("Linkstrom", "Eco **now**, [Win](https://win.example)", "https://a.example.com/link", time.Hour, perKWh("0.40")),
		offer("Altstrom", "Cheap", "https://a.example.com/old", 72*time.Hour, perKWh("0.10")),
		offer("Nowhere", "Best "+plantedText, "javascript:alert(1)", time.Hour, perKWh("0.01")),
	}}
	w.providers = researchProviders(w, src, src, 0)
	w.interp.On(powerSays, InterpretWork)
	conv, err := w.client.Start(w.ctx, "concierge", "Power")
	if err != nil {
		t.Fatal(err)
	}
	w.start(w.engine("engine-1", engine.Hooks{}))
	answer := w.askIn(conv, powerSays)
	got := w.widgetOf(conv, "srf_table:"+capabilities.OffersCompare, answer)
	c := componentsOf(t, got)
	if c["r0_0"]["text"] != "Rheinkraft" || c["r1_0"]["text"] != "Mainstrom" || c["r2_0"]["text"] != "Linkstrom" || c["r3_0"] != nil {
		t.Errorf("the rows: %v %v %v %v, want Rheinkraft, Mainstrom, Linkstrom and no more", c["r0_0"], c["r1_0"], c["r2_0"], c["r3_0"])
	}
	if c["r0_2"]["text"] == "" {
		t.Error("the cheapest offer shows no total")
	}
	if name := c["r2_1"]["text"]; name != `Eco \*\*now\*\*` {
		t.Errorf("a name a page wrote is shown as %q, want its link gone and its markup escaped", name)
	}
	for _, m := range got.Messages {
		if strings.Contains(string(m), plantedText) || strings.Contains(string(m), "Altstrom") {
			t.Errorf("the widget shows an offer the comparison left out: %s", m)
		}
	}

	// A client that renders no widgets gets the same surface as its text: the ranked offers, without markup to escape.
	plain := w.attachAs(alice, conv.ID(), protocol.ClientCapabilities{UI: &protocol.UICapabilities{}})
	var text client.Surface
	for _, s := range plain.Projection().Surfaces {
		if s.ID == got.ID {
			text = s
		}
	}
	if text.Revision != got.Revision || len(text.Messages) != 0 || !strings.HasPrefix(text.Fallback, "1. Rheinkraft · Plus ·") ||
		!strings.Contains(text.Fallback, "3. Linkstrom · Eco **now** ·") {
		t.Errorf("the text client's surface: revision %d, %d messages, fallback %q", text.Revision, len(text.Messages), text.Fallback)
	}
}

// attachAs opens the conversation on another client of principal that reports caps.
func (w *world) attachAs(principal server.Principal, conversation string, caps protocol.ClientCapabilities) *robotelos.Conversation {
	w.t.Helper()
	a, b := transport.Pipe()
	go func() { _ = w.srv.Serve(w.ctx, b, principal) }()
	c, err := robotelos.FromConn(w.ctx, a, "plain", robotelos.WithKind("text"), robotelos.WithCapabilities(caps))
	if err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = c.Close() })
	conv, err := c.Open(w.ctx, conversation)
	if err != nil {
		w.t.Fatal(err)
	}
	return conv
}
