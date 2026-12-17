// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build xphone_spike

package xphonespike

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emiago/sipgo"
	xphone "github.com/x-phone/xphone-go"
)

// Synthetic passwords of the private lab. They protect nothing.
const (
	alicePassword = "spike-alice-synthetic"
	bobPassword   = "spike-bob-synthetic"
)

// leg is one side of a call: it sends its marker and keeps every frame and digit it receives.
type leg struct {
	name   string
	call   xphone.Call
	mu     sync.Mutex
	frames [][]int16
	dtmf   []string
	ended  chan xphone.EndReason
	stop   context.CancelFunc
	done   sync.WaitGroup
}

func newLeg(name string, c xphone.Call) *leg {
	l := &leg{name: name, call: c, ended: make(chan xphone.EndReason, 1)}
	c.OnEnded(func(r xphone.EndReason) {
		select {
		case l.ended <- r:
		default:
		}
	})
	c.OnDTMF(func(d string) {
		l.mu.Lock()
		l.dtmf = append(l.dtmf, d)
		l.mu.Unlock()
	})
	return l
}

// start reads the decoded audio and, when hz is not zero, sends the marker every 20 ms.
func (l *leg) start(hz int) {
	ctx, cancel := context.WithCancel(context.Background())
	l.stop = cancel
	l.done.Add(1)
	go func() {
		defer l.done.Done()
		reader := l.call.PCMReader()
		for {
			select {
			case <-ctx.Done():
				return
			case frame, ok := <-reader:
				if !ok {
					return
				}
				l.mu.Lock()
				l.frames = append(l.frames, frame)
				l.mu.Unlock()
			}
		}
	}()
	if hz == 0 {
		return
	}
	l.done.Add(1)
	go func() {
		defer l.done.Done()
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		writer := l.call.PCMWriter()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				select {
				case writer <- Tone(hz):
				default:
				}
			}
		}
	}()
}

func (l *leg) halt() {
	if l.stop != nil {
		l.stop()
	}
	l.done.Wait()
}

func (l *leg) snapshot() [][]int16 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([][]int16(nil), l.frames...)
}

// waitMarker polls the received audio until CheckMarker passes, a wrong marker is heard, or the deadline passes.
func (l *leg) waitMarker(present int, absent []int, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		err := CheckMarker(l.snapshot(), present, absent)
		if err == nil || errors.Is(err, ErrWrongMarker) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s: no %d Hz within %v: %w", l.name, present, limit, errors.Join(context.DeadlineExceeded, err))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (l *leg) waitEnded(limit time.Duration) (xphone.EndReason, error) {
	select {
	case r := <-l.ended:
		return r, nil
	case <-time.After(limit):
		return 0, fmt.Errorf("%s: call did not end within %v", l.name, limit)
	}
}

func (l *leg) digits() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.dtmf, "")
}

// station is one phone with its answering behaviour. The extension that Asterisk rings names the behaviour:
// <phone>-<answer|silent|busy|ring|probe>-<marker Hz>. Asterisk puts it into the display name of From.
type station struct {
	name     string
	phone    xphone.Phone
	mu       sync.Mutex
	incoming map[string]chan *leg
	sipLog   io.Writer
	regRport chan int
	ackSeen  chan string
}

func (s *station) legFor(ext string) chan *leg {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch, ok := s.incoming[ext]
	if !ok {
		ch = make(chan *leg, 1)
		s.incoming[ext] = ch
	}
	return ch
}

var userPart = regexp.MustCompile(`sip:([^@;>]+)@`)

func (s *station) answer(c xphone.Call) {
	ext := c.FromName()
	if !strings.Contains(ext, "-") {
		ext = c.To() // the user part of To
		if m := userPart.FindStringSubmatch(ext); m != nil {
			ext = m[1]
		}
	}
	parts := strings.SplitN(ext, "-", 3)
	l := newLeg(s.name+"<"+ext, c)
	behaviour, hz := "", 0
	if len(parts) == 3 {
		behaviour = parts[1]
		hz, _ = strconv.Atoi(parts[2])
	}
	switch behaviour {
	case "answer", "probe":
		if err := c.Accept(); err == nil {
			l.start(hz)
		}
	case "silent":
		if err := c.Accept(); err == nil {
			l.start(0)
		}
	case "busy":
		_ = c.Reject(486, "Busy Here")
	case "ring":
		// Never answers: the caller cancels or times out.
	default:
		_ = c.Reject(404, "Not Found")
	}
	s.legFor(ext) <- l
}

var rportValue = regexp.MustCompile(`rport=([0-9]+)`)

