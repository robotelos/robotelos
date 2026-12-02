// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build voice_native

// Package livekit is the voice.Transport on LiveKit: the gateway joins the room as the agent,
// receives the person's audio as 16 kHz PCM, plays the agent's speech as a track and sends
// captions over the room's data channel.
//
// The media helpers of the LiveKit server SDK encode and decode Opus and resample with native
// libraries (libopus, libsoxr), so this package builds only with cgo. It is the only package
// of the module that needs them, and the gateway is built and run in a container.
package livekit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/livekit/media-sdk"
	lkagent "github.com/livekit/protocol/agent"
	"github.com/livekit/protocol/livekit"
	"github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
	lkmedia "github.com/livekit/server-sdk-go/v2/pkg/media"
	"github.com/pion/webrtc/v4"

	"github.com/robotelos/robotelos/protocol/transport/lane"
	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/datalane"
)

// CaptionTopic is the data channel topic of captions; clients subscribe to it.
const CaptionTopic = "robotelos.caption"

// Config says where the call is and who the agent is in it.
type Config struct {
	URL       string // wss://… of the LiveKit server or project
	APIKey    string
	APISecret string
	Room      string
	// Identity of the agent in the room; it must differ from the person's.
	Identity string
}

// Transport is a voice.Transport for one room.
type Transport struct {
	cfg Config

	mu      sync.Mutex
	room    *lksdk.Room
	track   *lkmedia.PCMLocalTrack
	handler func([]int16)
	done    chan struct{}
	once    sync.Once
	people  chan int
	router  *datalane.Router
}

var _ voice.Transport = (*Transport)(nil)

// New returns a transport; Join enters the room.
func New(cfg Config) *Transport {
	return &Transport{cfg: cfg, done: make(chan struct{}), people: make(chan int, 1), router: datalane.NewRouter()}
}

var _ voice.LaneProvider = (*Transport)(nil)

// Lane implements voice.LaneProvider: the lane over the room's data packets to this one participant.
func (t *Transport) Lane(peer string) lane.Lane { return t.router.Expect(peer) }

var _ voice.PeopleReporter = (*Transport)(nil)

// People implements voice.PeopleReporter: how many people (not agents) are in the room.
func (t *Transport) People() <-chan int { return t.people }

// countPeople reports the number of people in the room; a newer value replaces an unread one.
func (t *Transport) countPeople(room *lksdk.Room) {
	n := 0
	for _, p := range room.GetRemoteParticipants() {
		if p.Kind() != lksdk.ParticipantAgent {
			n++
		}
	}
	for {
		select {
		case t.people <- n:
			return
		default:
			select {
			case <-t.people:
			default:
			}
		}
	}
}

// Join implements voice.Transport.
func (t *Transport) Join(ctx context.Context) error {
	// The gateway joins as an agent (kind agent, from livekit/protocol's BuildAgentToken), not as a
	// plain participant: the server then does not count it as a person, so the room closes after
	// the person has left. A plain participant keeps the room open for ever (shown in
	// voice/agent/livekit_integration_test.go).
	yes := true
	token, err := lkagent.BuildAgentToken(t.cfg.APIKey, t.cfg.APISecret, t.cfg.Room, t.cfg.Identity, "Robotelos agent", "",
		map[string]string{"robotelos_role": "agent"},
		&livekit.ParticipantPermission{CanSubscribe: yes, CanPublish: yes, CanPublishData: yes})
	if err != nil {
		return fmt.Errorf("livekit: token: %w", err)
	}
	var room *lksdk.Room
	room = lksdk.NewRoom(&lksdk.RoomCallback{
		OnDisconnected:         func() { t.once.Do(func() { close(t.done) }) },
		OnParticipantConnected: func(*lksdk.RemoteParticipant) { t.countPeople(room) },
		OnParticipantDisconnected: func(rp *lksdk.RemoteParticipant) {
			t.router.OnParticipantDisconnected(rp)
			t.countPeople(room)
		},
		ParticipantCallback: lksdk.ParticipantCallback{
			OnDataPacket: t.router.OnDataPacket,
			OnTrackSubscribed: func(track *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, rp *lksdk.RemoteParticipant) {
				if track.Kind() != webrtc.RTPCodecTypeAudio || rp.Identity() == t.cfg.Identity {
					return
				}
				if _, err := lkmedia.NewPCMRemoteTrack(track, writer{t}, lkmedia.WithTargetSampleRate(voice.STTRate)); err != nil {
					logger.GetLogger().Warnw("livekit: cannot decode the person's audio", err)
				}
			},
		},
	})
	if err := room.JoinWithToken(t.cfg.URL, token); err != nil {
		return fmt.Errorf("livekit: join room %s: %w", t.cfg.Room, err)
	}
	track, err := lkmedia.NewPCMLocalTrack(voice.TTSRate, 1, logger.GetLogger())
	if err != nil {
		room.Disconnect()
		return fmt.Errorf("livekit: audio track: %w", err)
	}
	if _, err := room.LocalParticipant.PublishTrack(track, &lksdk.TrackPublicationOptions{Name: "agent"}); err != nil {
		room.Disconnect()
		return fmt.Errorf("livekit: publish the agent's audio: %w", err)
	}
	t.mu.Lock()
	t.room, t.track = room, track
	t.mu.Unlock()
	t.router.Attach(datalane.Participant(room.LocalParticipant))
	t.countPeople(room) // the people already in the room
	return nil
}

// writer receives decoded audio of the person.
type writer struct{ t *Transport }

func (w writer) WriteSample(s media.PCM16Sample) error {
	w.t.mu.Lock()
	h := w.t.handler
	w.t.mu.Unlock()
	if h != nil {
		h([]int16(s))
	}
	return nil
}
func (writer) Close() error { return nil }

// SetAudioHandler implements voice.Transport.
func (t *Transport) SetAudioHandler(h func(pcm []int16)) {
	t.mu.Lock()
	t.handler = h
	t.mu.Unlock()
}

// Play implements voice.Transport. The track queues the audio and plays it in real time.
func (t *Transport) Play(pcm []int16) error {
	t.mu.Lock()
	track := t.track
	t.mu.Unlock()
	if track == nil {
		return errors.New("livekit: not joined")
	}
	return track.WriteSample(media.PCM16Sample(pcm))
}

// Interrupt implements voice.Transport.
func (t *Transport) Interrupt() {
	t.mu.Lock()
	track := t.track
	t.mu.Unlock()
	if track != nil {
		track.ClearQueue()
	}
}

// SendCaption implements voice.Transport: a reliable message on the captions topic.
func (t *Transport) SendCaption(c voice.Caption) error {
	t.mu.Lock()
	room := t.room
	t.mu.Unlock()
	if room == nil {
		return errors.New("livekit: not joined")
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return room.LocalParticipant.PublishData(b, lksdk.WithDataPublishTopic(CaptionTopic), lksdk.WithDataPublishReliable(true))
}

// Done implements voice.Transport.
func (t *Transport) Done() <-chan struct{} { return t.done }

// Close implements voice.Transport.
func (t *Transport) Close() error {
	t.mu.Lock()
	room, track := t.room, t.track
	t.mu.Unlock()
	if track != nil {
		_ = track.Close()
	}
	if room != nil {
		room.Disconnect()
	}
	t.once.Do(func() { close(t.done) })
	return nil
}
