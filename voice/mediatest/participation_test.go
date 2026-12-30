// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mediatest

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/participation"
)

// The names of the participation cases, as the table of wrong providers and products states them.
const (
	consents     = "no-assistant-without-both-consents"
	silent       = "silent-until-attached"
	revokedOwner = "revocation-ends-the-audio-owner"
	revokedOther = "revocation-ends-the-audio-other"
)

// runParticipationVirtual runs one case on a call of its own in virtual time.
func runParticipationVirtual(t *testing.T, wrong wrongness, p product, c participationCase) (err error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		var m *mixer
		if m, err = newMixer(t.Context(), new(memNet).listen, wrong, false); err != nil {
			return
		}
		defer m.close()
		err = runParticipation(t.Context(), memParticipation(m), p, c, t.Logf)
	})
	return err
}

func TestARightProviderPassesEveryParticipationCase(t *testing.T) {
	t.Parallel()
	for _, latency := range []time.Duration{0, 100 * time.Millisecond} {
		right := wrongness{delay: func(mixState) time.Duration { return latency }}
		for _, c := range participationCases {
			t.Run(fmt.Sprintf("latency %v/%s", latency, c.name), func(t *testing.T) {
				t.Parallel()
				if err := runParticipationVirtual(t, right, product{}, c); err != nil {
					t.Error(err)
				}
			})
		}
	}
}

// TestParticipationWorksOnRealSockets runs the cases in real time with the transport of the product. The test itself is
// not parallel, so the tests in virtual time, which take every CPU, wait for it. The cases only run beside each other.
func TestParticipationWorksOnRealSockets(t *testing.T) { //nolint:tparallel // as said above
	for _, c := range participationCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m, err := newMixer(t.Context(), listenLoopback, wrongness{}, false)
			if err != nil {
				t.Fatal(err)
			}
			defer m.close()
			if err := runParticipation(t.Context(), nativeParticipation(m), product{}, c, t.Logf); err != nil {
				t.Error(err)
			}
		})
	}
}

// lenient is an admission that lets the assistant in with too few consents. It gives the missing ones itself.
type lenient struct {
	*participation.Session
	needed int
	given  map[participation.Principal]bool
}

func (l *lenient) Consent(subject participation.Principal, allowed bool) (uint64, error) {
	l.given[subject] = allowed
	return l.Session.Consent(subject, allowed)
}

func (l *lenient) Reserve(subject participation.Principal, req participation.Request) (*participation.Activation, bool, error) {
	given := 0
	for _, allowed := range l.given {
		if allowed {
			given++
		}
	}
	if given >= l.needed {
		for _, person := range []participation.Principal{req.Scope.Owner, req.Scope.Other} {
			var err error
			if req.ConsentRevision, err = l.Session.Consent(person, true); err != nil {
				return nil, false, err
			}
		}
	}
	return l.Session.Reserve(subject, req)
}

func needs(consents int) product {
	return product{admission: func(s *participation.Session, _ Provider) admission {
		return &lenient{Session: s, needed: consents, given: map[participation.Principal]bool{}}
	}}
}

// hasty is an admission that asks the provider before it decides.
type hasty struct {
	*participation.Session
	provider Provider
}

func (h hasty) Reserve(subject participation.Principal, req participation.Request) (*participation.Activation, bool, error) {
	if _, err := h.provider.Exists(context.Background(), req.ID); err != nil {
		return nil, false, err
	}
	return h.Session.Reserve(subject, req)
}

// playFrom takes Play from one transport and everything else from the other.
type playFrom struct {
	voice.Transport
	play voice.Transport
}

func (p playFrom) Play(pcm []int16) error { return p.play.Play(pcm) }

// latePlay goes on for 200 ms after the guard refused the first frame of an activation that had been active.
type latePlay struct {
	voice.Transport
	raw        voice.Transport
	activation *participation.Activation
	until      time.Time
}

func (p *latePlay) Play(pcm []int16) error {
	err := p.Transport.Play(pcm)
	if err == nil || p.activation.State() != participation.Closing {
		return err
	}
	if p.until.IsZero() {
		p.until = time.Now().Add(200 * time.Millisecond)
	}
	if time.Now().After(p.until) {
		return err
	}
	return p.raw.Play(pcm)
}

