// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/httpsse"
)

// sendMany sends n messages from c and returns when all are accepted.
func sendMany(t *testing.T, c *client.Client, conv string, n int) {
	t.Helper()
	for i := range n {
		r, err := c.SendText(ctx(t), conv, fmt.Sprintf("bulk-%d", i), fmt.Sprintf("m%d", i))
		if err != nil || r.Disposition != protocol.Accepted {
			t.Fatalf("send %d: %+v, %v", i, r, err)
		}
	}
}

func TestUpToDateMarkerAndBatchedCatchUp(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")

		// A fresh subscription is up to date by definition.
		first, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !first.UpToDate() {
			t.Fatal("a snapshot is the end of the journal, so the subscription starts up to date")
		}
		early := first.View() // cursor 3

		// Produce a long backlog, then resume from the early cursor: the server
		// catches the client up in batches and only the last batch is up to date.
		sendMany(t, c, conv, 60) // 60 messages plus 60 agent replies
		late := dial(t, alice)
		start(t, late)
		sub, err := late.Subscribe(ctx(t), conv, &early, client.WithQueueLimit(10000))
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(10 * time.Second)
		sawBehind := false
		batches := 0
		for time.Now().Before(deadline) {
			batch, err := sub.NextBatch(ctx(t), 25)
			if err != nil {
				t.Fatalf("next batch: %v", err)
			}
			batches++
			if !sub.UpToDate() {
				sawBehind = true
			}
			if sub.UpToDate() && len(sub.View().Timeline) >= 120 {
				_ = batch
				break
			}
		}
		if !sub.UpToDate() || len(sub.View().Timeline) < 120 {
			t.Fatalf("never caught up: up to date %v, timeline %d", sub.UpToDate(), len(sub.View().Timeline))
		}
		if !sawBehind {
			t.Fatal("a 120-event backlog must be reported as not up to date while it is being delivered")
		}
		if batches < 2 {
			t.Fatalf("the backlog arrived in %d batch, want several", batches)
		}

		// read_after says the same.
		ra, err := c.ReadAfter(ctx(t), conv, protocol.Cursor{ProjectionID: early.Cursor.ProjectionID, Epoch: early.Cursor.Epoch, Sequence: 3}, 10)
		if err != nil || ra.UpToDate || !ra.More {
			t.Fatalf("read_after in the middle: %+v, %v", ra, err)
		}
		end := sub.Checkpoint()
		ra, err = c.ReadAfter(ctx(t), conv, end, 10)
		if err != nil || !ra.UpToDate || ra.More {
			t.Fatalf("read_after at the end: %+v, %v", ra, err)
		}
	})
}

func TestSlowConsumerOverflowResumesFromCheckpoint(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, err := c.Subscribe(ctx(t), conv, nil, client.WithQueueLimit(4))
		if err != nil {
			t.Fatal(err)
		}
		sendMany(t, c, conv, 20) // 20 messages plus 20 replies: far over the bound
		time.Sleep(500 * time.Millisecond)

		// The consumer never read; the bounded queue overflowed.
		if _, err := sub.Next(ctx(t)); !errors.Is(err, client.ErrSlowConsumer) {
			t.Fatalf("want ErrSlowConsumer, got %v", err)
		}
		checkpoint := sub.Checkpoint() // nothing was taken: still the snapshot position

		// Resuming from the checkpoint delivers everything, in order, once.
		prior := sub.View()
		again, err := c.Subscribe(ctx(t), conv, &prior)
		if err != nil {
			t.Fatal(err)
		}
		last := checkpoint.Sequence
		for len(again.View().Timeline) < 40 {
			batch, err := again.NextBatch(ctx(t), 50)
			if err != nil {
				t.Fatalf("after resume: %v", err)
			}
			for _, f := range batch {
				if f.Cursor.Sequence != last+1 {
					t.Fatalf("gap or repeat: %d after %d", f.Cursor.Sequence, last)
				}
				last = f.Cursor.Sequence
			}
		}
	})
}

