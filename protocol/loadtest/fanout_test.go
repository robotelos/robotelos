// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"context"
	"encoding/json"
	"errors"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
)

// shapedConn lets a test disturb one connection: delay or fail a request it sends, or drop or
// end the pushes it receives.
type shapedConn struct {
	transport.Conn
	isPushMsg func([]byte) bool

	sends    atomic.Int64
	delayAt  int64 // the nth Send waits first; 0 means never
	delay    time.Duration
	failSend int64 // the nth Send fails; 0 means never

	pushes   atomic.Int64
	dropPush int64 // the nth push is dropped; 0 means never
	endAfter int64 // after this many pushes the connection ends; 0 means never

	dieAfter time.Duration // the connection ends this long after its first Recv; 0 means never
	started  atomic.Int64  // unix nanoseconds of the first Recv
}

func (c *shapedConn) Send(ctx context.Context, msg []byte) error {
	n := c.sends.Add(1)
	if c.failSend != 0 && n == c.failSend {
		return errors.New("injected send failure")
	}
	if c.delayAt != 0 && n == c.delayAt {
		select {
		case <-time.After(c.delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return c.Conn.Send(ctx, msg)
}

func (c *shapedConn) Recv(ctx context.Context) ([]byte, error) {
	for {
		rctx, cancel := ctx, context.CancelFunc(func() {})
		if c.dieAfter > 0 {
			c.started.CompareAndSwap(0, time.Now().UnixNano())
			rctx, cancel = context.WithDeadline(ctx, time.Unix(0, c.started.Load()).Add(c.dieAfter))
		}
		m, err := c.Conn.Recv(rctx)
		cancel()
		if err != nil && ctx.Err() == nil && rctx.Err() != nil {
			return nil, transport.ErrClosed // the connection died on schedule
		}
		if err != nil || c.isPushMsg == nil || !c.isPushMsg(m) {
			return m, err
		}
		n := c.pushes.Add(1)
		if c.endAfter != 0 && n > c.endAfter {
			return nil, transport.ErrClosed
		}
		if c.dropPush != 0 && n == c.dropPush {
			continue
		}
		return m, nil
	}
}

func isFramesPush(m []byte) bool {
	var env protocol.Envelope
	return json.Unmarshal(m, &env) == nil && env.Kind() == "push" && env.Push == protocol.PushFrames
}

// inProcess serves a server with the memstore and no worker, and returns a Dialer for it. wrap
// may disturb the nth connection that is dialed (0 is the sender, 1 the first follower).
func inProcess(t *testing.T, wrap func(n int, c transport.Conn) transport.Conn) Dialer {
	t.Helper()
	srv, err := server.New(server.Config{
		Store: memstore.New(), Workers: -1,
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1, // one principal carries the whole load
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); srv.Close() })
	var n atomic.Int64
	return func(dctx context.Context) (*client.Client, error) {
		a, z := transport.Pipe()
		go func() {
			_ = srv.Serve(ctx, z, server.Principal{ID: "par_l", Account: "acct_l", Display: "L", Via: server.ViaDirect})
		}()
		conn := a
		if wrap != nil {
			conn = wrap(int(n.Add(1))-1, a)
		}
		c := client.New(conn)
		if _, err := c.Initialize(dctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
			return nil, err
		}
		return c, nil
	}
}

func smallFanout(d Dialer) Fanout {
	return Fanout{Dial: d, AgentID: "mock", Followers: 5, Events: 30, Warmup: 5, Interval: 2 * time.Millisecond, Drain: 5 * time.Second}
}

// Every follower receives every event once and in order, and the latency of each delivery is
// recorded from the intended send time.
func TestFanoutDeliversEveryEventToEveryFollower(t *testing.T) {
	res, err := smallFanout(inProcess(t, nil)).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := res.Steady
	if p.Lost != 0 || p.Duplicates != 0 || p.Reordered != 0 || p.Errors != 0 {
		t.Fatalf("faults on a clean run: %+v", p)
	}
	if p.Events != 30 || p.Deliveries != 5*30 || p.Latency.Count() != 5*30 {
		t.Fatalf("events %d, deliveries %d, latencies %d; want 30, 150, 150", p.Events, p.Deliveries, p.Latency.Count())
	}
	if p.Latency.Quantile(0.5) <= 0 || p.Latency.Max() > 5*time.Second {
		t.Fatalf("p50 %v, max %v: not a plausible in-process latency", p.Latency.Quantile(0.5), p.Latency.Max())
	}
	if res.Scenario != "fanout" || res.Params["followers"] != "5" {
		t.Fatalf("scenario %q params %v", res.Scenario, res.Params)
	}
}

// A push that never reaches a follower makes the run invalid: a fast wrong answer is not an
// improvement.
func TestFanoutNoticesAPushThatNeverArrives(t *testing.T) {
	d := inProcess(t, func(n int, c transport.Conn) transport.Conn {
		if n == 2 { // the second follower loses its tenth push
			return &shapedConn{Conn: c, dropPush: 10, isPushMsg: isFramesPush}
		}
		return c
	})
	f := smallFanout(d)
	f.Drain = 300 * time.Millisecond
	res, err := f.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Usable() || res.Steady.Lost+res.Steady.Errors == 0 {
		t.Fatalf("a dropped push went unnoticed: %+v", res.Steady)
	}
}

// A follower whose connection ends is an error of the run, counted on its own, whatever else it
// lost on the way.
func TestFanoutCountsAFollowerWhoseConnectionEnds(t *testing.T) {
	d := inProcess(t, func(n int, c transport.Conn) transport.Conn {
		if n == 1 {
			return &shapedConn{Conn: c, endAfter: 5, isPushMsg: isFramesPush}
		}
		return c
	})
	f := smallFanout(d)
	f.Drain = 300 * time.Millisecond
	res, err := f.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Steady.Errors < 1 || res.Usable() {
		t.Fatalf("a connection that ended went unnoticed: %+v", res.Steady)
	}
}

// A command that fails is counted and the schedule goes on: the run still sends every event.
func TestFanoutCountsAFailedSendAndGoesOn(t *testing.T) {
	d := inProcess(t, func(n int, c transport.Conn) transport.Conn {
		if n == 0 {
			return &shapedConn{Conn: c, failSend: 12}
		}
		return c
	})
	f := smallFanout(d)
	f.Drain = 300 * time.Millisecond
	res, err := f.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if res.Steady.Errors != 1 || res.Steady.Events != 30 {
		t.Fatalf("errors %d events %d, want one counted failure of 30 events", res.Steady.Errors, res.Steady.Events)
	}
	if res.Steady.Lost != 5 { // the one event that was never sent is missing at each of the 5 followers
		t.Fatalf("lost %d, want 5", res.Steady.Lost)
	}
}

// When the server stalls a command, the sends behind it run late, and their latency, taken from
// the intended send time, includes the stall. A generator that waited for the answer before it
// sent the next request would report a clean tail.
func TestFanoutLatencyIncludesAStalledCommand(t *testing.T) {
	const stall = 300 * time.Millisecond
	d := inProcess(t, func(n int, c transport.Conn) transport.Conn {
		if n == 0 { // the sender: stall the 10th request (initialize, create, then messages)
			return &shapedConn{Conn: c, delayAt: 10, delay: stall}
		}
		return c
	})
	res, err := smallFanout(d).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	p := res.Steady
	if p.MaxScheduleLag < stall*8/10 {
		t.Fatalf("max schedule lag %v: the stall of %v did not show", p.MaxScheduleLag, stall)
	}
	if p.Latency.Max() < stall*8/10 {
		t.Fatalf("max latency %v: the stall of %v was hidden from the latency", p.Latency.Max(), stall)
	}
	// 27 of the 30 measured events were due during the stall; each of them waited for it. Taken
	// from the time they were actually sent, only the stalled one would show it.
	if p50 := p.Latency.Quantile(0.5); p50 < stall/2 {
		t.Fatalf("p50 %v: the events behind the stall must carry its delay, got a clean median", p50)
	}
	if res.Usable() {
		t.Fatal("a run whose generator fell behind its schedule must not be usable for a comparison")
	}
}

func TestFanoutRejectsAnEmptyScenario(t *testing.T) {
	dial := func(context.Context) (*client.Client, error) { return nil, nil }
	for name, f := range map[string]Fanout{
		"no dialer":    {Followers: 1, Events: 1, Interval: time.Millisecond},
		"no followers": {Dial: dial, Events: 1, Interval: time.Millisecond},
		"no events":    {Dial: dial, Followers: 1, Interval: time.Millisecond},
		"no interval":  {Dial: dial, Followers: 1, Events: 1},
	} {
		if _, err := f.Run(t.Context()); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestFanoutFailsWhenAConnectionCannotBeOpened(t *testing.T) {
	good := inProcess(t, nil)
	for name, failAt := range map[string]int{"sender": 1, "first follower": 2, "later follower": 4} {
		var n atomic.Int64
		d := func(ctx context.Context) (*client.Client, error) {
			if int(n.Add(1)) == failAt {
				return nil, errors.New("refused")
			}
			return good(ctx)
		}
		if _, err := smallFanout(d).Run(t.Context()); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	bad := smallFanout(good)
	bad.AgentID = "no-such-agent"
	if _, err := bad.Run(t.Context()); err == nil || !strings.Contains(err.Error(), "create conversation") {
		t.Errorf("an unknown agent must fail the run at the create, got %v", err)
	}
}

func TestFanoutStopsWhenItsContextEnds(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	f := smallFanout(inProcess(t, nil))
	f.Events, f.Interval = 1000, 10*time.Millisecond
	if _, err := f.Run(ctx); err == nil {
		t.Fatal("want an error when the context ends during the run")
	}
}

func TestStampRoundTrip(t *testing.T) {
	at := time.Unix(1700000000, 123)
	seq, got, ok := parseStamp(stamp(7, at))
	if !ok || seq != 7 || !got.Equal(at) {
		t.Fatalf("round trip gave %d %v %v", seq, got, ok)
	}
	for _, bad := range []string{"hello", "lt|", "lt|7", "lt|x|1", "lt|7|y", ""} {
		if _, _, ok := parseStamp(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
}

func TestStampOfIgnoresFramesThatAreNotStamped(t *testing.T) {
	text := func(s string) json.RawMessage {
		b, _ := json.Marshal(protocol.MessageContent{Parts: []protocol.Part{protocol.TextPart(s)}})
		return b
	}
	for name, fr := range map[string]protocol.Frame{
		"not a message":    {Event: protocol.Event{Type: protocol.TypeOutcome, Content: text(stamp(1, time.Now()))}},
		"other text":       {Event: protocol.Event{Type: protocol.TypeMessage, Content: text("hello")}},
		"content not json": {Event: protocol.Event{Type: protocol.TypeMessage, Content: json.RawMessage("not json")}},
		"no parts":         {Event: protocol.Event{Type: protocol.TypeMessage, Content: json.RawMessage(`{"parts":[]}`)}},
	} {
		if _, _, ok := stampOf(fr); ok {
			t.Errorf("%s: must not count as a stamped event", name)
		}
	}
	if seq, _, ok := stampOf(protocol.Frame{Event: protocol.Event{Type: protocol.TypeMessage, Content: text(stamp(3, time.Now()))}}); !ok || seq != 3 {
		t.Fatalf("a stamped message was not read: %d %v", seq, ok)
	}
}

func TestCurrentEnv(t *testing.T) {
	t.Setenv("PROCESSOR_IDENTIFIER", "")
	e := CurrentEnv()
	if e.GoVersion == "" || e.OS == "" || e.GOMAXPROCS < 1 || e.CPU == "" {
		t.Fatalf("incomplete environment: %+v", e)
	}
	t.Setenv("PROCESSOR_IDENTIFIER", "Test CPU")
	if got := CurrentEnv().CPU; got != "Test CPU" {
		t.Fatalf("cpu = %q", got)
	}
}

// A scenario with no Drain set waits for the default; a conversation that cannot be created fails
// the run.
func TestFanoutDefaultsAndCreateFailure(t *testing.T) {
	f := smallFanout(inProcess(t, nil))
	f.Drain = 0
	if _, err := f.Run(t.Context()); err != nil {
		t.Fatalf("default drain: %v", err)
	}
	d := inProcess(t, func(n int, c transport.Conn) transport.Conn {
		if n == 0 {
			return &shapedConn{Conn: c, failSend: 2} // initialize is request 1, create is request 2
		}
		return c
	})
	if _, err := smallFanout(d).Run(t.Context()); err == nil {
		t.Fatal("a failed create must fail the run")
	}
}

// The drain deadline is one deadline for all followers: with several followers that never
// complete, the run still ends after one Drain, not one per follower.
func TestFanoutDrainEndsWhenSeveralFollowersNeverComplete(t *testing.T) {
	d := inProcess(t, func(n int, c transport.Conn) transport.Conn {
		if n >= 1 { // every follower loses its tenth push
			return &shapedConn{Conn: c, dropPush: 10, isPushMsg: isFramesPush}
		}
		return c
	})
	f := smallFanout(d)
	f.Drain = 600 * time.Millisecond
	done := make(chan Result, 1)
	go func() {
		res, _ := f.Run(context.Background())
		done <- res
	}()
	select {
	case res := <-done:
		if res.Steady.Lost == 0 {
			t.Fatalf("followers that lost an event reported none: %+v", res.Steady)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the run did not end within one drain: the deadline must be shared by all followers")
	}
}

// Two runs against one server with one principal are independent: each makes its own
// conversation and its own commands. Fixed command IDs would make the second run replay the
// first run's receipts and deliver nothing.
func TestFanoutRunsOnOneServerAreIndependent(t *testing.T) {
	d := inProcess(t, nil)
	for i := range 2 {
		res, err := smallFanout(d).Run(t.Context())
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		p := res.Steady
		if p.Lost+p.Duplicates+p.Reordered+p.Errors != 0 || p.Deliveries != 5*30 {
			t.Fatalf("run %d is not clean: %+v", i, p)
		}
	}
}

// A command the server rejects is an error of the run, not a silent gap: here a second run reuses
// the command IDs of the first, so the server answers with a rejected receipt.
func TestFanoutCountsARejectedReceipt(t *testing.T) {
	d := inProcess(t, nil)
	f := smallFanout(d)
	f.RunID = "same"
	f.Drain = 300 * time.Millisecond
	if _, err := f.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	res, err := f.Run(t.Context()) // the same IDs, other content
	if err != nil {
		t.Fatal(err)
	}
	if res.Steady.Errors == 0 || res.Usable() {
		t.Fatalf("rejected commands went unnoticed: %+v", res.Steady)
	}
}

// A rejection carries the server's reason, so that a failed run says why.
func TestRejectedKeepsTheServersReason(t *testing.T) {
	r := protocol.Receipt{Disposition: protocol.Rejected, Error: &protocol.Error{Code: protocol.CodeInvalidCommand, Message: "no such agent"}}
	err := rejected("create conversation", r)
	var pe *protocol.Error
	if !errors.As(err, &pe) || pe.Code != protocol.CodeInvalidCommand || !strings.Contains(err.Error(), "create conversation") {
		t.Fatalf("the reason was lost: %v", err)
	}
	if err := rejected("send", protocol.Receipt{Disposition: protocol.Rejected}); err == nil || !strings.Contains(err.Error(), "send") {
		t.Fatalf("a rejection without a reason: %v", err)
	}
}

// A result from a working tree with uncommitted changes cannot be attributed to its commit, so
// the commit says so.
func TestCommitFromBuildSettings(t *testing.T) {
	set := func(kv ...string) []debug.BuildSetting {
		var s []debug.BuildSetting
		for i := 0; i < len(kv); i += 2 {
			s = append(s, debug.BuildSetting{Key: kv[i], Value: kv[i+1]})
		}
		return s
	}
	for name, c := range map[string]struct {
		in   []debug.BuildSetting
		want string
	}{
		"clean":               {set("vcs.revision", "abc", "vcs.modified", "false"), "abc"},
		"modified":            {set("vcs.revision", "abc", "vcs.modified", "true"), "abc-dirty"},
		"no modified setting": {set("vcs.revision", "abc"), "abc"},
		"no revision":         {set("vcs.modified", "true"), ""},
		"nothing":             {nil, ""},
	} {
		if got := commitFrom(c.in); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
