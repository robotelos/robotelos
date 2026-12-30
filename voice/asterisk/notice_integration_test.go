// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build integration

package asterisk

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/mediatest"
)

// The sound that scripts/test-asterisk-mixer-lab.sh installs in "en": voice/asterisk/cmd/notice-tone.
const (
	noticeSound  = "robotelos-notice"
	noticeTone   = 400
	noticeLength = 5 * time.Second
)

// noticeLab is the mixer lab with two people and a second Stasis application that has no channel in the bridge, so that the
// events of a playback reach it only through the subscription.
type noticeLab struct {
	mixerLab
	a, b      markerEndpoint
	listener  *Client
	events    *Events
	playbacks *Playbacks
	notice    *BridgeNotice
	started   <-chan string
	finished  <-chan Playback
}

func startNoticeLab(t *testing.T) noticeLab {
	t.Helper()
	lab := startMixerLab(t)
	a, b := lab.addHumans(t)
	listener, err := New(os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI"), os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI_USER"),
		os.Getenv("ROBOTELOS_TEST_ASTERISK_ARI_PASSWORD"), "lab-notice-"+lab.suffix)
	if err != nil {
		t.Fatal(err)
	}
	events, err := listener.Events(lab.ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = events.Close() })
	playbacks := &Playbacks{}
	started, finished := make(chan string, 8), make(chan Playback, 8)
	go func() {
		for {
			event, err := events.Next(lab.ctx)
			if err != nil {
				playbacks.End(err)
				return
			}
			if event.Playback != nil && event.Type == "PlaybackStarted" {
				select {
				case started <- event.Playback.ID:
				default:
				}
			}
			if event.Playback != nil && event.Type == "PlaybackFinished" {
				select {
				case finished <- *event.Playback:
				default:
				}
			}
			playbacks.Deliver(event)
		}
	}()
	// Asterisk may register the application shortly after the handshake.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		code, err := listener.call(lab.ctx, http.MethodGet, []string{"applications", listener.app}, nil, nil)
		if code == http.StatusOK && err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the second application is not registered: %v", err)
		}
	}
	notice, err := NewBridgeNotice(listener, lab.bridge, playbacks, noticeSound, 3*noticeLength)
	if err != nil {
		t.Fatal(err)
	}
	return noticeLab{
		mixerLab: lab, a: a, b: b, listener: listener, events: events, playbacks: playbacks, notice: notice,
		started: started, finished: finished,
	}
}

func (l noticeLab) give(language string) <-chan error {
	given := make(chan error, 1)
	go func() { given <- l.notice.Give(l.ctx, language) }()
	return given
}

func (l noticeLab) awaitStarted(t *testing.T, given <-chan error) string {
	t.Helper()
	select {
	case id := <-l.started:
		return id
	case err := <-given:
		t.Fatalf("the notice ended before its playback started: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("no PlaybackStarted")
	}
	return ""
}

func ended(t *testing.T, given <-chan error) error {
	t.Helper()
	select {
	case err := <-given:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("Give did not end")
		return nil
	}
}

// onlyPeople fails when anything but the two people is listed as a member of the bridge.
func (l noticeLab) onlyPeople(t *testing.T) {
	t.Helper()
	members, err := l.client.Members(l.ctx, l.bridge)
	want := []string{"a-" + l.suffix, "b-" + l.suffix}
	slices.Sort(members)
	if err != nil || !slices.Equal(members, want) {
		t.Fatalf("in the bridge are %q, want %q: %v", members, want, err)
	}
}

// noTone checks that both people hear each other and not the notice.
func (l noticeLab) noTone(t *testing.T) {
	t.Helper()
	l.a.hears(t, []int{mediatest.ToneB}, []int{mediatest.ToneA, noticeTone})
	l.b.hears(t, []int{mediatest.ToneA}, []int{mediatest.ToneB, noticeTone})
}

// awaitGone waits until Asterisk knows the playback no more.
func (l noticeLab) awaitGone(t *testing.T, id string, limit time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(l.ctx, limit)
	defer cancel()
	for {
		code, err := l.client.call(ctx, http.MethodGet, []string{"playbacks", id}, nil, nil)
		if code == http.StatusNotFound {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the playback is still there: %d %v", code, err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestTheBridgePlaysTheNotice(t *testing.T) {
	l := startNoticeLab(t)
	given := l.give("en")
	l.awaitStarted(t, given)
	heard := make(chan error, 2)
	go func() { heard <- l.a.Hears([]int{noticeTone, mediatest.ToneB}, []int{mediatest.ToneA}) }()
	go func() { heard <- l.b.Hears([]int{noticeTone, mediatest.ToneA}, []int{mediatest.ToneB}) }()
	var err error
	for playing := true; playing; {
		l.onlyPeople(t)
		select {
		case err = <-given:
			playing = false
		case <-time.After(100 * time.Millisecond):
		}
	}
	if err != nil {
		t.Fatalf("give: %v", err)
	}
	for range 2 {
		if err := <-heard; err != nil {
			t.Errorf("a person did not hear the notice: %v", err)
		}
	}
	l.onlyPeople(t)
	l.noTone(t)
}

func TestANoticeInAMissingLanguageIsRefused(t *testing.T) {
	l := startNoticeLab(t)
	// Without this the application would hear of no playback at all, and the look for one would prove nothing.
	if err := l.listener.Subscribe(l.ctx, "bridge:"+l.bridge); err != nil {
		t.Fatal(err)
	}
	if err := l.notice.Give(l.ctx, "de"); !errors.Is(err, ErrNoSound) {
		t.Fatalf("give: %v", err)
	}
	l.noTone(t)
	select {
	case id := <-l.started:
		t.Fatalf("playback %s started", id)
	case <-time.After(500 * time.Millisecond):
	}
}

func TestALostEventStreamMeansNoNotice(t *testing.T) {
	l := startNoticeLab(t)
	given := l.give("en")
	id := l.awaitStarted(t, given)
	began := time.Now()
	if err := l.events.Close(); err != nil {
		t.Fatal(err)
	}
	err := ended(t, given)
	if err == nil || !strings.Contains(err.Error(), "events ended") || strings.Contains(err.Error(), "stop the notice") {
		t.Fatalf("give: %v", err)
	}
	// Long before the sound would have ended by itself.
	l.awaitGone(t, id, time.Second)
	if took := time.Since(began); took >= noticeLength-time.Second {
		t.Fatalf("the playback was gone only after %v", took)
	}
	l.noTone(t)
}

// Asterisk reports "done" also for a playback that was stopped. This is the known limit of the notice.
func TestAStoppedNoticeReportsItsState(t *testing.T) {
	l := startNoticeLab(t)
	given := l.give("en")
	id := l.awaitStarted(t, given)
	began := time.Now()
	if err := l.client.StopPlayback(l.ctx, id); err != nil {
		t.Fatal(err)
	}
	err := ended(t, given)
	if took := time.Since(began); took >= noticeLength-time.Second {
		t.Fatalf("the notice ended only after %v", took)
	}
	select {
	case playback := <-l.finished:
		t.Logf("a stopped playback finishes as %q", playback.State)
		if playback.ID != id || playback.State != "done" {
			t.Errorf("finished %+v, want %s done", playback, id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no PlaybackFinished")
	}
	if err != nil {
		t.Errorf("give: %v", err)
	}
}
