// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package robotelos_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
)

// restarter sits between a client and the real server and ends the client's stream as a server
// does that demands a new snapshot: what was written until then is only in the new snapshot.
type restarter struct {
	transport.Conn

	mu          sync.Mutex
	lose        string // frames do not arrive until one contains this; a resnapshot arrives in its place
	onRead      func(n int, res *protocol.ReadAfterResult) *protocol.Error
	onSubscribe func(n int, res *protocol.SubscribeResult) (resnapshot bool)
	requests    map[string]protocol.Request // by id
	noFrames    bool                        // receipts do not say where the events of the command are
	reads       int
	subscribes  int
	queued      []byte
}

func (r *restarter) loseUntil(text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lose = text
}

func (r *restarter) readCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads
}

func (r *restarter) Send(ctx context.Context, msg []byte) error {
	var req protocol.Request
	if json.Unmarshal(msg, &req) == nil {
		r.mu.Lock()
		r.requests[req.ID] = req
		r.mu.Unlock()
	}
	return r.Conn.Send(ctx, msg)
}

func resnapshotPush(conversationID string) []byte {
	body, _ := json.Marshal(protocol.ResnapshotRequired{ConversationID: conversationID, Reason: "test"})
	out, _ := json.Marshal(protocol.Push{Push: protocol.PushResnapshot, Body: body})
	return out
}

func (r *restarter) Recv(ctx context.Context) ([]byte, error) {
	for {
		r.mu.Lock()
		q := r.queued
		r.queued = nil
		r.mu.Unlock()
		if q != nil {
			return q, nil
		}
		raw, err := r.Conn.Recv(ctx)
		if err != nil {
			return nil, err
		}
		if out := r.pass(raw); out != nil {
			return out, nil
		}
	}
}

// pass returns what the client gets in place of raw, nil for nothing.
func (r *restarter) pass(raw []byte) []byte {
	var env protocol.Envelope
	if json.Unmarshal(raw, &env) != nil {
		return raw
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	respond := func(res any, refused *protocol.Error) []byte {
		out := protocol.Response{ID: env.ID, OK: refused == nil, Error: refused}
		if refused == nil {
			out.Result, _ = json.Marshal(res)
		}
		raw, _ := json.Marshal(out)
		return raw
	}
	switch {
	case env.Push == protocol.PushFrames && r.lose != "":
		if !strings.Contains(string(env.Body), r.lose) {
			return nil
		}
		r.lose = ""
		var fp protocol.FramesPush
		_ = json.Unmarshal(env.Body, &fp)
		return resnapshotPush(fp.ConversationID)
	case env.Kind() == "response" && env.Error == nil && r.requests[env.ID].Op == protocol.OpCommand && r.noFrames:
		var rcp protocol.Receipt
		_ = json.Unmarshal(env.Result, &rcp)
		rcp.Frames = nil
		return respond(rcp, nil)
	case env.Kind() == "response" && env.Error == nil && r.requests[env.ID].Op == protocol.OpReadAfter:
		r.reads++
		if r.onRead != nil {
			var res protocol.ReadAfterResult
			_ = json.Unmarshal(env.Result, &res)
			return respond(res, r.onRead(r.reads, &res))
		}
	case env.Kind() == "response" && env.Error == nil && r.requests[env.ID].Op == protocol.OpSubscribe:
		r.subscribes++
		if r.onSubscribe != nil {
			var res protocol.SubscribeResult
			_ = json.Unmarshal(env.Result, &res)
			if r.onSubscribe(r.subscribes, &res) {
				var in protocol.SubscribeRequest
				_ = json.Unmarshal(r.requests[env.ID].Body, &in)
				r.queued = resnapshotPush(in.ConversationID)
			}
			return respond(res, nil)
		}
	}
	return raw
}

// restartable connects a client as p whose stream the test can end.
func restartable(t *testing.T, env *protocoltest.Env, p server.Principal) (*robotelos.Client, *gate, *restarter) {
	t.Helper()
	g := pipeTo(env, p)
	r := &restarter{Conn: g, requests: map[string]protocol.Request{}}
	c, err := robotelos.FromConn(env.Context(), r, "restartable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, g, r
}

// shared is a group with no agent that Alice follows through a restartable connection and Bob
// writes to.
type shared struct {
	env  *protocoltest.Env
	conv *robotelos.Conversation // Alice's
	bob  *robotelos.Conversation
	gate *gate
	r    *restarter
}

func share(t *testing.T) *shared {
	t.Helper()
	return shareFor(t, 0)
}

// lateReceipts delays every response by a millisecond. The server fans a message out before the
// sender has its receipt, so a test that does not wait for a sender can end under it.
type lateReceipts struct{ transport.Conn }

func (l lateReceipts) Recv(ctx context.Context) ([]byte, error) {
	raw, err := l.Conn.Recv(ctx)
	var env protocol.Envelope
	if err == nil && json.Unmarshal(raw, &env) == nil && env.Kind() == "response" {
		time.Sleep(time.Millisecond)
	}
	return raw, err
}

// shareFor is share with conversations that end after segment, if it is not zero.
func shareFor(t *testing.T, segment time.Duration) *shared {
	t.Helper()
	env := protocoltest.Start(t, protocoltest.WithConfig(func(c *server.Config) {
		c.CommandRate = -1
		c.Store = memstore.New().WithSegmentCap(segment)
	}))
	c, g, r := restartable(t, env, alice)
	conv, err := c.StartGroup(env.Context(), "shared")
	if err != nil {
		t.Fatal(err)
	}
	if err := conv.Invite(env.Context(), bob.ID, ""); err != nil {
		t.Fatal(err)
	}
	bc, err := robotelos.FromConn(env.Context(), lateReceipts{pipeTo(env, bob)}, "bob")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bc.Close() })
	b, err := bc.Join(env.Context(), conv.ID())
	if err != nil {
		t.Fatal(err)
	}
	send(env.Context(), t, b, "start")
	next(t, conv, "start")
	return &shared{env: env, conv: conv, bob: b, gate: g, r: r}
}

