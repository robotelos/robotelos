// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/voice/rtp"
)

// The names of the cases, as the table of wrong mixers states them.
const (
	before     = "people-hear-each-other-before"
	hearsBoth  = "assistant-hears-both-and-not-itself"
	bothHear   = "both-hear-assistant"
	during     = "people-hear-each-other-during"
	nothing    = "nothing-of-the-assistant-after-remove"
	after      = "people-hear-each-other-after"
	twice      = "same-id-attached-twice-makes-one-resource"
	removeMore = "remove-twice"
	stops      = "assistant-stops-sending-and-the-people-go-on"
	unbroken   = "people-are-not-interrupted"
)

// TestACaseWorksOnRealSockets runs one case over loopback UDP in real time. It is not parallel, so the tests in virtual
// time, which take every CPU, wait for it.
func TestACaseWorksOnRealSockets(t *testing.T) {
	c := cases[slices.IndexFunc(cases, func(c testCase) bool { return c.name == hearsBoth })]
	run := func(t *testing.T, wrong wrongness) error {
		t.Helper()
		m, err := newMixer(t.Context(), listenLoopback, wrong, false)
		if err != nil {
			t.Fatal(err)
		}
		defer m.close()
		return runCase(t.Context(), m, c, t.Logf)
	}
	t.Run("the right mixer passes", func(t *testing.T) {
		if err := run(t, wrongness{}); err != nil {
			t.Error(err)
		}
	})
	t.Run("a wrong mixer fails", func(t *testing.T) {
		wantFailure(t, run(t, hearsOnePerson))
	})
}

// TestTheNativeTransportWorksOnRealSockets puts the transport of the product in the place of the assistant, unchanged.
// The people stay raw probes. It is not parallel for the same reason.
func TestTheNativeTransportWorksOnRealSockets(t *testing.T) {
	for _, c := range cases {
		if c.name != hearsBoth && c.name != bothHear {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			m, err := newMixer(t.Context(), listenLoopback, wrongness{}, false)
			if err != nil {
				t.Fatal(err)
			}
			defer m.close()
			m.join = func(ctx context.Context, conn socket, peer netip.AddrPort) (AudioTransport, error) {
				transport, err := rtp.New(conn.(*net.UDPConn), peer)
				if err != nil {
					return nil, err
				}
				err = transport.Join(ctx)
				return transport, err
			}
			if err := runCase(t.Context(), m, c, t.Logf); err != nil {
				t.Error(err)
			}
		})
	}
}

// TestAListenerWorksOnARealSocket is not parallel for the same reason.
func TestAListenerWorksOnARealSocket(t *testing.T) {
	var conns [2]socket
	var address netip.AddrPort // of the second, which receives
	for i := range conns {
		var err error
		if conns[i], address, err = listenLoopback(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conns[i].Close() }()
	}
	e := Start(t.Context(), conns[0], address, ToneA, 1, conns[1])
	defer e.Stop()
	if err := Drain(e); err != nil { // it leaves an expired deadline on the socket
		t.Fatal(err)
	}
	ear := listen(e)
	err := poll(t.Context(), hearsLimit, func() (bool, error) {
		streams, err := ear.heard(nil)
		return holds(streams, ToneA), err
	})
	if err != nil {
		t.Fatalf("the listener does not hear the tone after a drain: %v", err)
	}

	e.Stop()
	time.Sleep(10 * frameTime) // the last packets are read, and the reader waits for one that does not come
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ear.stop()
	}()
	select {
	case <-stopped:
	case <-time.After(hearsLimit):
		t.Fatalf("stop did not end a blocked read within %v", hearsLimit)
	}
}

// noAudio is a call that ends its test when a case asks for the people.
type noAudio struct {
	Call
	t *testing.T
}

func (c noAudio) Humans() (a, b *Endpoint) {
	c.t.SkipNow()
	return nil, nil
}

// TestRunGivesEveryCaseItsOwnCall needs no audio: every case ends before it starts. So its subtests are skipped.
func TestRunGivesEveryCaseItsOwnCall(t *testing.T) {
	var got []string
	Run(t, Backend{Name: "no audio", Call: func(t *testing.T) Call {
		t.Helper()
		got = append(got, t.Name())
		return noAudio{t: t}
	}})
	want := []string{before, hearsBoth, bothHear, during, nothing, after, twice, removeMore, stops, unbroken}
	for i, name := range want {
		want[i] = t.Name() + "/" + name
	}
	if !slices.Equal(got, want) {
		t.Errorf("calls\n got %q\nwant %q", got, want)
	}
}

