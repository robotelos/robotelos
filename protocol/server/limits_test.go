// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/transport"
)

// clock is a time source a test moves by hand.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newClock() *clock { return &clock{t: time.Unix(1_800_000_000, 0)} }

// A bucket holds the burst and refills at the rate; what is not used does not pile up beyond the
// burst. When it is empty the answer says how long until the next token.
func TestCommandBucket(t *testing.T) {
	c := newClock()
	l := newPrincipalLimits(20, 100, 10, 20, c.now)
	for i := range 20 {
		if ok, _ := l.allow("a"); !ok {
			t.Fatalf("command %d of the burst of 20 was refused", i+1)
		}
	}
	ok, wait := l.allow("a")
	if ok || wait != 100*time.Millisecond {
		t.Fatalf("the 21st command: ok=%v wait=%v, want refused with 100 ms", ok, wait)
	}
	if ok, _ := l.allow("b"); !ok {
		t.Fatal("another principal shares the bucket of the first")
	}
	c.t = c.t.Add(100 * time.Millisecond)
	if ok, _ := l.allow("a"); !ok {
		t.Fatal("a token was due after 100 ms")
	}
	if ok, _ := l.allow("a"); ok {
		t.Fatal("only one token was due")
	}
	c.t = c.t.Add(time.Hour) // idle for a long time: the bucket is full, not overfull
	granted := 0
	for ; ; granted++ {
		if ok, _ := l.allow("a"); !ok {
			break
		}
	}
	if granted != 20 {
		t.Fatalf("after an hour of idling %d commands were granted, want the burst of 20", granted)
	}
}

func TestCommandRateCanBeSwitchedOff(t *testing.T) {
	l := newPrincipalLimits(20, 100, -1, 0, newClock().now)
	for range 10_000 {
		if ok, _ := l.allow("a"); !ok {
			t.Fatal("a negative rate must not limit")
		}
	}
}

func TestDefaultsAreTwentyPerSecondWithABurstOfForty(t *testing.T) {
	l := newPrincipalLimits(0, 0, 0, 0, newClock().now)
	if l.maxConns != 20 || l.maxSubs != 100 || l.rate != 20 || l.burst != 40 {
		t.Fatalf("defaults: %d connections, %d subscriptions, %v/s, burst %v", l.maxConns, l.maxSubs, l.rate, l.burst)
	}
	if l2 := newPrincipalLimits(0, 0, 5, 0, newClock().now); l2.burst != 10 {
		t.Fatalf("a burst of zero is twice the rate: %v", l2.burst)
	}
	if l3 := newPrincipalLimits(0, 0, 0.2, 0, newClock().now); l3.burst != 1 {
		t.Fatalf("the burst is at least one: %v", l3.burst)
	}
}

func TestConnectionsPerPrincipal(t *testing.T) {
	l := newPrincipalLimits(2, 100, -1, 0, newClock().now)
	for i := range 2 {
		if !l.admit("a") {
			t.Fatalf("connection %d of two is within the limit", i+1)
		}
	}
	if l.admit("a") {
		t.Fatal("a third connection was admitted")
	}
	if !l.admit("b") {
		t.Fatal("the limit of one principal must not count another's connections")
	}
	l.release("a")
	if !l.admit("a") {
		t.Fatal("a released connection did not make room")
	}
	l.release("zz") // never admitted: harmless
	for range 2 {
		l.release("a")
	}
	l.release("b")
	if conns, _ := l.tracked(); conns != 0 {
		t.Fatalf("%d principals still tracked after every connection left", conns)
	}
	unlimited := newPrincipalLimits(-1, 100, -1, 0, newClock().now)
	for range 1000 {
		if !unlimited.admit("a") {
			t.Fatal("a negative limit must not limit")
		}
	}
}

