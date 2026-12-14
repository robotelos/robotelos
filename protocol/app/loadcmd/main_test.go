// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/loadtest"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/serve"
)

var smallRun = []string{"--scenario", "fanout", "--followers", "3", "--events", "20", "--warmup", "3", "--interval", "2ms"}

// A run writes the result as JSON to stdout and, on request, the benchmark line to a file, and
// exits 0.
func TestRunWritesTheResult(t *testing.T) {
	bench := filepath.Join(t.TempDir(), "load.txt")
	var out, errb bytes.Buffer
	if code := run(append(smallRun, "--bench", bench), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var got struct {
		Scenario string
		Steady   struct{ Events, Deliveries int64 }
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out.String())
	}
	if got.Scenario != "fanout" || got.Steady.Events != 20 || got.Steady.Deliveries != 3*20 {
		t.Fatalf("result: %+v", got)
	}
	b, err := os.ReadFile(bench)
	if err != nil || !strings.HasPrefix(string(b), "BenchmarkLoad/fanout/") {
		t.Fatalf("benchmark file: %q, %v", b, err)
	}
}

// An objective that the run misses is a failure of the run: the exit code says so, and the
// reason is on stderr. Nothing else decides pass or fail.
func TestRunFailsWhenItMissesTheObjective(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(append(smallRun, "--slo-p99", "1ns"), &out, &errb); code != 1 {
		t.Fatalf("exit %d, want 1 for a missed p99 objective", code)
	}
	if !strings.Contains(errb.String(), "p99") {
		t.Fatalf("stderr does not name the objective: %q", errb.String())
	}
	out.Reset()
	errb.Reset()
	if code := run(append(smallRun, "--slo-p99", "1m"), &out, &errb); code != 0 {
		t.Fatalf("exit %d, want 0 for a generous objective: %s", code, errb.String())
	}
}

func TestRunRejectsBadArguments(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		code int
		text string
	}{
		"unknown scenario": {[]string{"--scenario", "nope"}, 2, `robotelos-load: unknown scenario "nope"`},
		"unknown flag":     {[]string{"--bogus"}, 2, "robotelos-load: unknown flag: --bogus"},
		"no followers":     {[]string{"--scenario", "fanout", "--followers", "0"}, 2, "robotelos-load: scenario fanout: --followers must be at least 1"},
		"bad bench path":   {append(append([]string{}, smallRun...), "--bench", filepath.Join(t.TempDir(), "no", "such", "dir", "x.txt")), 1, "write benchmark file"},
	} {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != c.code || !strings.Contains(errb.String(), c.text) {
			t.Errorf("%s: exit %d, want %d and %q: %s", name, code, c.code, c.text, errb.String())
		}
	}
}

func resultWith(mod func(*loadtest.Phase)) loadtest.Result {
	// a tail: the median is 1 ms, p99 is 100 ms
	h := loadtest.NewHistogram()
	for range 95 {
		h.Record(time.Millisecond)
	}
	for range 5 {
		h.Record(100 * time.Millisecond)
	}
	p := loadtest.Phase{Events: 1, Deliveries: 1, Latency: h}
	mod(&p)
	return loadtest.Result{Scenario: "fanout", Steady: p}
}

// What fails a run: a lost, repeated or reordered event, an error, or a missed objective. A
// generator that fell behind only warns.
func TestVerdict(t *testing.T) {
	cases := []struct {
		name     string
		mod      func(*loadtest.Phase)
		slo      time.Duration
		wantCode int
		wantText string
	}{
		{"clean", func(*loadtest.Phase) {}, 0, 0, ""},
		{"lost", func(p *loadtest.Phase) { p.Lost = 1 }, 0, 1, "lost 1"},
		{"duplicate", func(p *loadtest.Phase) { p.Duplicates = 2 }, 0, 1, "duplicates 2"},
		{"reordered", func(p *loadtest.Phase) { p.Reordered = 3 }, 0, 1, "reordered 3"},
		{"error", func(p *loadtest.Phase) { p.Errors = 4 }, 0, 1, "errors 4"},
		{"objective missed", func(*loadtest.Phase) {}, 50 * time.Millisecond, 1, "p99"},
		{"objective met", func(*loadtest.Phase) {}, time.Second, 0, ""},
		{"generator behind: warns, does not fail", func(p *loadtest.Phase) { p.MaxScheduleLag = 50 * time.Millisecond }, 0, 0, "behind its schedule"},
	}
	for _, c := range cases {
		var errb bytes.Buffer
		if got := verdict(resultWith(c.mod), c.slo, &errb); got != c.wantCode {
			t.Errorf("%s: exit %d, want %d (%s)", c.name, got, c.wantCode, errb.String())
		}
		if !strings.Contains(errb.String(), c.wantText) {
			t.Errorf("%s: stderr %q lacks %q", c.name, errb.String(), c.wantText)
		}
	}
}