func TestARightMixerPassesEveryCase(t *testing.T) {
	t.Parallel()
	for name, separate := range map[string]bool{"one mix": false, "separate copies": true} {
		for _, latency := range []time.Duration{0, 100 * time.Millisecond, 400 * time.Millisecond} {
			right := wrongness{delay: func(mixState) time.Duration { return latency }}
			for _, c := range cases {
				t.Run(fmt.Sprintf("%s/latency %v/%s", name, latency, c.name), func(t *testing.T) {
					t.Parallel()
					if err := runVirtual(t, right, separate, c); err != nil {
						t.Error(err)
					}
				})
			}
		}
	}
}

// runVirtual runs one case on a call of its own in virtual time: no stall of the machine looks like lost audio.
func runVirtual(t *testing.T, wrong wrongness, separate bool, c testCase) (err error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		var m *mixer
		if m, err = newMixer(t.Context(), new(memNet).listen, wrong, separate); err != nil {
			return
		}
		defer m.close()
		err = runCase(t.Context(), m, c, t.Logf)
	})
	return err
}

// wantFailure checks that an error blames the backend and not the test itself.
func wantFailure(t *testing.T, err error) {
	t.Helper()
	if _, ok := errors.AsType[*Failure](err); !ok {
		t.Errorf("%v is an error of the fixture, want a *Failure", err)
	}
}

// override changes the correct mixer where the function says so.
func override(when func(s mixState, from, to int) bool, gain float64) wrongness {
	return wrongness{gain: func(s mixState, from, to int) float64 {
		if when(s, from, to) {
			return gain
		}
		return rightGain(s, from, to)
	}}
}

// audibleAfterRemove is a mixer in which person B goes on hearing the removed assistant.
var audibleAfterRemove = override(func(s mixState, from, to int) bool { return s.removes > 0 && from == legX && to == legB }, 1)

// hearsOnePerson is a mixer in which the assistant hears person A only.
var hearsOnePerson = override(func(_ mixState, from, to int) bool { return from == legB && to == legX }, 0)

// mostly is true in 16 of 20 frames. The other four are in a row, so a wait for three good frames ends.
func (s mixState) mostly() bool { return s.frame%20 >= 4 }

// people is true for the way of one person to the other.
func people(from, to int) bool { return from != to && from != legX && to != legX }

// again is true from the second attach to the removal.
func (s mixState) again() bool { return s.attached() && s.attaches > 1 }

// repeated changes a mixer: it sends each packet twice where the function says so.
func (w wrongness) repeated(when func(s mixState, to int) bool) wrongness {
	w.copies = func(s mixState, to int) int {
		if when(s, to) {
			return 2
		}
		return 1
	}
	return w
}

// peopleLose is a mixer in which the people lose each other's frames once. The bounds are numbers of frames after the
// second attach.
func peopleLose(after, until time.Duration) wrongness {
	return override(func(s mixState, from, to int) bool {
		return s.againFor > after*frameTime && s.againFor <= until*frameTime && people(from, to)
	}, 0)
}