// missed writes these messages as Bob; Alice's stream ends at the last one, so she gets none.
func (s *shared) missed(t *testing.T, texts ...string) {
	t.Helper()
	s.r.loseUntil(`"text":"` + texts[len(texts)-1] + `"`)
	send(s.env.Context(), t, s.bob, texts...)
	synctest.Wait()
}

// backlog has CatchUp take this message, which Next has yet to return.
func (s *shared) backlog(t *testing.T, text string) {
	t.Helper()
	s.gate.set(func(g *gate) { g.hold = true })
	send(s.env.Context(), t, s.bob, "first")
	next(t, s.conv, "first") // not caught up
	send(s.env.Context(), t, s.bob, text)
	synctest.Wait()
	if err := catchUp(t, s.conv, 0); !errors.Is(err, robotelos.ErrNotCaughtUp) {
		t.Fatalf("setup: %v", err)
	}
	s.gate.set(func(g *gate) { g.hold = false })
}

// background runs f in a goroutine and has the test wait for it, also when the test fails earlier:
// otherwise the test can end, and with it the context of f, while f still waits for a receipt. Only
// the test goroutine reports the error.
func background(t *testing.T, f func() error) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- f() }()
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}

// asks has Alice ask, with Bob writing the reply a second later, and wants Ask to return want.
func (s *shared) asks(t *testing.T, want string) {
	t.Helper()
	background(t, func() error {
		time.Sleep(time.Second)
		return s.bob.Send(s.env.Context(), "reply")
	})
	ctx, cancel := context.WithTimeout(s.env.Context(), 5*time.Second)
	defer cancel()
	if m, err := s.conv.Ask(ctx, "question"); err != nil || m.Text != want || m.Mine {
		t.Fatalf("Ask returned %+v %v, want %q", m, err, want)
	}
}

func numbered(prefix string, n int) []string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("%s%d", prefix, i))
	}
	return out
}

// The agent has answered before the client has its new snapshot: Ask returns that answer, not an
// older one, and Next goes on after it.
func TestAskReturnsAReplyThatTheNewSnapshotAlreadyHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := protocoltest.Start(t, protocoltest.WithAgent("bot", protocoltest.Reply("first reply", "second reply", "third reply")))
		c, _, r := restartable(t, env, alice)
		conv, err := c.Start(env.Context(), "bot", "ask")
		if err != nil {
			t.Fatal(err)
		}
		ask := func(text, want string) {
			t.Helper()
			ctx, cancel := context.WithTimeout(env.Context(), 5*time.Second)
			defer cancel()
			m, err := conv.Ask(ctx, text)
			if err != nil || m.Text != want || m.Mine {
				t.Fatalf("asked %q: %+v %v, want %q", text, m, err, want)
			}
		}
		ask("one", "first reply")
		r.loseUntil("second reply")
		ask("two", "second reply")
		ask("three", "third reply")
	})
}

