// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
)

func unlimited(c *server.Config) { c.CommandRate = -1 }

// behind returns a group conversation with no agent whose consumer has taken a frame that did
// not say it is caught up.
func behind(t *testing.T, env *protocoltest.Env, c *robotelos.Client, g *gate) *robotelos.Conversation {
	t.Helper()
	conv, err := c.StartGroup(env.Context(), "catch up")
	if err != nil {
		t.Fatal(err)
	}
	fallBehind(env.Context(), t, conv, g)
	return conv
}

func fallBehind(ctx context.Context, t *testing.T, conv *robotelos.Conversation, g *gate) {
	t.Helper()
	g.set(func(g *gate) { g.hold = true })
	send(ctx, t, conv, "first")
	next(t, conv, "first")
	if conv.Subscription().UpToDate() {
		t.Fatal("setup: the conversation must be behind")
	}
}

func send(ctx context.Context, t *testing.T, conv *robotelos.Conversation, texts ...string) {
	t.Helper()
	for _, text := range texts {
		if err := conv.Send(ctx, text); err != nil {
			t.Fatal(err)
		}
	}
}

// next takes the messages with these texts, in this order, and fails rather than hangs.
func next(t *testing.T, conv *robotelos.Conversation, texts ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, want := range texts {
		m, err := conv.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for %q: %v", want, err)
		}
		if m.Text != want {
			t.Fatalf("got %q, want %q", m.Text, want)
		}
	}
}

func catchUp(t *testing.T, conv *robotelos.Conversation, wait time.Duration) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return conv.CatchUp(ctx, wait)
}