var wrongMixers = []struct {
	name     string
	wrong    wrongness
	separate bool
	fails    []string
}{
	{
		name:  "one direction between the people is missing",
		wrong: override(func(_ mixState, from, to int) bool { return from == legA && to == legB }, 0),
		fails: []string{before, during, nothing, after, twice, removeMore, stops, unbroken},
	},
	{
		name:  "a person hears themselves",
		wrong: override(func(_ mixState, from, to int) bool { return from == legA && to == legA }, 1),
		fails: []string{before, bothHear, during, after, twice, stops},
	},
	{
		name:  "the assistant hears itself",
		wrong: override(func(s mixState, from, to int) bool { return s.attached() && from == legX && to == legX }, 1),
		fails: []string{hearsBoth, twice},
	},
	{
		name: "the assistant hears itself in a separate copy", separate: true,
		wrong: override(func(s mixState, from, to int) bool { return s.attached() && from == legX && to == legX }, 1),
		fails: []string{hearsBoth, twice},
	},
	{
		name:  "the assistant hears one person only",
		wrong: hearsOnePerson,
		fails: []string{hearsBoth, nothing, twice, removeMore},
	},
	{
		name:  "the assistant reaches one person only",
		wrong: override(func(_ mixState, from, to int) bool { return from == legX && to == legB }, 0),
		fails: []string{bothHear, during, nothing, twice, removeMore, unbroken},
	},
	{
		name:  "attach answers and the assistant stays silent",
		wrong: override(func(_ mixState, from, _ int) bool { return from == legX }, 0),
		fails: []string{hearsBoth, bothHear, during, nothing, after, twice, removeMore, stops, unbroken},
	},
	{
		name:  "a person is cut while the assistant is attached",
		wrong: override(func(s mixState, from, to int) bool { return s.attached() && from == legA && to == legB }, 0),
		fails: []string{during, twice, stops, unbroken},
	},
	{
		name: "the people pause for 0.5 s at attach",
		wrong: override(func(s mixState, from, to int) bool {
			return s.attached() && s.attachedFor < 500*time.Millisecond && from != legX && to != legX
		}, 0),
		fails: []string{unbroken},
	},
	{
		name:  "the assistant is audible after remove",
		wrong: audibleAfterRemove,
		fails: []string{nothing, twice, removeMore},
	},
	{
		name: "the assistant is audible for 3 s after remove",
		wrong: override(func(s mixState, from, to int) bool {
			return s.removes > 0 && s.removedFor < 3*time.Second && from == legX && to != legX
		}, 1),
		fails: []string{nothing, twice, removeMore},
	},
	{
		name: "the assistant returns 1.3 s after remove",
		wrong: override(func(s mixState, from, to int) bool {
			return s.removes > 0 && s.removedFor >= 1300*time.Millisecond && from == legX && to != legX
		}, 1),
		fails: []string{nothing, twice, removeMore},
	},
	{
		name: "the removed assistant goes on at gain 0.2",
		wrong: override(func(s mixState, from, to int) bool {
			return s.removes > 0 && from == legX && to != legX
		}, 0.2),
		fails: []string{nothing, twice, removeMore},
	},
	{
		name: "the removed assistant still hears both people",
		wrong: override(func(s mixState, from, to int) bool {
			return s.removes > 0 && from != legX && to == legX
		}, 1),
		fails: []string{nothing, twice, removeMore},
	},
	{
		name: "the removed assistant keeps its separate copies", separate: true,
		wrong: override(func(s mixState, from, to int) bool {
			return s.removes > 0 && from != legX && to == legX
		}, 1),
		fails: []string{nothing, twice, removeMore},
	},
	{
		name: "80 ms of audio in every 400 ms",
		wrong: override(func(s mixState, _, _ int) bool {
			return s.mostly()
		}, 0),
		fails: []string{before, hearsBoth, bothHear, during, nothing, after, twice, removeMore, stops, unbroken},
	},
	{
		name: "80 ms of audio in every 400 ms while the assistant is attached",
		wrong: override(func(s mixState, _, _ int) bool {
			return s.attached() && s.mostly()
		}, 0),
		fails: []string{hearsBoth, bothHear, during, twice, stops, unbroken},
	},
	{
		name:  "remove cuts a person",
		wrong: override(func(s mixState, from, to int) bool { return s.removes > 0 && from == legA && to == legB }, 0),
		fails: []string{nothing, after, twice, removeMore, unbroken},
	},
	{
		name:  "the resource exists after remove",
		wrong: wrongness{existsForever: true},
		fails: []string{nothing, after, twice, removeMore, unbroken},
	},
	{
		name: "the second attach doubles the audio",
		wrong: override(func(s mixState, from, to int) bool {
			return s.attached() && s.attaches > 1 && from == legX && to != legX
		}, 2),
		fails: []string{twice},
	},
	{
		name: "the second attach halves the audio",
		wrong: override(func(s mixState, from, to int) bool {
			return s.attached() && s.attaches > 1 && from == legX && to != legX
		}, 0.5),
		fails: []string{twice},
	},
	{
		name:  "the second attach returns another endpoint",
		wrong: wrongness{secondAttachNew: true},
		fails: []string{twice},
	},
	{
		name: "one remove undoes only one of two attaches",
		wrong: override(func(s mixState, from, to int) bool {
			return s.removes > 0 && s.attaches > s.removes && from == legX && to != legX
		}, 1),
		fails: []string{twice},
	},
	{
		name:  "the second remove fails",
		wrong: wrongness{secondRemoveFails: true},
		fails: []string{removeMore},
	},
	{
		name:  "the second remove ends the call of the people",
		wrong: override(func(s mixState, _, _ int) bool { return s.removes > 1 }, 0),
		fails: []string{removeMore},
	},
	{
		name:  "the people fall silent when the assistant stops",
		wrong: override(func(s mixState, _, _ int) bool { return s.stopped }, 0),
		fails: []string{stops},
	},
	{
		name: "the people are cut 1 s after remove",
		wrong: override(func(s mixState, from, to int) bool {
			return s.removes > 0 && s.removedFor >= time.Second && people(from, to)
		}, 0),
		fails: []string{nothing, after, twice, removeMore},
	},
	{
		name: "the people are cut 1.5 s after remove",
		wrong: override(func(s mixState, from, to int) bool {
			return s.removes > 0 && s.removedFor >= 1500*time.Millisecond && people(from, to)
		}, 0),
		fails: []string{nothing, after, twice, removeMore},
	},
	{
		name: "the people are cut 1.5 s after the assistant stops",
		wrong: override(func(s mixState, from, to int) bool {
			return s.stoppedFor >= 1500*time.Millisecond && people(from, to)
		}, 0),
		fails: []string{stops},
	},
	{
		name: "the assistant hears itself in 16 of 20 frames",
		wrong: override(func(s mixState, from, to int) bool {
			return s.attached() && s.mostly() && from == legX && to == legX
		}, 1),
		fails: []string{hearsBoth, twice},
	},
	{
		name:  "a person hears themselves in 16 of 20 frames",
		wrong: override(func(s mixState, from, to int) bool { return s.mostly() && from == legA && to == legA }, 1),
		fails: []string{before, bothHear, during, after, twice, stops},
	},
	{
		name: "a person hears themselves in 16 of 20 frames while nothing is attached",
		wrong: override(func(s mixState, from, to int) bool {
			return !s.attached() && s.mostly() && from == legA && to == legA
		}, 1),
		fails: []string{before, after},
	},
	{
		name:  "the assistant gets 4 of 20 frames",
		wrong: override(func(s mixState, from, to int) bool { return s.mostly() && from != legX && to == legX }, 0),
		fails: []string{hearsBoth, twice},
	},
	{
		name:  "the people get 4 of 20 frames from the assistant",
		wrong: override(func(s mixState, from, to int) bool { return s.mostly() && from == legX && to != legX }, 0),
		fails: []string{bothHear, during, twice},
	},
	{
		// The fault begins after 0.4 s. A case that attaches at once is then always past it, however its first frames fall.
		name: "the people get 4 of 20 frames before the attach",
		wrong: override(func(s mixState, from, to int) bool {
			return s.attaches == 0 && s.frame >= 20 && s.mostly() && people(from, to)
		}, 0),
		fails: []string{before},
	},
	{
		name: "the second attach cuts a person until the removal",
		wrong: override(func(s mixState, from, to int) bool {
			return s.attached() && s.attaches > 1 && from == legA && to == legB
		}, 0),
		fails: []string{twice},
	},
	{
		name: "the people lose 20 frames once, from the second attach on",
		wrong: override(func(s mixState, from, to int) bool {
			return s.againFor > 0 && s.againFor <= 20*frameTime && people(from, to)
		}, 0),
		fails: []string{twice},
	},
	{
		name: "the people are cut for 1 s from the second attach on",
		wrong: override(func(s mixState, from, to int) bool {
			return s.againFor > 0 && s.againFor <= time.Second && people(from, to)
		}, 0),
		fails: []string{twice},
	},
	{
		// The fault begins after 25 frames: person B has heard the assistant again by then, and 50 frames are judged.
		name: "a person loses 20 frames of the assistant once after the second attach",
		wrong: override(func(s mixState, from, to int) bool {
			return s.againFor > 25*frameTime && s.againFor <= 45*frameTime && from == legX && to == legB
		}, 0),
		fails: []string{twice},
	},
	{
		name:  "everybody gets every packet twice",
		wrong: wrongness{}.repeated(func(mixState, int) bool { return true }),
		fails: []string{before, hearsBoth, bothHear, during, nothing, after, twice, removeMore, stops, unbroken},
	},
	{
		name:  "the assistant gets every packet twice from the second attach to the removal",
		wrong: wrongness{}.repeated(func(s mixState, to int) bool { return s.again() && to == legX }),
		fails: []string{twice},
	},
	{
		// The second copies fill what the people lost. The ways of the assistant show that there are too many.
		name:  "everybody gets every packet twice from the second attach to the removal, and the people lose 20 frames",
		wrong: peopleLose(0, 20).repeated(func(s mixState, _ int) bool { return s.again() }),
		fails: []string{twice},
	},
	{
		name:  "the second attach doubles the level of the assistant at person B",
		wrong: override(func(s mixState, from, to int) bool { return s.again() && from == legX && to == legB }, 2),
		fails: []string{twice},
	},
	{
		name:  "the second attach doubles the level of the people at the assistant",
		wrong: override(func(s mixState, from, to int) bool { return s.again() && from != legX && to == legX }, 2),
		fails: []string{twice},
	},
	{
		name:  "the resource never exists",
		wrong: wrongness{existsNever: true},
		fails: []string{nothing, after, twice, removeMore, unbroken},
	},
}

