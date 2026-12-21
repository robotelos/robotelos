//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/robotelos/robotelos/faultkit/wait"
	"github.com/robotelos/robotelos/voice/asterisk"
)

// asteriskLab is a real Asterisk that the lab script sets up. The test makes its own bridge and channels.
type asteriskLab struct {
	t                   *testing.T
	ctx                 context.Context
	ari, user, password string
	host                netip.Addr
	http                *http.Client
}

func newAsteriskLab(t *testing.T) *asteriskLab {
	t.Helper()
	ari := os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI")
	if ari == "" {
		t.Skip("set ROBOTELOS_TEST_ASTERISK_ARI to a dedicated Asterisk lab")
	}
	host, err := netip.ParseAddr(os.Getenv("ROBOTELOS_TEST_ASTERISK_RTP_HOST"))
	if err != nil || !host.Is4() {
		t.Fatal("ROBOTELOS_TEST_ASTERISK_RTP_HOST must name a reachable IPv4 address")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 3*time.Minute) // the cleanups still need it
	t.Cleanup(cancel)
	return &asteriskLab{
		t: t, ctx: ctx, ari: ari, host: host, http: &http.Client{Timeout: 5 * time.Second},
		user: os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI_USER"), password: os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI_PASSWORD"),
	}
}

// client is an ARI client for one Stasis application.
func (a *asteriskLab) client(app string) *asterisk.Client {
	a.t.Helper()
	c, err := asterisk.New(a.ari, a.user, a.password, app)
	if err != nil {
		a.t.Fatal(err)
	}
	return c
}

// do sends a request that asterisk.Client has no method for.
func (a *asteriskLab) do(method, path string, query url.Values) {
	a.t.Helper()
	req, err := http.NewRequestWithContext(a.ctx, method, a.ari+path+"?"+query.Encode(), http.NoBody)
	if err != nil {
		a.t.Fatal(err)
	}
	req.SetBasicAuth(a.user, a.password)
	res, err := a.http.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: request failed", method, path)
	}
	_ = res.Body.Close()
	if res.StatusCode > 299 {
		a.t.Fatalf("%s %s: HTTP %d", method, path, res.StatusCode)
	}
}

// stasis is the WebSocket of one application. It collects the channels that entered it.
type stasis struct {
	ws      *websocket.Conn
	mu      sync.Mutex
	entered map[string]bool
}

func (a *asteriskLab) listen(app string) *stasis {
	a.t.Helper()
	base, err := url.Parse(a.ari)
	if err != nil {
		a.t.Fatal(err)
	}
	base.Scheme = "ws"
	base.Path += "/events"
	base.RawQuery = url.Values{"app": {app}}.Encode()
	header := http.Header{}
	req, _ := http.NewRequestWithContext(a.ctx, http.MethodGet, a.ari, http.NoBody)
	req.SetBasicAuth(a.user, a.password)
	header.Set("Authorization", req.Header.Get("Authorization"))
	ws, _, err := websocket.Dial(a.ctx, base.String(), &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		a.t.Fatalf("open the WebSocket of %s: %v", app, err)
	}
	s := &stasis{ws: ws, entered: map[string]bool{}}
	a.t.Cleanup(func() { _ = ws.CloseNow() })
	go func() {
		for {
			_, body, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			var event struct {
				Type    string
				Channel struct{ ID string }
			}
			if json.Unmarshal(body, &event) == nil && event.Type == "StasisStart" {
				s.mu.Lock()
				s.entered[event.Channel.ID] = true
				s.mu.Unlock()
			}
		}
	}()
	return s
}

func (s *stasis) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entered[id]
}

// leg creates an External Media channel in the application of c, with a socket that only listens.
func (a *asteriskLab) leg(c *asterisk.Client, id string) {
	a.t.Helper()
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		a.t.Fatal(err)
	}
	a.t.Cleanup(func() { _ = conn.Close() })
	to := netip.AddrPortFrom(a.host, uint16(conn.LocalAddr().(*net.UDPAddr).Port))
	if err := c.Create(a.ctx, id, to); err != nil {
		a.t.Fatalf("create %s: %v", id, err)
	}
	a.t.Cleanup(func() { _ = c.Remove(context.Background(), id) })
}

