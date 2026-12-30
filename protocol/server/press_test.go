// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
)

// pressingAgent records the presses it is given and answers each with the action's id; a message it answers with "message".
type pressingAgent struct {
	mu      sync.Mutex
	presses []protocol.SurfacePressContent
	events  []string
	replies int
}

func (a *pressingAgent) Reply(context.Context, []protocol.Event) (protocol.AgentTurn, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.replies++
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("message")}}, nil
}

func (a *pressingAgent) Resume(context.Context, []protocol.Event, protocol.ApprovalRequest, bool) (protocol.AgentTurn, error) {
	return protocol.AgentTurn{}, nil
}

func (a *pressingAgent) Press(_ context.Context, _ []protocol.Event, ev protocol.Event) (protocol.AgentTurn, error) {
	var p protocol.SurfacePressContent
	if err := json.Unmarshal(ev.Content, &p); err != nil {
		return protocol.AgentTurn{}, fmt.Errorf("read the press: %w", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.presses = append(a.presses, p)
	a.events = append(a.events, ev.EventID+" by "+ev.Sender)
	return protocol.AgentTurn{Parts: []protocol.Part{protocol.TextPart("pressed " + p.ActionID)}}, nil
}

func (a *pressingAgent) seen() ([]protocol.SurfacePressContent, []string, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]protocol.SurfacePressContent(nil), a.presses...), append([]string(nil), a.events...), a.replies
}

type pressRig struct {
	*heardRig
	agent *pressingAgent
}

