// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package conformance is the Conformance SDK: a suite that any Robotelos server
// deployment passes, whatever its transport or store. Run it against your own
// server, gateway or transport binding to prove that it behaves as the
// protocol says. The suite talks to the server only through the friendly client
// (protocol/client/robotelos), so it checks what an application sees.
//
// # The contract your server must meet
//
//   - Register the agent "mock" as mockagent.Agent{} (no delay, no failure).
//   - Accept the principals in Principals and let the suite connect as any of
//     them through Target.Connect.
//   - Isolate accounts: Principals[2] and Principals[3] are in other accounts
//     than Principals[0] and Principals[1]; Principals[4] shares their account.
//     A principal of another account never reaches a conversation, not even
//     after an invitation by its ID.
//
// # Using it
//
//	func TestConformance(t *testing.T) {
//		conformance.Run(t, func(t *testing.T) conformance.Target {
//			srv := startMyServer(t) // with the mock agent and the principals
//			return conformance.Target{Connect: func(t testing.TB, p server.Principal) *robotelos.Client {
//				return dialAs(t, srv, p)
//			}}
//		})
//	}
//
// Set Target.Faults to run the fault
// scenarios as well; see FaultScenarios.
//
// Each scenario gets a fresh target, so scenarios never depend on each other.
// To test a store alone, use protocol/server/storetest instead.
package conformance

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/server"
)

// Principals the suite connects as. The first two share an account.
var Principals = []server.Principal{
	{ID: "par_user1", Account: "acct_1", Display: "User One", Via: server.ViaDirect},
	{ID: "par_user2", Account: "acct_1", Display: "User Two", Via: server.ViaDirect},
	{ID: "par_user3", Account: "acct_2", Display: "User Three", Via: server.ViaDirect},
	{ID: "par_user4", Account: "acct_3", Display: "User Four", Via: server.ViaDirect},
	{ID: "par_user5", Account: "acct_1", Display: "User Five", Via: server.ViaDirect},
}

// Target is the server under test, seen from a client.
type Target struct {
	// Connect returns a connected, initialized client authenticated as p. It
	// registers its own cleanup with t.
	Connect func(t testing.TB, p server.Principal) *robotelos.Client
	// Faults is optional: the handle that breaks the storage under the server.
	// When set, the suite also runs FaultScenarios; when nil, those scenarios are
	// skipped. An in-memory server uses a faulttest.Store; a server on a real
	// database can use a proxy in front of it (faultkit/proxy).
	Faults Faults
}

// Faults breaks the storage under a server in the two ways the fault scenarios
// need. How it does so is the target's business: wrap the store, or cut the wire
// to the database.
type Faults interface {
	// LoseNextCommitAck arranges that the next command's commit is applied but
	// its acknowledgement is lost: the server sees an error and the data is
	// durable.
	LoseNextCommitAck()
	// RefuseNextCommands arranges that the next n command attempts fail before
	// they are applied. A target that cannot count them may refuse for a short
	// time instead.
	RefuseNextCommands(n int)
	// Fired is how many injected faults have hit so far.
	Fired() int
}

// Scenario is one named behavior.
type Scenario struct {
	Name string
	Run  func(t *testing.T, tg Target)
}

// Scenarios lists every scenario, so a caller can run a subset.
func Scenarios() []Scenario {
	return []Scenario{
		{"RoundTrip", roundTrip},
		{"CommandsAreIdempotent", idempotent},
		{"AccountsAreIsolated", isolation},
		{"ApprovalAnswersOnce", approval},
		{"GroupInviteJoinAndTalk", groupTalk},
		{"AgentsAnswerGroupMentionsOnly", groupMentions},
		{"GroupAuthorization", groupAuthorization},
		{"RemovedParticipantStopsReceiving", removedStops},
		{"AgentsLeaveWithTheirOwner", agentsLeave},
	}
}

// Run runs every scenario as a subtest with a fresh target.
func Run(t *testing.T, newTarget func(t *testing.T) Target) {
	t.Helper()
	for _, sc := range append(Scenarios(), FaultScenarios()...) {
		t.Run(sc.Name, func(t *testing.T) {
			sc.Run(t, newTarget(t))
		})
	}
}

func ctxFor(tb testing.TB) context.Context {
	tb.Helper()
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	tb.Cleanup(cancel)
	return c
}

func must(tb testing.TB, err error, what string) {
	tb.Helper()
	if err != nil {
		tb.Fatalf("%s: %v", what, err)
	}
}

// until consumes the conversation's incoming frames until cond holds.
func until(tb testing.TB, ctx context.Context, conv *robotelos.Conversation, what string, cond func() bool) {
	tb.Helper()
	for !cond() {
		if _, err := conv.Subscription().Next(ctx); err != nil {
			tb.Fatalf("waiting for %s: %v", what, err)
		}
	}
}

