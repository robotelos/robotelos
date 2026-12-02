// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

package livekit_test

import (
	"context"
	"encoding/json"
	"github.com/livekit/protocol/auth"
	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/voice/datalane"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/livekit/media-sdk"
	"github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
	lkmedia "github.com/livekit/server-sdk-go/v2/pkg/media"
	"github.com/pion/webrtc/v4"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/inference"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
	"github.com/robotelos/robotelos/voice/livekit"
)

// The tests of the LiveKit transport against a real room (level 0 of docs/architecture/voice-e2e-plan.md):
// a real LiveKit server, the real gateway with the real LiveKit transport, a protocol server
// with a mock agent, a fake of the inference gateway, and a person who joins the room as a
// browser would. It needs LiveKit's native media libraries, so it runs in the build container
// against a server given by VOICE_E2E_LIVEKIT_URL (with the key and secret in
// VOICE_E2E_LIVEKIT_KEY and VOICE_E2E_LIVEKIT_SECRET); without them it is skipped.

func goertzel(x []int16, rate, freq float64) float64 {
	w := 2 * math.Pi * freq / rate
	c := 2 * math.Cos(w)
	var s1, s2 float64
	for _, v := range x {
		s := float64(v) + c*s1 - s2
		s2, s1 = s1, s
	}
	return s1*s1 + s2*s2 - c*s1*s2
}

type sink struct {
	mu      sync.Mutex
	samples []int16
	first   time.Time // when the first loud audio arrived
}

func (s *sink) WriteSample(p media.PCM16Sample) error {
	s.mu.Lock()
	if s.first.IsZero() {
		for _, v := range p {
			if v > 1500 || v < -1500 {
				s.first = time.Now()
				break
			}
		}
	}
	s.samples = append(s.samples, []int16(p)...)
	s.mu.Unlock()
	return nil
}
func (s *sink) Close() error { return nil }
func (s *sink) copy() []int16 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int16(nil), s.samples...)
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

