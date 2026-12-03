// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package diag

import (
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, url string) (int, []byte) {
	t.Helper()
	c := http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// The listener serves the pprof profiles on a loopback address.
func TestServesProfilesOnLoopback(t *testing.T) {
	l, err := Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	base := "http://" + l.Addr()

	code, body := get(t, base+"/debug/pprof/heap")
	if code != http.StatusOK || len(body) < 2 || body[0] != 0x1f || body[1] != 0x8b {
		t.Fatalf("heap: %d, not a gzip pprof (%d bytes)", code, len(body))
	}
	if code, body := get(t, base+"/debug/pprof/goroutine?debug=1"); code != http.StatusOK || !strings.Contains(string(body), "goroutine profile") {
		t.Fatalf("goroutine: %d %.60s", code, body)
	}
	if code, body := get(t, base+"/debug/pprof/profile?seconds=1"); code != http.StatusOK || len(body) < 2 || body[0] != 0x1f {
		t.Fatalf("cpu profile: %d, %d bytes", code, len(body))
	}
	if code, _ := get(t, base+"/debug/pprof/mutex"); code != http.StatusOK {
		t.Fatalf("mutex: %d", code)
	}
	if code, body := get(t, base+"/debug/pprof/"); code != http.StatusOK || !strings.Contains(string(body), "heap") {
		t.Fatalf("index: %d %.60s", code, body)
	}
}

// Nothing else is served, and not the command line: it holds the arguments of the process,
// which can hold a token.
func TestServesNothingElse(t *testing.T) {
	l, err := Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	for _, path := range []string{"/", "/metrics", "/debug/pprof/cmdline", "/debug/vars", "/admin"} {
		if code, _ := get(t, "http://"+l.Addr()+path); code != http.StatusNotFound {
			t.Errorf("%s answered %d, want 404", path, code)
		}
	}
}

// Profiles hold memory and stacks, so an address that reaches other machines is refused unless
// the operator asks for it by name.
func TestRefusesAnAddressThatIsNotLoopback(t *testing.T) {
	for _, addr := range []string{":0", "0.0.0.0:0", "[::]:0", "192.0.2.1:0", "example.com:0"} {
		if l, err := Start(addr); err == nil {
			_ = l.Close()
			t.Errorf("%q was accepted", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0", "localhost:0"} {
		l, err := Start(addr)
		if err != nil {
			if addr == "[::1]:0" {
				t.Logf("no IPv6 loopback here: %v", err)
				continue
			}
			t.Errorf("%q was refused: %v", addr, err)
			continue
		}
		_ = l.Close()
	}
	// Checked without listening: a real wildcard socket makes Windows ask for firewall access.
	if err := CheckAddr(":0", true); err != nil {
		t.Fatalf("AllowRemote did not allow :0: %v", err)
	}
}

// Start must hand AllowRemote to the address check. 192.0.2.1 (TEST-NET-1) is not a local address, so the
// listen call fails without opening a socket: the error shows which side of the check Start stopped on.
func TestStartPassesAllowRemoteToTheAddressCheck(t *testing.T) {
	const addr = "192.0.2.1:0"
	_, err := Start(addr)
	if err == nil || !strings.Contains(err.Error(), "not a loopback address") {
		t.Fatalf("without AllowRemote: got %v, want the loopback refusal", err)
	}
	l, err := Start(addr, AllowRemote())
	if err == nil {
		_ = l.Close() // this host owns 192.0.2.1; the option was honored
		return
	}
	if strings.Contains(err.Error(), "not a loopback address") {
		t.Fatalf("AllowRemote was not passed to the address check: %v", err)
	}
}

func TestRefusesAnAddressThatIsNotAnAddress(t *testing.T) {
	for _, addr := range []string{"", "nonsense", "127.0.0.1", "127.0.0.1:port"} {
		if l, err := Start(addr); err == nil {
			_ = l.Close()
			t.Errorf("%q was accepted", addr)
		}
	}
}

// Mutex contention is sampled while the listener runs and is back to its old setting afterwards.
func TestMutexSamplingFollowsTheListener(t *testing.T) {
	prev := runtime.SetMutexProfileFraction(0) // start from a known state, whatever ran before
	t.Cleanup(func() { runtime.SetMutexProfileFraction(prev) })
	l, err := Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if got := runtime.SetMutexProfileFraction(-1); got != 5 {
		t.Fatalf("fraction %d while running, want 5", got)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if got := runtime.SetMutexProfileFraction(-1); got != 0 {
		t.Fatalf("fraction %d after close, want 0", got)
	}
}

func TestCloseStopsListening(t *testing.T) {
	l, err := Start("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if c, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "tcp", addr); err == nil {
		_ = c.Close()
		t.Fatal("the listener still accepts connections after Close")
	}
	if err := l.Close(); err != nil {
		t.Fatalf("a second Close must be harmless: %v", err)
	}
}

// CheckAddr says whether Start would accept an address, without binding it, so that a
// configuration can be refused at startup with the reason.
func TestCheckAddr(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:6060": true, "localhost:6060": true, "[::1]:6060": true,
		":6060": false, "0.0.0.0:6060": false, "10.1.2.3:6060": false, "nonsense": false, "": false,
	} {
		if err := CheckAddr(addr, false); (err == nil) != ok {
			t.Errorf("CheckAddr(%q, false) = %v, want ok=%v", addr, err, ok)
		}
	}
	if err := CheckAddr(":6060", true); err != nil {
		t.Errorf("a remote address was refused although allowed: %v", err)
	}
	if err := CheckAddr("nonsense", true); err == nil {
		t.Error("an allowed remote setting must not accept something that is not an address")
	}
}