// TestAWrongProviderOrProductFailsTheStatedCases is the proof that the participation cases listen: each row fails exactly
// the stated cases, each case is failed by some row, and no failure is an error of the test itself.
func TestAWrongProviderOrProductFailsTheStatedCases(t *testing.T) {
	t.Parallel()
	afterRemove := func(way func(from, to int) bool) wrongness {
		return override(func(s mixState, from, to int) bool { return s.removes > 0 && from != to && way(from, to) }, 1)
	}
	caught := map[string]bool{}
	for _, w := range []struct {
		name  string
		wrong wrongness
		with  product
		fails []string
	}{
		{
			name: "the resource is in the call after create",
			wrong: override(func(s mixState, from, to int) bool {
				return s.removes == 0 && from != to
			}, 1),
			fails: []string{silent},
		},
		{
			name:  "attach answers and brings nobody in",
			wrong: override(func(_ mixState, from, to int) bool { return from == legX || to == legX }, 0),
			fails: []string{silent, revokedOwner, revokedOther},
		},
		{
			name:  "remove only answers",
			wrong: afterRemove(func(int, int) bool { return true }),
			fails: []string{revokedOwner, revokedOther},
		},
		{
			name:  "remove takes out only the way to the people",
			wrong: afterRemove(func(_, to int) bool { return to == legX }),
			fails: []string{revokedOwner, revokedOther},
		},
		{
			name:  "remove takes out only the way to the assistant",
			wrong: afterRemove(func(from, _ int) bool { return from == legX }),
			fails: []string{revokedOwner, revokedOther},
		},
		{
			name:  "the resource never exists",
			wrong: wrongness{existsNever: true},
			fails: []string{revokedOwner, revokedOther},
		},
		{
			name:  "every resource exists forever",
			wrong: wrongness{existsForever: true},
			fails: []string{silent, revokedOwner, revokedOther},
		},
		{
			name: "remove cuts the people for 0.5 s",
			wrong: override(func(s mixState, from, to int) bool {
				return s.removes > 0 && s.removedFor < 500*time.Millisecond && people(from, to)
			}, 0),
			fails: []string{revokedOwner, revokedOther},
		},
		{
			// Only the count over the whole case sees it: the first window begins later.
			name: "the people pause for 0.5 s at attach",
			wrong: override(func(s mixState, from, to int) bool {
				return s.attached() && s.attachedFor < 500*time.Millisecond && people(from, to)
			}, 0),
			fails: []string{revokedOwner, revokedOther},
		},
		{
			// The consent is taken back about 2.5 s after the attach. Only the tap sees that the silence is no proof then.
			name: "the assistant gets nothing for 1 s while the guard refuses",
			wrong: override(func(s mixState, _, to int) bool {
				return to == legX && s.attachedFor > 4500*time.Millisecond && s.attachedFor <= 5500*time.Millisecond
			}, 0),
			fails: []string{revokedOwner, revokedOther},
		},
		{
			// The guard is closed by then. Only the part around the guard sees that the silence came from the backend.
			name: "the people stop hearing the assistant 5 s after the attach",
			wrong: override(func(s mixState, from, to int) bool {
				return from == legX && to != legX && s.attachedFor > 5*time.Second
			}, 0),
			fails: []string{revokedOwner, revokedOther},
		},
		{
			// The people hear it in the first half second, which is not judged. Only the count of the frames sees it.
			name: "Play ends 200 ms late",
			with: product{guard: func(a *participation.Activation, raw voice.Transport) voice.Transport {
				guarded := a.GuardAudio(raw)
				return playFrom{Transport: guarded, play: &latePlay{Transport: guarded, raw: raw, activation: a}}
			}},
			fails: []string{revokedOwner, revokedOther},
		},
		{
			name:  "no guard",
			with:  product{guard: func(_ *participation.Activation, raw voice.Transport) voice.Transport { return raw }},
			fails: []string{silent, revokedOwner, revokedOther},
		},
		{
			name: "a guard only for Play",
			with: product{guard: func(a *participation.Activation, raw voice.Transport) voice.Transport {
				return playFrom{Transport: raw, play: a.GuardAudio(raw)}
			}},
			fails: []string{revokedOwner, revokedOther},
		},
		{
			name: "a guard only for the handler",
			with: product{guard: func(a *participation.Activation, raw voice.Transport) voice.Transport {
				return playFrom{Transport: a.GuardAudio(raw), play: raw}
			}},
			fails: []string{silent, revokedOwner, revokedOther},
		},
		{name: "one consent is enough", with: needs(1), fails: []string{consents}},
		{name: "no consent is needed", with: needs(0), fails: []string{consents}},
		{
			name:  "the provider is asked before the refusal",
			with:  product{admission: func(s *participation.Session, p Provider) admission { return hasty{s, p} }},
			fails: []string{consents},
		},
	} {
		for _, name := range w.fails {
			caught[name] = true
		}
		t.Run(w.name, func(t *testing.T) {
			t.Parallel()
			var failed []string
			for _, c := range participationCases {
				t.Run(c.name, func(t *testing.T) {
					if err := runParticipationVirtual(t, w.wrong, w.with, c); err != nil {
						failed = append(failed, c.name)
						wantFailure(t, err)
						t.Log(err)
					}
				})
			}
			if !slices.Equal(failed, w.fails) {
				t.Errorf("failed cases\n got %q\nwant %q", failed, w.fails)
			}
		})
	}
	for _, c := range participationCases {
		if !caught[c.name] {
			t.Errorf("no row fails %s", c.name)
		}
	}
}

