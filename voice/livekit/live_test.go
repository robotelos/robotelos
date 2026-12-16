// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

package livekit_test

import (
	"context"
	"io"
	"os"
	"strings"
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
	"github.com/robotelos/robotelos/voice/livekit"
)

// TestLiveSpokenConversation is level 2 of the plan: the real LiveKit Cloud project and
// real LiveKit Inference. A person "speaks" a German sentence (synthesized with the TTS
// and published into the room), the gateway recognizes it, the mock agent answers, and the
// answer is synthesized and heard in the room. It reports how long each step took.
//
// It needs LIVEKIT_URL, LIVEKIT_API_KEY and LIVEKIT_API_SECRET in the environment and spends
// a few cents of Inference credit; without them it is skipped.
func TestLiveSpokenConversation(t *testing.T) {
	url, key, secret := os.Getenv("LIVEKIT_URL"), os.Getenv("LIVEKIT_API_KEY"), os.Getenv("LIVEKIT_API_SECRET")
	if url == "" || key == "" || secret == "" {
		t.Skip("LIVEKIT_URL, LIVEKIT_API_KEY and LIVEKIT_API_SECRET are not set")
	}
	const sentence = "Hallo, ich möchte einen Tisch für zwei Personen buchen."
	inf := inference.Client{BaseURL: os.Getenv("ROBOTELOS_VOICE_LIVEKIT_INFERENCE_URL"), Key: key, Secret: secret}
	lang := voice.TTSOptions{Model: "cartesia/sonic-2", Language: "de"}

	// What the person says, as audio.
	var speech []int16
	if err := inf.Synthesize(t.Context(), sentence, lang, func(p []int16) error { speech = append(speech, p...); return nil }); err != nil {
		t.Fatalf("synthesize the person's sentence: %v", err)
	}

	env := protocoltest.Start(t)
	person := protocoltest.NewPrincipal("par_alice", "acct_1")
	voiceConv, err := env.Connect(person).Start(env.Context(), "mock", "Anruf")
	if err != nil {
		t.Fatal(err)
	}
	text, err := env.Connect(person).Open(env.Context(), voiceConv.ID())
	if err != nil {
		t.Fatal(err)
	}
	g := gateway.New(gateway.Config{
		LiveKitURL: url, APIKey: key, APISecret: secret, STT: inf, TTS: inf, Quiet: 900 * time.Millisecond,
		STTOptions: voice.STTOptions{Model: "deepgram/nova-3", Language: "de"}, TTSOptions: lang,
		NewTransport: func(room string) voice.Transport {
			return livekit.New(livekit.Config{URL: url, APIKey: key, APISecret: secret, Room: room, Identity: "robotelos-agent"})
		},
		OpenConversation: func(context.Context, gateway.StartRequest) (voice.Conversation, io.Closer, error) {
			return voiceConv, nopCloser{}, nil
		},
	})
	t.Cleanup(g.Close)
	started, err := g.Start(t.Context(), gateway.StartRequest{ConversationID: voiceConv.ID(), RobotelosToken: "tok", UserIdentity: "alice", Language: "de"})
	if err != nil {
		t.Fatal(err)
	}

	heard := &sink{}
	room := lksdk.NewRoom(&lksdk.RoomCallback{ParticipantCallback: lksdk.ParticipantCallback{
		OnTrackSubscribed: func(tr *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
			if tr.Kind() == webrtc.RTPCodecTypeAudio && rp.Identity() == "robotelos-agent" {
				_, _ = lkmedia.NewPCMRemoteTrack(tr, heard, lkmedia.WithTargetSampleRate(16000))
			}
		},
	}})
	if err := room.JoinWithToken(started.LiveKitURL, started.UserToken); err != nil {
		t.Fatalf("join: %v", err)
	}
	defer room.Disconnect()
	mic, err := lkmedia.NewPCMLocalTrack(voice.TTSRate, 1, logger.GetLogger())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := room.LocalParticipant.PublishTrack(mic, &lksdk.TrackPublicationOptions{Name: "mic"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Second) // the agent has subscribed to the microphone

	spoke := time.Now()
	for off := 0; off < len(speech); off += 480 { // 20 ms of 24 kHz, in real time
		_ = mic.WriteSample(media.PCM16Sample(speech[off:min(off+480, len(speech))]))
		time.Sleep(20 * time.Millisecond)
	}
	endOfSpeech := time.Now()

	var said, answered string
	var saidAt, answeredAt time.Time
	for said == "" || answered == "" {
		m, err := text.Next(env.Context())
		if err != nil {
			t.Fatal(err)
		}
		if m.Mine {
			said, saidAt = m.Text, time.Now()
		} else {
			answered, answeredAt = m.Text, time.Now()
		}
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && heard.firstLoud().IsZero() {
		time.Sleep(20 * time.Millisecond)
	}
	firstAudio := heard.firstLoud()

	t.Logf("the person said:  %q", sentence)
	t.Logf("recognized as:    %q", said)
	t.Logf("the agent said:   %q", answered)
	t.Logf("speaking took %v; the message appeared %v after the end of speech (includes the %v quiet time); the answer %v later; the first audio of the answer %v after the answer",
		endOfSpeech.Sub(spoke).Round(time.Millisecond), saidAt.Sub(endOfSpeech).Round(time.Millisecond), 900*time.Millisecond,
		answeredAt.Sub(saidAt).Round(time.Millisecond), firstAudio.Sub(answeredAt).Round(time.Millisecond))

	low := strings.ToLower(said)
	if !strings.Contains(low, "tisch") || !strings.Contains(low, "zwei") {
		t.Errorf("the recognized text %q lacks the key words", said)
	}
	if !strings.HasPrefix(answered, "You said: ") {
		t.Errorf("the agent answered %q", answered)
	}
	if firstAudio.IsZero() {
		t.Error("the person never heard the answer")
	}
}