// TestAWrongMixerFailsTheStatedCases is the proof that the cases listen: each wrong mixer fails exactly the stated
// cases, each case is failed by some wrong mixer, and no failure is an error of the test itself.
func TestAWrongMixerFailsTheStatedCases(t *testing.T) {
	t.Parallel()
	caught := map[string]bool{}
	for _, w := range wrongMixers {
		for _, name := range w.fails {
			caught[name] = true
		}
		t.Run(w.name, func(t *testing.T) {
			t.Parallel()
			var failed []string
			for _, c := range cases {
				t.Run(c.name, func(t *testing.T) {
					if err := runVirtual(t, w.wrong, w.separate, c); err != nil {
						failed = append(failed, c.name)
						wantFailure(t, err)
						t.Log(err)
					}
				})
			}
			t.Logf("failed cases: %q", failed)
			if !slices.Equal(failed, w.fails) {
				t.Errorf("failed cases\n got %q\nwant %q", failed, w.fails)
			}
		})
	}
	for _, c := range cases {
		if !caught[c.name] {
			t.Errorf("no wrong mixer fails %s", c.name)
		}
	}
}

// stalled holds back every packet of a mixer from 0.75 s after the second attach until the given time. The second moment
// of the repeated attach, at which its window ends, is 1.0 to 1.15 s after that attach.
func stalled(until time.Duration) func(mixState) time.Duration {
	return func(s mixState) time.Duration {
		if s.againFor < 750*time.Millisecond {
			return 0
		}
		return until - s.againFor
	}
}

