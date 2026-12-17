// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

package livekit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/livekit/media-sdk"
	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
	lkmedia "github.com/livekit/server-sdk-go/v2/pkg/media"
	"github.com/pion/webrtc/v4"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
)

// Person is a caller.Person on LiveKit: a participant that publishes a microphone track and
// listens to the audio the agent plays, to tell when the agent answered. The agent is the participant of kind agent (the gateway
// joins as one); the audio of other people in the room is not the agent's speech and is only counted (OthersLoudFrames).
type Person struct {
	// Settle is how long after joining the person waits before speaking, so that the agent has
	// subscribed to the microphone; default 1.5 s.
	Settle time.Duration
	// TrailingSilence follows every utterance, so that speech recognition closes the phrase;
	// default 1.2 s. It is queued after Speak returns.
	TrailingSilence time.Duration

	mu     sync.Mutex
	room   *lksdk.Room
	mic    *lkmedia.PCMLocalTrack
	det    *caller.Detector
	others atomic.Int64 // loud frames received from the other people in the room
}

var (
	_ caller.Person      = (*Person)(nil)
	_ caller.OtherHearer = (*Person)(nil)
)

// loudLevel is the level above which a sample counts as sound, as for the agent's speech.
const loudLevel = 1500

// NewPerson returns a person that has not joined.
func NewPerson() *Person {
	return &Person{det: caller.NewDetector(loudLevel, 700*time.Millisecond)}
}

type detectorSink struct{ d *caller.Detector }

func (s detectorSink) WriteSample(p media.PCM16Sample) error {
	s.d.Feed([]int16(p), time.Now())
	return nil
}
func (detectorSink) Close() error { return nil }

// loudCounter counts the frames that have a loud sample.
type loudCounter struct{ n *atomic.Int64 }

func (s loudCounter) WriteSample(p media.PCM16Sample) error {
	for _, v := range p {
		if v > loudLevel || v < -loudLevel {
			s.n.Add(1)
			return nil
		}
	}
	return nil
}
func (loudCounter) Close() error { return nil }

// sinkFor is where the audio of a participant of that kind goes: only the agent's feeds the speech detector, and with it the
// timeline and the answers of the agent; the audio of anybody else (the other person of a call of two) is only counted as loud
// frames, the proof that a line of the other person reached the call.
func (p *Person) sinkFor(kind lksdk.ParticipantKind) lkmedia.PCMRemoteTrackWriter {
	if kind == lksdk.ParticipantAgent {
		return detectorSink{p.det}
	}
	return loudCounter{&p.others}
}

// PersonToken returns a minter of tokens that let an identity join a room as a plain participant (kind standard) that publishes
// and subscribes, signed with the key of the LiveKit project. The voice caller lets the other person of a call of two join with it
// (caller.RoomCall).
func PersonToken(key, secret string) func(room, identity string) (string, error) {
	return func(room, identity string) (string, error) {
		yes := true
		tok, err := auth.NewAccessToken(key, secret).
			SetVideoGrant(&auth.VideoGrant{RoomJoin: true, Room: room, CanPublish: &yes, CanSubscribe: &yes, CanPublishData: &yes}).
			SetIdentity(identity).SetValidFor(2 * time.Hour).ToJWT()
		if err != nil {
			return "", fmt.Errorf("livekit: the token of %s: %w", identity, err)
		}
		return tok, nil
	}
}

// OthersLoudFrames implements caller.OtherHearer.
func (p *Person) OthersLoudFrames() int { return int(p.others.Load()) }

