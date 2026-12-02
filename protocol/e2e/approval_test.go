// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

func isType(typ string) func(protocol.Event) bool {
	return func(e protocol.Event) bool { return e.Type == typ }
}

// startApproval sends "run <cmd>" and returns the open obligation's id.
func startApproval(t *testing.T, c *client.Client, sub *client.Subscription, conv, cmd string) string {
	t.Helper()
	if _, err := c.SendText(ctx(t), conv, protocol.NewID("cmd"), "run "+cmd); err != nil {
		t.Fatal(err)
	}
	obl := nextMessage(t, sub, isType(protocol.TypeObligation))
	return *obl.StateKey
}

func TestApprovalRunsTheActionAfterApprove(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		oblID := startApproval(t, c, sub, conv, "ls -la")

		// The surface is bound to the obligation and carries a plain-text fallback.
		srf := nextMessage(t, sub, isType(protocol.TypeSurface))
		var sc protocol.SurfaceContent
		if err := json.Unmarshal(srf.Content, &sc); err != nil {
			t.Fatal(err)
		}
		if sc.ObligationID != oblID || sc.Format != "a2ui/1.0" || len(sc.Messages) != 2 || len(sc.Fallback) == 0 {
			t.Fatalf("surface: %+v", sc)
		}
		if !strings.Contains(string(sc.Messages[1]), `"choice":"approve"`) || !strings.Contains(string(sc.Messages[1]), oblID) {
			t.Fatalf("surface has no approve action: %s", sc.Messages[1])
		}
		if strings.Contains(string(sc.Messages[1]), "sha256:") {
			t.Fatal("the digest must not travel in the surface")
		}

		oc, ok := sub.View().Obligation(oblID)
		if !ok || oc.Status != protocol.ObligationOpen || oc.Version != 1 || oc.Target == nil || oc.Target.EffectiveDigest == "" {
			t.Fatalf("obligation: %+v", oc)
		}

		rcp, err := c.AnswerObligation(ctx(t), sub, oblID, protocol.AnswerApprove)
		if err != nil || rcp.Disposition != protocol.Accepted {
			t.Fatalf("answer: %+v, %v", rcp, err)
		}
		out := nextMessage(t, sub, isType(protocol.TypeOutcome))
		var oco protocol.OutcomeContent
		_ = json.Unmarshal(out.Content, &oco)
		if oco.Status != "succeeded" || *oco.Parts[0].Text != "Done. Ran: ls -la" {
			t.Fatalf("outcome: %s", out.Content)
		}
		if len(out.Relations) != 1 || out.Relations[0].RelType != protocol.RelCause || out.Relations[0].EventID != rcp.Events[0] {
			t.Fatalf("the outcome must be caused by the answer: %+v", out.Relations)
		}
		got, _ := sub.View().Obligation(oblID)
		if got.Status != protocol.ObligationAnswered || got.Version != 2 || got.Answer.Kind != protocol.AnswerApprove {
			t.Fatalf("obligation after answer: %+v", got)
		}
	})
}

func TestApprovalRejectDoesNotRun(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, _ := c.Subscribe(ctx(t), conv, nil)
		oblID := startApproval(t, c, sub, conv, "rm -rf /")
		if rcp, err := c.AnswerObligation(ctx(t), sub, oblID, protocol.AnswerReject); err != nil || rcp.Disposition != protocol.Accepted {
			t.Fatalf("reject: %+v, %v", rcp, err)
		}
		msg := nextMessage(t, sub, func(e protocol.Event) bool {
			return isMessage(e) && e.Sender != alice.ID && strings.Contains(text(t, e), "did not run")
		})
		_ = msg
		for _, e := range sub.View().Timeline {
			if e.Type == protocol.TypeOutcome {
				t.Fatal("a rejected action must not produce a success outcome")
			}
		}
	})
}

func TestOnlyOneDeviceAnswersAndTamperedDigestIsStale(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		phone, laptop := dial(t, alice), dial(t, alice)
		start(t, phone)
		start(t, laptop)
		conv := newConversation(t, phone, "mock")
		subP, _ := phone.Subscribe(ctx(t), conv, nil)
		subL, _ := laptop.Subscribe(ctx(t), conv, nil)
		oblID := startApproval(t, phone, subP, conv, "make deploy")
		nextMessage(t, subL, isType(protocol.TypeObligation))

		// A command with the wrong digest is STALE and changes nothing.
		target, _ := json.Marshal(protocol.AnswerObligationTarget{ObligationID: oblID, ExpectedVersion: 1})
		bad, _ := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerApprove}, RequestDigest: "sha256:deadbeef"})
		r, err := laptop.Command(ctx(t), protocol.Command{CommandID: "tamper", Type: protocol.CmdAnswerObligation, ConversationID: conv, Target: target, Content: bad})
		if err != nil || r.Disposition != protocol.Stale {
			t.Fatalf("tampered digest: %+v, %v", r, err)
		}
		if oc, _ := subP.View().Obligation(oblID); oc.Status != protocol.ObligationOpen {
			t.Fatal("a stale answer must not change the obligation")
		}

		// The phone answers; the laptop's later answer is STALE and it sees the answered state.
		if r, err := phone.AnswerObligation(ctx(t), subP, oblID, protocol.AnswerApprove); err != nil || r.Disposition != protocol.Accepted {
			t.Fatalf("phone answer: %+v, %v", r, err)
		}
		nextMessage(t, subL, func(e protocol.Event) bool {
			return e.Type == protocol.TypeObligation && strings.Contains(string(e.Content), `"answered"`)
		})
		// The laptop's view is already answered, so go around the helper: answer version 1 again.
		okDigest, _ := subL.View().Obligation(oblID)
		good, _ := json.Marshal(protocol.AnswerObligationContent{Answer: protocol.Answer{Kind: protocol.AnswerReject}, RequestDigest: okDigest.Target.EffectiveDigest})
		r, err = laptop.Command(ctx(t), protocol.Command{CommandID: "late", Type: protocol.CmdAnswerObligation, ConversationID: conv, Target: target, Content: good})
		if err != nil || r.Disposition != protocol.Stale {
			t.Fatalf("second answer: %+v, %v", r, err)
		}
		// Exactly one run happened.
		nextMessage(t, subL, isType(protocol.TypeOutcome))
		time.Sleep(100 * time.Millisecond)
		n := 0
		for _, e := range subL.View().Timeline {
			if e.Type == protocol.TypeOutcome {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%d outcomes, want 1", n)
		}
	})
}

func TestExpiredApprovalCannotBeAnswered(t *testing.T) {
	srv, err := server.New(server.Config{
		Agents:        []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
		ObligationTTL: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, alice) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	start(t, c)
	conv := newConversation(t, c, "mock")
	sub, _ := c.Subscribe(ctx(t), conv, nil)
	oblID := startApproval(t, c, sub, conv, "date")
	time.Sleep(20 * time.Millisecond)
	r, err := c.AnswerObligation(ctx(t), sub, oblID, protocol.AnswerApprove)
	if err != nil || r.Disposition != protocol.Rejected || r.Error.Code != protocol.CodeExpired {
		t.Fatalf("expired answer: %+v, %v", r, err)
	}
}