// TestAStallAtTheSecondMomentIsNoLoss proves both sides: what is only late does not fail the repeated attach, and what
// never comes fails it.
func TestAStallAtTheSecondMomentIsNoLoss(t *testing.T) {
	t.Parallel()
	c := testCase{twice, attachedTwice}
	t.Run("a right mixer with a stall of 400 ms passes", func(t *testing.T) {
		t.Parallel()
		if err := runVirtual(t, wrongness{delay: stalled(1150 * time.Millisecond)}, false, c); err != nil {
			t.Error(err)
		}
	})
	t.Run("a stall that never ends fails", func(t *testing.T) {
		t.Parallel()
		wantFailure(t, runVirtual(t, wrongness{delay: stalled(time.Hour)}, false, c))
	})
	t.Run("20 frames lost directly before the second moment fail", func(t *testing.T) {
		t.Parallel()
		wantFailure(t, runVirtual(t, peopleLose(30, 50), false, c))
	})
}

// TestAPauseBetweenTheTwoReadsHidesNoLoss pauses the test itself between its reads of what was heard and what was sent.
// The people lose 20 frames, which is as many as come in the pause.
func TestAPauseBetweenTheTwoReadsHidesNoLoss(t *testing.T) {
	t.Parallel()
	for name, readings := range map[string]int{"at the second moment": 0, "at a later reading": 5} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var err error
			paused := 0
			synctest.Test(t, func(t *testing.T) {
				m, openErr := newMixer(t.Context(), new(memNet).listen, peopleLose(0, 20), false)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer m.close()
				left := map[*direction]int{}
				err = runCase(t.Context(), m, testCase{twice, func(r *room) error {
					r.betweenReads = func(d *direction) {
						m.mu.Lock()
						again := m.state.attaches > 1
						m.mu.Unlock()
						// A way that has begun is read for the second moment and after it.
						if !again || !d.began || d.from == r.assistant || d.ear.conns[0] == r.assistant.streams[0] {
							return
						}
						left[d]++
						if left[d] == readings+1 {
							paused++
							time.Sleep(400 * time.Millisecond)
						}
					}
					return attachedTwice(r)
				}}, t.Logf)
			})
			wantFailure(t, err)
			if paused == 0 {
				t.Error("no read was paused")
			}
		})
	}
}