// A principal that has left is forgotten once its bucket is full again, so that the table does
// not grow with every principal that ever connected; one that left with an empty bucket is
// remembered, so that reconnecting is not a way around the rate.
func TestIdleBucketsAreForgottenOnlyWhenFull(t *testing.T) {
	c := newClock()
	l := newPrincipalLimits(20, 100, 10, 20, c.now)
	l.sweepAt = 1 // look for forgettable buckets as soon as there is more than one
	l.admit("spent")
	for range 20 {
		l.allow("spent")
	}
	l.release("spent")
	l.admit("fresh")
	l.allow("fresh")
	l.release("fresh")
	l.admit("x") // a connection opening is what triggers the look
	l.release("x")
	if ok, _ := l.allow("spent"); ok {
		t.Fatal("reconnecting must not refill a bucket that was empty a moment ago")
	}
	c.t = c.t.Add(10 * time.Second) // everything is full again
	l.admit("y1")
	l.release("y1")
	if _, buckets := l.tracked(); buckets > 1 {
		t.Fatalf("%d buckets remembered although every one is full again", buckets)
	}
}

// --- the server ---

func limitCfg(mod func(*Config)) Config {
	cfg := Config{
		Store: memstore.New(), Workers: -1,
		Agents: []AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: &scriptedAgent{}}},
	}
	if mod != nil {
		mod(&cfg)
	}
	return cfg
}

// dial connects a client for p to srv and initializes it.
func dial(t *testing.T, srv *Server, p Principal) (*client.Client, error) {
	t.Helper()
	a, b := transport.Pipe()
	go func() { _ = srv.Serve(context.Background(), b, p) }()
	c := client.New(a)
	t.Cleanup(func() { _ = c.Close() })
	_, err := c.Initialize(context.Background(), protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "t"}})
	return c, err
}

func code(err error) string {
	if pe, ok := errors.AsType[*protocol.Error](err); ok {
		return pe.Code
	}
	return ""
}

// The connection over the limit is answered with the reason and closed; the others are not
// touched, and when one leaves there is room again.
func TestConnectionLimitAnswersTheNewcomerWithTheReason(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, err := New(limitCfg(func(c *Config) { c.MaxConnectionsPerPrincipal = 2 }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		alice, bob := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}, Principal{ID: "par_b", Account: "acct", Via: ViaDirect}
		c1, err := dial(t, srv, alice)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dial(t, srv, alice); err != nil {
			t.Fatal(err)
		}
		_, err = dial(t, srv, alice)
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Code != protocol.CodeLimitExceeded || pe.Message == "" {
			t.Fatalf("the third connection: %v, want limit_exceeded with a message", err)
		}
		if _, err := dial(t, srv, bob); err != nil {
			t.Fatalf("another principal was refused: %v", err)
		}
		_ = c1.Close()
		synctest.Wait()
		if _, err := dial(t, srv, alice); err != nil {
			t.Fatalf("no room after a connection left: %v", err)
		}
	})
}

func TestSubscriptionLimitPerConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, err := New(limitCfg(func(c *Config) { c.MaxSubscriptionsPerConnection = 2; c.CommandRate = -1 }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		c, err := dial(t, srv, Principal{ID: "par_a", Account: "acct", Via: ViaDirect})
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		var convs []string
		for i := range 3 {
			r, err := c.CreateConversation(ctx, fmt.Sprintf("c%d", i), "mock", "t")
			if err != nil || r.ConversationID == "" {
				t.Fatalf("create %d: %+v %v", i, r, err)
			}
			convs = append(convs, r.ConversationID)
		}
		for _, id := range convs[:2] {
			if _, err := c.Subscribe(ctx, id, nil); err != nil {
				t.Fatalf("subscribe within the limit: %v", err)
			}
		}
		if _, err := c.Subscribe(ctx, convs[2], nil); code(err) != protocol.CodeLimitExceeded {
			t.Fatalf("the third subscription: %v, want limit_exceeded", err)
		}
		if _, err := c.Subscribe(ctx, convs[0], nil); err != nil {
			t.Fatalf("subscribing again to a conversation already followed must not count twice: %v", err)
		}
		if err := c.Unsubscribe(ctx, convs[1]); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Subscribe(ctx, convs[2], nil); err != nil {
			t.Fatalf("no room after an unsubscribe: %v", err)
		}
	})
}

