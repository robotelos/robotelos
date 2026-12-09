// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command robotelos-load drives a load scenario against the delivery path and reports the latency
// from the intended send time to the arrival at every follower, with a check that no event was
// lost, repeated or reordered. Design: docs/architecture/measurement-design.md.
//
// Exit status: 0 when the run is clean and meets its objective; 1 when an event was lost,
// repeated or reordered, a connection failed, an objective was missed, or the run could not be
// carried out; 2 for bad arguments. A run whose generator fell behind its own schedule is
// reported as not usable for a comparison (a warning and "usable": false) but does not fail:
// its numbers are inconclusive, not wrong.
//
// With -out (and so with -suite) the run is recorded (run.json, report.md, all.txt) and the exit
// status is that of the record: 0 pass, 1 fail, 3 incomplete, 4 technical error, 5 cancelled.
// With -judge (which needs -url, -out, a Grafana and an environment) each recorded run is also
// judged by the queries of -stress-dir, asked of Prometheus through Grafana; see judge.go.
// With -accept-baseline the arguments are directories of stored runs, whose baselines are written to
// -stress-dir; no server is asked; see accept.go.
//
// It is a developer tool: it has no parity in the CLI, MCP or UI.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"go.opentelemetry.io/otel/baggage"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/loadtest"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/serve"
	"github.com/robotelos/robotelos/protocol/transport"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// verdict decides the exit status from the result alone.
func verdict(res loadtest.Result, sloP99 time.Duration, stderr io.Writer) int {
	p := res.Steady
	code := 0
	if p.Lost+p.Duplicates+p.Reordered+p.Errors > 0 {
		say(stderr, "FAIL: lost %d, duplicates %d, reordered %d, errors %d\n", p.Lost, p.Duplicates, p.Reordered, p.Errors)
		code = 1
	}
	if got := p.Latency.Quantile(0.99); sloP99 > 0 && got > sloP99 {
		say(stderr, "FAIL: p99 %v exceeds the objective %v\n", got, sloP99)
		code = 1
	}
	if p.MaxScheduleLag > loadtest.MaxUsableScheduleLag {
		say(stderr, "WARNING: the generator fell %v behind its schedule; do not compare this run\n", p.MaxScheduleLag)
	}
	return code
}

func appendBench(path string, res loadtest.Result) (err error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = fmt.Errorf("close %s: %w", path, cerr)
		}
	}()
	return res.WriteBench(f)
}

// tokenEnv names the variable that holds the bearer token for an external server. A token is
// never a flag, so it does not land in a shell history or a process list.
const tokenEnv = "ROBOTELOS_LOAD_TOKEN"

// loopbackToken is the token of the server the tool starts itself. It protects nothing: that
// server listens on loopback and holds no data.
const loopbackToken = "robotelos-load-loopback"

var loadPrincipal = server.Principal{ID: "par_load", Account: "acct_load", Display: "Load"}