func participant(conv *robotelos.Conversation, id string) client.Participant {
	for _, p := range conv.Participants() {
		if p.ID == id {
			return p
		}
	}
	return client.Participant{}
}

func agentIDs(conv *robotelos.Conversation) []string {
	var out []string
	for _, p := range conv.Participants() {
		if p.Kind == "agent" {
			out = append(out, p.ID)
		}
	}
	return out
}

func roundTrip(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	c := tg.Connect(t, Principals[0])
	conv, err := c.Start(ctx, "mock", "round trip")
	must(t, err, "start")
	reply, err := conv.Ask(ctx, "hello")
	must(t, err, "ask")
	if reply.Mine || !strings.Contains(reply.Text, "hello") {
		t.Fatalf("the agent should answer with the text, got %+v", reply)
	}
}

func idempotent(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	c := tg.Connect(t, Principals[0])
	conv, err := c.Start(ctx, "mock", "idempotent")
	must(t, err, "start")
	low := c.Low()
	first, err := low.SendText(ctx, conv.ID(), "cmd_same", "once")
	must(t, err, "first send")
	again, err := low.SendText(ctx, conv.ID(), "cmd_same", "once")
	must(t, err, "retry")
	if first.Disposition != protocol.Accepted || again.Disposition != protocol.Accepted || again.ReceiptID != first.ReceiptID {
		t.Fatalf("a retry returns the original receipt: %+v / %+v", first, again)
	}
	other, err := low.SendText(ctx, conv.ID(), "cmd_same", "different text")
	must(t, err, "conflicting send")
	if other.Disposition != protocol.Conflict {
		t.Fatalf("the same command id with another payload is a conflict, got %q", other.Disposition)
	}
	// Exactly one copy of the message exists.
	until(t, ctx, conv, "the agent's reply", func() bool {
		n := 0
		for _, m := range client.Project(conv.ID(), c.Principal(), conv.Subscription().View()).Messages {
			if m.Text == "once" {
				n++
			}
		}
		return n >= 1 && strings.Contains(lastText(conv, c.Principal()), "You said: once")
	})
	n := 0
	for _, m := range client.Project(conv.ID(), c.Principal(), conv.Subscription().View()).Messages {
		if m.Text == "once" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the message was stored %d times, want 1", n)
	}
}

func lastText(conv *robotelos.Conversation, self string) string {
	ms := client.Project(conv.ID(), self, conv.Subscription().View()).Messages
	if len(ms) == 0 {
		return ""
	}
	return ms[len(ms)-1].Text
}

func isolation(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	conv, err := tg.Connect(t, Principals[0]).Start(ctx, "mock", "private")
	must(t, err, "start")
	for _, p := range []server.Principal{Principals[1], Principals[2]} {
		if _, err := tg.Connect(t, p).Open(ctx, conv.ID()); err == nil {
			t.Fatalf("%s is not in the conversation and must not open it", p.ID)
		}
	}
}

func approval(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	conv, err := tg.Connect(t, Principals[0]).Start(ctx, "mock", "approval")
	must(t, err, "start")
	must(t, conv.Send(ctx, "run ls -la"), "send")
	pending, err := conv.WaitApproval(ctx)
	must(t, err, "wait for the approval")
	must(t, conv.Approve(ctx, pending.ID), "approve")
	if err := conv.Approve(ctx, pending.ID); !robotelos.IsStale(err) {
		t.Fatalf("a second answer must be stale, got %v", err)
	}
}

// pair starts a group owned by Principals[0] and has Principals[1] join.
func pair(t *testing.T, tg Target, role string) (owner, member *robotelos.Conversation) {
	t.Helper()
	ctx := ctxFor(t)
	oc := tg.Connect(t, Principals[0])
	owner, err := oc.StartGroup(ctx, "group", "mock")
	must(t, err, "start group")
	must(t, owner.Invite(ctx, Principals[1].ID, role), "invite")
	member, err = tg.Connect(t, Principals[1]).Join(ctx, owner.ID())
	must(t, err, "join")
	return owner, member
}

func groupTalk(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	owner, member := pair(t, tg, "")
	must(t, member.Send(ctx, "hi owner"), "member sends")
	for {
		m, err := owner.Next(ctx)
		must(t, err, "owner receives")
		if m.Text == "hi owner" {
			if m.Mine || m.Sender != Principals[1].ID {
				t.Fatalf("the message should be from the member: %+v", m)
			}
			break
		}
	}
	until(t, ctx, owner, "both participants joined", func() bool {
		a := participant(owner, Principals[0].ID)
		b := participant(owner, Principals[1].ID)
		return a.Membership == "join" && b.Membership == "join"
	})
}

