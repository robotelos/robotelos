// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
)

// Benchmarks of the delivery path (step F0 of docs/architecture/realtime-delivery-design.md,
// how to run them: docs/architecture/benchmarks.md).
//
// They count what the path does (store reads) next to how long it takes, because counts do not
// move with the load of the machine and times do. They run on the memstore, which wakes
// waiters by channel, so they show the reads per subscription and not the idle poll or the
// global wake-up of the PostgreSQL store.

// countingStore counts the reads the delivery path makes.
type countingStore struct {
	store.Store
	views atomic.Int64
}

func (c *countingStore) View(ctx context.Context, id string, fn func(store.Reader) error) error {
	c.views.Add(1)
	return c.Store.View(ctx, id, fn)
}

// benchConn is one client connection.
type benchConn struct{ c transport.Conn }

// benchRig is a server with one conversation, one sending client and a number of following
// clients, all in one process on in-memory pipes.
type benchRig struct {
	tb        testing.TB
	ctx       context.Context
	srv       *Server
	cs        *countingStore
	conv      string
	sender    *benchConn
	followers []*benchConn
	commands  int

	delivered  atomic.Int64 // committed frames the followers received
	ephemerals atomic.Int64 // ephemeral frames the followers received
	signal     chan struct{}
	viewsMark  int64
}

// newBenchRig connects subs following clients to a new conversation. Ephemeral clients ask
// for ephemeral frames. When subs > 0 it sends one message and waits for every follower to
// receive it, so every subscription has reached its first wait before anything is measured.
func newBenchRig(tb testing.TB, subs int, ephemeral bool) *benchRig {
	tb.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &benchRig{tb: tb, ctx: ctx, cs: &countingStore{Store: memstore.New()}, signal: make(chan struct{}, 1)}
	srv, err := New(Config{
		Store: r.cs, Workers: -1,
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, // the benchmark drives many connections as one principal
		Agents: []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: fuzzAgent{}}},
	})
	if err != nil {
		cancel()
		tb.Fatal(err)
	}
	r.srv = srv
	tb.Cleanup(func() { cancel(); srv.Close() })

	r.sender = r.open()
	r.initialize(r.sender, false)
	env := r.call(r.sender, "create", protocol.OpCommand, protocol.Command{
		CommandID: "create", Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	})
	var rcp protocol.Receipt
	_ = json.Unmarshal(env.Result, &rcp)
	if rcp.ConversationID == "" {
		tb.Fatalf("create: %+v", env)
	}
	r.conv = rcp.ConversationID

	for range subs {
		f := r.open()
		r.initialize(f, ephemeral)
		r.call(f, "sub", protocol.OpSubscribe, protocol.SubscribeRequest{ConversationID: r.conv})
		r.followers = append(r.followers, f)
		go r.read(f)
	}
	if subs > 0 {
		r.publishOne()
		r.settle()
	}
	return r
}

func (r *benchRig) open() *benchConn {
	a, z := transport.Pipe()
	go func() { _ = r.srv.Serve(r.ctx, z, testPrincipal) }()
	return &benchConn{c: a}
}

func (r *benchRig) initialize(c *benchConn, ephemeral bool) {
	req := protocol.InitializeRequest{ProtocolVersions: []string{"1"}}
	if ephemeral {
		req.Capabilities = protocol.EphemeralCapabilities()
	}
	r.call(c, "init", protocol.OpInitialize, req)
}

// call sends a request and returns its response. It is for connections that are not being
// read by r.read: pushes that arrive meanwhile are skipped.
func (r *benchRig) call(c *benchConn, id, op string, body any) protocol.Envelope {
	raw, _ := json.Marshal(body)
	req, _ := json.Marshal(protocol.Request{ID: id, Op: op, Body: raw})
	if err := c.c.Send(r.ctx, req); err != nil {
		r.tb.Fatal(err)
	}
	for {
		m, err := c.c.Recv(r.ctx)
		if err != nil {
			r.tb.Fatal(err)
		}
		var env protocol.Envelope
		if json.Unmarshal(m, &env) == nil && env.Kind() == "response" && env.ID == id {
			return env
		}
	}
}

// read counts what a following client is pushed, until the rig ends.
func (r *benchRig) read(c *benchConn) {
	for {
		m, err := c.c.Recv(r.ctx)
		if err != nil {
			return
		}
		var env protocol.Envelope
		if json.Unmarshal(m, &env) != nil || env.Kind() != "push" {
			continue
		}
		switch env.Push {
		case protocol.PushFrames:
			var fp protocol.FramesPush
			if json.Unmarshal(env.Body, &fp) == nil {
				r.delivered.Add(int64(len(fp.Frames)))
			}
		case protocol.PushEphemeral:
			r.ephemerals.Add(1)
		default:
			continue
		}
		select {
		case r.signal <- struct{}{}:
		default:
		}
	}
}

// waitFor blocks until the counter reaches want.
func (r *benchRig) waitFor(c *atomic.Int64, want int64) {
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	for c.Load() < want {
		select {
		case <-r.signal:
		case <-timeout.C:
			r.tb.Fatalf("delivery stalled at %d of %d", c.Load(), want)
		case <-r.ctx.Done():
			return
		}
	}
}

// submit commits one message from the sending client.
func (r *benchRig) submit() {
	r.commands++
	id := fmt.Sprintf("m%d", r.commands)
	content, _ := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart("x")}})
	r.call(r.sender, id, protocol.OpCommand, protocol.Command{
		CommandID: id, Type: protocol.CmdSubmitMessage,
		ConversationID: r.conv, Content: content,
	})
}