// The transport over a real room: the agent's speech arrives on its audio track, and the words of
// both sides arrive as captions. The conversation itself is covered by the specs of the end to end
// suite (voice/scripts/chain-specs).
func TestTheAgentsAudioAndCaptionsReachThePersonInTheRoom(t *testing.T) {
	url, key, secret := e2eEnv(t)
	env := protocoltest.Start(t)
	voiceConv, err := env.Connect(protocoltest.NewPrincipal("par_alice", "acct_1")).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}

	fake := inferencetest.New(t, "secret", "Book a table for two")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	g := gateway.New(gateway.Config{
		LiveKitURL: url, APIKey: key, APISecret: secret, STT: inf, TTS: inf, Quiet: 400 * time.Millisecond,
		NewTransport: func(room string) voice.Transport {
			return livekit.New(livekit.Config{URL: url, APIKey: key, APISecret: secret, Room: room, Identity: "robotelos-agent"})
		},
		OpenConversation: func(context.Context, gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			return voiceConv, nopCloser{}, nil
		},
	})
	t.Cleanup(g.Close)
	started, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: voiceConv.ID(), RobotelosToken: "tok", UserIdentity: "alice", UserName: "Alice"})
	if err != nil {
		t.Fatal(err)
	}

	// The person joins with the token the gateway gave, as a browser would.
	heard := &sink{}
	var capMu sync.Mutex
	final := map[string]string{} // the last final caption of each role
	room := lksdk.NewRoom(&lksdk.RoomCallback{ParticipantCallback: lksdk.ParticipantCallback{
		OnTrackSubscribed: func(tr *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
			if tr.Kind() == webrtc.RTPCodecTypeAudio && rp.Identity() == "robotelos-agent" {
				_, _ = lkmedia.NewPCMRemoteTrack(tr, heard, lkmedia.WithTargetSampleRate(16000))
			}
		},
		OnDataPacket: func(d lksdk.DataPacket, _ lksdk.DataReceiveParams) {
			if up, ok := d.(*lksdk.UserDataPacket); ok && up.Topic == livekit.CaptionTopic {
				var c voice.Caption
				if json.Unmarshal(up.Payload, &c) == nil && c.Final {
					capMu.Lock()
					final[c.Role] = c.Text
					capMu.Unlock()
				}
			}
		},
	}})
	if err := room.JoinWithToken(url, started.UserToken); err != nil {
		t.Fatalf("the person could not join: %v", err)
	}
	defer room.Disconnect()
	mic, err := lkmedia.NewPCMLocalTrack(16000, 1, logger.GetLogger())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := room.LocalParticipant.PublishTrack(mic, &lksdk.TrackPublicationOptions{Name: "mic"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond) // the agent has subscribed to the microphone

	// The person speaks for a second and then is quiet, in real time.
	send := func(pcm []int16) {
		for off := 0; off < len(pcm); off += 320 {
			_ = mic.WriteSample(media.PCM16Sample(pcm[off:min(off+320, len(pcm))]))
			time.Sleep(20 * time.Millisecond)
		}
	}
	send(inferencetest.Tone(1000))
	send(inferencetest.Silence(1500))

	// The person hears the answer: a tone from the fake synthesizer, through Opus and the network.
	loud := func(p []int16) int {
		n := 0
		for _, v := range p {
			if v > 1500 || v < -1500 {
				n++
			}
		}
		return n
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) && loud(heard.copy()) < 6000 {
		time.Sleep(50 * time.Millisecond)
	}
	pcm := heard.copy()
	if loud(pcm) < 6000 {
		t.Fatalf("the person heard only %d loud samples of %d", loud(pcm), len(pcm))
	}
	// Look at the loudest stretch: the track also carries silence around the speech.
	best, bestRMS := 0, 0.0
	for off := 0; off+2000 <= len(pcm); off += 500 {
		var sum float64
		for _, v := range pcm[off : off+2000] {
			sum += float64(v) * float64(v)
		}
		if sum > bestRMS {
			best, bestRMS = off, sum
		}
	}
	win := pcm[best : best+2000]
	if goertzel(win, 16000, 440) < 20*goertzel(win, 16000, 2000) {
		t.Errorf("the agent speech did not arrive as the synthesized tone (440 Hz power %.0f, 2000 Hz power %.0f)", goertzel(win, 16000, 440), goertzel(win, 16000, 2000))
	}

	// Both lines are published as final captions in the room.
	const said, answered = "Book a table for two", "You said: Book a table for two"
	captions := func() (user, agent string) {
		capMu.Lock()
		defer capMu.Unlock()
		return final["user"], final["agent"]
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if user, agent := captions(); user != "" && agent != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if user, agent := captions(); user != said || agent != answered {
		t.Errorf("captions in the room: user %q, agent %q", user, agent)
	}
}

func (s *sink) firstLoud() time.Time { s.mu.Lock(); defer s.mu.Unlock(); return s.first }

func e2eEnv(t *testing.T) (url, key, secret string) {
	t.Helper()
	url, key, secret = os.Getenv("VOICE_E2E_LIVEKIT_URL"), os.Getenv("VOICE_E2E_LIVEKIT_KEY"), os.Getenv("VOICE_E2E_LIVEKIT_SECRET")
	if url == "" {
		t.Skip("VOICE_E2E_LIVEKIT_URL is not set (this test runs in the build container, see voice/README.md)")
	}
	return url, key, secret
}

// When the person leaves the room without any hang-up from outside, the gateway notices it from
// the room and ends the session after the grace. The room itself closes too, because the gateway
// joined as an agent.
func TestTheSessionEndsWhenThePersonLeavesTheRoom(t *testing.T) {
	url, key, secret := e2eEnv(t)
	env := protocoltest.Start(t)
	voiceConv, err := env.Connect(protocoltest.NewPrincipal("par_alice", "acct_1")).Start(env.Context(), "mock", "Call")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	g := gateway.New(gateway.Config{
		LiveKitURL: url, APIKey: key, APISecret: secret, STT: inf, TTS: inf,
		Grace: time.Second, JoinTimeout: time.Minute,
		NewTransport: func(room string) voice.Transport {
			return livekit.New(livekit.Config{URL: url, APIKey: key, APISecret: secret, Room: room, Identity: "robotelos-agent"})
		},
		OpenConversation: func(context.Context, gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			return voiceConv, nopCloser{}, nil
		},
	})
	t.Cleanup(g.Close)
	started, err := g.Start(env.Context(), gateway.StartRequest{ConversationID: voiceConv.ID(), RobotelosToken: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	p := livekit.NewPerson()
	p.Settle = 500 * time.Millisecond
	if err := p.Join(env.Context(), url, started.UserToken); err != nil {
		t.Fatal(err)
	}
	if g.Active() != 1 {
		t.Fatalf("active = %d with the person in the room", g.Active())
	}
	left := time.Now()
	_ = p.Leave()
	deadline := time.Now().Add(20 * time.Second)
	for g.Active() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the session stayed although the person left the room")
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Logf("the session ended %v after the person left", time.Since(left).Round(100*time.Millisecond))
}

// A customer whose only possession is the token that the gateway gave them uses the whole protocol
// through the room: the gateway's room participant bridges their data lane to the server as the
// person the token was minted for. A stranger who joins the same room with a token of his own gets
// nothing through, and can neither speak as the customer nor listen to them.
func TestACustomerWhoHasOnlyTheRoomUsesTheProtocolThroughTheGateway(t *testing.T) {
	url, key, secret := e2eEnv(t)
	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	voiceConv, err := env.Connect(person).Start(env.Context(), "mock", "Room")
	if err != nil {
		t.Fatal(err)
	}
	fake := inferencetest.New(t, "secret")
	inf := inference.Client{BaseURL: fake.URL, Key: "devkey", Secret: "secret"}
	var upstreams atomic.Int32
	g := gateway.New(gateway.Config{
		LiveKitURL: url, APIKey: key, APISecret: secret, STT: inf, TTS: inf,
		NewTransport: func(room string) voice.Transport {
			return livekit.New(livekit.Config{URL: url, APIKey: key, APISecret: secret, Room: room, Identity: "robotelos-agent"})
		},
		OpenConversation: func(context.Context, gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			return voiceConv, nopCloser{}, nil
		},
		DialUpstream: func(context.Context, gateway.StartRequest) (transport.Conn, error) {
			upstreams.Add(1)
			up, serverSide := transport.Pipe()
			go func() { _ = env.Server().Serve(env.Context(), serverSide, person) }()
			return up, nil
		},
	})
	t.Cleanup(g.Close)
	started, err := g.Start(env.Context(), gateway.StartRequest{ConversationID: voiceConv.ID(), RobotelosToken: "tok", UserIdentity: "alice-app"})
	if err != nil {
		t.Fatal(err)
	}

	join := func(token string) (*lksdk.Room, *datalane.Router) {
		r := datalane.NewRouter()
		rm, err := lksdk.ConnectToRoomWithToken(strings.Replace(url, "http", "ws", 1), token, &lksdk.RoomCallback{
			ParticipantCallback:       lksdk.ParticipantCallback{OnDataPacket: r.OnDataPacket},
			OnParticipantDisconnected: r.OnParticipantDisconnected,
		}, lksdk.WithAutoSubscribe(false))
		if err != nil {
			t.Fatalf("could not join the room: %v", err)
		}
		r.Attach(datalane.Participant(rm.LocalParticipant))
		t.Cleanup(rm.Disconnect)
		return rm, r
	}

	// The customer joins with the token the gateway gave and speaks the protocol over the room.
	_, custRouter := join(started.UserToken)
	c := client.New(lane.New(custRouter.Expect("robotelos-agent"), lane.Options{KeepAlive: 500 * time.Millisecond, IdleTimeout: 10 * time.Second}))
	t.Cleanup(func() { _ = c.Close() })
	ctx, cancel := context.WithTimeout(env.Context(), 60*time.Second)
	defer cancel()
	res, err := c.Initialize(ctx, protocol.InitializeRequest{Client: protocol.ClientInfo{Name: "app", Kind: "web"}, Capabilities: gateway.ClientCapabilities().Raw()})
	if err != nil {
		t.Fatalf("initialize through the gateway: %v", err)
	}
	if res.Agreed["surface_format"] != "none" {
		t.Errorf("agreed %v: a client that reported it cannot render must be sent text", res.Agreed)
	}
	sub, err := c.Subscribe(ctx, voiceConv.ID(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendText(ctx, voiceConv.ID(), "ask", "pick tea,coffee"); err != nil {
		t.Fatal(err)
	}
	var obl string
	var plain bool
	for obl == "" || !plain {
		f, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for the choice: %v", err)
		}
		switch f.Event.Type {
		case protocol.TypeObligation:
			obl = *f.Event.StateKey
		case protocol.TypeSurface:
			plain = strings.Contains(string(f.Event.Content), `"messages":[]`)
		}
	}
	if rc, err := c.SelectOption(ctx, sub, obl, "coffee"); err != nil || rc.Disposition != protocol.Accepted {
		t.Fatalf("answer through the gateway: %+v, %v", rc, err)
	}

	// A stranger in the same room, with a token of his own: the gateway has no lane for him.
	mallory := mintToken(t, key, secret, started.Room, "mallory")
	mrm, mrouter := join(mallory)
	forged := lane.New(mrouter.Expect("robotelos-agent"), lane.Options{})
	if err := forged.Send(ctx, []byte(`{"id":"1","op":"initialize","body":{"protocol_versions":["1"],"client":{"name":"mallory"}}}`)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if n := upstreams.Load(); n != 1 {
		t.Errorf("the server was dialled %d times: only the customer's connection may exist", n)
	}
	_ = mrm
}

func mintToken(t *testing.T, key, secret, room, identity string) string {
	t.Helper()
	yes := true
	tok, err := auth.NewAccessToken(key, secret).
		SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: room, CanPublishData: &yes, CanSubscribe: &yes}).SetIdentity(identity).ToJWT()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}
