// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package asterisk

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	prng "math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/mediatest"
	"github.com/robotelos/robotelos/voice/rtp"
)

// TestExternalMediaMixer runs the common media cases with synthetic RTP
// endpoints on an isolated Asterisk instance. The two human stand-ins are
// already bridged when the assistant attaches. SIP signaling and consent are
// covered by later tests.
func TestExternalMediaMixer(t *testing.T) {
	runMediaCases(t, "Asterisk, the assistant is a raw RTP probe", startProbe)
}

// TestExternalMediaMixerWithNativeTransport runs the same cases with the RTP
// transport of the product as the assistant. The humans stay raw probes.
func TestExternalMediaMixerWithNativeTransport(t *testing.T) {
	runMediaCases(t, "Asterisk, the assistant is voice/rtp", startNative)
}

// startFunc starts a party on the socket that the mixer sends to.
type startFunc func(t *testing.T, ctx context.Context, conn *net.UDPConn, peer netip.AddrPort, hz int, ssrc uint32) *mediatest.Endpoint

func startProbe(_ *testing.T, ctx context.Context, conn *net.UDPConn, peer netip.AddrPort, hz int, ssrc uint32) *mediatest.Endpoint {
	return mediatest.Start(ctx, conn, peer, hz, ssrc, conn)
}

// startNative needs no SSRC: the transport chooses its own.
func startNative(t *testing.T, ctx context.Context, conn *net.UDPConn, peer netip.AddrPort, hz int, _ uint32) *mediatest.Endpoint {
	t.Helper()
	transport, err := rtp.New(conn, peer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = transport.Close() })
	if err := transport.Join(ctx); err != nil {
		t.Fatal(err)
	}
	return mediatest.StartTransport(ctx, transport, hz)
}

func runMediaCases(t *testing.T, name string, assistant startFunc) {
	t.Helper()
	mediatest.Run(t, mediatest.Backend{
		Name: name, Version: labVersion(t), Digest: os.Getenv("ROBOTELOS_TEST_ASTERISK_DIGEST"),
		Call: func(t *testing.T) mediatest.Call {
			t.Helper()
			lab := startMixerLab(t)
			a, b := lab.addHumans(t)
			return &mixerCall{Client: lab.client, t: t, lab: lab, a: a, b: b, start: assistant, assistants: map[string]markerEndpoint{}}
		},
	})
}

// TestParticipationOnExternalMediaMixer runs the common cases of consent and
// revocation. The assistant is on the RTP transport of the product.
func TestParticipationOnExternalMediaMixer(t *testing.T) {
	mediatest.RunParticipation(t, mediatest.ParticipationBackend{
		Name: "Asterisk, participation with voice/rtp", Version: labVersion(t), Digest: os.Getenv("ROBOTELOS_TEST_ASTERISK_DIGEST"),
		Call: func(t *testing.T) mediatest.ParticipationCall {
			t.Helper()
			lab := startMixerLab(t)
			a, b := lab.addHumans(t)
			return mediatest.ParticipationCall{
				A: a.Endpoint, B: b.Endpoint, Bridge: lab.bridge,
				Provider: &labProvider{Client: lab.client, t: t, host: lab.host, conns: map[string]*net.UDPConn{}},
			}
		},
	})
}

// labProvider is the lab as a provider of the participation cases. The client
// attaches, removes and observes the assistant channel.
type labProvider struct {
	*Client
	t     *testing.T
	host  netip.Addr
	conns map[string]*net.UDPConn // by resource ID
}

// Create binds the socket first, because the mixer needs its address. The test
// closes it, also when nobody asks for the transport.
func (p *labProvider) Create(ctx context.Context, id string) error {
	conn, destination, err := openLeg(p.t, p.Client, id, p.host)
	if err != nil {
		return err
	}
	p.conns[id] = conn
	return p.Client.Create(ctx, id, destination)
}

// Transport needs Create before it.
func (p *labProvider) Transport(ctx context.Context, id string) (voice.Transport, error) {
	peer, err := p.Peer(ctx, id)
	if err != nil {
		return nil, err
	}
	transport, err := rtp.New(p.conns[id], peer)
	if err != nil {
		return nil, err
	}
	p.t.Cleanup(func() { _ = transport.Close() })
	err = transport.Join(ctx)
	return transport, err
}

