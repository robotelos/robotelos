// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

package livekit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/livekit/media-sdk"
	"github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
	lkmedia "github.com/livekit/server-sdk-go/v2/pkg/media"
	"github.com/pion/webrtc/v4"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
)

// Person is a caller.Person on LiveKit: a participant that publishes a microphone track and
// listens to the audio the agent plays, to tell when the agent answered.
type Person struct {
	// Settle is how long after joining the person waits before speaking, so that the agent has
	// subscribed to the microphone; default 1.5 s.
	Settle time.Duration
	// TrailingSilence follows every utterance, so that speech recognition closes the phrase;
	// default 1.2 s. It is queued after Speak returns.
	TrailingSilence time.Duration

	mu   sync.Mutex
	room *lksdk.Room
	mic  *lkmedia.PCMLocalTrack
	det  *caller.Detector
}

var _ caller.Person = (*Person)(nil)

// NewPerson returns a person that has not joined.
func NewPerson() *Person {
	return &Person{det: caller.NewDetector(1500, 700*time.Millisecond)}
}

type detectorSink struct{ d *caller.Detector }

func (s detectorSink) WriteSample(p media.PCM16Sample) error {
	s.d.Feed([]int16(p), time.Now())
	return nil
}
func (detectorSink) Close() error { return nil }

// Join implements caller.Person.
func (p *Person) Join(ctx context.Context, url, token string) error {
	room := lksdk.NewRoom(&lksdk.RoomCallback{ParticipantCallback: lksdk.ParticipantCallback{
		OnTrackSubscribed: func(tr *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, _ *lksdk.RemoteParticipant) {
			if tr.Kind() != webrtc.RTPCodecTypeAudio {
				return
			}
			if _, err := lkmedia.NewPCMRemoteTrack(tr, detectorSink{p.det}, lkmedia.WithTargetSampleRate(voice.STTRate)); err != nil {
				logger.GetLogger().Warnw("livekit: cannot decode the agent's audio", err)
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