// rightMixer returns a correct mixer in memory, for a test in virtual time.
func rightMixer(t *testing.T) *mixer {
	t.Helper()
	m, err := newMixer(t.Context(), new(memNet).listen, wrongness{}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.close)
	return m
}

// wantFixtureError checks that an error is there and does not blame the backend.
func wantFixtureError(t *testing.T, err error, text string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), text) {
		t.Fatalf("error %v, want one with %q", err, text)
	}
	if _, ok := errors.AsType[*Failure](err); ok {
		t.Fatalf("%v blames the backend", err)
	}
}

func TestHearsRefusesAnEmptyListOfPresentTones(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, _ := rightMixer(t).Humans()
		wantFixtureError(t, a.Hears(nil, []int{assistantTone}), "no present tone")
	})
}

func TestHearsAndDrainReportAClosedSocketAsAFixtureError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := rightMixer(t)
		a, _ := m.Humans()
		_ = a.streams[0].(socket).Close()
		wantFixtureError(t, a.Hears([]int{ToneB}, nil), "closed")
		wantFixtureError(t, Drain(a), "closed")
	})
}

// mutedByRemove is a fixture fault: one party stops sending with the removal.
type mutedByRemove struct {
	*mixer
	party func(*mixer) *Endpoint
}

func (c mutedByRemove) Remove(ctx context.Context, id string) error {
	c.party(c.mixer).Stop()
	return c.mixer.Remove(ctx, id)
}

func TestNoCaseAcceptsTheAbsenceOfAStoppedSender(t *testing.T) {
	t.Parallel()
	for name, party := range map[string]func(*mixer) *Endpoint{
		"the assistant": func(m *mixer) *Endpoint { return m.assistant },
		"person A":      func(m *mixer) *Endpoint { return m.people[0] },
	} {
		for _, c := range cases {
			if !slices.Contains([]string{nothing, twice, removeMore}, c.name) {
				continue
			}
			t.Run(name+" in "+c.name, func(t *testing.T) {
				t.Parallel()
				var err error
				synctest.Test(t, func(t *testing.T) {
					err = runCase(t.Context(), mutedByRemove{rightMixer(t), party}, c, t.Logf)
				})
				wantFixtureError(t, err, name+" sent only")
			})
		}
	}
}

// mutedLater is a fixture fault: one party stops sending some time after the first attach.
type mutedLater struct {
	*mixer
	party func(*mixer) *Endpoint
	after time.Duration
}

func (c mutedLater) Attach(ctx context.Context, id string, tone int) (*Endpoint, error) {
	assistant, err := c.mixer.Attach(ctx, id, tone)
	if c.state.attaches == 1 && err == nil {
		time.AfterFunc(c.after, c.party(c.mixer).Stop)
	}
	return assistant, err
}