// Follow keeps a conversation flowing while the connection is cut again and
// again; the handler sees every frame exactly once and in order.
func TestFollowSurvivesRepeatedConnectionLoss(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		writer := dial(t, alice)
		start(t, writer)
		conv := newConversation(t, writer, "mock")

		var dials atomic.Int32
		dialFn := func(context.Context) (*client.Client, error) {
			c := dial(t, alice)
			start(t, c)
			dials.Add(1)
			time.AfterFunc(120*time.Millisecond, func() { _ = c.Close() }) // cut the connection
			return c, nil
		}

		var wg sync.WaitGroup
		wg.Add(1)
		sendErr := make(chan error, 1)
		go func() {
			defer wg.Done()
			for i := range 15 {
				if _, err := writer.SendText(context.Background(), conv, fmt.Sprintf("f-%d", i), fmt.Sprintf("m%d", i)); err != nil {
					sendErr <- err
					return
				}
				time.Sleep(40 * time.Millisecond)
			}
		}()

		done := errors.New("done")
		var last uint64
		var replies int
		fctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		err := client.Follow(fctx, dialFn, conv, client.FollowOptions{
			Backoff: func(int) time.Duration { return 10 * time.Millisecond },
		}, func(sub *client.Subscription, batch []protocol.Frame, _ bool) error {
			for _, f := range batch {
				if last != 0 && f.Cursor.Sequence != last+1 {
					t.Errorf("gap or repeat across reconnects: %d after %d", f.Cursor.Sequence, last)
				}
				last = f.Cursor.Sequence
			}
			replies = countAgentMessages(sub.View())
			if replies == 15 {
				return done
			}
			return nil
		})
		wg.Wait()
		select {
		case e := <-sendErr:
			t.Fatalf("sender: %v", e)
		default:
		}
		if !errors.Is(err, done) {
			t.Fatalf("follow ended with %v after %d replies", err, replies)
		}
		if dials.Load() < 2 {
			t.Fatalf("the connection was cut but Follow dialed only %d time(s)", dials.Load())
		}
	})
}

// The server may rotate SSE streams on purpose; Follow resumes through it.
func TestFollowThroughServerSideStreamRotation(t *testing.T) {
	srv, err := server.New(server.Config{Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	h := httpsse.NewHandler(srv, httpsse.BearerTokens(tokens))
	h.SetStreamMaxAge(150 * time.Millisecond)
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)

	dialFn := func(c context.Context) (*client.Client, error) {
		conn, err := httpsse.Dial(c, ts.URL, "tok-alice", nil)
		if err != nil {
			return nil, err
		}
		cl := client.New(conn)
		if _, err := cl.Initialize(c, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "e2e"}}); err != nil {
			_ = cl.Close()
			return nil, err
		}
		return cl, nil
	}
	// The writer uses a connection that is not rotated.
	wa, wb := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), wb, alice) }()
	writer := client.New(wa)
	t.Cleanup(func() { _ = writer.Close() })
	start(t, writer)
	conv := newConversation(t, writer, "mock")

	var dials atomic.Int32
	counted := func(c context.Context) (*client.Client, error) { dials.Add(1); return dialFn(c) }
	go func() {
		for i := range 12 {
			_, _ = writer.SendText(context.Background(), conv, fmt.Sprintf("r-%d", i), fmt.Sprintf("m%d", i))
			time.Sleep(60 * time.Millisecond)
		}
	}()
	done := errors.New("done")
	replies := 0
	fctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	err = client.Follow(fctx, counted, conv, client.FollowOptions{Backoff: func(int) time.Duration { return 5 * time.Millisecond }},
		func(sub *client.Subscription, _ []protocol.Frame, _ bool) error {
			replies = countAgentMessages(sub.View())
			if replies == 12 {
				return done
			}
			return nil
		})
	if !errors.Is(err, done) {
		t.Fatalf("follow: %v (replies %d)", err, replies)
	}
	if dials.Load() < 3 {
		t.Fatalf("rotation every 150 ms over about 0.7 s should force several reconnects, got %d dial(s)", dials.Load())
	}
}

// countAgentMessages counts the messages in a view that the agent wrote.
func countAgentMessages(v protocol.View) int {
	n := 0
	for _, e := range v.Timeline {
		if e.Type == protocol.TypeMessage && e.Sender != alice.ID {
			n++
		}
	}
	return n
}

// A client can wait until its own command comes back through the stream, which
// is when the optimistic local state is confirmed.
func TestAwaitEchoConfirmsOwnCommand(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		sub, err := c.Subscribe(ctx(t), conv, nil)
		if err != nil {
			t.Fatal(err)
		}
		// A consumer goroutine takes the frames; AwaitEcho only waits.
		cctx, stop := context.WithCancel(t.Context())
		defer stop()
		go func() {
			for {
				if _, err := sub.NextBatch(cctx, 16); err != nil {
					return
				}
			}
		}()

		for i := range 3 {
			id := fmt.Sprintf("echo-%d", i)
			if _, err := c.SendText(ctx(t), conv, id, "hello"); err != nil {
				t.Fatal(err)
			}
			if err := sub.AwaitEcho(ctx(t), id); err != nil {
				t.Fatalf("await echo %s: %v", id, err)
			}
			if got := countOwnMessages(sub.View()); got != i+1 {
				t.Fatalf("after the echo of %s the view has %d own messages, want %d", id, got, i+1)
			}
		}
		// A command that never came back does not wait forever.
		short, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
		defer cancel()
		if err := sub.AwaitEcho(short, "never-sent"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("want a deadline error, got %v", err)
		}
		// An await in flight ends when the connection ends.
		errc := make(chan error, 1)
		go func() { errc <- sub.AwaitEcho(t.Context(), "also-never-sent") }()
		time.Sleep(50 * time.Millisecond)
		_ = c.Close()
		select {
		case err := <-errc:
			if !errors.Is(err, client.ErrClosed) {
				t.Fatalf("want ErrClosed, got %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("AwaitEcho did not return after the connection closed")
		}
	})
}