// The new snapshot holds the question and what was said before it, and nobody has answered.
func TestAskDoesNotTakeAnOlderMessageOfTheNewSnapshotForTheReply(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := share(t)
		s.r.loseUntil(`"text":"question"`)
		ctx, cancel := context.WithTimeout(s.env.Context(), 5*time.Second)
		defer cancel()
		if m, err := s.conv.Ask(ctx, "question"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Ask returned %+v %v, want it to wait until its context ends", m, err)
		}
		send(s.env.Context(), t, s.bob, "late answer")
		next(t, s.conv, "late answer")
	})
}

// Bob wrote something that Alice has not taken when she asks. Wherever it waits for her, it is
// not the reply to a question that came after it.
func TestAskPassesOverWhatWasWrittenBeforeTheQuestion(t *testing.T) {
	for name, older := range map[string]func(*testing.T, *shared){
		"queued": func(t *testing.T, s *shared) {
			t.Helper()
			send(s.env.Context(), t, s.bob, "older")
			synctest.Wait()
		},
		"taken by CatchUp": func(t *testing.T, s *shared) {
			t.Helper()
			s.backlog(t, "older")
		},
		"skipped by a new snapshot": func(t *testing.T, s *shared) {
			t.Helper()
			s.missed(t, "older")
		},
		"skipped by a new snapshot at the question": func(t *testing.T, s *shared) {
			t.Helper()
			s.r.loseUntil(`"text":"question"`)
			send(s.env.Context(), t, s.bob, "older")
			synctest.Wait()
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := share(t)
				older(t, s)
				s.asks(t, "reply")
				send(s.env.Context(), t, s.bob, "after")
				next(t, s.conv, "after")
			})
		})
	}
}

// A server that does not say where the question is leaves nothing to compare with: no message is
// passed over, so that a reply never is.
func TestAskWithoutThePositionOfTheQuestionPassesNothingOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := share(t)
		s.backlog(t, "older")
		s.r.noFrames = true
		s.asks(t, "older")
		next(t, s.conv, "question", "reply")
	})
}

// What Alice had yet to take of a conversation that has ended is from before a question in its
// successor, whoever moved her there.
func TestAskInASuccessorPassesOverItsPredecessor(t *testing.T) {
	const segment = 10 * time.Second
	for _, movedBefore := range []bool{true, false} {
		t.Run(fmt.Sprintf("moved before: %t", movedBefore), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := shareFor(t, segment)
				s.r.onRead = func(int, *protocol.ReadAfterResult) *protocol.Error {
					return &protocol.Error{Code: protocol.CodeInternal, Message: "broken"}
				}
				s.backlog(t, "older")
				s.missed(t, "also older")
				if err := catchUp(t, s.conv, time.Second); err == nil {
					t.Fatal("setup: the read did not fail")
				}
				s.r.onRead = nil
				old := s.conv.ID()
				time.Sleep(segment)
				if movedBefore {
					sent := make(chan error, 1)
					go func() { sent <- s.conv.Send(s.env.Context(), "moves on") }()
					if err := <-sent; err != nil || s.conv.ID() == old {
						t.Fatalf("setup: not moved: %v", err)
					}
				}
				s.asks(t, "reply")
				if s.conv.ID() == old {
					t.Fatal("setup: the conversation did not end")
				}
			})
		})
	}
}

