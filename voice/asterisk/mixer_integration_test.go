// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package asterisk

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	prng "math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestExternalMediaMixer uses three synthetic RTP endpoints on an isolated
// Asterisk instance. The two human stand-ins are already bridged when the
// assistant attaches. SIP signaling and consent are covered by later tests.
func TestExternalMediaMixer(t *testing.T) {
	lab := startMixerLab(t)
	a := addMarker(t, lab.ctx, lab.client, lab.bridge, "a-"+lab.suffix, lab.host, 350, 1)
	b := addMarker(t, lab.ctx, lab.client, lab.bridge, "b-"+lab.suffix, lab.host, 550, 2)
	lab.checkAssistant(t, a, b)
}

func TestSIPCallMixer(t *testing.T) {
	address := os.Getenv("ROBOTELOS_TEST_ASTERISK_SIP")
	if address == "" {
		t.Skip("set ROBOTELOS_TEST_ASTERISK_SIP to the isolated SIP lab listener")
	}
	sip, err := netip.ParseAddrPort(address)
	if err != nil || !sip.Addr().Unmap().IsLoopback() || sip.Port() == 0 {
		t.Fatal("ROBOTELOS_TEST_ASTERISK_SIP must be a loopback address and port")
	}
	lab := startMixerLab(t)
	a := dialLab(t, lab.ctx, sip, lab.extension, "a", 350, 1)
	lab.attachHuman(t)
	b := dialLab(t, lab.ctx, sip, lab.extension, "b", 550, 2)
	lab.attachHuman(t)
	lab.checkAssistant(t, a, b)
}

type mixerLab struct {
	ctx                       context.Context
	client                    *Client
	bridge, suffix, extension string
	host                      netip.Addr
	channels                  <-chan string
}

func startMixerLab(t *testing.T) mixerLab {
	t.Helper()
	endpoint := os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI")
	if endpoint == "" {
		t.Skip("set ROBOTELOS_TEST_ASTERISK_ARI to a dedicated Asterisk lab")
	}
	host, err := netip.ParseAddr(os.Getenv("ROBOTELOS_TEST_ASTERISK_RTP_HOST"))
	if err != nil || !host.Is4() || host.IsUnspecified() {
		t.Fatal("ROBOTELOS_TEST_ASTERISK_RTP_HOST must name a reachable IPv4 address")
	}
	suffix := rand.Text()
	extension := fmt.Sprintf("7%010d", prng.Uint32())
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	t.Cleanup(cancel)
	client, err := New(endpoint, os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI_USER"), os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI_PASSWORD"), "lab-"+extension)
	if err != nil {
		t.Fatal(err)
	}
	channels := startStasis(t, ctx, client)

	bridge := "bridge-" + suffix
	bridgePath := []string{"bridges", bridge}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := client.call(cleanup, http.MethodDelete, bridgePath, nil, nil); err != nil {
			t.Errorf("remove lab bridge: %v", err)
		}
	})
	if _, err := client.call(ctx, http.MethodPost, []string{"bridges"}, url.Values{
		"bridgeId": {bridge}, "type": {"mixing,proxy_media"},
	}, nil); err != nil {
		t.Fatal(err)
	}

	return mixerLab{ctx: ctx, client: client, bridge: bridge, suffix: suffix, extension: extension, host: host, channels: channels}
}

func (l mixerLab) attachHuman(t *testing.T) {
	t.Helper()
	select {
	case channel := <-l.channels:
		if err := l.client.Attach(l.ctx, l.bridge, channel); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SIP endpoint never entered Stasis")
	}
}

func (l mixerLab) checkAssistant(t *testing.T, a, b markerEndpoint) {
	t.Helper()
	drain(t, a.UDPConn, b.UDPConn)
	a.hears(t, []int{550}, []int{350, 850})
	b.hears(t, []int{350}, []int{550, 850})
	assistantID := "assistant-" + l.suffix
	assistant := addMarker(t, l.ctx, l.client, l.bridge, assistantID, l.host, 850, 3)
	drain(t, assistant.UDPConn, a.UDPConn, b.UDPConn)
	assistant.hears(t, []int{350, 550}, []int{850})
	a.hears(t, []int{550, 850}, []int{350})
	b.hears(t, []int{350, 850}, []int{550})

	assistant.cancel()
	if err := l.client.Remove(l.ctx, assistantID); err != nil {
		t.Fatal(err)
	}
	waitChannelGone(t, l.ctx, l.client, assistantID)
	drain(t, a.UDPConn, b.UDPConn)
	a.hears(t, []int{550}, []int{350, 850})
	b.hears(t, []int{350}, []int{550, 850})
}

// drain discards audio queued before a bridge change, so the next phase
// check reads only what the mixer sends after it. The window also lets the
// mixer settle, and runs concurrently for every endpoint.
func drain(t *testing.T, conns ...*net.UDPConn) {
	t.Helper()
	drainFor(t, 300*time.Millisecond, conns...)
}

// hearsDrain is the drain every hears call runs first. It is short because
// hears runs many times per lab context. It is safe only because every source
// that hears looks for keeps sending while it is checked.
const hearsDrain = 150 * time.Millisecond