// The evidence for rate limiting: a principal that floods is held to its rate and burst, answered
// with rate_limited and a wait that is true, while another principal, working during the flood,
// is never refused. With the limiter off the flood is let through whole, which is what happened
// before.
func TestOneFloodingPrincipalDoesNotStarveAnother(t *testing.T) {
	type outcome struct {
		accepted, limited, bobRefused int
		wait                          time.Duration
	}
	flood := func(t *testing.T, mod func(*Config)) (o outcome) {
		t.Helper()
		synctest.Test(t, func(t *testing.T) {
			srv, err := New(limitCfg(mod))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(srv.Close)
			ctx := context.Background()
			a, err := dial(t, srv, Principal{ID: "par_flood", Account: "acct", Via: ViaDirect})
			if err != nil {
				t.Fatal(err)
			}
			b, err := dial(t, srv, Principal{ID: "par_calm", Account: "acct", Via: ViaDirect})
			if err != nil {
				t.Fatal(err)
			}
			for i := range 200 { // the flood: 200 commands within one instant
				_, err := a.CreateConversation(ctx, fmt.Sprintf("f%d", i), "mock", "flood")
				var pe *protocol.Error
				switch {
				case err == nil:
					o.accepted++
				case errors.As(err, &pe) && pe.Code == protocol.CodeRateLimited:
					o.limited++
					o.wait = time.Duration(pe.RetryAfterMs) * time.Millisecond
					if !pe.Retryable {
						t.Errorf("rate_limited must be retryable")
					}
				default:
					t.Fatalf("flood %d: %v", i, err)
				}
				if i%20 == 0 { // the other principal works during the flood
					if _, err := b.CreateConversation(ctx, fmt.Sprintf("b%d", i), "mock", "calm"); err != nil {
						o.bobRefused++
					}
				}
			}
		})
		return o
	}

	on := flood(t, nil) // the defaults: 20 per second, burst 40
	t.Logf("with the limiter: %+v", on)
	if on.accepted != 40 || on.limited != 160 {
		t.Errorf("the flood: %d accepted, %d limited; want the burst of 40 and 160 refused", on.accepted, on.limited)
	}
	if on.wait < 40*time.Millisecond || on.wait > 60*time.Millisecond {
		t.Errorf("wait %v, want about 50 ms (one token at 20 per second)", on.wait)
	}
	if on.bobRefused != 0 {
		t.Errorf("the calm principal was refused %d times during the flood", on.bobRefused)
	}

	off := flood(t, func(c *Config) { c.CommandRate = -1 })
	t.Logf("without the limiter: %+v", off)
	if off.accepted != 200 || off.limited != 0 {
		t.Errorf("with the limiter off: %d accepted, %d limited; want all 200 let through", off.accepted, off.limited)
	}
}

// The wait the answer names is true: after it the command goes through. The rate is per
// principal, over all its connections, and reading is not limited.
func TestRateLimitIsPerPrincipalAndTheWaitIsTrue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, err := New(limitCfg(func(c *Config) { c.CommandRate = 10; c.CommandBurst = 5 }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		ctx := context.Background()
		p := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
		one, _ := dial(t, srv, p)
		two, _ := dial(t, srv, p) // a second connection of the same principal
		n := 0
		create := func(c *client.Client) error {
			n++
			_, err := c.CreateConversation(ctx, fmt.Sprintf("c%d", n), "mock", "t")
			return err
		}
		for i := range 5 { // the burst is spent across both connections
			c := one
			if i%2 == 1 {
				c = two
			}
			if err := create(c); err != nil {
				t.Fatalf("command %d: %v", i+1, err)
			}
		}
		err = create(one)
		var pe *protocol.Error
		if !errors.As(err, &pe) || pe.Code != protocol.CodeRateLimited {
			t.Fatalf("the sixth command: %v, want rate_limited", err)
		}
		if err := create(two); code(err) != protocol.CodeRateLimited {
			t.Fatalf("the other connection of the same principal shares the bucket: %v", err)
		}
		time.Sleep(time.Duration(pe.RetryAfterMs) * time.Millisecond)
		if err := create(one); err != nil {
			t.Fatalf("after the named wait of %d ms the command was still refused: %v", pe.RetryAfterMs, err)
		}
		// Reading is not a command: a principal at its limit can still read.
		if _, err := one.ReadAfter(ctx, "unknown", protocol.Cursor{}, 10); code(err) == protocol.CodeRateLimited {
			t.Fatal("a read was rate limited")
		}
	})
}

