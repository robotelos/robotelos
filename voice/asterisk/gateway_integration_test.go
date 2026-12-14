// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package asterisk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/protocoltest"
	"github.com/robotelos/robotelos/protocol/protocoltest/telephony"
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
	evidence := telephony.NewEvidence(telephony.SIPLab)
	if path := os.Getenv("ROBOTELOS_TEST_TELEPHONY_EVIDENCE"); path != "" {
		t.Cleanup(func() {
			data, err := json.MarshalIndent(evidence, "", "  ")
			if err != nil {
				t.Errorf("encode telephony evidence: %v", err)
				return
			}
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Errorf("write telephony evidence: %v", err)
			}
		})
	}
	lab := startMixerLab(t)
	a := dialLab(t, lab.ctx, sip, lab.extension, "a", 350, 1)
	lab.attachHuman(t)
	b := dialLab(t, lab.ctx, sip, lab.extension, "b", 550, 2)
	lab.attachHuman(t)
	observe(evidence, func() { a.hears(t, []int{550}, []int{350, 850}) }, telephony.BeforeBToA)
	observe(evidence, func() { b.hears(t, []int{350}, []int{550, 850}) }, telephony.BeforeAToB)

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
	observe(evidence, func() { a.hears(t, []int{550, 850}, []int{350}) }, telephony.DuringBToA, telephony.AssistantToA)
	observe(evidence, func() { b.hears(t, []int{350, 850}, []int{550}) }, telephony.DuringAToB, telephony.AssistantToB)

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
	observe(evidence, func() { waitChannelGone(t, lab.ctx, lab.client, assistant) }, telephony.AssistantRemoved)
	observe(evidence, func() { a.hears(t, []int{550}, []int{350, 850}) }, telephony.AfterBToA)
	observe(evidence, func() { b.hears(t, []int{350}, []int{550, 850}) }, telephony.AfterAToB)
}

// A failed probe can call Fatal. Record its result during stack unwinding.
func observe(evidence telephony.Evidence, probe func(), checks ...telephony.Check) {
	passed := false
	defer func() {
		for _, check := range checks {
			evidence.Record(check, passed)
		}
	}()
	probe()
	passed = true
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

// labTTS speaks an 850 Hz marker until the session stops it. A one-shot
// reply could end before the post-removal check, and a silent but still
// bridged assistant would then pass that check too. The reply is paced in
// real time, with a small lead so the playout never runs dry, and bounded by
// labTTSMax so it cannot outlive the lab.
type labTTS struct{}

const (
	labTTSChunk = 100 * time.Millisecond
	labTTSLead  = 3 // chunks sent before pacing starts
	labTTSMax   = 30 * time.Second
)

func (labTTS) Synthesize(ctx context.Context, text string, _ voice.TTSOptions, emit func([]int16) error) error {
	if text != "You said: hello conference" {
		return fmt.Errorf("unexpected lab response %q", text)
	}
	// 850 Hz completes whole cycles in 100 ms, so the chunks join without a click.
	pcm := make([]int16, voice.TTSRate*int(labTTSChunk/time.Millisecond)/1000)
	for i := range pcm {
		pcm[i] = int16(1800 * math.Sin(2*math.Pi*850*float64(i)/voice.TTSRate))
	}
	tick := time.NewTicker(labTTSChunk)
	defer tick.Stop()
	for sent := 0; sent < int(labTTSMax/labTTSChunk); sent++ {
		if err := emit(pcm); err != nil {
			return err
		}
		if sent < labTTSLead {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
	return nil
}

// TestLabTTSPlaysUntilStopped needs no lab. The post-removal check only
// proves the assistant is gone if the assistant was still speaking when it
// was removed, so the lab reply must keep sending until it is stopped.
func TestLabTTSPlaysUntilStopped(t *testing.T) {
	const reply = "You said: hello conference"
	t.Run("context end", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		emits := make(chan struct{}, 1024)
		done := make(chan error, 1)
		go func() {
			done <- labTTS{}.Synthesize(ctx, reply, voice.TTSOptions{}, func(pcm []int16) error {
				if level16(pcm, 850) < 200 {
					t.Error("lab reply chunk lacks the 850 Hz marker")
				}
				emits <- struct{}{}
				return nil
			})
		}()
		listen := time.After(time.Second)
		for listening := true; listening; {
			select {
			case err := <-done:
				t.Fatalf("lab reply ended after %d chunks before it was stopped: %v", len(emits), err)
			case <-listen:
				listening = false
			}
		}
		if len(emits) < 4 {
			t.Fatalf("lab reply sent %d chunks in a second, want a continuous stream", len(emits))
		}
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("lab reply kept playing after its context ended")
		}
	})
	t.Run("emit error", func(t *testing.T) {
		stop := errors.New("playout stopped")
		calls := 0
		err := labTTS{}.Synthesize(t.Context(), reply, voice.TTSOptions{}, func([]int16) error {
			if calls++; calls == 2 {
				return stop
			}
			return nil
		})
		if !errors.Is(err, stop) || calls != 2 {
			t.Fatalf("Synthesize = %v after %d emits, want the first emit error after 2", err, calls)
		}
	})
}

func level16(pcm []int16, hz int) float64 {
	var real, imag float64
	for i, sample := range pcm {
		sin, cos := math.Sincos(2 * math.Pi * float64(hz*i) / voice.TTSRate)
		real += float64(sample) * cos
		imag += float64(sample) * sin
	}
	return math.Hypot(real, imag) / float64(len(pcm))
}