// TestAWindowNeedsItsSenders stops one sender in the middle of the judged window of each case. The frames that it did
// not send are no loss in the backend, and the absence of its tone proves nothing.
func TestAWindowNeedsItsSenders(t *testing.T) {
	t.Parallel()
	const assistant = "the assistant"
	parties := map[string]func(*mixer) *Endpoint{
		"person A": func(m *mixer) *Endpoint { return m.people[0] },
		"person B": func(m *mixer) *Endpoint { return m.people[1] },
		assistant:  func(m *mixer) *Endpoint { return m.assistant },
	}
	for _, w := range []struct {
		in, muted string
		after     time.Duration
	}{
		{hearsBoth, "person A", 1600 * time.Millisecond},
		{hearsBoth, assistant, 1600 * time.Millisecond},
		{bothHear, "person A", 1600 * time.Millisecond},
		{bothHear, assistant, 1600 * time.Millisecond},
		{during, "person B", 1600 * time.Millisecond},
		{during, assistant, 1600 * time.Millisecond},
		{after, "person A", 1800 * time.Millisecond},
		{twice, "person B", 1800 * time.Millisecond},
		{twice, assistant, 1800 * time.Millisecond},
		{stops, "person A", 1800 * time.Millisecond},
	} {
		t.Run(w.muted+" in "+w.in, func(t *testing.T) {
			t.Parallel()
			c := cases[slices.IndexFunc(cases, func(c testCase) bool { return c.name == w.in })]
			var err error
			synctest.Test(t, func(t *testing.T) {
				err = runCase(t.Context(), mutedLater{rightMixer(t), parties[w.muted], w.after}, c, t.Logf)
			})
			wantFixtureError(t, err, w.muted+" sent only")
		})
	}
	for name, after := range map[string]time.Duration{"from the start": 0, "in the window": 1200 * time.Millisecond} {
		t.Run("person A "+name+" in "+before, func(t *testing.T) {
			t.Parallel()
			var err error
			synctest.Test(t, func(t *testing.T) {
				m := rightMixer(t)
				time.AfterFunc(after, m.people[0].Stop)
				err = runCase(t.Context(), m, testCase{before, peopleAlone}, t.Logf)
			})
			wantFixtureError(t, err, "person A sent only")
		})
	}
}

// slowAttach is a backend that takes a second for each attach. Meanwhile the frames of the people queue unread.
type slowAttach struct{ *mixer }

func (c slowAttach) Attach(ctx context.Context, id string, tone int) (*Endpoint, error) {
	time.Sleep(time.Second)
	return c.mixer.Attach(ctx, id, tone)
}

func TestFramesFromBeforeTheWindowHideNoLoss(t *testing.T) {
	var err error
	synctest.Test(t, func(t *testing.T) {
		cut := override(func(s mixState, from, to int) bool {
			return s.removes > 0 && s.removedFor < 600*time.Millisecond && from == legA && to == legB
		}, 0)
		m, openErr := newMixer(t.Context(), new(memNet).listen, cut, false)
		if openErr != nil {
			t.Fatal(openErr)
		}
		defer m.close()
		err = runCase(t.Context(), slowAttach{m}, testCase{after, peopleAfter}, t.Logf)
	})
	wantFailure(t, err)
}

func TestStopWaitsForTheSender(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, _ := rightMixer(t).Humans()
		a.Stop()
		sent := a.sent.Load()
		time.Sleep(3 * frameTime)
		if again := a.sent.Load(); again != sent {
			t.Errorf("%d frames sent after Stop", again-sent)
		}
	})
}

func TestASendErrorIsAFixtureError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := rightMixer(t)
		conn, peer, err := m.listen()
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
		c := testCase{name: "passes", run: func(r *room) error {
			r.assistant = Start(r.ctx, conn, peer, assistantTone, 3)
			return poll(r.ctx, hearsLimit, func() (bool, error) { return r.assistant.sendErr.Load() != nil, nil })
		}}
		wantFixtureError(t, runCase(t.Context(), m, c, t.Logf), "send")
	})
}

func TestPollKeepsItsBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		never := func() (bool, error) { return false, nil }
		if err := poll(t.Context(), 2*frameTime, never); !errors.Is(err, errPollBound) {
			t.Errorf("poll = %v, want the end of its bound", err)
		}
		broken := errors.New("lookup failed")
		if err := poll(t.Context(), hearsLimit, func() (bool, error) { return false, broken }); !errors.Is(err, broken) {
			t.Errorf("poll = %v, want the error of the lookup", err)
		}
	})
}

