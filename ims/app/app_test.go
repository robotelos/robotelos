// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

const patience = 10 * time.Second // the longest wait for something that must happen

// logBuffer collects the log of a process that runs in another goroutine.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// process is a running Application Server and the core server that talks to it.
type process struct {
	t      *testing.T
	stop   context.CancelFunc
	status chan int
	health string
	as     netip.AddrPort
	core   *net.UDPConn
	log    *logBuffer
}

func localUDP(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func addrOf(conn *net.UDPConn) netip.AddrPort { return conn.LocalAddr().(*net.UDPAddr).AddrPort() }

func localTCP(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0") //nolint:noctx // a local test listener
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

// start runs the process on free ports. change can replace parts of the environment.
func start(t *testing.T, drain string, change func(*environment)) *process {
	t.Helper()
	p := &process{t: t, status: make(chan int, 1), core: localUDP(t), log: &logBuffer{}}
	freeUDP, freeTCP := localUDP(t), localTCP(t)
	p.as, p.health = addrOf(freeUDP), freeTCP.Addr().String()
	_, _ = freeUDP.Close(), freeTCP.Close()
	settings := map[string]string{
		envListen: p.as.String(), envHost: "as.ims.example", envPeers: "scscf=" + addrOf(p.core).String(), envInsecureUDP: "true",
		envHealthListen: p.health, envDrain: drain,
	}
	env := environment{
		getenv: lookup(settings), listenSIP: listenSIP, listenHealth: listenHealth,
		drain: context.WithTimeout,
		log:   slog.New(slog.NewJSONHandler(p.log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}
	if change != nil {
		change(&env)
	}
	ctx, cancel := context.WithCancel(t.Context())
	p.stop = cancel
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		p.status <- run(ctx, env)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-ended:
		case <-time.After(patience):
			t.Error("the process did not end")
		}
	})
	return p
}

// set replaces one setting.
func (env *environment) set(name, value string) {
	settings := env.getenv
	env.getenv = func(key string) string {
		if key == name {
			return value
		}
		return settings(key)
	}
}

func (p *process) wait() int {
	p.t.Helper()
	select {
	case status := <-p.status:
		return status
	case <-time.After(patience):
		p.t.Fatal("the process did not end")
		return -1
	}
}

// get returns 0 while nothing answers.
func (p *process) get(path string) (int, string) {
	p.t.Helper()
	client := http.Client{Timeout: patience, Transport: &http.Transport{DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(p.t.Context(), http.MethodGet, "http://"+p.health+path, http.NoBody)
	if err != nil {
		p.t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, ""
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		p.t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func (p *process) untilReadyz(want int) {
	p.t.Helper()
	deadline := time.Now().Add(patience)
	for {
		got, _ := p.get("/readyz")
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("/readyz is %d, want %d; log: %s", got, want, p.log)
		}
		time.Sleep(5 * time.Millisecond) // between two looks at a condition
	}
}

func (p *process) ask(packet string) string {
	p.t.Helper()
	if _, err := p.core.WriteToUDPAddrPort([]byte(packet), p.as); err != nil {
		p.t.Fatal(err)
	}
	if err := p.core.SetReadDeadline(time.Now().Add(patience)); err != nil {
		p.t.Fatal(err)
	}
	buf := make([]byte, 65535)
	n, _, err := p.core.ReadFromUDPAddrPort(buf)
	if err != nil {
		p.t.Fatalf("no answer: %v", err)
	}
	return string(buf[:n])
}

func sipRequest(method, uri, headers string) string {
	return method + " " + uri + " SIP/2.0\r\nVia: SIP/2.0/UDP 127.0.0.1;branch=z9hG4bKsecretbranch\r\n" + headers +
		"From: <sip:+4930999@secret.example>;tag=secrettag\r\nTo: <sip:+4930123@secret.example>\r\nCall-ID: secretcall\r\n" +
		"CSeq: 1 " + method + "\r\nContent-Length: 10\r\n\r\nsecretbody"
}

func (p *process) setup() string {
	return sipRequest("INVITE", "sip:+4930123@secret.example", "P-Served-User: <sip:+4930999@secret.example>;sescase=orig\r\n"+
		"Route: <sip:as.ims.example:"+p.port()+";lr>\r\nRoute: <sip:secretmark@scscf;lr>\r\n")
}

func (p *process) port() string {
	_, port, _ := net.SplitHostPort(p.as.String())
	return port
}

func (p *process) options() string { return sipRequest("OPTIONS", "sip:as.ims.example:"+p.port(), "") }

func TestHealthReadinessAndCounters(t *testing.T) {
	p := start(t, "0s", nil)
	p.untilReadyz(http.StatusOK)
	if code, _ := p.get("/healthz"); code != http.StatusOK {
		t.Errorf("/healthz is %d", code)
	}
	if code, _ := p.get("/other"); code != http.StatusNotFound {
		t.Errorf("/other is %d", code)
	}
	if got := p.ask(p.setup()); !strings.HasPrefix(got, "INVITE ") {
		t.Fatalf("call setup came back as %q", got)
	}
	p.ask(p.setup())
	if got := p.ask(p.options()); !strings.HasPrefix(got, "SIP/2.0 200 ") {
		t.Fatalf("status request got %q", got)
	}
	want := "# HELP robotelos_ims_as_messages_total SIP packets by result, direction and method.\n" +
		"# TYPE robotelos_ims_as_messages_total counter\n" +
		"robotelos_ims_as_messages_total{result=\"answered_200\",direction=\"unknown\",method=\"OPTIONS\"} 1\n" +
		"robotelos_ims_as_messages_total{result=\"forwarded_request\",direction=\"originating\",method=\"INVITE\"} 2\n" +
		"# HELP robotelos_ims_as_read_errors_total Failed reads of the SIP socket.\n" +
		"# TYPE robotelos_ims_as_read_errors_total counter\n" +
		"robotelos_ims_as_read_errors_total 0\n"
	// The answer leaves before it is counted, so look until the last one is in.
	deadline := time.Now().Add(patience)
	for {
		code, body := p.get("/metrics")
		if code == http.StatusOK && body == want {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("/metrics is %d\n got: %s\nwant: %s", code, body, want)
		}
		time.Sleep(5 * time.Millisecond) // between two looks at a condition
	}
	p.stop()
	if status := p.wait(); status != 0 {
		t.Errorf("status %d, want 0", status)
	}
}

func TestReadErrorsAreCounted(t *testing.T) {
	m := newMetrics()
	m.ReadError()
	m.ReadError()
	if text := m.text(); !strings.HasSuffix(text, "robotelos_ims_as_read_errors_total 2\n") {
		t.Errorf("metrics %q", text)
	}
}

// The test ends the drain itself, so no look at the process can come too late.
func TestDrainForwardsUntilItsEnd(t *testing.T) {
	asked := make(chan time.Duration, 1)
	end := make(chan context.CancelFunc, 1)
	p := start(t, "10m", func(env *environment) {
		env.drain = func(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
			drained, cancel := context.WithCancel(ctx)
			asked <- d
			end <- cancel
			return drained, cancel
		}
	})
	p.untilReadyz(http.StatusOK)
	p.stop()
	p.untilReadyz(http.StatusServiceUnavailable)
	if code, _ := p.get("/healthz"); code != http.StatusOK {
		t.Errorf("/healthz is %d while stopping", code)
	}
	if got := p.ask(p.setup()); !strings.HasPrefix(got, "INVITE ") {
		t.Errorf("a call setup while stopping came back as %q", got)
	}
	if got := p.ask(p.options()); !strings.HasPrefix(got, "SIP/2.0 503 ") {
		t.Errorf("a status request while stopping got %q", got)
	}
	if d := <-asked; d != 10*time.Minute {
		t.Errorf("the drain lasts %v, want the configured 10m", d)
	}
	select {
	case status := <-p.status:
		t.Fatalf("the process ended with %d before the drain did", status)
	default:
	}
	(<-end)()
	if status := p.wait(); status != 0 {
		t.Errorf("status %d, want 0", status)
	}
	if code, _ := p.get("/healthz"); code != 0 {
		t.Errorf("/healthz still answers with %d", code)
	}
}

func TestTheDrainEndsAfterTheConfiguredTime(t *testing.T) {
	const drain = 200 * time.Millisecond
	p := start(t, drain.String(), nil)
	p.untilReadyz(http.StatusOK)
	stopped := time.Now()
	p.stop()
	if status := p.wait(); status != 0 {
		t.Errorf("status %d, want 0", status)
	}
	if took := time.Since(stopped); took < drain {
		t.Errorf("ended after %v, want at least %v", took, drain)
	}
}

// The stop also closes the connection of a client that sent only half a health request.
func TestTheStopClosesAStalledHealthConnection(t *testing.T) {
	p := start(t, "0s", nil)
	p.untilReadyz(http.StatusOK)
	stalled, err := net.Dial("tcp4", p.health) //nolint:noctx // a local connection
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stalled.Close() }()
	if _, err := io.WriteString(stalled, "GET /healthz HTTP/1.1\r\n"); err != nil {
		t.Fatal(err)
	}
	p.untilReadyz(http.StatusOK) // the server takes connections in order, so it has the stalled one now
	p.stop()
	if status := p.wait(); status != 0 {
		t.Errorf("status %d, want 0", status)
	}
	if err := stalled.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var timeout net.Error
	if _, err := stalled.Read(make([]byte, 1)); err == nil || errors.As(err, &timeout) && timeout.Timeout() {
		t.Errorf("the stalled connection is still open after the end: %v", err)
	}
}

func TestInvalidSettingsEndWith2AndOpenNoSocket(t *testing.T) {
	log, opened := &logBuffer{}, 0
	status := run(t.Context(), environment{
		getenv:       lookup(map[string]string{envHost: "sip:+4930123@secret.example"}),
		listenSIP:    func(netip.AddrPort) (sipSocket, error) { opened++; return nil, errors.New("unexpected") },
		listenHealth: func(string) (net.Listener, error) { opened++; return nil, errors.New("unexpected") },
		log:          slog.New(slog.NewJSONHandler(log, nil)),
	})
	if status != 2 || opened != 0 {
		t.Errorf("status %d with %d sockets, want 2 and none", status, opened)
	}
	for _, name := range []string{envListen, envHost, envPeers, envInsecureUDP} {
		if !strings.Contains(log.String(), name) {
			t.Errorf("the log does not name %s: %s", name, log)
		}
	}
	if strings.Contains(log.String(), "4930123") {
		t.Errorf("the log repeats the value: %s", log)
	}
}

func TestAnOccupiedSIPPortEndsWith1AndIsNeverReady(t *testing.T) {
	var healthOpened bool
	p := start(t, "0s", func(env *environment) {
		occupied := localUDP(t)
		env.set(envListen, addrOf(occupied).String())
		env.listenHealth = func(string) (net.Listener, error) { healthOpened = true; return nil, errors.New("unexpected") }
	})
	if status := p.wait(); status != 1 {
		t.Errorf("status %d, want 1", status)
	}
	// Without the health listener nothing can report readiness.
	if healthOpened {
		t.Error("the health address was opened before the SIP socket")
	}
}

func TestAnOccupiedHealthPortEndsWith1AndFreesTheSIPPort(t *testing.T) {
	p := start(t, "0s", func(env *environment) {
		occupied := localTCP(t)
		env.set(envHealthListen, occupied.Addr().String())
	})
	if status := p.wait(); status != 1 {
		t.Errorf("status %d, want 1", status)
	}
	conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(p.as))
	if err != nil {
		t.Fatalf("the SIP port is still in use: %v", err)
	}
	_ = conn.Close()
}

// brokenSocket fails every read once broken is closed.
type brokenSocket struct {
	broken chan struct{}
}

func (s *brokenSocket) ReadFromUDPAddrPort([]byte) (int, netip.AddrPort, error) {
	<-s.broken
	return 0, netip.AddrPort{}, errors.New("socket is broken")
}

func (s *brokenSocket) WriteToUDPAddrPort(b []byte, _ netip.AddrPort) (int, error) {
	return len(b), nil
}
func (s *brokenSocket) Close() error { return nil }

func TestRepeatedReadErrorsEndWith1(t *testing.T) {
	for name, drain := range map[string]string{"while running": "0s", "while stopping": "10m"} {
		t.Run(name, func(t *testing.T) {
			socket := &brokenSocket{broken: make(chan struct{})}
			p := start(t, drain, func(env *environment) {
				env.listenSIP = func(netip.AddrPort) (sipSocket, error) { return socket, nil }
			})
			p.untilReadyz(http.StatusOK)
			if name == "while stopping" {
				p.stop()
				p.untilReadyz(http.StatusServiceUnavailable)
			}
			close(socket.broken)
			if status := p.wait(); status != 1 {
				t.Errorf("status %d, want 1", status)
			}
		})
	}
}

func TestALostSIPSocketEndsWith1(t *testing.T) {
	sockets := make(chan sipSocket, 1)
	p := start(t, "10m", func(env *environment) {
		env.listenSIP = func(address netip.AddrPort) (sipSocket, error) {
			s, err := listenSIP(address)
			sockets <- s
			return s, err
		}
	})
	p.untilReadyz(http.StatusOK)
	if err := (<-sockets).Close(); err != nil {
		t.Fatal(err)
	}
	if status := p.wait(); status != 1 {
		t.Errorf("status %d, want 1", status)
	}
}

func TestALostHealthListenerEndsWith1(t *testing.T) {
	listeners := make(chan net.Listener, 1)
	p := start(t, "10m", func(env *environment) {
		env.listenHealth = func(address string) (net.Listener, error) {
			l, err := listenHealth(address)
			listeners <- l
			return l, err
		}
	})
	p.untilReadyz(http.StatusOK)
	if err := (<-listeners).Close(); err != nil {
		t.Fatal(err)
	}
	if status := p.wait(); status != 1 {
		t.Errorf("status %d, want 1", status)
	}
}

// Every kind of packet passes while the process and the SIP library log at the lowest level.
func TestTheLogHoldsNoDataOfACall(t *testing.T) {
	before := slog.Default()
	library := &logBuffer{}
	slog.SetDefault(slog.New(slog.NewTextHandler(library, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })

	p := start(t, "0s", nil)
	p.untilReadyz(http.StatusOK)
	for _, packet := range []string{
		"secretgarbage +4930123",
		"INVITE sip:+4930123@secret.example SIP/2.0\r\nsecretheader\r\n\r\n",
		sipRequest("ACK", "sip:+4930123@secret.example", ""),
		"SIP/2.0 200 OK\r\nVia: secretvia\r\nCall-ID: secretcall\r\n\r\n",
	} {
		if _, err := p.core.WriteToUDPAddrPort([]byte(packet), p.as); err != nil {
			t.Fatal(err)
		}
	}
	p.ask(p.setup())
	p.ask(sipRequest("INVITE", "sip:+4930123@secret.example", ""))
	p.ask(sipRequest("INVITE", "sip:+4930123@secret.example", "Max-Forwards: 0\r\n"))
	_, text := p.get("/metrics")
	p.stop()
	p.wait()
	out := p.log.String() + library.String() + text
	if !strings.Contains(p.log.String(), "IMS Application Server") {
		t.Errorf("the log does not say that the server started: %s", p.log)
	}
	for _, forbidden := range []string{"4930", "secret", "sip:", "header", "branch", "parse"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("the output contains %q: %s", forbidden, out)
		}
	}
}