// Without --url a transport runs against a server the tool starts on loopback, so the cost of
// each binding can be compared without a deployment.
func TestRunOverEachTransportOnLoopback(t *testing.T) {
	for _, tr := range []string{"ws", "grpc", "sse"} {
		var out, errb bytes.Buffer
		if code := run(append(smallRun, "--transport", tr), &out, &errb); code != 0 {
			t.Errorf("%s: exit %d: %s", tr, code, errb.String())
			continue
		}
		var got struct {
			Steady struct{ Deliveries, Lost int64 }
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Steady.Deliveries != 3*20 || got.Steady.Lost != 0 {
			t.Errorf("%s: %v %+v", tr, err, got)
		}
	}
}

// With --url the tool dials a deployed server. The token comes from the environment and is never
// a flag, so it does not land in a shell history or a process list.
func TestRunAgainstAnExternalServer(t *testing.T) {
	l := startServer(t, "ext-token")
	t.Setenv(tokenEnv, "ext-token")
	var out, errb bytes.Buffer
	if code := run(append(smallRun, "--transport", "ws", "--url", l.WebSocketURL), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	for tr, addr := range map[string]string{"grpc": l.GRPCAddr, "sse": l.SSEURL} { // the right binding is dialed
		out.Reset()
		errb.Reset()
		if code := run(append(smallRun, "--transport", tr, "--url", addr), &out, &errb); code != 0 {
			t.Fatalf("%s: exit %d: %s", tr, code, errb.String())
		}
	}
	t.Setenv(tokenEnv, "wrong")
	out.Reset()
	errb.Reset()
	if code := run(append(smallRun, "--transport", "ws", "--url", l.WebSocketURL), &out, &errb); code != 1 {
		t.Fatalf("a wrong token must fail the run, exit %d", code)
	}
}

func TestRunNeedsATokenForAnExternalServer(t *testing.T) {
	t.Setenv(tokenEnv, "")
	var out, errb bytes.Buffer
	if code := run(append(smallRun, "--transport", "ws", "--url", "ws://127.0.0.1:1/v1/ws"), &out, &errb); code != 2 || !strings.Contains(errb.String(), tokenEnv) {
		t.Fatalf("exit %d, stderr %q: want 2 and the name of the variable", code, errb.String())
	}
	t.Setenv(tokenEnv, "some-token") // so that the url, and not the token, is what is refused
	errb.Reset()
	if code := run(append(smallRun, "--transport", "pipe", "--url", "x"), &out, &errb); code != 2 || !strings.Contains(errb.String(), "--url does not apply to the in-process pipe") {
		t.Fatalf("a url for the in-process pipe must be refused, exit %d: %s", code, errb.String())
	}
	errb.Reset()
	if code := run(append(smallRun, "--transport", "carrier-pigeon"), &out, &errb); code != 2 || !strings.Contains(errb.String(), `unknown transport "carrier-pigeon"`) {
		t.Fatalf("an unknown transport must be refused, exit %d: %s", code, errb.String())
	}
}

// startServer serves all three transports on loopback with one token.
func startServer(t *testing.T, token string) *serve.Listener {
	t.Helper()
	srv, _, err := newServer(nil)
	if err != nil {
		t.Fatal(err)
	}
	l, err := serve.Start(srv, serve.Config{
		HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0",
		Tokens: map[string]server.Principal{token: {ID: "par_x", Account: "acct_x", Display: "X"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close(); srv.Close() })
	return l
}

// Each scenario is a strategy behind --scenario: the same flags, transports and verdict apply to
// all of them.
func TestRunEachScenario(t *testing.T) {
	cases := []struct {
		args       []string
		scenario   string
		deliveries int64
	}{
		{[]string{"--scenario", "fanout", "--followers", "3", "--events", "10", "--warmup", "2", "--interval", "2ms"}, "fanout", 30},
		{[]string{"--scenario", "many", "--conversations", "3", "--followers", "2", "--events", "8", "--warmup", "2", "--interval", "3ms"}, "many-conversations", 48},
		{[]string{"--scenario", "idle", "--followers", "4", "--hold", "50ms"}, "idle", 4},
		{[]string{"--scenario", "reconnect", "--followers", "3", "--before", "3", "--during", "4"}, "reconnect-storm", 15},
	}
	for _, c := range cases {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != 0 {
			t.Errorf("%s: exit %d: %s", c.scenario, code, errb.String())
			continue
		}
		var got struct {
			Scenario string
			Steady   struct{ Deliveries int64 }
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Scenario != c.scenario || got.Steady.Deliveries != c.deliveries {
			t.Errorf("%s: %v %+v, want %d deliveries", c.scenario, err, got, c.deliveries)
		}
	}
}

func TestRunRejectsBadScenarioArguments(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		text string
	}{
		"many without conversations": {[]string{"--scenario", "many", "--conversations", "0"}, "--conversations must be at least 1"},
		"idle with a negative hold":  {[]string{"--scenario", "idle", "--hold", "-1s"}, "--hold cannot be negative"},
		"reconnect without a gap":    {[]string{"--scenario", "reconnect", "--during", "0"}, "--during must be at least 1"},
	} {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != 2 || !strings.Contains(errb.String(), c.text) {
			t.Errorf("%s: exit %d, want 2 and %q: %s", name, code, c.text, errb.String())
		}
	}
}

// --hold reaches the idle scenario: the measured duration of an idle run is the hold.
func TestRunIdleHonoursHold(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"--scenario", "idle", "--followers", "2", "--hold", "80ms"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var got struct {
		Params map[string]string
		Steady struct {
			DurationNS int64 `json:"duration_ns"`
		}
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || got.Steady.DurationNS != int64(80*time.Millisecond) || got.Params["hold"] != "80ms" {
		t.Fatalf("%v %+v", err, got)
	}
}

// A run against a server this process started also says what that server did, in the names its
// dashboard uses, and what the run cost the process.
func TestRunReportsWhatTheServerDid(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(smallRun, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var got struct {
		Server  map[string]float64
		Process struct {
			Goroutines int
			HeapBytes  uint64 `json:"heap_bytes"`
		}
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Server["robotelos.stream.frames"] < 3*20 || got.Server["robotelos.stream.delivery.lag.count"] < 3*20 {
		t.Fatalf("the server's own numbers are missing or too low: %v", got.Server)
	}
	if got.Process.Goroutines < 1 || got.Process.HeapBytes == 0 {
		t.Fatalf("process numbers missing: %+v", got.Process)
	}
}

// Against a server in another process there are no server numbers to read here, and the result
// says nothing rather than something false; the process numbers are the generator's own.
func TestRunAgainstAnExternalServerHasNoServerSection(t *testing.T) {
	l := startServer(t, "ext-token")
	t.Setenv(tokenEnv, "ext-token")
	var out, errb bytes.Buffer
	if code := run(append(smallRun, "--transport", "ws", "--url", l.WebSocketURL), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if _, has := got["server"]; has {
		t.Fatalf("a result for an external server must not carry server numbers: %s", got["server"])
	}
	if _, has := got["process"]; !has {
		t.Fatal("the generator's own cost belongs in every result")
	}
}

// --cpuprofile, --mutexprofile and --memprofile write pprof files for the run, so that a number can
// be explained as well as compared. A pprof file is gzip data.
func TestRunWritesProfiles(t *testing.T) {
	dir := t.TempDir()
	cpu, mutex, mem := filepath.Join(dir, "cpu.pprof"), filepath.Join(dir, "mutex.pprof"), filepath.Join(dir, "mem.pprof")
	var out, errb bytes.Buffer
	args := append(append([]string{}, smallRun...), "--cpuprofile", cpu, "--mutexprofile", mutex, "--memprofile", mem)
	if code := run(args, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	for _, p := range []string{cpu, mutex, mem} {
		b, err := os.ReadFile(p)
		if err != nil || len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
			t.Errorf("%s is not a pprof (gzip) file: %v, %d bytes", filepath.Base(p), err, len(b))
		}
	}
}

func TestRunFailsWhenAProfileCannotBeWritten(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "no", "such", "dir", "p.pprof")
	for _, flag := range []string{"--cpuprofile", "--mutexprofile", "--memprofile"} {
		var out, errb bytes.Buffer
		if code := run(append(append([]string{}, smallRun...), flag, bad), &out, &errb); code != 1 {
			t.Errorf("%s: exit %d, want 1: %s", flag, code, errb.String())
		}
	}
}

// A server in another process exports Prometheus text; the tool reads it before and after the
// run and reports the difference.
func TestRunReadsAnExternalServersMetrics(t *testing.T) {
	l := startServer(t, "ext-token")
	t.Setenv(tokenEnv, "ext-token")
	var scrapes atomic.Int64
	m := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := scrapes.Add(1) // the first scrape is before the run, the second after it
		_, _ = fmt.Fprintf(w, "# TYPE robotelos_stream_frames_total counter\nrobotelos_stream_frames_total{transport=\"ws\"} %d\nrobotelos_unchanged 5\n", 10+50*(n-1))
	}))
	t.Cleanup(m.Close)
	var out, errb bytes.Buffer
	if code := run(append(smallRun, "--transport", "ws", "--url", l.WebSocketURL, "--metrics-url", m.URL), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var got struct{ Server map[string]float64 }
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Server["robotelos_stream_frames_total"] != 50 {
		t.Fatalf("server numbers: %v, want a change of 50 in frames", got.Server)
	}
	if _, has := got.Server["robotelos_unchanged"]; has {
		t.Fatalf("a metric that did not move must not be reported: %v", got.Server)
	}
}

func TestRunFailsWhenTheMetricsEndpointIsDown(t *testing.T) {
	l := startServer(t, "ext-token")
	t.Setenv(tokenEnv, "ext-token")
	var out, errb bytes.Buffer
	if code := run(append(smallRun, "--transport", "ws", "--url", l.WebSocketURL, "--metrics-url", "http://127.0.0.1:1/metrics"), &out, &errb); code != 1 {
		t.Fatalf("exit %d, want 1: %s", code, errb.String())
	}
}

// The profiles of a server in another process are fetched and written to the directory.
func TestRunFetchesAnExternalServersProfiles(t *testing.T) {
	l := startServer(t, "ext-token")
	t.Setenv(tokenEnv, "ext-token")
	var asked sync.Map
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.URL.Path+"?"+r.URL.RawQuery, true)
		_, _ = w.Write([]byte{0x1f, 0x8b, 0x08})
	}))
	t.Cleanup(p.Close)
	dir := t.TempDir()
	var out, errb bytes.Buffer
	args := append(append([]string{}, smallRun...), "--transport", "ws", "--url", l.WebSocketURL, "--pprof-url", p.URL, "--pprof-dir", dir, "--pprof-seconds", "2")
	if code := run(args, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	for _, name := range []string{"cpu.pprof", "heap.pprof", "mutex.pprof"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || len(b) < 2 || b[0] != 0x1f {
			t.Errorf("%s: %v %d bytes", name, err, len(b))
		}
	}
	if _, ok := asked.Load("/debug/pprof/profile?seconds=2"); !ok {
		t.Error("the CPU profile was not asked for with the configured seconds")
	}
}

func TestRunRefusesRemoteObservationWithoutAnExternalServer(t *testing.T) {
	t.Setenv(tokenEnv, "some-token") // so that the flags, and not a missing token, are what is refused
	for name, c := range map[string]struct {
		args []string
		text string
	}{
		"metrics for a server the tool started": {[]string{"--metrics-url", "http://x/metrics"}, "--metrics-url and --pprof-url observe the server at --url"},
		"pprof without a directory":             {[]string{"--url", "ws://127.0.0.1:1/v1/ws", "--transport", "ws", "--pprof-url", "http://x"}, "--pprof-url needs --pprof-dir"},
		"pprof for a server the tool started":   {[]string{"--pprof-url", "http://x", "--pprof-dir", t.TempDir()}, "--metrics-url and --pprof-url observe the server at --url"},
		"pprof with no seconds":                 {[]string{"--url", "ws://127.0.0.1:1/v1/ws", "--transport", "ws", "--pprof-url", "http://x", "--pprof-dir", t.TempDir(), "--pprof-seconds", "0"}, "--pprof-seconds must be at least 1"},
	} {
		var out, errb bytes.Buffer
		if code := run(append(append([]string{}, smallRun...), c.args...), &out, &errb); code != 2 || !strings.Contains(errb.String(), c.text) {
			t.Errorf("%s: exit %d, want 2 and %q: %s", name, code, c.text, errb.String())
		}
	}
}
