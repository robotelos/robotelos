// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mediatest holds the cases that every media backend must pass: an assistant joins a call of two people, hears
// and is heard, and leaves, and the people's own call goes on. Only decoded audio counts as proof. An answer of the
// backend's control interface never does. Only tests import this package.
//
// What the cases do not find, shown with wrong mixers:
//
//   - audio between the people that is lost later than about one second after a second Attach and before Remove
//   - lost frames that are followed by repeated ones in the same window: the repeated ones fill the number up
//   - audio where only some packets arrive twice, up to 25 of 50
//   - a wrong level, as long as a second Attach does not change it: no case judges the level itself, or compares it
//     before and after the first Attach or Remove
//   - people who hear themselves at up to about 20 % of the level
//   - a delay: the assistant 450 ms late passes everything
//
// What they do not find when the assistant is on a voice transport (StartTransport):
//
//   - a backend that repeats packets to the assistant, when the transport drops duplicates
//   - a delay in the queue of the transport. Frames that wait there at the first moment of a window hide as many lost
//     ones: up to 12 for a queue of 240 ms
//   - a Play that blocks for a short time, such as 25 ms each time. The endpoint calls Play in the loop that sends its
//     tone, so fewer frames count as sent, and the loss does not show
//   - neighbouring frames in swapped order, in either direction
//   - every fourth frame from Play lost, in most cases: about 10 to 14 of 50 frames are missing then, and the bound is
//     10. Only same-id-attached-twice-makes-one-resource found it in every run so far. both-hear-assistant
//     and people-hear-each-other-during found it in some runs, and the other cases in none
//   - how the transport filters the audio from 24 kHz: the three samples that it makes one of are equal
//   - the second sample of each pair of 16 kHz audio: only the first is read
//
// The participation cases (RunParticipation) ask more: the assistant is in the call only with the consent of both people
// and after its attach, and a consent that is taken back ends its audio in both directions before anything is removed.
// The audio goes through the real package participation. What these cases do not find:
//
//   - who gave a consent, and whether an announcement was played: both are only told to the session
//   - an assistant that goes on for up to 0.5 s of audio after a consent was taken back, at the people. At the assistant no
//     frame may come
//   - a short repetition of the people's audio between two windows, up to 25 frames over the whole case
//   - a guard that opens again more than about 4 s after the revocation, and a removed assistant that comes back after about
//     3.5 s
//   - a consent that is taken back between the request and the attach
//   - a resource that stays after an unclear answer, the same request twice, and a new consent after a revocation
//   - what a store keeps after a crash: the record of the session is in memory
//
// What can fail a right backend: a stall of the machine of more than about 0.5 s in a window in which everybody goes on
// sending. At its start the frames look like audio that arrived twice, at its end like lost audio.
package mediatest

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/participation"
)

// The marker tones. Each fills whole cycles of a 20 ms frame, so frames join without a click. A marker is a square wave,
// and at 8 kHz its odd harmonics fold back into the band. Those of ToneA and ToneB stay on odd multiples of 50 Hz and
// those of assistantTone on even ones, so none leaks into the measurement of the other. A Call gives its people the tones
// ToneA and ToneB.
const (
	ToneA         = 350
	ToneB         = 550
	assistantTone = 900
)

// Call is one established call of two people on a media backend. The backend owns the people's media.
type Call interface {
	// Humans returns the two people, sending ToneA and ToneB.
	Humans() (a, b *Endpoint)
	// Attach brings an assistant with this resource ID and tone into the call. For an ID that is attached it repeats
	// the request to the backend and returns the same Endpoint. The tone goes on until the context ends or the case
	// stops it, also after Remove.
	Attach(ctx context.Context, id string, tone int) (*Endpoint, error)
	// ResourceInventory removes and observes the assistant's resource only.
	participation.ResourceInventory
}

// Backend describes what runs the cases.
type Backend struct {
	Name, Version, Digest string
	// Declared capabilities. No base case needs or checks one.
	SeparateStreams, SelectiveInjection bool
	// Call establishes a new call and ends it with the test.
	Call func(t *testing.T) Call
}

// identity names what runs the cases, for the log.
func identity(name, version, digest string) string {
	return fmt.Sprintf("backend %s, version %s, digest %s", name, cmp.Or(version, "unknown"), cmp.Or(digest, "unknown"))
}

// report says what ran, and which capabilities nobody has shown.
func (b Backend) report() []string {
	capability := func(name string, declared bool) string {
		if declared {
			return name + ": declared, no base case checks it"
		}
		return name + ": not declared"
	}
	return []string{
		identity(b.Name, b.Version, b.Digest),
		capability("separate streams", b.SeparateStreams),
		capability("selective injection", b.SelectiveInjection),
	}
}

// Run runs every base case as a subtest on its own call.
func Run(t *testing.T, b Backend) {
	t.Helper()
	for _, line := range b.report() {
		t.Log(line)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := runCase(t.Context(), b.Call(t), c, t.Logf); err != nil {
				t.Error(err)
			}
		})
	}
}

// caseLimit ends a case whose backend hangs. Every single wait of a case is much shorter.
const caseLimit = 30 * time.Second

// room is one call during one case.
type room struct {
	ctx       context.Context
	call      Call
	a, b      *Endpoint
	id        string
	assistant *Endpoint
	logf      func(format string, args ...any)
	// betweenReads is called between the reads of what was heard and what was sent. Only a test sets it.
	betweenReads func(*direction)
}

type testCase struct {
	name string
	run  func(*room) error
}

func runCase(ctx context.Context, call Call, c testCase, logf func(string, ...any)) error {
	ctx, cancel := context.WithTimeout(ctx, caseLimit)
	defer cancel()
	r := &room{ctx: ctx, call: call, id: "assistant-" + rand.Text(), logf: logf}
	r.a, r.b = call.Humans()
	err := c.run(r)
	// A tone that was never sent says nothing about the backend, whatever the case found.
	for _, e := range []*Endpoint{r.a, r.b, r.assistant} {
		if e == nil {
			continue
		}
		if sendErr := e.sendErr.Load(); sendErr != nil {
			return fmt.Errorf("send a tone: %w", *sendErr)
		}
	}
	return err
}