func TestCatchUpKeepsEveryMessageForNextInOrder(t *testing.T) {
	env := protocoltest.Start(t, protocoltest.WithConfig(unlimited))
	c, g := gated(t, env, alice)
	conv := behind(t, env, c, g)
	g.set(func(g *gate) { g.mark = `"text":"end"` })
	send(env.Context(), t, conv, "a", "b", "end")
	before := conv.Subscription().Checkpoint().Sequence
	if err := catchUp(t, conv, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := conv.Subscription().Checkpoint().Sequence; got != before+3 || !conv.Subscription().UpToDate() {
		t.Fatalf("not caught up: sequence %d after %d", got, before)
	}
	next(t, conv, "a", "b", "end")
	send(env.Context(), t, conv, "after")
	next(t, conv, "after")
}

func TestCatchUpThatRunsOutOfTimeLosesNothingAndLeavesNextWorking(t *testing.T) {
	env := protocoltest.Start(t)
	c, g := gated(t, env, alice)
	conv := behind(t, env, c, g)
	send(env.Context(), t, conv, "a", "b")
	g.await(t, "b")
	for range 2 { // a second time too: the first must not have broken the subscription
		if err := catchUp(t, conv, 50*time.Millisecond); !errors.Is(err, robotelos.ErrNotCaughtUp) {
			t.Fatalf("want ErrNotCaughtUp, got %v", err)
		}
	}
	next(t, conv, "a", "b")
	send(env.Context(), t, conv, "c")
	next(t, conv, "c")
}

func TestCatchUpWithoutWaitTakesWhatIsQueued(t *testing.T) {
	env := protocoltest.Start(t)
	c, g := gated(t, env, alice)
	conv := behind(t, env, c, g)
	send(env.Context(), t, conv, "a", "b")
	g.await(t, "b")
	before := conv.Subscription().Checkpoint().Sequence
	if err := catchUp(t, conv, 0); !errors.Is(err, robotelos.ErrNotCaughtUp) {
		t.Fatalf("want ErrNotCaughtUp, got %v", err)
	}
	if got := conv.Subscription().Checkpoint().Sequence; got != before+2 {
		t.Fatalf("queued frames were not taken: %d after %d", got, before)
	}
	// The mark that says "caught up" may come without a frame.
	g.set(func(g *gate) { g.marker = `"text":"c"` })
	send(env.Context(), t, conv, "c")
	g.awaitRaw(t, "[mark]")
	if err := catchUp(t, conv, 0); err != nil {
		t.Fatalf("queued up to the mark: %v", err)
	}
	next(t, conv, "a", "b", "c")
}

func TestCatchUpTakesASuccessorFrameAndNextStillFollowsIt(t *testing.T) {
	const segment = time.Second
	env := protocoltest.Start(t, protocoltest.WithConfig(func(c *server.Config) { c.Store = memstore.New().WithSegmentCap(segment) }))
	c, g := gated(t, env, alice)
	b := env.Connect(bob)
	conv, err := c.StartGroup(env.Context(), "long")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Invite(env.Context(), bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	bconv, err := b.Join(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	fallBehind(env.Context(), t, conv, g)
	g.set(func(g *gate) { g.mark = `"successor":` })
	old := conv.ID()
	time.Sleep(segment + 100*time.Millisecond)
	send(env.Context(), t, bconv, "moves bob on") // ends the segment
	g.awaitRaw(t, `"successor":`)
	before := conv.Subscription().Checkpoint().Sequence
	if err := catchUp(t, conv, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if conv.Subscription().Checkpoint().Sequence == before || conv.ID() != old {
		t.Fatalf("CatchUp must take the successor frame and leave following to Next (id %s)", conv.ID())
	}
	sent := make(chan error, 1)
	go func() {
		for conv.ID() == old && env.Context().Err() == nil {
			time.Sleep(5 * time.Millisecond)
		}
		sent <- bconv.Send(env.Context(), "in the successor")
	}()
	next(t, conv, "in the successor")
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if conv.ID() == old || conv.ID() != bconv.ID() {
		t.Fatalf("not followed: %s", conv.ID())
	}
}

// The server demands a new snapshot while there is a backlog. The snapshot holds only the last
// page of the timeline, and recovering takes longer than the wait.
func TestCatchUpResnapshotsWithoutTheDeadlineAndKeepsTheBacklog(t *testing.T) {
	env := protocoltest.Start(t, protocoltest.WithConfig(unlimited))
	c, g := gated(t, env, alice, robotelos.WithCapabilities(protocol.ClientCapabilities{UI: &protocol.UICapabilities{}}))
	conv := behind(t, env, c, g)
	var texts []string
	for i := range protocol.DefaultLimits().PageSize + 10 {
		texts = append(texts, fmt.Sprintf("m%d", i))
	}
	send(env.Context(), t, conv, texts...)
	g.await(t, texts[len(texts)-1])
	// Now able to render widgets: the server demands a new snapshot.
	if _, err := c.Low().UpdateCapabilities(env.Context(), protocol.ClientCapabilities{UI: &protocol.UICapabilities{Surfaces: []protocol.SurfaceCapability{protocol.A2UI10}}}); err != nil {
		t.Fatal(err)
	}
	g.set(func(g *gate) { g.slow, g.hold = 300*time.Millisecond, false })
	old := conv.Subscription()
	if err := catchUp(t, conv, 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if conv.Subscription() == old {
		t.Fatal("CatchUp did not subscribe again")
	}
	next(t, conv, texts...)
	send(env.Context(), t, conv, "after")
	next(t, conv, "after")
}

func TestCatchUpReconnectsAndResumes(t *testing.T) {
	env := protocoltest.Start(t)
	c, g := gated(t, env, alice)
	robotelos.SetRedial(c, func(ctx context.Context) (*client.Client, error) {
		cl := client.New(pipeTo(env, alice))
		_, err := cl.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "again"}})
		return cl, err
	})
	conv := behind(t, env, c, g)
	send(env.Context(), t, conv, "a")
	g.await(t, "a")
	oconv, err := env.Connect(alice).Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	_ = g.Close() // the connection is lost
	send(env.Context(), t, oconv, "while away")
	if err := catchUp(t, conv, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	next(t, conv, "a", "while away")
}

func TestCatchUpReturnsEveryOtherError(t *testing.T) {
	check := func(t *testing.T, err error) {
		t.Helper()
		if err == nil || errors.Is(err, robotelos.ErrNotCaughtUp) {
			t.Fatalf("want an error of its own, got %v", err)
		}
	}
	setup := func(t *testing.T) (*protocoltest.Env, *robotelos.Conversation, *gate) {
		t.Helper()
		env := protocoltest.Start(t)
		c, g := gated(t, env, alice)
		return env, behind(t, env, c, g), g
	}
	t.Run("the caller gives up", func(t *testing.T) {
		_, conv, _ := setup(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := conv.CatchUp(ctx, time.Second)
		check(t, err)
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
	t.Run("the caller's deadline is the shorter one", func(t *testing.T) {
		_, conv, _ := setup(t)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		err := conv.CatchUp(ctx, time.Minute)
		check(t, err)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	})
	t.Run("a frame is missing", func(t *testing.T) {
		env, conv, g := setup(t)
		g.set(func(g *gate) { g.drop = `"text":"lost"` })
		send(env.Context(), t, conv, "lost", "later")
		g.await(t, "later")
		err := catchUp(t, conv, time.Second)
		check(t, err)
		if !errors.Is(err, protocol.ErrGap) {
			t.Fatal(err)
		}
	})
	t.Run("the connection is lost for good", func(t *testing.T) {
		_, conv, g := setup(t)
		_ = g.Close()
		check(t, catchUp(t, conv, time.Second))
	})
	t.Run("the conversation was closed", func(t *testing.T) {
		env, conv, _ := setup(t)
		if err := conv.Close(env.Context()); err != nil {
			t.Fatal(err)
		}
		err := catchUp(t, conv, time.Second)
		check(t, err)
		if !errors.Is(err, client.ErrClosed) {
			t.Fatal(err)
		}
	})
	t.Run("removed from the conversation", func(t *testing.T) {
		env := protocoltest.Start(t)
		c, g := gated(t, env, bob)
		conv, err := env.Connect(alice).StartGroup(env.Context(), "g")
		if err != nil {
			t.Fatal(err)
		}
		if err := conv.Invite(env.Context(), bob.ID, ""); err != nil {
			t.Fatal(err)
		}
		bconv, err := c.Join(env.Context(), conv.ID())
		if err != nil {
			t.Fatal(err)
		}
		fallBehind(env.Context(), t, bconv, g)
		if err := conv.Remove(env.Context(), bob.ID); err != nil {
			t.Fatal(err)
		}
		err = catchUp(t, bconv, 5*time.Second)
		check(t, err)
		if _, ok := errors.AsType[*protocol.Error](err); !ok {
			t.Fatalf("the server's refusal must be inspectable: %v", err)
		}
	})
}

func TestNextAndTheProjectionSayHowAMessageCameIn(t *testing.T) {
	env := protocoltest.Start(t)
	conv, err := env.Connect(alice).StartGroup(env.Context(), "modality")
	if err != nil {
		t.Fatal(err)
	}
	spoken, _ := gated(t, env, alice, robotelos.WithKind(protocol.ModalityVoice))
	vconv, err := spoken.Open(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	send(env.Context(), t, vconv, "spoken")
	send(env.Context(), t, conv, "typed")
	var got []string
	for range 2 {
		m, err := conv.Next(env.Context())
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, m.Text+":"+m.Modality)
	}
	want := []string{"spoken:voice", "typed:"}
	if !slices.Equal(got, want) {
		t.Fatalf("Next: %v, want %v", got, want)
	}
	got = nil
	for _, m := range conv.Projection().Messages {
		got = append(got, m.Text+":"+m.Modality)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Projection: %v, want %v", got, want)
	}
}

// question sends "pick tea,coffee", takes the agent's question and then catches up, as a voice
// gateway does: the obligation comes in a later frame of the same commit.
func question(ctx context.Context, t *testing.T, conv *robotelos.Conversation, opts ...robotelos.SendOption) client.Message {
	t.Helper()
	if err := conv.Send(ctx, "pick tea,coffee", opts...); err != nil {
		t.Fatal(err)
	}
	for {
		m, err := conv.Next(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !m.Mine {
			if err := conv.CatchUp(ctx, 5*time.Second); err != nil {
				t.Fatal(err)
			}
			return m
		}
	}
}

func TestOpenChoicesNamesTheMessageTheQuestionRepliesTo(t *testing.T) {
	env := protocoltest.Start(t)
	conv, err := env.Connect(alice).Start(env.Context(), "mock", "choice")
	if err != nil {
		t.Fatal(err)
	}
	if got := conv.OpenChoices(); len(got) != 0 {
		t.Fatalf("before any question: %+v", got)
	}
	q := question(env.Context(), t, conv)
	again, err := env.Connect(alice).Open(env.Context(), conv.ID()) // from a snapshot
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]*robotelos.Conversation{"live": conv, "snapshot": again} {
		got := v.OpenChoices()
		if len(got) != 1 || q.ReplyTo == "" || got[0].TriggerEventID != q.ReplyTo {
			t.Fatalf("%s: %+v, the question replies to %q", name, got, q.ReplyTo)
		}
		if left := time.Until(got[0].ExpiresAt); left < 10*time.Minute || left > 16*time.Minute {
			t.Fatalf("%s: expires in %s", name, left)
		}
	}
	if err := conv.Choose(env.Context(), conv.Choices()[0].ID, "tea"); err != nil {
		t.Fatal(err)
	}
	for len(conv.Choices()) != 0 {
		if _, err := conv.Subscription().Next(env.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if got := conv.OpenChoices(); len(got) != 0 {
		t.Fatalf("answered: %+v", got)
	}
}

func TestOpenChoicesLeavesOutExpiredChoicesAndApprovals(t *testing.T) {
	env := protocoltest.Start(t, protocoltest.WithConfig(func(c *server.Config) { c.ObligationTTL = time.Nanosecond }))
	conv, err := env.Connect(alice).Start(env.Context(), "mock", "expired")
	if err != nil {
		t.Fatal(err)
	}
	question(env.Context(), t, conv)
	if len(conv.Choices()) != 1 {
		t.Fatalf("setup: %+v", conv.Choices())
	}
	if got := conv.OpenChoices(); len(got) != 0 {
		t.Fatalf("expired: %+v", got)
	}

	live := protocoltest.Start(t)
	appr, err := live.Connect(alice).Start(live.Context(), "mock", "approval")
	if err != nil {
		t.Fatal(err)
	}
	send(live.Context(), t, appr, "run ls")
	if _, err := appr.WaitApproval(live.Context()); err != nil {
		t.Fatal(err)
	}
	if got := appr.OpenChoices(); len(got) != 0 {
		t.Fatalf("an approval is not a choice: %+v", got)
	}
}

func TestOpenChoicesLeavesOutAChoiceSomebodyElseMustAnswer(t *testing.T) {
	env := protocoltest.Start(t)
	conv, err := env.Connect(alice).StartGroup(env.Context(), "g", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Invite(env.Context(), bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	bconv, err := env.Connect(bob).Join(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	var agent string
	for _, p := range conv.Participants() {
		if p.Kind == "agent" {
			agent = p.ID
		}
	}
	question(env.Context(), t, conv, robotelos.Mention(agent))
	for len(bconv.Choices()) == 0 {
		if _, err := bconv.Subscription().Next(env.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(conv.OpenChoices()) != 1 {
		t.Fatalf("the owner of the agent: %+v", conv.OpenChoices())
	}
	if got := bconv.OpenChoices(); len(got) != 0 {
		t.Fatalf("bob is not a responder: %+v", got)
	}
}

// The consumer fell further behind than the subscription holds: catching up subscribes again from
// the last frame taken, and nothing is missing or repeated.
func TestCatchUpResumesAfterFallingTooFarBehind(t *testing.T) {
	env := protocoltest.Start(t, protocoltest.WithConfig(unlimited))
	c, g := gated(t, env, alice)
	conv := behind(t, env, c, g)
	var texts []string
	for i := range client.DefaultQueueLimit + 10 {
		texts = append(texts, fmt.Sprintf("m%d", i))
	}
	last := texts[len(texts)-1]
	g.set(func(g *gate) { g.mark = `"text":"` + last + `"` })
	send(env.Context(), t, conv, texts...)
	g.await(t, last)
	old := conv.Subscription()
	if err := catchUp(t, conv, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if conv.Subscription() == old {
		t.Fatal("setup: the queue did not overflow")
	}
	next(t, conv, texts...)
}

func TestNextAfterCloseDoesNotHandOutWhatCatchUpTook(t *testing.T) {
	env := protocoltest.Start(t)
	c, g := gated(t, env, alice)
	conv := behind(t, env, c, g)
	send(env.Context(), t, conv, "a")
	g.await(t, "a")
	if err := catchUp(t, conv, 0); !errors.Is(err, robotelos.ErrNotCaughtUp) {
		t.Fatal(err)
	}
	if err := conv.Close(env.Context()); err != nil {
		t.Fatal(err)
	}
	if m, err := conv.Next(env.Context()); !errors.Is(err, client.ErrClosed) {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestOpenChoicesNamesTheQuestionMessage(t *testing.T) {
	env := protocoltest.Start(t)
	conv, err := env.Connect(alice).Start(env.Context(), "mock", "choice")
	if err != nil {
		t.Fatal(err)
	}
	q := question(env.Context(), t, conv)
	got := conv.OpenChoices()
	if len(got) != 1 || q.EventID == "" || got[0].QuestionEventID != q.EventID {
		t.Fatalf("%+v, the question is %q", got, q.EventID)
	}
}
