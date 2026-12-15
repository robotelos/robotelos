// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package voice is the core of the voice gateway (docs/architecture/voice-e2e-plan.md): it
// turns the speech of a person in a call into messages of a Robotelos conversation, and the
// messages of the agent into speech. It owns audio and nothing else: no domain model, no
// access to the engine. It is a client of the conversation protocol.
//
// The core is plain Go with no native dependencies. What needs a native library or a
// network service sits behind three small interfaces: the call (Transport, implemented
// for LiveKit in package livekit), speech recognition (STT) and speech synthesis (TTS),
// implemented for LiveKit Inference in package inference. The core is therefore tested
// with fakes on any machine, and the real parts are tested in a container.
package voice

import (
	"context"

	"github.com/robotelos/robotelos/protocol/transport/lane"
)

// Audio formats. Everything inside the gateway is 16-bit mono PCM.
const (
	// STTRate is the sample rate speech recognition receives.
	STTRate = 16000
	// TTSRate is the sample rate speech synthesis returns and the call plays.
	TTSRate = 24000
)

// Transcript is what speech recognition heard.
type Transcript struct {
	Text       string
	Final      bool // false: an interim guess that may still change
	Language   string
	Confidence float64
}

// STTOptions choose the recognizer.
type STTOptions struct {
	Model    string // for example deepgram/nova-3
	Language string // for example de, or empty for the model's default
}

// STT is speech recognition.
type STT interface {
	Open(ctx context.Context, o STTOptions) (STTStream, error)
}

// STTStream is one recognition session. Write takes 16 kHz mono PCM of any length.
type STTStream interface {
	Write(pcm []int16) error
	// Transcripts delivers what was heard; it is closed when the session ends.
	Transcripts() <-chan Transcript
	// Close ends the session after the last phrase has been recognized.
	Close() error
}

// BusyReporter is optionally implemented by an STTStream that knows whether it still owes a transcript: an utterance is in progress, queued
// or being recognized, or its text is not yet read. A session with barge-in polls it and does not resume the agent's speech before. It
// must return at once, also while Write is blocked. A recognizer without it keeps the agent paused by its interim transcripts.
type BusyReporter interface {
	Busy() bool
}

// TTSOptions choose the voice.
type TTSOptions struct {
	Model    string // for example cartesia/sonic-2
	Voice    string // a provider voice id; empty for the model's default
	Language string
}

// TTS is speech synthesis.
type TTS interface {
	// Synthesize speaks the text and hands the audio (24 kHz mono PCM) to emit in order,
	// as it is produced. It returns when the text is spoken or emit fails.
	Synthesize(ctx context.Context, text string, o TTSOptions, emit func(pcm []int16) error) error
}

// Caption is a line for the person in the call to read: what they said (interim until it
// is final) and what the agent says. The same text is spoken and shown.
type Caption struct {
	Role  string `json:"role"` // "user" or "agent"
	Text  string `json:"text"`
	Final bool   `json:"final"`
}

// PeopleReporter is implemented by a Transport that knows how many people are in the call. The
// value is sent once at the start and at every change (a newer value replaces an unread one).
// A call that reports presence ends its session when the last person has left and does not come
// back within the grace (Session.Grace), or when nobody comes at all (Session.JoinTimeout). The
// work the agent does for the person is not part of the call and goes on.
type PeopleReporter interface {
	People() <-chan int
}

// LaneProvider is implemented by a Transport whose room can also carry the conversation protocol
// over its data channel, for a customer whose only connection is the room. Lane returns the lane to
// that one participant (and to nobody else); a new call of Lane after the previous lane ended returns
// a fresh one, which is what a customer that dropped and came back is given.
type LaneProvider interface {
	Lane(peer string) lane.Lane
}

// Transport is the call, as the gateway sees it: a place where a person speaks and listens.
type Transport interface {
	// Join enters the call as the agent.
	Join(ctx context.Context) error
	// SetAudioHandler registers the receiver of the person's speech (16 kHz mono PCM).
	SetAudioHandler(h func(pcm []int16))
	// Play queues agent speech (24 kHz mono PCM) for the person to hear.
	Play(pcm []int16) error
	// Interrupt drops what is queued and not yet played (the person spoke over the agent).
	Interrupt()
	// SendCaption shows a line to the person.
	SendCaption(c Caption) error
	// Done is closed when the call ends or the transport fails.
	Done() <-chan struct{}
	// Close releases the transport, including after an unsuccessful Join.
	Close() error
}

// FeatureReporter is optionally implemented by a Conversation that knows what the server of its connection advertised;
// *robotelos.Conversation implements it. A session sends spoke_before_end on a heard marker only when the server advertised
// protocol.FeatureHeardSpokeBeforeEnd (ADR 0038 M14), and the old shape otherwise.
type FeatureReporter interface {
	HasServerFeature(name string) bool
}