// The conversation ends after the question, and the reply is written in the successor.
func TestAskReturnsAReplyInALaterSuccessor(t *testing.T) {
	const segment = 10 * time.Second
	for _, snapshot := range []bool{false, true} {
		t.Run(fmt.Sprintf("skipped by a new snapshot: %t", snapshot), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := shareFor(t, segment)
				other, err := s.env.Connect(alice).Open(s.env.Context(), s.conv.ID())
				if err != nil {
					t.Fatal(err)
				}
				old := s.conv.ID()
				background(t, func() error {
					time.Sleep(segment)
					if err := other.Send(s.env.Context(), "moves on"); err != nil {
						return err
					}
					time.Sleep(time.Second) // Alice has followed
					if snapshot {
						s.r.loseUntil(`"text":"reply"`)
					}
					// Alice's own message comes first: Ask goes on to the reply, and drops nothing on the way.
					if err := other.Send(s.env.Context(), "still here"); err != nil {
						return err
					}
					return s.bob.Send(s.env.Context(), "reply")
				})
				m, err := s.conv.Ask(s.env.Context(), "question")
				if err != nil || m.Text != "reply" {
					t.Fatalf("Ask returned %+v %v, want the reply", m, err)
				}
				if s.conv.ID() == old {
					t.Fatal("setup: the conversation did not end")
				}
			})
		})
	}
}

// More was missed than one page holds. Next returns all of it once and in order, before what
// comes after the new snapshot.
func TestNothingIsLostOverANewSnapshot(t *testing.T) {
	texts := numbered("m", 2*protocol.DefaultLimits().PageSize+10)
	t.Run("in Next", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := share(t)
			s.missed(t, texts...)
			next(t, s.conv, texts[0])
			send(s.env.Context(), t, s.bob, "after")
			next(t, s.conv, append(texts[1:], "after")...)
		})
	})
	t.Run("in CatchUp, after its backlog", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := share(t)
			s.gate.set(func(g *gate) { g.hold = true })
			send(s.env.Context(), t, s.bob, "first")
			next(t, s.conv, "first") // not caught up
			send(s.env.Context(), t, s.bob, "a", "b")
			synctest.Wait()
			if err := catchUp(t, s.conv, 0); !errors.Is(err, robotelos.ErrNotCaughtUp) {
				t.Fatalf("setup: %v", err)
			}
			s.gate.set(func(g *gate) { g.hold = false })
			s.missed(t, texts...)
			if err := catchUp(t, s.conv, 5*time.Second); err != nil {
				t.Fatal(err)
			}
			send(s.env.Context(), t, s.bob, "after")
			next(t, s.conv, append(append([]string{"a", "b"}, texts...), "after")...)
		})
	})
}

// Reading what was missed fails on the second page. The caller is told, and the next call goes on
// where the failed one stopped, also when the stream was ended again meanwhile.
func TestAFailedReadOfWhatWasMissedIsContinued(t *testing.T) {
	texts := numbered("m", protocol.DefaultLimits().PageSize+10)
	refuse := func(n int, _ *protocol.ReadAfterResult) *protocol.Error {
		if n == 2 {
			return &protocol.Error{Code: protocol.CodeInternal, Message: "broken"}
		}
		return nil
	}
	setup := func(t *testing.T) *shared {
		t.Helper()
		s := share(t)
		s.r.onRead = refuse
		s.missed(t, texts...)
		return s
	}
	wantRefused := func(t *testing.T, err error) {
		t.Helper()
		if pe, ok := errors.AsType[*protocol.Error](err); !ok || pe.Code != protocol.CodeInternal {
			t.Fatalf("want the server's refusal, got %v", err)
		}
	}
	t.Run("in Next", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := setup(t)
			page := protocol.DefaultLimits().PageSize
			next(t, s.conv, texts[:page]...)
			_, err := s.conv.Next(s.env.Context())
			wantRefused(t, err)
			s.missed(t, "x", "y")
			next(t, s.conv, append(texts[page:], "x", "y")...)
			send(s.env.Context(), t, s.bob, "after")
			next(t, s.conv, "after")
		})
	})
	t.Run("in CatchUp", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := share(t)
			s.r.onRead = refuse
			s.gate.set(func(g *gate) { g.hold = true })
			send(s.env.Context(), t, s.bob, "a")
			next(t, s.conv, "a") // not caught up
			s.missed(t, texts...)
			wantRefused(t, catchUp(t, s.conv, 5*time.Second))
			next(t, s.conv, texts...)
		})
	})
	t.Run("not after Close", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s := setup(t)
			next(t, s.conv, texts[:protocol.DefaultLimits().PageSize]...)
			_, err := s.conv.Next(s.env.Context())
			wantRefused(t, err)
			if err := s.conv.Close(s.env.Context()); err != nil {
				t.Fatal(err)
			}
			reads := s.r.readCount()
			if m, err := s.conv.Next(s.env.Context()); !errors.Is(err, client.ErrClosed) || s.r.readCount() != reads {
				t.Fatalf("%+v %v after Close, %d more reads", m, err, s.r.readCount()-reads)
			}
		})
	})
}