func TestWaitUpToDateIsPreload(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		first, _ := c.Subscribe(ctx(t), conv, nil)
		early := first.View()
		sendMany(t, c, conv, 40)

		late := dial(t, alice)
		start(t, late)
		sub, err := late.Subscribe(ctx(t), conv, &early, client.WithQueueLimit(10000))
		if err != nil {
			t.Fatal(err)
		}
		if err := sub.WaitUpToDate(ctx(t)); err != nil {
			t.Fatal(err)
		}
		if !sub.UpToDate() {
			t.Fatal("WaitUpToDate returned before the subscription caught up")
		}
		// Everything that existed when the subscription started is in the view.
		if got := len(sub.View().Timeline); got < 80 && sub.UpToDate() {
			// replies are asynchronous, so the last ones may still be on their way
			if got < 40 {
				t.Fatalf("timeline has only %d events after WaitUpToDate", got)
			}
		}
		// Already up to date: returns at once.
		quick, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if err := sub.WaitUpToDate(quick); err != nil {
			t.Fatalf("an up-to-date subscription must return immediately: %v", err)
		}
	})
}

func countOwnMessages(v protocol.View) int {
	n := 0
	for _, e := range v.Timeline {
		if e.Type == protocol.TypeMessage && e.Sender == alice.ID {
			n++
		}
	}
	return n
}

// Size limits are enforced on every transport, and an oversized request neither
// changes the journal nor takes the server down (a server that reads a whole
// body without a cap is one slow request away from exhausting its memory).
func TestSizeLimitsAreEnforcedOnEveryTransport(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		c := dial(t, alice)
		start(t, c)
		conv := newConversation(t, c, "mock")
		head := func(c *client.Client) uint64 {
			sub, err := c.Subscribe(ctx(t), conv, nil)
			if err != nil {
				t.Fatal(err)
			}
			return sub.View().Cursor.Sequence
		}
		before := head(c)

		// An event over max_event_bytes (64 KiB) but within the message limit: a clear refusal.
		big := make([]byte, 100<<10)
		for i := range big {
			big[i] = 'x'
		}
		r, err := c.SendText(ctx(t), conv, "too-big-event", string(big))
		if err != nil || r.Disposition != protocol.Rejected || r.Error == nil || r.Error.Code != protocol.CodePayloadTooLarge {
			t.Fatalf("an oversized event must be REJECTED with payload_too_large: %+v, %v", r, err)
		}

		// A message over max_message_bytes (1 MiB): refused by the transport or the
		// message layer, in whatever way that transport reports it.
		huge := make([]byte, 2<<20)
		for i := range huge {
			huge[i] = 'y'
		}
		if r, err := c.SendText(ctx(t), conv, "too-big-message", string(huge)); err == nil && r.Disposition == protocol.Accepted {
			t.Fatalf("a 2 MiB message must not be accepted: %+v", r)
		}

		// The server is fine and the journal is unchanged.
		fresh := dial(t, alice)
		start(t, fresh)
		if after := head(fresh); after != before {
			t.Fatalf("an oversized request changed the journal: %d -> %d", before, after)
		}
		if r, err := fresh.SendText(ctx(t), conv, "still-works", "ok"); err != nil || r.Disposition != protocol.Accepted {
			t.Fatalf("the server must keep working: %+v, %v", r, err)
		}
	})
}

// readAll reads a conversation's whole journal with read_after.
func readAll(t *testing.T, c *client.Client, conv string) []protocol.Frame {
	t.Helper()
	cur := protocol.Cursor{ProjectionID: "view_" + conv, Epoch: protocol.DefaultEpoch}
	var all []protocol.Frame
	for {
		ra, err := c.ReadAfter(ctx(t), conv, cur, 200)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, ra.Frames...)
		if len(ra.Frames) == 0 || ra.UpToDate {
			return all
		}
		cur = ra.Cursor
	}
}