// TestTheLastFramesAreAwaited runs the wait after both people stopped. A sent ten frames; the first eight came in time.
func TestTheLastFramesAreAwaited(t *testing.T) {
	const second = time.Second
	every := func(step, end time.Duration) (at []time.Duration) {
		for d := step; d <= end; d += step {
			at = append(at, d)
		}
		return at
	}
	for _, c := range []struct {
		name        string
		tone, other []time.Duration // when frames with the tone and without it arrive
		sent        int
		ends        time.Duration
		missing     int
		bound       bool
	}{
		{name: "they come after a pause", tone: []time.Duration{2 * second, 2 * second}, sent: 10, ends: 2 * second},
		{
			name: "they come behind many frames without the tone",
			tone: []time.Duration{second, 2 * second}, other: every(frameTime, 5*second), sent: 10, ends: 2 * second,
		},
		{name: "they never come", sent: 10, ends: 3 * second, missing: 2},
		{name: "they never come and other frames do", other: every(frameTime, 5*second), sent: 10, ends: 3 * second, missing: 2},
		{name: "one comes late and one never", tone: []time.Duration{second}, sent: 10, ends: 4 * second, missing: 1},
		{name: "single frames keep coming", tone: every(second, 9*second), sent: 100, ends: 10 * second, missing: 83, bound: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ear := &listener{streams: make([][]heardFrame, 2)} // two streams, so that a silent one does not end the wait
				arrive := func(hz int) {
					ear.mu.Lock()
					defer ear.mu.Unlock()
					ear.streams[0] = append(ear.streams[0], heardFrame{levels: map[int]float64{hz: 2 * presentLevel}, at: time.Now()})
				}
				for range 8 {
					arrive(ToneA)
				}
				for _, after := range c.tone {
					time.AfterFunc(after, func() { arrive(ToneA) })
				}
				for _, after := range c.other {
					time.AfterFunc(after, func() { arrive(assistantTone) })
				}
				d := &direction{name: "from A to B", tone: ToneA, from: &Endpoint{}, ear: ear}
				d.from.sent.Store(int64(c.sent))
				var log strings.Builder
				r := &room{ctx: t.Context(), logf: func(format string, args ...any) { fmt.Fprintf(&log, format, args...) }}

				start := time.Now()
				if err := r.awaitLast([]*direction{d}); err != nil {
					t.Error(err)
				}
				// The frames are looked at once for each frame time.
				if took := time.Since(start); took < c.ends || took > c.ends+2*frameTime {
					t.Errorf("the wait took %v, want %v", took, c.ends)
				}
				if sent, heard, _ := d.count(); sent-heard != c.missing {
					t.Errorf("%d frames are missing, want %d", sent-heard, c.missing)
				}
				if got := strings.Contains(log.String(), "bound"); got != c.bound {
					t.Errorf("the bound is in the log: %t, want %t; log %q", got, c.bound, log.String())
				}
				time.Sleep(5 * second) // the other frames end
			})
		})
	}
}

// slowingSocket delivers what it sends one second late from the given time on, like a backend that fills a buffer.
type slowingSocket struct {
	socket
	from time.Time
}

func (s slowingSocket) WriteToUDPAddrPort(packet []byte, to netip.AddrPort) (int, error) {
	if time.Now().Before(s.from) {
		return s.socket.WriteToUDPAddrPort(packet, to)
	}
	late := slices.Clone(packet)
	time.AfterFunc(time.Second, func() { _, _ = s.socket.WriteToUDPAddrPort(late, to) })
	return len(packet), nil
}

func TestFramesThatComeLateAreNotMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		network, from := new(memNet), time.Now().Add(holdTime+holdTime/2) // while the people are watched
		m, err := newMixer(t.Context(), func() (socket, netip.AddrPort, error) {
			s, address, err := network.listen()
			return slowingSocket{s, from}, address, err
		}, wrongness{}, false)
		if err != nil {
			t.Fatal(err)
		}
		defer m.close()
		if err := runCase(t.Context(), m, testCase{unbroken, peopleNotInterrupted}, t.Logf); err != nil {
			t.Error(err)
		}
	})
}

func TestTheReportNamesWhatIsNotDeclared(t *testing.T) {
	got := Backend{Name: "x", Version: "1", SeparateStreams: true}.report()
	want := []string{
		"backend x, version 1, digest unknown",
		"separate streams: declared, no base case checks it",
		"selective injection: not declared",
	}
	if !slices.Equal(got, want) {
		t.Errorf("report\n got %q\nwant %q", got, want)
	}
}