// mixerCall is the lab's bridge as a call of the common media cases. The
// client removes and observes the assistant channel.
type mixerCall struct {
	*Client
	t          *testing.T
	lab        mixerLab
	a, b       markerEndpoint
	start      startFunc // of the assistant
	assistants map[string]markerEndpoint
}

func (c *mixerCall) Humans() (a, b *mediatest.Endpoint) { return c.a.Endpoint, c.b.Endpoint }

// Attach repeats both requests for a channel that is already there, as a
// caller does that lost the replies.
func (c *mixerCall) Attach(ctx context.Context, id string, tone int) (*mediatest.Endpoint, error) {
	assistant, again := c.assistants[id]
	if !again {
		assistant = addParty(c.t, ctx, c.lab.client, c.lab.bridge, id, c.lab.host, tone, 3, c.start)
		c.assistants[id] = assistant
		return assistant.Endpoint, nil
	}
	if err := c.Create(ctx, id, assistant.destination); err != nil {
		if exists, lookupErr := c.Exists(ctx, id); lookupErr != nil || !exists {
			return nil, fmt.Errorf("repeat create, exists=%t: %w", exists, errors.Join(err, lookupErr))
		}
	}
	return assistant.Endpoint, c.Client.Attach(ctx, c.lab.bridge, id)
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

// TestMembersShowAnAttachAtOnce: the look after an attach decides whether the audio opens, and it asks only once. The log says how
// long a look before and a look after an attach take together.
func TestMembersShowAnAttachAtOnce(t *testing.T) {
	const attaches = 100
	lab := startMixerLab(t)
	a, b := lab.addHumans(t)
	people := []string{"a-" + lab.suffix, "b-" + lab.suffix}
	looks := make([]time.Duration, 0, attaches)
	for n := range attaches {
		id := fmt.Sprintf("rbt-lab-%s-%d", lab.suffix, n)
		_, destination, err := openLeg(t, lab.client, id, lab.host)
		if err != nil {
			t.Fatal(err)
		}
		if err := lab.client.Create(lab.ctx, id, destination); err != nil {
			t.Fatal(err)
		}
		look := func(want ...string) time.Duration {
			start := time.Now()
			members, err := lab.client.Members(lab.ctx, lab.bridge)
			took := time.Since(start)
			slices.Sort(members)
			slices.Sort(want)
			if err != nil || !slices.Equal(members, want) {
				t.Fatalf("attach %d: in the bridge are %q, want %q: %v", n, members, want, err)
			}
			return took
		}
		before := look(slices.Clone(people)...)
		if err := lab.client.Attach(lab.ctx, lab.bridge, id); err != nil {
			t.Fatal(err)
		}
		looks = append(looks, before+look(append(slices.Clone(people), id)...))
		if err := lab.client.Remove(lab.ctx, id); err != nil {
			t.Fatal(err)
		}
		waitChannelGone(t, lab.ctx, lab.client, id)
	}
	slices.Sort(looks)
	t.Logf("%d attaches, each visible at once; both looks together: median %v, maximum %v", attaches, looks[attaches/2], looks[attaches-1])
	a.hears(t, []int{mediatest.ToneB}, []int{mediatest.ToneA})
	b.hears(t, []int{mediatest.ToneA}, []int{mediatest.ToneB})
}

type mixerLab struct {
	ctx                       context.Context
	client                    *Client
	bridge, suffix, extension string
	host                      netip.Addr
	channels                  <-chan string
}

// labClient returns a client of its own Stasis application on the lab, and the
// address for RTP. It opens nothing there.
func labClient(t *testing.T) (client *Client, host netip.Addr, extension string) {
	t.Helper()
	endpoint := os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI")
	if endpoint == "" {
		t.Skip("set ROBOTELOS_TEST_ASTERISK_ARI to a dedicated Asterisk lab")
	}
	host, err := netip.ParseAddr(os.Getenv("ROBOTELOS_TEST_ASTERISK_RTP_HOST"))
	if err != nil || !host.Is4() || host.IsUnspecified() {
		t.Fatal("ROBOTELOS_TEST_ASTERISK_RTP_HOST must name a reachable IPv4 address")
	}
	extension = fmt.Sprintf("7%010d", prng.Uint32())
	client, err = New(endpoint, os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI_USER"), os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI_PASSWORD"), "lab-"+extension)
	if err != nil {
		t.Fatal(err)
	}
	return client, host, extension
}