// The server cannot give what was missed: Next goes on with what is new and does not ask again.
func TestWhatTheServerCannotReadIsSkipped(t *testing.T) {
	for name, answer := range map[string]protocol.ReadAfterResult{
		"the position is refused": {ResnapshotReason: protocol.CodeCursorExpired},
		"an empty page":           {More: true},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := share(t)
				s.r.onRead = func(_ int, res *protocol.ReadAfterResult) *protocol.Error { *res = answer; return nil }
				s.missed(t, "gone")
				background(t, func() error { // once Next has nothing left but to wait
					synctest.Wait()
					return s.bob.Send(s.env.Context(), "after")
				})
				next(t, s.conv, "after")
				if n := s.r.readCount(); n != 1 {
					t.Fatalf("%d reads, want 1", n)
				}
			})
		})
	}
}

// The conversation ended and Send moved on to its successor while something missed was still to
// be read: it is read from the conversation it was written in, before what the successor holds.
func TestWhatWasMissedIsReadFromItsOwnConversation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const segment = time.Minute
		env := protocoltest.Start(t, protocoltest.WithConfig(func(c *server.Config) {
			c.Store = memstore.New().WithSegmentCap(segment)
			c.CommandRate = -1
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 2*segment) // outlives the segment, unlike the one of env
		defer cancel()
		c, _, r := restartable(t, env, alice)
		conv, err := c.StartGroup(ctx, "long")
		if err != nil {
			t.Fatal(err)
		}
		other, err := env.Connect(alice).Open(ctx, conv.ID())
		if err != nil {
			t.Fatal(err)
		}
		r.onRead = func(n int, _ *protocol.ReadAfterResult) *protocol.Error {
			if n == 1 {
				return &protocol.Error{Code: protocol.CodeInternal, Message: "broken"}
			}
			return nil
		}
		r.loseUntil(`"text":"b"`)
		send(ctx, t, other, "a", "b")
		synctest.Wait()
		if _, err := conv.Next(ctx); err == nil {
			t.Fatal("setup: the read did not fail")
		}
		old := conv.ID()
		time.Sleep(segment + time.Second)
		send(ctx, t, conv, "in the successor")
		if conv.ID() == old {
			t.Fatal("setup: the conversation did not end")
		}
		next(t, conv, "a", "b")
		send(ctx, t, conv, "after")
		next(t, conv, "in the successor", "after")
	})
}

// Open drops the history it loads. A new snapshot in the middle of that does not bring it back.
func TestOpenWithANewSnapshotWhileLoadingReturnsNoHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := share(t)
		c, _, r := restartable(t, s.env, alice)
		r.onSubscribe = func(n int, res *protocol.SubscribeResult) bool {
			if n != 1 {
				return false
			}
			res.UpToDate = false // more to load; then the stream ends
			send(s.env.Context(), t, s.bob, "history")
			return true
		}
		conv, err := c.Open(s.env.Context(), s.conv.ID())
		if err != nil {
			t.Fatal(err)
		}
		if r.subscribes != 2 {
			t.Fatalf("setup: %d subscribes, want 2", r.subscribes)
		}
		send(s.env.Context(), t, s.bob, "after")
		next(t, conv, "after")
	})
}

// WaitApproval finds a request that is only in the new snapshot. As ever, it drops the messages
// that arrive while it waits.
func TestWaitApprovalFindsTheRequestInANewSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		env := protocoltest.Start(t)
		c, _, r := restartable(t, env, alice)
		conv, err := c.Start(env.Context(), "mock", "approval")
		if err != nil {
			t.Fatal(err)
		}
		r.loseUntil(protocol.TypeObligation)
		send(env.Context(), t, conv, "run ls")
		if _, err := conv.WaitApproval(env.Context()); err != nil {
			t.Fatal(err)
		}
		send(env.Context(), t, conv, "after")
		next(t, conv, "after")
	})
}