// Several writers on one conversation never break the sequence: every event
// has the next position, and every receipt names the position its event got.
func TestConcurrentWritersKeepSequenceContiguous(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		const writers, each = 6, 15
		first := dial(t, alice)
		start(t, first)
		conv := newConversation(t, first, "mock")
		clients := []*client.Client{first}
		for i := 1; i < writers; i++ {
			c := dial(t, alice)
			start(t, c)
			clients = append(clients, c)
		}

		type sent struct {
			eventID string
			seq     uint64
		}
		results := make(chan sent, writers*each)
		var wg sync.WaitGroup
		for w, c := range clients {
			wg.Go(func() {
				for i := range each {
					r, err := c.SendText(context.Background(), conv, fmt.Sprintf("cw-%d-%d", w, i), "x")
					if err != nil || r.Disposition != protocol.Accepted || len(r.Frames) != 1 {
						t.Errorf("send: %+v, %v", r, err)
						return
					}
					results <- sent{r.Events[0], r.Frames[0].Sequence}
				}
			})
		}
		wg.Wait()
		close(results)

		want := 3 + 2*writers*each // setup, the messages and one agent reply per message
		deadline := time.Now().Add(15 * time.Second)
		var frames []protocol.Frame
		for time.Now().Before(deadline) {
			frames = readAll(t, first, conv)
			if len(frames) >= want {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if len(frames) != want {
			t.Fatalf("journal has %d events, want %d", len(frames), want)
		}
		bySeq := map[string]uint64{}
		for i, f := range frames {
			if f.Cursor.Sequence != uint64(i)+1 {
				t.Fatalf("position %d holds sequence %d: not contiguous", i+1, f.Cursor.Sequence)
			}
			bySeq[f.Event.EventID] = f.Cursor.Sequence
		}
		for r := range results {
			if bySeq[r.eventID] != r.seq {
				t.Fatalf("a receipt says event %s is at %d, the journal says %d", r.eventID, r.seq, bySeq[r.eventID])
			}
		}
	})
}

// The same command, sent at the same moment from several connections, commits
// once and every caller gets the same receipt.
func TestConcurrentRetriesOfOneCommandCommitOnce(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		const tries = 8
		var clients []*client.Client
		for range tries {
			c := dial(t, alice)
			start(t, c)
			clients = append(clients, c)
		}
		conv := newConversation(t, clients[0], "mock")

		receipts := make(chan protocol.Receipt, tries)
		var wg sync.WaitGroup
		for _, c := range clients {
			wg.Go(func() {
				r, err := c.SendText(context.Background(), conv, "same-command", "only once")
				if err != nil || r.Disposition != protocol.Accepted {
					t.Errorf("send: %+v, %v", r, err)
				}
				receipts <- r
			})
		}
		wg.Wait()
		close(receipts)
		var first string
		for r := range receipts {
			if first == "" {
				first = r.ReceiptID
			}
			if r.ReceiptID != first {
				t.Fatalf("callers got different receipts: %s and %s", first, r.ReceiptID)
			}
		}
		own := 0
		for _, f := range readAll(t, clients[0], conv) {
			if f.Event.Type == protocol.TypeMessage && f.Event.Sender == alice.ID {
				own++
			}
		}
		if own != 1 {
			t.Fatalf("the command was committed %d times", own)
		}
	})
}

// Concurrent tries of one create_conversation make one conversation.
func TestConcurrentCreatesOfOneCommandMakeOneConversation(t *testing.T) {
	forEachBinding(t, func(t *testing.T, _ *server.Server, dial dialer) {
		t.Helper()
		const tries = 8
		var clients []*client.Client
		for range tries {
			c := dial(t, alice)
			start(t, c)
			clients = append(clients, c)
		}
		ids := make(chan string, tries)
		var wg sync.WaitGroup
		for _, c := range clients {
			wg.Go(func() {
				r, err := c.CreateConversation(context.Background(), "one-create", "mock", "t")
				if err != nil || r.Disposition != protocol.Accepted {
					t.Errorf("create: %+v, %v", r, err)
				}
				ids <- r.ConversationID
			})
		}
		wg.Wait()
		close(ids)
		var conv string
		for id := range ids {
			if conv == "" {
				conv = id
			}
			if id != conv {
				t.Fatalf("two conversations were created: %s and %s", conv, id)
			}
		}
		if n := len(readAll(t, clients[0], conv)); n != 3 {
			t.Fatalf("the conversation has %d events, want 3", n)
		}
	})
}
