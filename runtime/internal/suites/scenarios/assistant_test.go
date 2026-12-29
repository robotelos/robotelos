//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package scenarios

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
)

// One assistant per person (ADR 0063, robotelos/robotelos#593): with a personal agent, every device of a person reaches the one
// conversation with it, also through another replica of the gateway, and what the assistant did from one device is there on the
// other. Another person, and the same person in another environment, each have an assistant of their own.

// personalGateway is a replica of the gateway in env whose concierge is personal.
func (w *world) personalGateway(env string) *server.Server {
	w.t.Helper()
	return w.gatewayWith(func(c *server.Config) {
		c.Environment = env
		for i := range c.Agents {
			c.Agents[i].Personal = true
		}
	})
}

// until reads conv until a message of the agent's contains text, and returns everything read, the person's own messages too.
func (w *world) until(conv *robotelos.Conversation, text string) []string {
	w.t.Helper()
	var read []string
	for {
		m, err := conv.Next(w.ctx)
		if err != nil {
			w.t.Fatalf("waiting for %q after %q: %v", text, read, err)
		}
		read = append(read, m.Text)
		if !m.Mine && strings.Contains(m.Text, text) {
			return read
		}
	}
}

// AS1: Alice asks on her phone, through one replica; her laptop, through another, starts a conversation with the assistant and is in
// the same one: her request and the result are there.
func TestAS1_EveryDeviceOfAPersonIsInTheOneConversationWithTheAssistant(t *testing.T) {
	w := plannerWorld(t, ReserveAnswer)
	w.start(w.engine("engine-1", engine.Hooks{}))
	phone := w.connect(w.personalGateway("prod"), alice)
	laptop := w.connect(w.personalGateway("prod"), alice)

	onPhone, err := phone.Start(w.ctx, "concierge", "Dinner")
	if err != nil {
		t.Fatal(err)
	}
	if err := onPhone.Send(w.ctx, "Book a table for two at 19:00"); err != nil {
		t.Fatal(err)
	}
	w.requireAchieved(w.until(onPhone, "Done:")[1:])

	onLaptop, err := laptop.Start(w.ctx, "concierge", "Something else")
	if err != nil {
		t.Fatal(err)
	}
	if onLaptop.ID() != onPhone.ID() {
		t.Fatalf("the laptop is in %s, the phone in %s", onLaptop.ID(), onPhone.ID())
	}
	// The phone has read everything, so nothing is unread on the laptop: its history holds the request and the result.
	var history []string
	for _, m := range onLaptop.Projection().Messages {
		history = append(history, m.Text)
	}
	if len(history) < 3 || history[0] != "Book a table for two at 19:00" || !strings.HasPrefix(history[len(history)-1], "Done:") {
		t.Errorf("the laptop's history is %q; want the request from the phone and the result", history)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_conversations`); n != 1 {
		t.Errorf("%d conversations exist, want the one", n)
	}
	if n := w.count(`SELECT count(*) FROM robotelos_assistant_instances WHERE principal = $1 AND environment = 'prod' AND agent_id = 'concierge'`, alice.ID); n != 1 {
		t.Errorf("%d assistant instances of Alice, want 1", n)
	}
}

// AS2: Bob of the same account and Alice's assistant in staging are other assistants: each has a conversation of its own, and Bob
// cannot open Alice's. A concierge that is not personal still starts a new conversation each time.
func TestAS2_AnotherPersonAndAnotherEnvironmentHaveTheirOwnAssistant(t *testing.T) {
	w := newWorld(t)
	prod := w.personalGateway("prod")
	start := func(c *robotelos.Client) string {
		t.Helper()
		conv, err := c.Start(w.ctx, "concierge", "x")
		if err != nil {
			t.Fatal(err)
		}
		return conv.ID()
	}
	alicesProd := start(w.connect(prod, alice))
	bobs := start(w.connect(prod, bob))
	alicesStaging := start(w.connect(w.personalGateway("stg"), alice))
	if alicesProd == bobs || alicesProd == alicesStaging || bobs == alicesStaging {
		t.Fatalf("assistants share a conversation: Alice %s, Bob %s, Alice in staging %s", alicesProd, bobs, alicesStaging)
	}
	if _, err := w.connect(prod, bob).Open(w.ctx, alicesProd); err == nil {
		t.Error("Bob opened Alice's conversation with her assistant")
	}
	if n := w.count(`SELECT count(*) FROM robotelos_assistant_instances`); n != 3 {
		t.Errorf("%d assistant instances, want 3", n)
	}
	ordinary := w.connect(w.gateway(), alice)
	if first, second := start(ordinary), start(ordinary); first == second || first == alicesProd {
		t.Errorf("a concierge that is not personal gave %s and %s (the assistant's is %s)", first, second, alicesProd)
	}
}