func startMixerLab(t *testing.T) mixerLab {
	t.Helper()
	client, host, extension := labClient(t)
	suffix := rand.Text()
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	t.Cleanup(cancel)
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

func labVersion(t *testing.T) string {
	t.Helper()
	client, _, _ := labClient(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var info struct{ System struct{ Version string } }
	if _, err := client.call(ctx, http.MethodGet, []string{"asterisk", "info"}, url.Values{"only": {"system"}}, &info); err != nil {
		t.Fatal(err)
	}
	return info.System.Version
}

func (l mixerLab) addHumans(t *testing.T) (a, b markerEndpoint) {
	t.Helper()
	a = addMarker(t, l.ctx, l.client, l.bridge, "a-"+l.suffix, l.host, mediatest.ToneA, 1)
	b = addMarker(t, l.ctx, l.client, l.bridge, "b-"+l.suffix, l.host, mediatest.ToneB, 2)
	return a, b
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
	drain(t, a, b)
	a.hears(t, []int{550}, []int{350, 850})
	b.hears(t, []int{350}, []int{550, 850})
	assistantID := "assistant-" + l.suffix
	assistant := addMarker(t, l.ctx, l.client, l.bridge, assistantID, l.host, 850, 3)
	drain(t, assistant, a, b)
	assistant.hears(t, []int{350, 550}, []int{850})
	a.hears(t, []int{550, 850}, []int{350})
	b.hears(t, []int{350, 850}, []int{550})

	assistant.Stop()
	if err := l.client.Remove(l.ctx, assistantID); err != nil {
		t.Fatal(err)
	}
	waitChannelGone(t, l.ctx, l.client, assistantID)
	drain(t, a, b)
	a.hears(t, []int{550}, []int{350, 850})
	b.hears(t, []int{350}, []int{550, 850})
}

func drain(t *testing.T, endpoints ...markerEndpoint) {
	t.Helper()
	parties := make([]*mediatest.Endpoint, len(endpoints))
	for i, e := range endpoints {
		parties[i] = e.Endpoint
	}
	if err := mediatest.Drain(parties...); err != nil {
		t.Fatal(err)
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
	*mediatest.Endpoint
	// destination is where the mixer sends audio of an external media channel.
	destination netip.AddrPort
}

func (m markerEndpoint) hears(t *testing.T, present, absent []int) {
	t.Helper()
	if err := m.Hears(present, absent); err != nil {
		t.Fatal(err)
	}
}

func addMarker(t *testing.T, ctx context.Context, client *Client, bridge, id string, host netip.Addr, hz int, ssrc uint32) markerEndpoint {
	t.Helper()
	return addParty(t, ctx, client, bridge, id, host, hz, ssrc, startProbe)
}

// openLeg binds the socket of one leg. The end of the test closes it and removes
// the channel.
func openLeg(t *testing.T, client *Client, id string, host netip.Addr) (conn *net.UDPConn, destination netip.AddrPort, err error) {
	t.Helper()
	conn, err = net.ListenUDP("udp4", nil)
	if err != nil {
		return nil, destination, fmt.Errorf("bind the RTP socket: %w", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := client.Remove(cleanup, id); err != nil {
			t.Errorf("remove lab channel %s: %v", id, err)
		}
	})
	return conn, netip.AddrPortFrom(host, uint16(conn.LocalAddr().(*net.UDPAddr).Port)), nil
}

func addParty(t *testing.T, ctx context.Context, client *Client, bridge, id string, host netip.Addr, hz int, ssrc uint32, start startFunc) markerEndpoint {
	t.Helper()
	conn, destination, err := openLeg(t, client, id, host)
	if err != nil {
		t.Fatal(err)
	}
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
	endpoint := start(t, ctx, conn, peer, hz, ssrc)
	t.Cleanup(endpoint.Stop)
	return markerEndpoint{Endpoint: endpoint, destination: destination}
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