// brokenPlay is a transport whose Play fails, or waits until the case ends.
type brokenPlay struct {
	voice.Transport
	play func() error
}

func (b brokenPlay) Play(pcm []int16) error {
	if err := b.play(); err != nil {
		return err
	}
	return b.Transport.Play(pcm)
}

// TestAFaultOfTheAssistantIsAFixtureError breaks Play of the assistant's transport. A refusal of the guard is the only
// error that is none, and a silence proves nothing when nobody speaks.
func TestAFaultOfTheAssistantIsAFixtureError(t *testing.T) {
	t.Parallel()
	for _, w := range []struct {
		name, text string
		play       func(ctx context.Context, m *mixer) error
	}{
		{"Play fails", "send a tone", func(context.Context, *mixer) error { return errors.New("broken") }},
		{"the assistant falls silent with the removal", "the assistant sent only", func(ctx context.Context, m *mixer) error {
			m.mu.Lock()
			removed := m.state.removes > 0
			m.mu.Unlock()
			if removed {
				<-ctx.Done()
			}
			return nil
		}},
	} {
		t.Run(w.name, func(t *testing.T) {
			t.Parallel()
			var err error
			synctest.Test(t, func(t *testing.T) {
				m := rightMixer(t)
				call := memParticipation(m)
				provider := call.Provider.(*memProvider)
				enter := provider.enter
				provider.enter = func(ctx context.Context, conn socket, peer netip.AddrPort) (voice.Transport, error) {
					transport, err := enter(ctx, conn, peer)
					return brokenPlay{transport, func() error { return w.play(ctx, m) }}, err
				}
				err = runParticipation(t.Context(), call, product{}, participationCases[len(participationCases)-1], t.Logf)
			})
			wantFixtureError(t, err, w.text)
		})
	}
}

// TestRunParticipationGivesEveryCaseItsOwnCall needs no audio: every case ends before it starts.
func TestRunParticipationGivesEveryCaseItsOwnCall(t *testing.T) {
	var got []string
	RunParticipation(t, ParticipationBackend{Name: "no audio", Call: func(t *testing.T) ParticipationCall {
		t.Helper()
		got = append(got, t.Name())
		t.SkipNow()
		return ParticipationCall{}
	}})
	want := []string{consents, silent, revokedOwner, revokedOther}
	for i, name := range want {
		want[i] = t.Name() + "/" + name
	}
	if !slices.Equal(got, want) {
		t.Errorf("calls\n got %q\nwant %q", got, want)
	}
}

// TestAWindowThatGoesOnFindsWhatTheOthersFind runs the window that stops nobody. It begins about 30 frames after the
// people, and its second moment is 50 frames later.
func TestAWindowThatGoesOnFindsWhatTheOthersFind(t *testing.T) {
	t.Parallel()
	losing := override(func(s mixState, from, to int) bool { return s.frame >= 45 && s.frame < 65 && people(from, to) }, 0)
	for _, w := range []struct {
		name   string
		wrong  wrongness
		paused bool
		fails  bool
	}{
		{"a right mixer", wrongness{}, false, false},
		{"a right mixer and a pause between the reads", wrongness{}, true, false},
		{"20 lost frames", losing, false, true},
		{"20 lost frames and a pause between the reads", losing, true, true},
		{"every packet twice", wrongness{}.repeated(func(mixState, int) bool { return true }), false, true},
	} {
		t.Run(w.name, func(t *testing.T) {
			t.Parallel()
			var err error
			paused := map[*direction]bool{}
			synctest.Test(t, func(t *testing.T) {
				m, openErr := newMixer(t.Context(), new(memNet).listen, w.wrong, false)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer m.close()
				err = runCase(t.Context(), m, testCase{"window", func(r *room) error {
					r.betweenReads = func(d *direction) {
						if w.paused && d.began && !paused[d] { // the second moment
							paused[d] = true
							time.Sleep(400 * time.Millisecond)
						}
					}
					ws := r.watchPeople(assistantTone)
					defer ws.stop()
					result := r.judgeGoingOn(ws)
					sent := r.a.sent.Load()
					time.Sleep(5 * frameTime)
					if r.a.sent.Load() == sent || r.b.sent.Load() == 0 {
						t.Error("the window stopped a person")
					}
					return result
				}}, t.Logf)
			})
			if w.paused && len(paused) != 2 {
				t.Errorf("%d ways were paused, want 2", len(paused))
			}
			if w.fails {
				wantFailure(t, err)
			} else if err != nil {
				t.Error(err)
			}
		})
	}
}
