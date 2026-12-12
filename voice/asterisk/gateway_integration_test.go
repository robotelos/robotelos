// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package asterisk

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/netip"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
	"github.com/robotelos/robotelos/voice/rtp"
)

func TestNativeGatewayInSIPCall(t *testing.T) {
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
	a.hears(t, []int{550}, []int{350, 850})
	b.hears(t, []int{350}, []int{550, 850})

	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	destination := netip.AddrPortFrom(lab.host, conn.LocalAddr().(*net.UDPAddr).AddrPort().Port())
	assistant := "gateway-" + lab.suffix
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := lab.client.Remove(cleanup, assistant); err != nil {
			t.Errorf("remove gateway leg: %v", err)
		}
	})
	if err := lab.client.Create(lab.ctx, assistant, destination); err != nil {
		t.Fatal(err)
	}
	peer, err := lab.client.Peer(lab.ctx, assistant)
	if err != nil {
		t.Fatal(err)
	}
	transport, err := rtp.New(conn, peer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = transport.Close() })

	env := protocoltest.Start(t)
	owner := protocoltest.NewPrincipal("par_alice", "acct_lab")
	conversation, err := env.Connect(owner).Start(env.Context(), "mock", "Authorized shared lab conversation")
	if err != nil {
		t.Fatal(err)
	}
	g := gateway.New(gateway.Config{STT: labSTT{}, TTS: labTTS{}, Quiet: 40 * time.Millisecond})
	t.Cleanup(g.Close)
	participation, cancel := context.WithCancel(lab.ctx)
	defer cancel()
	closed := make(closedConversation)
	id, err := g.StartNative(participation, gateway.PreparedSession{
		Conversation: conversation, Closer: closed, Transport: transport, Language: "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := lab.client.Attach(lab.ctx, lab.bridge, assistant); err != nil {
		t.Fatal(err)
	}
	a.hears(t, []int{550, 850}, []int{350})
	b.hears(t, []int{350, 850}, []int{550})

	cancel()
	g.Stop(id)
	select {
	case <-closed:
	default:
		t.Fatal("gateway left the conversation connection open")
	}
	if err := lab.client.Remove(lab.ctx, assistant); err != nil {
		t.Fatal(err)
	}
	waitChannelGone(t, lab.ctx, lab.client, assistant)
	a.hears(t, []int{550}, []int{350, 850})
	b.hears(t, []int{350}, []int{550, 850})
}

type closedConversation chan struct{}

func (c closedConversation) Close() error {
	close(c)
	return nil
}

type labSTT struct{}

func (labSTT) Open(ctx context.Context, _ voice.STTOptions) (voice.STTStream, error) {
	stream := &labRecognition{result: make(chan voice.Transcript, 1)}
	context.AfterFunc(ctx, func() { _ = stream.Close() })
	return stream, nil
}

type labRecognition struct {
	mu           sync.Mutex
	sent, closed bool
	result       chan voice.Transcript
}

func (s *labRecognition) Write(pcm []int16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.sent {
		return nil
	}
	for _, sample := range pcm {
		if sample > 300 || sample < -300 {
			s.result <- voice.Transcript{Text: "hello conference", Final: true}
			s.sent = true
			break
		}
	}
	return nil
}

func (s *labRecognition) Transcripts() <-chan voice.Transcript { return s.result }

func (s *labRecognition) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.result)
	}
	return nil
}

type labTTS struct{}

func (labTTS) Synthesize(_ context.Context, text string, _ voice.TTSOptions, emit func([]int16) error) error {
	if text != "You said: hello conference" {
		return fmt.Errorf("unexpected lab response %q", text)
	}
	pcm := make([]int16, voice.TTSRate/2)
	for i := range pcm {
		pcm[i] = int16(1800 * math.Sin(2*math.Pi*850*float64(i)/voice.TTSRate))
	}
	return emit(pcm)
}