// Every refusal is counted by its reason, so that an operator sees which limit is hit and how
// often, and can tell a limit that is too tight from a client that misbehaves.
func TestRefusalsAreCountedByReason(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reader := sdkmetric.NewManualReader()
		srv, err := New(limitCfg(func(c *Config) {
			c.MaxConnectionsPerPrincipal, c.MaxSubscriptionsPerConnection = 1, 1
			c.CommandRate, c.CommandBurst = 1, 3
			c.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
		}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		ctx := context.Background()
		p := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
		c, err := dial(t, srv, p)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = dial(t, srv, p) // a second connection: refused (connections)
		var convs []string
		for i := range 2 {
			r, err := c.CreateConversation(ctx, fmt.Sprintf("c%d", i), "mock", "t")
			if err != nil {
				t.Fatal(err)
			}
			convs = append(convs, r.ConversationID)
		}
		if _, err := c.Subscribe(ctx, convs[0], nil); err != nil {
			t.Fatal(err)
		}
		_, _ = c.Subscribe(ctx, convs[1], nil)              // refused (subscriptions)
		_, _ = c.CreateConversation(ctx, "c2", "mock", "t") // the third of the burst of three
		_, _ = c.CreateConversation(ctx, "c3", "mock", "t") // refused (commands)
		_, _ = c.CreateConversation(ctx, "c4", "mock", "t") // refused (commands)

		var rm metricdata.ResourceMetrics
		if err := reader.Collect(ctx, &rm); err != nil {
			t.Fatal(err)
		}
		got := map[string]int64{}
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				if m.Name != "robotelos.limit.rejected" {
					continue
				}
				for _, dp := range m.Data.(metricdata.Sum[int64]).DataPoints {
					reason, _ := dp.Attributes.Value("robotelos.reason")
					got[reason.AsString()] += dp.Value
				}
			}
		}
		want := map[string]int64{"connections": 1, "subscriptions": 1, "commands": 2}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("refusals by %s: %d, want %d (all: %v)", k, got[k], v, got)
			}
		}
	})
}

// The same principal ID in another account is another principal: its connections and commands
// are not counted with the first one's.
func TestTheSameIDInAnotherAccountIsAnotherPrincipal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv, err := New(limitCfg(func(c *Config) { c.MaxConnectionsPerPrincipal = 1; c.CommandRate, c.CommandBurst = 1, 1 }))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(srv.Close)
		one, err := dial(t, srv, Principal{ID: "par_a", Account: "acct_1", Via: ViaDirect})
		if err != nil {
			t.Fatal(err)
		}
		two, err := dial(t, srv, Principal{ID: "par_a", Account: "acct_2", Via: ViaDirect})
		if err != nil {
			t.Fatalf("the same ID in another account shares the connection limit: %v", err)
		}
		ctx := context.Background()
		if _, err := one.CreateConversation(ctx, "x1", "mock", "t"); err != nil {
			t.Fatal(err)
		}
		if _, err := two.CreateConversation(ctx, "x2", "mock", "t"); err != nil {
			t.Fatalf("the same ID in another account shares the rate limit: %v", err)
		}
	})
}

// The checks run on every command and every connection, so what they cost is measured:
// go test ./protocol/server -run '^$' -bench 'Allow|Admit' -benchmem

func BenchmarkAllowCommand(b *testing.B) {
	l := newPrincipalLimits(20, 100, 1e9, 1<<30, time.Now) // a bucket that never runs dry: the cost of the check itself
	b.ReportAllocs()
	for b.Loop() {
		l.allow("acct\x00par_a")
	}
}

func BenchmarkAdmitAndRelease(b *testing.B) {
	l := newPrincipalLimits(20, 100, -1, 0, time.Now)
	b.ReportAllocs()
	for b.Loop() {
		l.admit("acct\x00par_a")
		l.release("acct\x00par_a")
	}
}

// With room for one connection, the second is answered with the reason and a message, every time.
func TestSecondConnectionOverALimitOfOneGetsTheReason(t *testing.T) {
	srv, err := New(limitCfg(func(c *Config) { c.MaxConnectionsPerPrincipal = 1 }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	p := Principal{ID: "par_a", Account: "acct", Via: ViaDirect}
	if _, err := dial(t, srv, p); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		_, err := dial(t, srv, p)
		pe, ok := errors.AsType[*protocol.Error](err)
		if !ok || pe.Code != protocol.CodeLimitExceeded || pe.Message == "" {
			t.Fatalf("second connection %d: %v, want limit_exceeded with a message", i, err)
		}
	}
}