func newStation(t *testing.T, name, password, server, out string) *station {
	t.Helper()
	logFile, err := os.Create(filepath.Join(out, "sip-"+name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = logFile.Close() })
	s := &station{name: name, incoming: map[string]chan *leg{}, sipLog: logFile, regRport: make(chan int, 4), ackSeen: make(chan string, 16)}
	var logMu sync.Mutex
	observer := func(m xphone.SIPMessage) {
		logMu.Lock()
		_ = json.NewEncoder(logFile).Encode(m)
		logMu.Unlock()
		if m.Direction == xphone.SIPInbound && m.IsResponse && m.Method == "REGISTER" && m.StatusCode == 200 {
			if v := rportValue.FindStringSubmatch(m.Headers["Via"]); v != nil {
				port, _ := strconv.Atoi(v[1])
				select {
				case s.regRport <- port:
				default:
				}
			}
		}
		if m.Direction == xphone.SIPInbound && !m.IsResponse && m.Method == "ACK" {
			select {
			case s.ackSeen <- m.CallID:
			default:
			}
		}
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if os.Getenv("XPHONE_SPIKE_DEBUG") != "" {
		logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	s.phone = xphone.New(
		xphone.WithCredentials(name, password, server),
		xphone.WithNAT(),
		// With WithCodecs(CodecPCMU) alone the offer of Dial carried no telephone-event (run 1 of the spike), so
		// RFC 4733 is named explicitly.
		xphone.WithCodecs(xphone.CodecPCMU, xphone.CodecTelephoneEvent),
		xphone.WithDtmfMode(xphone.DtmfRfc4733),
		xphone.WithSIPObserver(observer),
		xphone.WithLogger(logger),
	)
	s.phone.OnIncoming(s.answer)
	return s
}

// ManifestCall is what the capture check expects of one call.
type ManifestCall struct {
	Name      string `json:"name"`
	CallerHz  int    `json:"caller_hz"`
	CalleeHz  int    `json:"callee_hz"`
	CallerRTP int    `json:"caller_rtp"`
	CalleeRTP int    `json:"callee_rtp"`
	ToCallee  string `json:"dtmf_to_callee,omitempty"`
	ToCaller  string `json:"dtmf_to_caller,omitempty"`
	Silent    bool   `json:"callee_silent,omitempty"` // negative control: the callee sends no marker
}

// Manifest is written by TestAsteriskLab and read by TestCaptureEvidence.
type Manifest struct {
	LocalIP  string         `json:"local_ip"`
	Asterisk string         `json:"asterisk"`
	Calls    []ManifestCall `json:"calls"`
	Probe    map[string]any `json:"direct_probe"`
	Cleanup  map[string]any `json:"cleanup"`
}

var audioPort = regexp.MustCompile(`(?m)^m=audio ([0-9]+) `)

func sdpPort(t *testing.T, sdp string) int {
	t.Helper()
	m := audioPort.FindStringSubmatch(sdp)
	if m == nil {
		t.Fatalf("no m=audio line in SDP:\n%s", sdp)
	}
	port, _ := strconv.Atoi(m[1])
	return port
}

func checkPCMU(t *testing.T, c xphone.Call) {
	t.Helper()
	if c.Codec() != xphone.CodecPCMU {
		t.Errorf("negotiated codec %v, want PCMU", c.Codec())
	}
	if !strings.Contains(c.RemoteSDP(), "PCMU/8000") || !strings.Contains(c.LocalSDP(), "PCMU/8000") {
		t.Errorf("SDP without PCMU:\nlocal:\n%s\nremote:\n%s", c.LocalSDP(), c.RemoteSDP())
	}
}

func socketCount() int {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	n := 0
	for _, e := range entries {
		if target, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && strings.HasPrefix(target, "socket:") {
			n++
		}
	}
	return n
}

// TestAsteriskLab runs the cases of #687 against the private Asterisk of scripts/test-xphone-spike.sh.
func TestAsteriskLab(t *testing.T) {
	server := os.Getenv("XPHONE_SPIKE_ASTERISK")
	out := os.Getenv("XPHONE_SPIKE_OUT")
	if server == "" || out == "" {
		t.Skip("XPHONE_SPIKE_ASTERISK and XPHONE_SPIKE_OUT name the lab; scripts/test-xphone-spike.sh sets them")
	}
	manifest := Manifest{Asterisk: server, LocalIP: os.Getenv("XPHONE_SPIKE_LOCAL_IP"), Probe: map[string]any{}, Cleanup: map[string]any{}}
	defer func() {
		data, _ := json.MarshalIndent(manifest, "", "  ")
		if err := os.WriteFile(filepath.Join(out, "manifest.json"), data, 0o644); err != nil {
			t.Error(err)
		}
	}()
	goroutinesBefore, socketsBefore := runtime.NumGoroutine(), socketCount()
	alice := newStation(t, "alice", alicePassword, server, out)
	bob := newStation(t, "bob", bobPassword, server, out)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	ok := t.Run("registration", func(t *testing.T) {
		for _, s := range []*station{alice, bob} {
			if err := s.phone.Connect(ctx); err != nil {
				t.Fatalf("%s: register: %v", s.name, err)
			}
			if s.phone.State() != xphone.PhoneStateRegistered {
				t.Fatalf("%s: state %v after Connect", s.name, s.phone.State())
			}
		}
	})
	if !ok {
		t.FailNow()
	}

	// call places a call, waits for the callee's leg and checks answer, SDP, both markers and DTMF.
	call := func(t *testing.T, caller, callee *station, ext string, callerHz, calleeHz int, others []int, digitIn, digitOut string) (*leg, *leg) {
		t.Helper()
		c, err := caller.phone.Dial(ctx, ext, xphone.WithDialTimeout(10*time.Second))
		if err != nil {
			t.Fatalf("dial %s: %v", ext, err)
		}
		out := newLeg(caller.name+">"+ext, c)
		out.start(callerHz)
		var in *leg
		select {
		case in = <-callee.legFor(ext):
		case <-time.After(5 * time.Second):
			t.Fatalf("%s never saw the call %s", callee.name, ext)
		}
		if c.State() != xphone.StateActive || in.call.State() != xphone.StateActive {
			t.Errorf("dialog states caller=%v callee=%v, want active", c.State(), in.call.State())
		}
		checkPCMU(t, c)
		checkPCMU(t, in.call)
		if err := in.waitMarker(callerHz, append([]int{calleeHz}, others...), 4*time.Second); err != nil {
			t.Errorf("callee hears caller: %v", err)
		}
		if err := out.waitMarker(calleeHz, append([]int{callerHz}, others...), 4*time.Second); err != nil {
			t.Errorf("caller hears callee: %v", err)
		}
		if digitIn != "" {
			if err := c.SendDTMF(digitIn); err != nil {
				t.Errorf("send DTMF %s: %v", digitIn, err)
			}
			if err := in.call.SendDTMF(digitOut); err != nil {
				t.Errorf("send DTMF %s: %v", digitOut, err)
			}
			deadline := time.Now().Add(3 * time.Second)
			for (in.digits() != digitIn || out.digits() != digitOut) && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
			if in.digits() != digitIn || out.digits() != digitOut {
				t.Errorf("DTMF: callee got %q (want %q), caller got %q (want %q)", in.digits(), digitIn, out.digits(), digitOut)
			}
		}
		manifest.Calls = append(manifest.Calls, ManifestCall{
			Name: ext, CallerHz: callerHz, CalleeHz: calleeHz,
			CallerRTP: sdpPort(t, c.LocalSDP()), CalleeRTP: sdpPort(t, in.call.LocalSDP()),
			ToCallee: digitIn, ToCaller: digitOut,
		})
		return out, in
	}
	hangup := func(t *testing.T, ender, other *leg) {
		t.Helper()
		if err := ender.call.End(); err != nil {
			t.Errorf("%s: end: %v", ender.name, err)
		}
		if r, err := ender.waitEnded(5 * time.Second); err != nil || r != xphone.EndedByLocal {
			t.Errorf("%s: ended %v, %v; want local", ender.name, r, err)
		}
		if r, err := other.waitEnded(5 * time.Second); err != nil || r != xphone.EndedByRemote {
			t.Errorf("%s: ended %v, %v; want remote (BYE)", other.name, r, err)
		}
		ender.halt()
		other.halt()
	}
	all := []int{600, 1400, 800, 1600, 1000, 1800, 1200, 2000, 400, 2200, 500, 2400}
	without := func(keep ...int) []int {
		var rest []int
		for _, hz := range all {
			if !strings.Contains(fmt.Sprint(keep), strconv.Itoa(hz)) {
				rest = append(rest, hz)
			}
		}
		return rest
	}

	t.Run("alice_calls_bob_caller_hangs_up", func(t *testing.T) {
		out, in := call(t, alice, bob, "bob-answer-1400", 600, 1400, without(600, 1400), "5", "9")
		// Negative control on real audio: the wrong marker must fail the check.
		if err := CheckMarker(in.snapshot(), 1400, nil); !errors.Is(err, ErrMarkerMissing) {
			t.Errorf("negative control: checking the callee for its own marker gave %v, want ErrMarkerMissing", err)
		}
		if err := CheckMarker(in.snapshot(), 2400, []int{600}); !errors.Is(err, ErrWrongMarker) {
			t.Errorf("negative control: expecting 2400 Hz while 600 Hz plays gave %v, want ErrWrongMarker", err)
		}
		hangup(t, out, in)
	})
	t.Run("bob_calls_alice_callee_hangs_up", func(t *testing.T) {
		out, in := call(t, bob, alice, "alice-answer-800", 1600, 800, without(800, 1600), "", "")
		hangup(t, in, out)
	})
	t.Run("busy_486", func(t *testing.T) {
		_, err := alice.phone.Dial(ctx, "bob-busy-0", xphone.WithDialTimeout(10*time.Second))
		var res *sipgo.ErrDialogResponse
		if err == nil {
			t.Fatal("busy call was answered")
		}
		if !errors.As(err, &res) || res.Res.StatusCode != 486 {
			t.Errorf("busy call failed with %v, want a 486 response", err)
		}
		t.Logf("caller error: %v", err)
	})
	t.Run("cancel_before_answer", func(t *testing.T) {
		dialCtx, stop := context.WithCancel(ctx)
		result := make(chan error, 1)
		go func() {
			_, err := alice.phone.Dial(dialCtx, "bob-ring-cancel", xphone.WithDialTimeout(20*time.Second))
			result <- err
		}()
		var in *leg
		select {
		case in = <-bob.legFor("bob-ring-cancel"):
		case <-time.After(5 * time.Second):
			stop()
			t.Fatal("bob never rang")
		}
		time.Sleep(300 * time.Millisecond) // a provisional response must have reached the caller
		stop()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled dial returned %v", err)
		}
		if r, err := in.waitEnded(5 * time.Second); err != nil || r != xphone.EndedByCancelled {
			t.Errorf("callee ended %v, %v; want cancelled (the caller side sent CANCEL and got 487; see the capture)", r, err)
			_ = in.call.End() // release the call that xphone still holds as ringing
		}
	})
	t.Run("dial_timeout", func(t *testing.T) {
		start := time.Now()
		_, err := alice.phone.Dial(ctx, "bob-ring-timeout", xphone.WithDialTimeout(2*time.Second))
		elapsed := time.Since(start)
		if !errors.Is(err, xphone.ErrDialTimeout) || elapsed > 4*time.Second {
			t.Errorf("dial timeout returned %v after %v, want ErrDialTimeout after about 2 s", err, elapsed)
		}
		in := <-bob.legFor("bob-ring-timeout")
		if r, err := in.waitEnded(5 * time.Second); err != nil || r != xphone.EndedByCancelled {
			t.Errorf("callee ended %v, %v; want cancelled (the caller side sent CANCEL and got 487; see the capture)", r, err)
			_ = in.call.End() // release the call that xphone still holds as ringing
		}
	})
	t.Run("concurrent_calls", func(t *testing.T) {
		pairs := [][2]int{{1000, 1800}, {1200, 2000}, {400, 2200}}
		var wg sync.WaitGroup
		var mu sync.Mutex
		var legs [][2]*leg
		for _, p := range pairs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c, err := alice.phone.Dial(ctx, fmt.Sprintf("bob-answer-%d", p[1]), xphone.WithDialTimeout(10*time.Second))
				if err != nil {
					t.Errorf("concurrent dial %v: %v", p, err)
					return
				}
				out := newLeg(fmt.Sprintf("alice>%d", p[1]), c)
				out.start(p[0])
				in := <-bob.legFor(fmt.Sprintf("bob-answer-%d", p[1]))
				mu.Lock()
				legs = append(legs, [2]*leg{out, in})
				mu.Unlock()
			}()
		}
		wg.Wait()
		if len(legs) != len(pairs) {
			t.Fatalf("%d of %d concurrent calls up", len(legs), len(pairs))
		}
		for _, l := range legs {
			var p [2]int
			for _, q := range pairs {
				if strings.HasSuffix(l[0].name, strconv.Itoa(q[1])) {
					p = q
				}
			}
			if err := l[1].waitMarker(p[0], without(p[0], p[1]), 4*time.Second); err != nil {
				t.Errorf("concurrent %v callee: %v", p, err)
			}
			if err := l[0].waitMarker(p[1], without(p[0], p[1]), 4*time.Second); err != nil {
				t.Errorf("concurrent %v caller: %v", p, err)
			}
			manifest.Calls = append(manifest.Calls, ManifestCall{Name: fmt.Sprintf("bob-answer-%d", p[1]), CallerHz: p[0], CalleeHz: p[1],
				CallerRTP: sdpPort(t, l[0].call.LocalSDP()), CalleeRTP: sdpPort(t, l[1].call.LocalSDP())})
		}
		for i, l := range legs {
			if i%2 == 0 {
				hangup(t, l[0], l[1])
			} else {
				hangup(t, l[1], l[0])
			}
		}
	})
	t.Run("negative_silent_callee_times_out", func(t *testing.T) {
		c, err := alice.phone.Dial(ctx, "bob-silent-0", xphone.WithDialTimeout(10*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		out := newLeg("alice>silent", c)
		out.start(500)
		in := <-bob.legFor("bob-silent-0")
		if err := in.waitMarker(500, nil, 4*time.Second); err != nil {
			t.Errorf("callee hears caller: %v", err)
		}
		// Negative control: the callee sends nothing, so waiting for its marker must fail by timeout.
		err = out.waitMarker(2400, nil, 2*time.Second)
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, ErrMarkerMissing) {
			t.Errorf("waiting for a marker that nobody sends gave %v, want deadline exceeded and missing marker", err)
		}
		t.Logf("negative control (expected failure): %v", err)
		manifest.Calls = append(manifest.Calls, ManifestCall{Name: "bob-silent-0", CallerHz: 500, CalleeHz: 2400, Silent: true,
			CallerRTP: sdpPort(t, c.LocalSDP()), CalleeRTP: sdpPort(t, in.call.LocalSDP())})
		hangup(t, out, in)
	})
	t.Run("direct_probe_contact_port", func(t *testing.T) {
		// Alice calls Bob without Asterisk, at the port that Asterisk saw in Bob's REGISTER (rport).
		var port int
		select {
		case port = <-bob.regRport:
		default:
			t.Fatal("no rport in the answer to Bob's REGISTER")
		}
		host := manifest.LocalIP
		target := fmt.Sprintf("sip:bob-probe-0@%s:%d", host, port)
		manifest.Probe["target"] = target
		for len(bob.ackSeen) > 0 {
			<-bob.ackSeen
		}
		probeCtx, stop := context.WithTimeout(ctx, 8*time.Second)
		defer stop()
		c, err := alice.phone.Dial(probeCtx, target, xphone.WithDialTimeout(8*time.Second))
		manifest.Probe["dial_error"] = fmt.Sprint(err)
		var in *leg
		select {
		case in = <-bob.legFor("bob-probe-0"):
		case <-time.After(3 * time.Second):
		}
		manifest.Probe["bob_received_invite"] = in != nil
		if err != nil {
			t.Logf("probe dial failed: %v", err)
			return
		}
		// The Contact of Bob's 200 OK is read from the capture (tcpdump -A), not from xphone.
		ack := false
		select {
		case <-bob.ackSeen:
			ack = true
		case <-time.After(3 * time.Second):
		}
		manifest.Probe["bob_received_ack"] = ack
		t.Logf("PROBE: Bob received the ACK=%v (the Contact of the 200 OK is in the capture)", ack)
		_ = c.End()
		if in != nil {
			_ = in.call.End()
			in.halt()
		}
	})
	t.Run("cleanup", func(t *testing.T) {
		for _, s := range []*station{alice, bob} {
			if err := s.phone.Disconnect(); err != nil {
				t.Errorf("%s: disconnect: %v", s.name, err)
			}
		}
		deadline := time.Now().Add(45 * time.Second)
		g, sockets := runtime.NumGoroutine(), socketCount()
		for (g > goroutinesBefore+2 || sockets > socketsBefore) && time.Now().Before(deadline) {
			time.Sleep(500 * time.Millisecond)
			g, sockets = runtime.NumGoroutine(), socketCount()
		}
		manifest.Cleanup = map[string]any{"goroutines_before": goroutinesBefore, "goroutines_after": g, "sockets_before": socketsBefore, "sockets_after": sockets}
		t.Logf("cleanup: goroutines %d -> %d, sockets %d -> %d", goroutinesBefore, g, socketsBefore, sockets)
		if g > goroutinesBefore+2 {
			buf := make([]byte, 1<<20)
			n := runtime.Stack(buf, true)
			_ = os.WriteFile(filepath.Join(out, "goroutines-left.txt"), buf[:n], 0o644)
			t.Errorf("goroutines left: %d before, %d after 45 s (stacks in goroutines-left.txt)", goroutinesBefore, g)
		}
		if sockets > socketsBefore {
			t.Errorf("sockets left: %d before, %d after", socketsBefore, sockets)
		}
	})
}