func newPressRig(t *testing.T, agent Agent) *pressRig {
	t.Helper()
	ms := memstore.New()
	srv, err := New(Config{Store: ms, Workers: 1, TurnPoll: 5 * time.Millisecond, CommandRate: -1, Agents: []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: agent}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	r := &heardRig{t: t, ms: ms, srv: srv}
	r.owner = r.dial(testPrincipal)
	rc, err := r.owner.CreateConversation(context.Background(), "create", "mock", "press")
	if err != nil || rc.ConversationID == "" {
		t.Fatalf("create: %+v %v", rc, err)
	}
	r.conv = rc.ConversationID
	r.agentPar = r.participantOfKind("agent")
	r.agentMsg = r.appendAgentMessage(r.conv, r.agentPar, "Two things run for you.")
	pa, _ := agent.(*pressingAgent)
	return &pressRig{heardRig: r, agent: pa}
}

// widget puts revision revision of the surface id into the conversation, made by sender, with the given actions.
func (r *pressRig) widget(id, sender string, revision int, actions ...string) {
	r.t.Helper()
	key := id
	raw, _ := json.Marshal(protocol.SurfaceContent{
		Format: protocol.SurfaceFormatA2UI, CatalogID: protocol.A2UIBasicCatalog, Revision: revision,
		Fallback: []protocol.Part{protocol.TextPart("1. a")}, AnchorEventID: r.agentMsg.EventID, Actions: actions,
	})
	e := protocol.Event{EventID: protocol.NewID("evt"), ConversationID: r.conv, Type: protocol.TypeSurface, Sender: sender, StateKey: &key, CreatedAt: "2026-01-01T00:00:00Z", Content: raw}
	if err := r.ms.Update(store.AsSystem(context.Background()), r.conv, func(tx store.Tx) error { _, err := tx.Append(sender, "x", []protocol.Event{e}); return err }); err != nil {
		r.t.Fatal(err)
	}
}

func (r *pressRig) press(c *client.Client, commandID, surface string, revision int, action string) protocol.Receipt {
	r.t.Helper()
	rc, err := c.SurfaceAction(context.Background(), r.conv, commandID, surface, revision, action)
	if err != nil {
		r.t.Fatalf("press %s: %v", commandID, err)
	}
	return rc
}

// messages are the texts of the conversation's messages.
func (r *pressRig) messages() []string {
	r.t.Helper()
	var out []string
	if err := r.ms.View(store.AsSystem(context.Background()), r.conv, func(rd store.Reader) error {
		for _, e := range rd.Messages(rd.Head()) {
			var mc protocol.MessageContent
			if json.Unmarshal(e.Content, &mc) == nil && len(mc.Parts) > 0 {
				if mc.Parts[0].Text != nil {
					out = append(out, *mc.Parts[0].Text)
				}
			}
		}
		return nil
	}); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// ADR 0054 decision 4: a press names the surface, the revision shown and an action id. The server records it, wakes the agent that made
// the surface with the press instead of a message, and the agent's answer is posted like any reply. A repeat of the command is the same
// press.
func TestAPressWakesTheAgentThatMadeTheSurface(t *testing.T) {
	r := newPressRig(t, &pressingAgent{})
	r.widget("srf_list:things.list", r.agentPar, 1, "pause-r0", "end-r0")

	rc := r.press(r.owner, "p1", "srf_list:things.list", 1, "pause-r0")
	wantAccepted(t, rc)
	ev := r.event(rc.Events[0]).Event
	var pc protocol.SurfacePressContent
	if err := json.Unmarshal(ev.Content, &pc); err != nil || ev.Type != protocol.TypeSurfacePress || ev.Sender != testPrincipal.ID || ev.Via != testPrincipal.Via || ev.StateKey == nil ||
		*ev.StateKey != "srf_list:things.list@1/pause-r0" ||
		pc != (protocol.SurfacePressContent{SurfaceID: "srf_list:things.list", Revision: 1, ActionID: "pause-r0", AnchorEventID: r.agentMsg.EventID}) {
		t.Fatalf("the press event: %+v %+v", ev, pc)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(strings.Join(r.messages(), "|"), "pressed pause-r0") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	presses, events, replies := r.agent.seen()
	if len(presses) != 1 || presses[0] != pc || events[0] != ev.EventID+" by "+testPrincipal.ID || replies != 0 {
		t.Fatalf("the agent was given %+v %v and %d messages, want the one press", presses, events, replies)
	}
	if !strings.Contains(strings.Join(r.messages(), "|"), "pressed pause-r0") {
		t.Fatalf("the agent's answer to the press was not posted: %v", r.messages())
	}
	head := r.head()
	if again := r.press(r.owner, "p1", "srf_list:things.list", 1, "pause-r0"); again.Disposition != protocol.Accepted || again.Events[0] != rc.Events[0] || r.head() != head {
		t.Fatalf("the same press again: %+v, head %d then %d", again, head, r.head())
	}
	if twice := r.press(r.owner, "p2", "srf_list:things.list", 1, "pause-r0"); twice.Disposition != protocol.Stale || r.head() != head {
		t.Fatalf("the button pressed a second time: %+v", twice)
	}
	wantAccepted(t, r.press(r.owner, "p3", "srf_list:things.list", 1, "end-r0"))
	if presses, _, _ := r.agent.seen(); len(presses) > 2 {
		t.Fatalf("the agent was woken %d times", len(presses))
	}
}

// A press that names anything but a current revision and a declared action of a surface an agent made is refused, and wakes nobody: an
// older revision is stale, so a button that was replaced does nothing.
func TestAPressOfAnOldOrUnknownButtonIsRefused(t *testing.T) {
	r := newPressRig(t, &pressingAgent{})
	r.widget("srf_list:things.list", r.agentPar, 1, "pause-r0")
	r.widget("srf_list:things.list", r.agentPar, 2, "resume-r0")
	r.widget("srf_mine", testPrincipal.ID, 1, "go")
	head := r.head()
	for name, c := range map[string]struct {
		surface  string
		revision int
		action   string
		want     string
	}{
		"an older revision":       {"srf_list:things.list", 1, "pause-r0", protocol.Stale},
		"a later revision":        {"srf_list:things.list", 3, "resume-r0", protocol.Stale},
		"an undeclared action":    {"srf_list:things.list", 2, "pause-r0", protocol.Rejected},
		"an unknown surface":      {"srf_list:other.list", 1, "pause-r0", protocol.Rejected},
		"an obligation's surface": {"srf_obl_1", 1, "approve", protocol.Rejected},
		"no revision":             {"srf_list:things.list", 0, "resume-r0", protocol.Rejected},
		"a bad action id":         {"srf_list:things.list", 2, "Resume R0", protocol.Rejected},
		"a member's surface":      {"srf_mine", 1, "go", protocol.Stale},
	} {
		if rc := r.press(r.owner, "p-"+strings.ReplaceAll(name, " ", "-"), c.surface, c.revision, c.action); rc.Disposition != c.want {
			t.Errorf("%s: %+v, want %s", name, rc, c.want)
		}
	}
	if r.head() != head {
		t.Error("a refused press wrote to the conversation")
	}
	r.widget("srf_obl_1", r.agentPar, 1, "approve")
	if rc := r.press(r.owner, "p-obl", "srf_obl_1", 1, "approve"); rc.Disposition != protocol.Rejected {
		t.Errorf("a press of an obligation's surface: %+v", rc)
	}
	r.addMember("par_bot", "agent", "member", "join")
	if rc := r.press(r.dial(Principal{ID: "par_bot", Account: "acct_t", Via: ViaDirect}), "p-bot", "srf_list:things.list", 2, "resume-r0"); rc.Disposition != protocol.Rejected {
		t.Errorf("an agent pressed: %+v", rc)
	}
	r.addMember("par_left", "member", "member", "leave")
	if rc := r.press(r.dial(Principal{ID: "par_left", Account: "acct_t", Via: ViaDirect}), "p-left", "srf_list:things.list", 2, "resume-r0"); rc.Disposition == protocol.Accepted {
		t.Errorf("a member who left pressed: %+v", rc)
	}
	time.Sleep(50 * time.Millisecond)
	if presses, _, _ := r.agent.seen(); len(presses) != 0 {
		t.Errorf("a refused press woke the agent: %+v", presses)
	}
}

// An agent that takes no presses has no buttons that do anything: a press of its surface is refused.
func TestAPressOfASurfaceOfAnAgentWithoutPressesIsRefused(t *testing.T) {
	r := newPressRig(t, answeringAgent{})
	r.widget("srf_list:things.list", r.agentPar, 1, "pause-r0")
	if rc := r.press(r.owner, "p1", "srf_list:things.list", 1, "pause-r0"); rc.Disposition == protocol.Accepted {
		t.Fatalf("pressed: %+v", rc)
	}
}

// The circuit breaker in front of an agent passes presses on to an agent that takes them, and says that one that does not takes none.
func TestTheBreakerPassesPressesOn(t *testing.T) {
	if !takesPresses(NewCircuitBreaker(&pressingAgent{}, BreakerConfig{})) || takesPresses(NewCircuitBreaker(answeringAgent{}, BreakerConfig{})) {
		t.Fatal("the breaker does not tell whether its agent takes presses")
	}
	r := newPressRig(t, NewCircuitBreaker(&pressingAgent{}, BreakerConfig{}))
	r.widget("srf_list:things.list", r.agentPar, 1, "pause-r0")
	wantAccepted(t, r.press(r.owner, "p1", "srf_list:things.list", 1, "pause-r0"))
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(strings.Join(r.messages(), "|"), "pressed pause-r0") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(strings.Join(r.messages(), "|"), "pressed pause-r0") {
		t.Fatalf("the press did not reach the agent behind the breaker: %v", r.messages())
	}
}