// publishOne commits one message and waits until every follower has it. It returns how long
// that took, from the command to the last delivery.
func (r *benchRig) publishOne() time.Duration {
	want := r.delivered.Load() + int64(len(r.followers))
	start := time.Now()
	r.submit()
	r.waitFor(&r.delivered, want)
	return time.Since(start)
}

// settle waits until the store reads stop, so reads that follow the last delivery (a pump
// looks at the journal once more before it waits) are counted with it.
func (r *benchRig) settle() {
	last, stable := r.cs.views.Load(), 0
	for i := 0; i < 500 && stable < 3; i++ {
		time.Sleep(time.Millisecond)
		if v := r.cs.views.Load(); v == last {
			stable++
		} else {
			last, stable = v, 0
		}
	}
}

// mark starts counting reads; reads returns how many happened since.
func (r *benchRig) mark()        { r.viewsMark = r.cs.views.Load() }
func (r *benchRig) reads() int64 { return r.cs.views.Load() - r.viewsMark }

// percentile returns the p-th percentile (0 to 1) of the durations.
func percentile(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), d...)
	slices.Sort(s)
	return s[min(int(float64(len(s))*p), len(s)-1)]
}

// BenchmarkDeliveryReads is the cost of one committed event when S connections of one
// process follow the conversation: store reads (views/event, views/event/sub) and the time
// from the command to the last delivery (p99-ns). allocs/op counts the whole
// process, the in-process clients included: compare it before and after, not in absolute terms.
func BenchmarkDeliveryReads(b *testing.B) {
	for _, subs := range []int{1, 10, 100} {
		b.Run(fmt.Sprintf("subs=%d", subs), func(b *testing.B) {
			b.ReportAllocs()
			rig := newBenchRig(b, subs, false)
			rig.mark()
			var lat []time.Duration
			for b.Loop() {
				lat = append(lat, rig.publishOne())
			}
			b.StopTimer()
			rig.settle()
			n := float64(len(lat))
			b.ReportMetric(float64(rig.reads())/n, "views/event")
			b.ReportMetric(float64(rig.reads())/n/float64(subs), "views/event/sub")
			b.ReportMetric(float64(percentile(lat, 0.99)), "p99-ns")
		})
	}
}

// BenchmarkEphemeralFanout is the cost of one ephemeral frame published to S clients that
// asked for ephemeral frames, in one process and without a bus.
func BenchmarkEphemeralFanout(b *testing.B) {
	for _, subs := range []int{1, 10, 100} {
		b.Run(fmt.Sprintf("subs=%d", subs), func(b *testing.B) {
			b.ReportAllocs()
			rig := newBenchRig(b, subs, true)
			rig.mark()
			var lat []time.Duration
			i := 0
			for b.Loop() {
				i++
				f := protocol.EphemeralFrame{
					ConversationID: rig.conv, Kind: protocol.EphemeralProgress,
					Key: fmt.Sprintf("run/%d", i), Data: json.RawMessage(`{"text":"booking a table"}`),
				}
				want := rig.ephemerals.Load() + int64(subs)
				start := time.Now()
				n, err := rig.srv.PublishEphemeral(rig.ctx, f)
				if err != nil || n != subs {
					b.Fatalf("delivered to %d of %d: %v", n, subs, err)
				}
				rig.waitFor(&rig.ephemerals, want)
				lat = append(lat, time.Since(start))
			}
			b.StopTimer()
			n := float64(len(lat))
			b.ReportMetric(float64(rig.reads())/n, "views/frame")
			b.ReportMetric(float64(percentile(lat, 0.99)), "p99-ns")
		})
	}
}

// BenchmarkSubmitMessage is the cost of committing one message nobody follows.
func BenchmarkSubmitMessage(b *testing.B) {
	b.ReportAllocs()
	rig := newBenchRig(b, 0, false)
	rig.mark()
	for b.Loop() {
		rig.submit()
	}
	b.StopTimer()
	b.ReportMetric(float64(rig.reads())/float64(b.N), "views/op")
}

// The reads one event costs stay within a ceiling, and every follower gets every event once.
// The ceiling is per event for all followers together, not per follower: the feed reads a
// conversation once for everybody (design doc, section 10), so the cost of an event does not grow
// with the number of followers. Before the feed it was about two reads per event and follower, and the
// ceiling 2.5 per follower. A ceiling is lowered, not raised, when the delivery changes.
func TestDeliveryReadsStayWithinCeiling(t *testing.T) {
	cases := []struct {
		subs, events int
		ceiling      float64 // reads per event, for all followers together
	}{
		{subs: 10, events: 50, ceiling: 1.5},
		{subs: 50, events: 50, ceiling: 1.5},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("subs=%d", c.subs), func(t *testing.T) {
			rig := newBenchRig(t, c.subs, false)
			rig.mark()
			for range c.events {
				rig.publishOne()
			}
			rig.settle()
			perEvent := float64(rig.reads()) / float64(c.events)
			t.Logf("%.2f reads per event for %d followers (ceiling %.1f)", perEvent, c.subs, c.ceiling)
			if perEvent > c.ceiling {
				t.Errorf("%.2f reads per event for %d followers, ceiling %.1f: the cost of an event must not grow with the followers", perEvent, c.subs, c.ceiling)
			}
			if got, want := rig.delivered.Load(), int64((c.events+1)*c.subs); got != want {
				t.Errorf("followers received %d frames, want %d: one of each event per follower", got, want)
			}
		})
	}
}