// Join implements caller.Person.
func (p *Person) Join(ctx context.Context, url, token string) error {
	room := lksdk.NewRoom(&lksdk.RoomCallback{ParticipantCallback: lksdk.ParticipantCallback{
		OnTrackSubscribed: func(tr *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
			if tr.Kind() != webrtc.RTPCodecTypeAudio {
				return
			}
			if _, err := lkmedia.NewPCMRemoteTrack(tr, p.sinkFor(rp.Kind()), lkmedia.WithTargetSampleRate(voice.STTRate)); err != nil {
				logger.GetLogger().Warnw("livekit: cannot decode the audio of a participant", err)
			}
		},
	}})
	if err := room.JoinWithToken(url, token); err != nil {
		return fmt.Errorf("livekit: the person could not join: %w", err)
	}
	mic, err := lkmedia.NewPCMLocalTrack(voice.TTSRate, 1, logger.GetLogger())
	if err != nil {
		room.Disconnect()
		return fmt.Errorf("livekit: microphone track: %w", err)
	}
	if _, err := room.LocalParticipant.PublishTrack(mic, &lksdk.TrackPublicationOptions{Name: "mic"}); err != nil {
		room.Disconnect()
		return fmt.Errorf("livekit: publish the microphone: %w", err)
	}
	p.mu.Lock()
	p.room, p.mic = room, mic
	p.mu.Unlock()
	settle := p.Settle
	if settle <= 0 {
		settle = 1500 * time.Millisecond
	}
	select {
	case <-time.After(settle):
	case <-ctx.Done():
		room.Disconnect()
		return fmt.Errorf("livekit: the person was waiting to speak: %w", ctx.Err())
	}
	return nil
}

// Speak implements caller.Person: the speech is paced in real time, so it returns when the voiced
// audio has been played; the trailing silence is queued behind it. Silence still queued from the
// utterance before is played first (at most TrailingSilence, which ctx does not cut short).
func (p *Person) Speak(ctx context.Context, pcm []int16) error {
	p.mu.Lock()
	mic := p.mic
	p.mu.Unlock()
	if mic == nil {
		return errors.New("livekit: the person has not joined")
	}
	const chunk = voice.TTSRate / 50 // 20 ms
	mic.WaitForPlayout()             // or the speech would be played later than it is paced
	next := time.Now()
	for off := 0; off < len(pcm); off += chunk {
		if err := mic.WriteSample(media.PCM16Sample(pcm[off:min(off+chunk, len(pcm))])); err != nil {
			return fmt.Errorf("livekit: write speech: %w", err)
		}
		next = next.Add(20 * time.Millisecond)
		select {
		case <-time.After(time.Until(next)):
		case <-ctx.Done():
			return fmt.Errorf("livekit: speaking: %w", ctx.Err())
		}
	}
	silence := p.TrailingSilence
	if silence <= 0 {
		silence = 1200 * time.Millisecond
	}
	for off := 0; off < int(silence/(20*time.Millisecond)); off++ {
		if err := mic.WriteSample(media.PCM16Sample(make([]int16, chunk))); err != nil {
			return fmt.Errorf("livekit: write silence: %w", err)
		}
	}
	return nil
}

// ListenForAgent implements caller.Person.
func (p *Person) ListenForAgent(ctx context.Context, after time.Time, within time.Duration) (caller.AgentSpeech, bool, error) {
	sp, ok, err := p.det.Wait(ctx, after, within)
	if err != nil {
		return caller.AgentSpeech{}, false, fmt.Errorf("livekit: listen: %w", err)
	}
	return sp, ok, nil
}

// AwaitAgentSpeaking implements caller.Person.
func (p *Person) AwaitAgentSpeaking(ctx context.Context, within time.Duration) (time.Time, bool, error) {
	since, ok, err := p.det.AwaitSpeaking(ctx, within)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("livekit: wait for the agent: %w", err)
	}
	return since, ok, nil
}

// AgentStretches implements caller.Person.
func (p *Person) AgentStretches() []caller.AgentSpeech { return p.det.Stretches() }

// Leave implements caller.Person.
func (p *Person) Leave() error {
	p.mu.Lock()
	room, mic := p.room, p.mic
	p.room, p.mic = nil, nil
	p.mu.Unlock()
	if mic != nil {
		_ = mic.Close()
	}
	if room != nil {
		room.Disconnect()
	}
	return nil
}