func groupMentions(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	owner, member := pair(t, tg, "")
	until(t, ctx, member, "the agent in the view", func() bool { return len(agentIDs(member)) == 1 })
	agent := agentIDs(member)[0]

	must(t, member.Send(ctx, "just people talking"), "unmentioned message")
	reply, err := member.Ask(ctx, "agent, are you there", robotelos.Mention(agent))
	must(t, err, "mentioned message")
	if !strings.Contains(reply.Text, "agent, are you there") {
		t.Fatalf("the agent should answer the mentioned message, got %q", reply.Text)
	}
	// The unmentioned message got no answer.
	countSaid := func() (n int) {
		for _, m := range client.Project(owner.ID(), Principals[0].ID, owner.Subscription().View()).Messages {
			if strings.HasPrefix(m.Text, "You said:") {
				n++
			}
		}
		return n
	}
	until(t, ctx, owner, "the agent reply", func() bool { return countSaid() >= 1 })
	if said := countSaid(); said != 1 {
		t.Fatalf("the agent answered %d times, want exactly 1 (only the mention)", said)
	}
}

func groupAuthorization(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	owner, member := pair(t, tg, "")

	// A plain member cannot invite, add agents, change roles or remove others.
	for what, err := range map[string]error{
		"invite":    member.Invite(ctx, Principals[2].ID, ""),
		"add agent": member.AddAgent(ctx, "mock"),
		"set role":  member.SetRole(ctx, Principals[0].ID, "observer"),
		"remove":    member.Remove(ctx, Principals[0].ID),
	} {
		if err == nil {
			t.Errorf("a member must not %s", what)
		}
	}

	// Someone who was not invited cannot join.
	if _, err := tg.Connect(t, Principals[2]).Join(ctx, owner.ID()); err == nil {
		t.Error("a stranger must not join")
	}
	// An invitation is for one person: it does not let the invitee choose a role.
	must(t, owner.Invite(ctx, Principals[4].ID, "observer"), "invite an observer")
	observer, err := tg.Connect(t, Principals[4]).Join(ctx, owner.ID())
	must(t, err, "the observer joins")
	if err := observer.Send(ctx, "may I speak"); err == nil {
		t.Error("an observer must not speak")
	}
	// A principal of another account cannot join, even when invited by its ID: the
	// conversation is not visible outside its home account (cross-account guests are not built).
	must(t, owner.Invite(ctx, Principals[3].ID, "member"), "invite an ID of another account")
	if _, err := tg.Connect(t, Principals[3]).Join(ctx, owner.ID()); err == nil {
		t.Error("a principal of another account must not join")
	}

	// The last owner cannot leave or be demoted; with a second owner they can.
	if err := owner.Leave(ctx); err == nil {
		t.Error("the last owner must not leave")
	}
	if err := owner.SetRole(ctx, Principals[0].ID, "member"); err == nil {
		t.Error("the last owner must not be demoted")
	}
	must(t, owner.SetRole(ctx, Principals[1].ID, "owner"), "promote the member")
	must(t, owner.Leave(ctx), "the first owner may now leave")
	// Anyone who left no longer sees the conversation.
	if _, err := tg.Connect(t, Principals[0]).Open(ctx, owner.ID()); err == nil {
		t.Error("someone who left must not open the conversation")
	}
	// A direct conversation does not change its participants.
	direct, err := tg.Connect(t, Principals[2]).Start(ctx, "mock", "direct")
	must(t, err, "start direct")
	if err := direct.Invite(ctx, Principals[3].ID, ""); err == nil {
		t.Error("a direct conversation must not take new participants")
	}
}

func removedStops(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	owner, member := pair(t, tg, "")
	got := make(chan error, 1)
	go func() {
		for {
			if _, err := member.Subscription().Next(ctx); err != nil {
				got <- err
				return
			}
		}
	}()
	must(t, owner.Remove(ctx, Principals[1].ID), "remove")
	select {
	case err := <-got:
		if !errors.Is(err, client.ErrResnapshot) {
			t.Fatalf("a removed participant's stream must end with a resnapshot request, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal("a removed participant kept receiving")
	}
	if err := member.Send(ctx, "still here?"); err == nil {
		t.Fatal("a removed participant must not send")
	}
}

func agentsLeave(t *testing.T, tg Target) {
	t.Helper()
	ctx := ctxFor(t)
	owner, member := pair(t, tg, "owner")
	must(t, member.AddAgent(ctx, "mock"), "the second owner adds an agent")
	until(t, ctx, owner, "two agents", func() bool { return len(joinedAgents(owner)) == 2 })
	must(t, member.Leave(ctx), "the second owner leaves")
	until(t, ctx, owner, "the added agent to leave", func() bool { return len(joinedAgents(owner)) == 1 })
}

func joinedAgents(conv *robotelos.Conversation) []string {
	var out []string
	for _, p := range conv.Participants() {
		if p.Kind == "agent" && p.Membership == "join" {
			out = append(out, p.ID)
		}
	}
	return out
}