// The process lists and removes a leg of an application whose WebSocket has been closed, which sits in a bridge that another
// application made. The channels of the two people stay. A second leg without a row is removed by the search.
func TestTheProcessCleansUpOnTheRealAsterisk(t *testing.T) {
	a := newAsteriskLab(t)
	l := newLab(t)
	binary(t) // build before the legs exist: the build takes time
	suffix := strings.ToLower(rand.Text()[:10])
	installation := "r" + suffix // a random installation: no other lab shares it
	prefix := "rbt-" + installation + "-"
	dead, orphan := prefix+"dead-"+suffix, prefix+"orphan-"+suffix
	people := []string{"a-" + suffix, "b-" + suffix}
	bridge := "bridge-" + suffix

	// The people come in through application B, which stays up. The legs come in through application A, which goes away.
	appA, appB := "lab-a-"+suffix, "lab-b-"+suffix
	clientA, clientB := a.client(appA), a.client(appB)
	wsB, wsA := a.listen(appB), a.listen(appA)
	a.do(http.MethodPost, "/bridges", url.Values{"bridgeId": {bridge}, "type": {"mixing,proxy_media"}})
	t.Cleanup(func() { a.do(http.MethodDelete, "/bridges/"+bridge, nil) })
	for _, id := range people {
		a.leg(clientB, id)
	}
	wait.Eventually(t, "the people in application B", 20*time.Second, func() bool { return wsB.has(people[0]) && wsB.has(people[1]) })
	for _, id := range people {
		if err := clientB.Attach(a.ctx, bridge, id); err != nil {
			t.Fatal(err)
		}
	}
	a.leg(clientA, dead)
	a.leg(clientA, orphan)
	wait.Eventually(t, "both legs in application A", 20*time.Second, func() bool { return wsA.has(dead) && wsA.has(orphan) })
	if err := clientA.Attach(a.ctx, bridge, dead); err != nil {
		t.Fatal(err)
	}
	if err := wsA.ws.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Logf("close the WebSocket of A: %v", err) // the server may have answered the close already
	}

	// Before the process starts: the legs are still there, and the first is still in the bridge. This is what the test is about.
	for _, id := range []string{dead, orphan} {
		if ok, err := clientB.Exists(a.ctx, id); err != nil || !ok {
			t.Fatalf("%s is gone after the WebSocket closed: %v, %v", id, ok, err)
		}
	}
	if members, err := clientB.Members(a.ctx, bridge); err != nil || !slices.Contains(members, dead) {
		t.Fatalf("the first leg is not in the bridge: %q, %v", members, err)
	}

	// The row of the first leg belongs to a dead owner, and its resource is the ID of the leg.
	call := newCall()
	l.openAs("stopped", call, dead)
	l.exec(`UPDATE robotelos_participation_calls SET lease_until = clock_timestamp() - interval '1 second' WHERE call_id = '` + call + `'`)
	// Asterisk itself could drop a leg between the check above and the start of the process, and the test would stay green. Both legs
	// and the first leg in the bridge have to hold at every look for about 3 s, directly before the start.
	for range 10 {
		for _, id := range []string{dead, orphan} {
			if ok, err := clientB.Exists(a.ctx, id); err != nil || !ok {
				t.Fatalf("%s is gone before the start of the process: %v, %v", id, ok, err)
			}
		}
		if members, err := clientB.Members(a.ctx, bridge); err != nil || !slices.Contains(members, dead) {
			t.Fatalf("the first leg left the bridge before the start of the process: %q, %v", members, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	c := l.startReady(t, func(s settings) {
		s[envARIURL], s[envARIUser], s[envARIPassword], s[envInstallation] = a.ari, a.user, a.password, installation
	})
	wait.Eventually(t, "the end of the row", childWait, func() bool { return l.ended() == 1 && l.unfinished() == 0 })
	gone := func(id string) bool {
		ok, err := clientB.Exists(a.ctx, id)
		return err == nil && !ok
	}
	wait.Eventually(t, "both legs removed", childWait, func() bool { return gone(dead) && gone(orphan) })
	wait.Eventually(t, "the path in the metrics", childWait, func() bool {
		visits, _ := c.metric("robotelos_participation_sweep_visits_total", `outcome="cleaned"`)
		removals, _ := c.metric("robotelos_participation_leftovers_removals_total", `result="ok"`)
		return visits >= 1 && removals >= 1
	})
	for _, id := range people {
		if ok, err := clientB.Exists(a.ctx, id); err != nil || !ok {
			t.Errorf("the channel of a person is gone: %s: %v, %v", id, ok, err)
		}
	}
	if members, err := clientB.Members(a.ctx, bridge); err != nil || len(members) != 2 || fmt.Sprint(slices.Sorted(slices.Values(members))) != fmt.Sprint(slices.Sorted(slices.Values(people))) {
		t.Errorf("the bridge holds %q, want the two people: %v", members, err)
	}
	if c.exited() {
		t.Errorf("the process ended with %d; output:\n%s", c.code, c.log())
	}
}