func drainFor(t *testing.T, window time.Duration, conns ...*net.UDPConn) {
	t.Helper()
	errs := make(chan error, len(conns))
	for _, conn := range conns {
		go func() {
			if err := conn.SetReadDeadline(time.Now().Add(window)); err != nil {
				errs <- fmt.Errorf("drain: set read deadline: %w", err)
				return
			}
			var packet [1500]byte
			for {
				if _, err := conn.Read(packet[:]); err != nil {
					if ne := net.Error(nil); errors.As(err, &ne) && ne.Timeout() {
						errs <- nil
					} else {
						errs <- fmt.Errorf("drain: %w", err)
					}
					return
				}
			}
		}()
	}
	for range conns {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

func startStasis(t *testing.T, ctx context.Context, c *Client) <-chan string {
	t.Helper()
	uri := c.base.JoinPath("events")
	uri.Scheme = "ws" + strings.TrimPrefix(uri.Scheme, "http")
	uri.RawQuery = url.Values{"app": {c.app}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(c.user, c.password)
	ws, _, err := websocket.Dial(ctx, uri.String(), &websocket.DialOptions{HTTPClient: c.http, HTTPHeader: req.Header})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	channels := make(chan string, 8)
	go func() {
		for {
			_, body, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var event struct {
				Type    string
				Channel struct{ ID string }
			}
			if json.Unmarshal(body, &event) == nil && event.Type == "StasisStart" && event.Channel.ID != "" {
				select {
				case channels <- event.Channel.ID:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return channels
}

type markerEndpoint struct {
	*net.UDPConn
	cancel context.CancelFunc
}

func addMarker(t *testing.T, ctx context.Context, client *Client, bridge, id string, host netip.Addr, hz int, ssrc uint32) markerEndpoint {
	t.Helper()
	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	destination := netip.AddrPortFrom(host, uint16(conn.LocalAddr().(*net.UDPAddr).Port))
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := client.Remove(cleanup, id); err != nil {
			t.Errorf("remove lab channel %s: %v", id, err)
		}
	})
	if err := client.Create(ctx, id, destination); err != nil {
		t.Fatal(err)
	}
	peer, err := client.Peer(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Attach(ctx, bridge, id); err != nil {
		t.Fatal(err)
	}
	stream, cancel := context.WithCancel(ctx)
	t.Cleanup(cancel)
	go sendMarker(stream, conn, peer, hz, ssrc)
	return markerEndpoint{UDPConn: conn, cancel: cancel}
}

func sendMarker(ctx context.Context, c *net.UDPConn, peer netip.AddrPort, hz int, ssrc uint32) {
	var packet [12 + 160]byte
	packet[0] = 0x80 // RTP version 2, static PCMU payload type
	binary.BigEndian.PutUint32(packet[8:], ssrc)
	for i := 0; i < 160; i++ {
		packet[12+i] = 0xcc
		if math.Sin(2*math.Pi*float64(hz*i)/8000) < 0 {
			packet[12+i] = 0x4c
		}
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for seq := uint32(0); ; seq++ {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			binary.BigEndian.PutUint16(packet[2:], uint16(seq))
			binary.BigEndian.PutUint32(packet[4:], seq*160)
			if _, err := c.WriteToUDPAddrPort(packet[:], peer); err != nil {
				return
			}
		}
	}
}

// hears drains first, so packets queued before the last bridge change never
// count as evidence for the current phase.
func (m markerEndpoint) hears(t *testing.T, present, absent []int) {
	t.Helper()
	drainFor(t, hearsDrain, m.UDPConn)
	if err := m.SetReadDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	matches := 0
	var packet [1500]byte
	for matches < 3 {
		n, err := m.Read(packet[:])
		if err != nil {
			t.Fatal(fmt.Errorf("expected tones %v without %v: %w", present, absent, err))
		}
		if n != 172 || packet[0] != 0x80 || packet[1]&0x7f != 0 {
			continue
		}
		if tonesMatch(packet[12:n], present, absent) {
			matches++
		} else {
			matches = 0
		}
	}
}

func tonesMatch(pcmu []byte, present, absent []int) bool {
	for _, hz := range present {
		if level(pcmu, hz) < 200 {
			return false
		}
	}
	for _, hz := range absent {
		if level(pcmu, hz) >= 150 {
			return false
		}
	}
	return true
}

func level(pcmu []byte, hz int) float64 {
	var real, imag float64
	for i, value := range pcmu {
		value = ^value
		sample := ((int(value&15)<<3)+132)<<((value>>4)&7) - 132
		if value&0x80 != 0 {
			sample = -sample
		}
		sin, cos := math.Sincos(2 * math.Pi * float64(hz*i) / 8000)
		real += float64(sample) * cos
		imag += float64(sample) * sin
	}
	return math.Hypot(real, imag) / float64(len(pcmu))
}

func waitChannelGone(t *testing.T, ctx context.Context, client *Client, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		exists, err := client.Exists(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !exists {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("assistant resource still present: %v", ctx.Err())
		case <-tick.C:
		}
	}
}