// newServer builds a server on the memstore with no worker and an agent that never answers, "mock". It
// measures the delivery path without a database. extra are agents beside the mock, for a test.
func newServer(mr *loadtest.MetricsReader, extra ...server.AgentSpec) (*server.Server, metric.MeterProvider, error) {
	var mp metric.MeterProvider // nil selects no metrics
	if mr != nil {
		mp = sdkmetric.NewMeterProvider(sdkmetric.WithReader(mr.Reader()))
	}
	srv, err := server.New(server.Config{
		Store: memstore.New(), Workers: -1, MeterProvider: mp,
		// The generator drives all its connections and commands as one principal: the limits per
		// principal would measure themselves.
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: append([]server.AgentSpec{{ID: loadtest.MockAgent, Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}, extra...),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("new server: %w", err)
	}
	return srv, mp, nil
}

// target is what a run measures: how to dial it, how to release it, and, when the server runs in
// this process, how to read its metrics.
type target struct {
	dial    loadtest.Dialer
	close   func()
	metrics loadtest.Snapshotter // nil when there is nothing to read
}

// measure runs a scenario and adds what the server did and what the run cost this process.
// Every connection and command of the scenario carries id as the run id baggage member, so that a
// trace search can find the requests of one case. That includes the warm-up events a scenario
// sends itself; the judge's warm-up (judging.begin) runs outside measure and is not tagged. An id
// that a server would ignore is not tagged: a one-line warning goes to warn and the run goes on.
// Server numbers are the change over the whole run, set-up and drain included.
func measure(ctx context.Context, tg *target, r runner, id string, warn io.Writer) (loadtest.Result, error) {
	var before map[string]float64
	if tg.metrics != nil {
		var err error
		if before, err = tg.metrics.Snapshot(ctx); err != nil {
			return loadtest.Result{}, fmt.Errorf("read server metrics: %w", err)
		}
	}
	ctx = withRunID(ctx, id, warn)
	p0 := loadtest.ReadProcess()
	res, err := r.Run(ctx)
	if err != nil {
		return loadtest.Result{}, fmt.Errorf("scenario: %w", err)
	}
	res.Process = loadtest.ReadProcess().Since(p0)
	if tg.metrics != nil {
		after, err := tg.metrics.Snapshot(ctx)
		if err != nil {
			return loadtest.Result{}, fmt.Errorf("read server metrics: %w", err)
		}
		res.Server = loadtest.Delta(before, after)
	}
	return res, nil
}

// openTarget prepares the target for a binding. Without a url it starts a server in this process
// (over a pipe, or on loopback for ws, grpc and sse). The second result is the exit status for
// an error: 2 for bad arguments, 1 otherwise.
func openTarget(transportName, url, metricsURL, token string) (*target, int, error) {
	switch transportName {
	case "pipe", "ws", "grpc", "sse":
	default:
		return nil, 2, fmt.Errorf("unknown transport %q (known: pipe, ws, grpc, sse)", transportName)
	}
	if transportName == "pipe" && url != "" {
		return nil, 2, errors.New("-url does not apply to the in-process pipe")
	}

	if url != "" { // an external server; the url is for the binding that was asked for
		if err := loadtest.CheckTokenTransport(transportName, url); err != nil {
			return nil, 2, err
		}
		tg := &target{dial: dialerFor(transportName, endpoints{ws: url, sse: url, grpc: url}, token), close: func() {}}
		if metricsURL != "" {
			tg.metrics = loadtest.NewScraper(metricsURL)
		}
		return tg, 0, nil
	}
	mr := loadtest.NewMetricsReader()
	srv, mp, err := newServer(mr)
	if err != nil {
		return nil, 1, err
	}
	if transportName == "pipe" {
		ctx, cancel := context.WithCancel(context.Background())
		dial := func(dctx context.Context) (*client.Client, error) {
			a, z := transport.Pipe()
			go func() { _ = srv.Serve(ctx, z, loadPrincipal) }()
			c := client.New(a)
			if _, err := c.Initialize(dctx, protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
				_ = c.Close()
				return nil, fmt.Errorf("initialize: %w", err)
			}
			return c, nil
		}
		return &target{dial: dial, metrics: mr, close: sync.OnceFunc(func() { cancel(); srv.Close() })}, 0, nil
	}
	l, err := serve.Start(srv, serve.Config{
		HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0", MeterProvider: mp,
		Tokens: map[string]server.Principal{loopbackToken: loadPrincipal},
	})
	if err != nil {
		srv.Close()
		return nil, 1, fmt.Errorf("start loopback server: %w", err)
	}
	e := endpoints{ws: l.WebSocketURL, sse: l.SSEURL, grpc: l.GRPCAddr}
	return &target{dial: dialerFor(transportName, e, loopbackToken), metrics: mr, close: sync.OnceFunc(func() { _ = l.Close(); srv.Close() })}, 0, nil
}

// endpoints are where one server can be reached over each binding.
type endpoints struct{ ws, sse, grpc string }

func dialerFor(transportName string, e endpoints, token string) loadtest.Dialer {
	switch transportName {
	case "ws":
		return loadtest.DialWebSocket(e.ws, token)
	case "grpc":
		return loadtest.DialGRPC(e.grpc, token)
	default:
		return loadtest.DialSSE(e.sse, token)
	}
}

// say writes a diagnostic. A failure to write to the terminal has nowhere to be reported.
func say(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }

// params are the numbers the scenarios draw on; each scenario uses the ones it needs.
type params struct {
	followers, conversations, events, warmup, before, during int
	interval, drain, hold                                    time.Duration
	seed                                                     uint64
	agent                                                    string // the agent of the conversations; "" is the mock
}

// runner is a scenario that can be run: the strategy behind -scenario.
type runner interface {
	Run(ctx context.Context) (loadtest.Result, error)
}

// newScenario checks the parameters of a scenario and returns the function that binds it to a
// Dialer, so that bad arguments are refused before a server is started or a connection opened.
func newScenario(name string, p params) (func(loadtest.Dialer) runner, error) {
	need := func(ok bool, what string) error {
		if !ok {
			return fmt.Errorf("scenario %s: %s", name, what)
		}
		return nil
	}
	switch name {
	case "fanout":
		if err := errors.Join(need(p.followers >= 1, "-followers must be at least 1"), need(p.events >= 1, "-events must be at least 1"), need(p.interval > 0, "-interval must be above 0")); err != nil {
			return nil, err
		}
		return func(d loadtest.Dialer) runner {
			return loadtest.Fanout{Dial: d, AgentID: loadtest.AgentOrMock(p.agent), Followers: p.followers, Events: p.events, Warmup: p.warmup, Interval: p.interval, Drain: p.drain, Seed: p.seed}
		}, nil
	case "many":
		if err := errors.Join(need(p.conversations >= 1, "-conversations must be at least 1"), need(p.followers >= 1, "-followers must be at least 1"), need(p.events >= 1, "-events must be at least 1"), need(p.interval > 0, "-interval must be above 0")); err != nil {
			return nil, err
		}
		return func(d loadtest.Dialer) runner {
			return loadtest.ManyConversations{Dial: d, AgentID: loadtest.AgentOrMock(p.agent), Conversations: p.conversations, FollowersPer: p.followers, Events: p.events, Warmup: p.warmup, Interval: p.interval, Drain: p.drain, Seed: p.seed}
		}, nil
	case "idle":
		if err := errors.Join(need(p.followers >= 1, "-followers must be at least 1"), need(p.hold >= 0, "-hold cannot be negative")); err != nil {
			return nil, err
		}
		return func(d loadtest.Dialer) runner {
			return loadtest.Idle{Dial: d, AgentID: loadtest.AgentOrMock(p.agent), Connections: p.followers, Hold: p.hold, Drain: p.drain, Seed: p.seed}
		}, nil
	case "reconnect":
		if err := errors.Join(need(p.followers >= 1, "-followers must be at least 1"), need(p.before >= 0, "-before cannot be negative"), need(p.during >= 1, "-during must be at least 1")); err != nil {
			return nil, err
		}
		return func(d loadtest.Dialer) runner {
			return loadtest.ReconnectStorm{Dial: d, AgentID: loadtest.AgentOrMock(p.agent), Followers: p.followers, Before: p.before, During: p.during, Drain: p.drain, Seed: p.seed}
		}, nil
	}
	return nil, fmt.Errorf("unknown scenario %q (known: fanout, many, idle, reconnect)", name)
}

// checkRemoteFlags refuses the flags that observe a server in another process when there is none
// to observe, or when they are incomplete. It returns the exit status, 0 for fine.
func checkRemoteFlags(url, metricsURL, pprofURL, pprofDir string, pprofSeconds int, stderr io.Writer) int {
	if (metricsURL != "" || pprofURL != "") && url == "" {
		say(stderr, "-metrics-url and -pprof-url observe the server at -url; a server the tool starts itself is read in process\n")
		return 2
	}
	if pprofURL != "" && pprofDir == "" {
		say(stderr, "-pprof-url needs -pprof-dir, where the profiles are written\n")
		return 2
	}
	if pprofURL != "" && pprofSeconds < 1 {
		say(stderr, "-pprof-seconds must be at least 1\n")
		return 2
	}
	return 0
}

// withRunID returns ctx with id as the baggage member the client sends with every request, next to
// any baggage ctx has. An id that is not valid is not tagged and is warned about.
func withRunID(ctx context.Context, id string, warn io.Writer) context.Context {
	if !protocol.ValidRunID(id) {
		say(warn, "WARNING: run id %q is not valid as a trace tag (1 to %d of A-Z a-z 0-9 . _ -); its requests are not tagged\n", id, protocol.MaxRunIDLen)
		return ctx
	}
	return tagContext(ctx, protocol.RunIDBaggageKey, id, warn)
}

// tagContext sets the baggage member key=value on ctx. When the pair is not a valid member it warns
// and returns ctx unchanged. A valid run id with the run id key is always a valid member; the
// fallback is for a caller that passes anything else.
func tagContext(ctx context.Context, key, value string, warn io.Writer) context.Context {
	m, err := baggage.NewMemberRaw(key, value)
	if err == nil {
		var b baggage.Baggage
		if b, err = baggage.FromContext(ctx).SetMember(m); err == nil {
			return baggage.ContextWithBaggage(ctx, b)
		}
	}
	say(warn, "WARNING: run id %q cannot be tagged: %v\n", value, err)
	return ctx
}
