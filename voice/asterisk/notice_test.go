// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
)

var _ voice.Notice = (*BridgeNotice)(nil)

// noticeARI answers the requests of a notice. Set it up before the first Give.
type noticeARI struct {
	soundStatus, subscribeStatus, playStatus, stopStatus int
	sound                                                string
	dropPlay                                             bool            // the answer to the play request is lost
	played                                               func(id string) // runs inside the play request, before the answer
	playbacks                                            Playbacks
	client                                               *Client

	mu    sync.Mutex
	asked []string
	id    string // of the playback that was asked for
}

func newNoticeARI(t *testing.T) *noticeARI {
	t.Helper()
	f := &noticeARI{
		soundStatus: http.StatusOK, subscribeStatus: http.StatusOK, playStatus: http.StatusCreated, stopStatus: http.StatusNoContent,
		sound: `{"id":"robotelos-notice","formats":[{"language":"en","format":"slin"}]}`,
	}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	var err error
	if f.client, err = New(server.URL+"/ari", "lab", eventsPassword, "lab-app"); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *noticeARI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	line := r.Method + " " + r.URL.Path
	if r.URL.RawQuery != "" {
		line += "?" + r.URL.RawQuery
	}
	f.mu.Lock()
	f.asked = append(f.asked, line)
	f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/ari/sounds/"):
		w.WriteHeader(f.soundStatus)
		_, _ = io.WriteString(w, f.sound)
	case strings.HasSuffix(r.URL.Path, "/subscription"):
		w.WriteHeader(f.subscribeStatus)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/ari/bridges/room/play/"):
		id := strings.TrimPrefix(r.URL.Path, "/ari/bridges/room/play/")
		f.mu.Lock()
		f.id = id
		f.mu.Unlock()
		if f.played != nil {
			f.played(id)
		}
		if f.dropPlay {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(f.playStatus)
	case r.Method == http.MethodDelete:
		w.WriteHeader(f.stopStatus)
	default:
		w.WriteHeader(http.StatusTeapot)
	}
}

// requests returns what was asked, with the playback ID replaced by ID.
func (f *noticeARI) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.asked)
	for i := range out {
		if f.id != "" {
			out[i] = strings.ReplaceAll(out[i], f.id, "ID")
		}
	}
	return out
}

func (f *noticeARI) notice(t *testing.T, limit time.Duration) *BridgeNotice {
	t.Helper()
	n, err := NewBridgeNotice(f.client, "room", &f.playbacks, "robotelos-notice", limit)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// finishes makes the fake report the state while the play request is still open.
func (f *noticeARI) finishes(state string) {
	f.played = func(id string) { f.playbacks.Deliver(finishedEvent(id, state)) }
}

const (
	askSound     = "GET /ari/sounds/robotelos-notice"
	askSubscribe = "POST /ari/applications/lab-app/subscription?eventSource=bridge%3Aroom"
	askPlay      = "POST /ari/bridges/room/play/ID?lang=en&media=sound%3Arobotelos-notice"
	askStop      = "DELETE /ari/playbacks/ID"
)

func (f *noticeARI) wasAsked(t *testing.T, want ...string) {
	t.Helper()
	if got := f.requests(); !slices.Equal(got, want) {
		t.Errorf("asked\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func (f *noticeARI) nobodyWaits(t *testing.T) {
	t.Helper()
	f.playbacks.mu.Lock()
	defer f.playbacks.mu.Unlock()
	if n := len(f.playbacks.waiting); n != 0 {
		t.Errorf("%d waiters left", n)
	}
}

// An event that arrives inside the play request is not lost, so the waiter is registered before that request.
func TestANoticeThatFinishesDuringThePlayRequestIsGiven(t *testing.T) {
	f := newNoticeARI(t)
	f.finishes("done")
	if err := f.notice(t, 5*time.Second).Give(soon(t), "en"); err != nil {
		t.Fatal(err)
	}
	f.wasAsked(t, askSound, askSubscribe, askPlay)
	f.nobodyWaits(t)
}

func TestAFailedPlaybackIsNoNoticeAndNeedsNoStop(t *testing.T) {
	f := newNoticeARI(t)
	f.finishes("failed")
	err := f.notice(t, 5*time.Second).Give(soon(t), "en")
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("give: %v", err)
	}
	f.wasAsked(t, askSound, askSubscribe, askPlay)
	f.nobodyWaits(t)
}

func TestANoticeWithoutDoneIsStopped(t *testing.T) {
	for name, tc := range map[string]struct {
		played func(f *noticeARI, id string)
		want   string
	}{
		"another state":   {func(f *noticeARI, id string) { f.playbacks.Deliver(finishedEvent(id, "paused")) }, "paused"},
		"the stream ends": {func(f *noticeARI, _ string) { f.playbacks.End(errors.New("socket lost")) }, "socket lost"},
		"the limit":       {func(f *noticeARI, _ string) { f.playbacks.Deliver(finishedEvent("another", "done")) }, "limit"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newNoticeARI(t)
			f.played = func(id string) { tc.played(f, id) }
			err := f.notice(t, 100*time.Millisecond).Give(soon(t), "en")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("give: %v, want %q", err, tc.want)
			}
			f.wasAsked(t, askSound, askSubscribe, askPlay, askStop)
			f.nobodyWaits(t)
		})
	}
}

func TestAnEndedContextStopsTheNotice(t *testing.T) {
	f := newNoticeARI(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.played = func(string) { time.AfterFunc(50*time.Millisecond, cancel) }
	if err := f.notice(t, 5*time.Second).Give(ctx, "en"); !errors.Is(err, context.Canceled) {
		t.Fatalf("give: %v", err)
	}
	f.wasAsked(t, askSound, askSubscribe, askPlay, askStop)
	f.nobodyWaits(t)
}

func TestARefusedPlayRequestIsStopped(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusConflict, http.StatusInternalServerError} {
		f := newNoticeARI(t)
		f.playStatus = status
		err := f.notice(t, 5*time.Second).Give(soon(t), "en")
		refused, ok := errors.AsType[*StatusError](err)
		if !ok || refused.Code != status {
			t.Errorf("give: %v, want status %d", err, status)
		}
		f.wasAsked(t, askSound, askSubscribe, askPlay, askStop)
		f.nobodyWaits(t)
	}
}

func TestAPlayRequestWithoutAnAnswerIsStopped(t *testing.T) {
	f := newNoticeARI(t)
	f.dropPlay = true
	if err := f.notice(t, 5*time.Second).Give(soon(t), "en"); err == nil {
		t.Fatal("a lost answer was taken as given")
	}
	f.wasAsked(t, askSound, askSubscribe, askPlay, askStop)
}

func TestAFailedStopIsReportedWithTheReason(t *testing.T) {
	f := newNoticeARI(t)
	f.stopStatus = http.StatusInternalServerError
	err := f.notice(t, 50*time.Millisecond).Give(soon(t), "en")
	if err == nil || !strings.Contains(err.Error(), "limit") || !strings.Contains(err.Error(), "stop the notice") {
		t.Fatalf("give: %v", err)
	}
	f = newNoticeARI(t)
	f.stopStatus = http.StatusNotFound // gone already
	if err := f.notice(t, 50*time.Millisecond).Give(soon(t), "en"); err == nil || strings.Contains(err.Error(), "stop the notice") {
		t.Fatalf("give: %v", err)
	}
}

func TestNothingIsPlayedWithoutTheSoundInTheLanguage(t *testing.T) {
	for name, tc := range map[string]struct {
		status         int
		body, language string
		noSound        bool
	}{
		"no such sound":    {http.StatusNotFound, "", "en", true},
		"another language": {http.StatusOK, `{"formats":[{"language":"en","format":"slin"}]}`, "de", true},
		"no region match":  {http.StatusOK, `{"formats":[{"language":"de","format":"slin"}]}`, "de_DE", true},
		"no formats":       {http.StatusOK, `{}`, "en", true},
		"a server failure": {http.StatusInternalServerError, "", "en", false},
		"not JSON":         {http.StatusOK, "{", "en", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newNoticeARI(t)
			f.soundStatus, f.sound = tc.status, tc.body
			err := f.notice(t, time.Second).Give(soon(t), tc.language)
			if err == nil || errors.Is(err, ErrNoSound) != tc.noSound {
				t.Fatalf("give: %v", err)
			}
			if tc.noSound && !strings.Contains(err.Error(), `no notice in language "`+tc.language+`"`) {
				t.Errorf("give: %v", err)
			}
			f.wasAsked(t, askSound)
		})
	}
}

func TestABadLanguageTagAsksNothing(t *testing.T) {
	f := newNoticeARI(t)
	n := f.notice(t, time.Second)
	for _, language := range []string{"", "e", "EN", "en-US", "en&media=x", "../en", "english", "en_"} {
		if err := n.Give(soon(t), language); err == nil {
			t.Errorf("accepted %q", language)
		}
	}
	f.wasAsked(t)
}

func TestARefusedSubscriptionPlaysNothing(t *testing.T) {
	f := newNoticeARI(t)
	f.subscribeStatus = http.StatusNotFound
	if err := f.notice(t, time.Second).Give(soon(t), "en"); err == nil {
		t.Fatal("given without the subscription")
	}
	f.wasAsked(t, askSound, askSubscribe)
}

func TestABridgeNoticeNeedsItsSettings(t *testing.T) {
	f := newNoticeARI(t)
	p := &Playbacks{}
	for name, build := range map[string]func() (*BridgeNotice, error){
		"no client":  func() (*BridgeNotice, error) { return NewBridgeNotice(nil, "room", p, "notice", time.Second) },
		"bad bridge": func() (*BridgeNotice, error) { return NewBridgeNotice(f.client, "a/b", p, "notice", time.Second) },
		"no router":  func() (*BridgeNotice, error) { return NewBridgeNotice(f.client, "room", nil, "notice", time.Second) },
		"no sound":   func() (*BridgeNotice, error) { return NewBridgeNotice(f.client, "room", p, "", time.Second) },
		"no limit":   func() (*BridgeNotice, error) { return NewBridgeNotice(f.client, "room", p, "notice", 0) },
		"negative":   func() (*BridgeNotice, error) { return NewBridgeNotice(f.client, "room", p, "notice", -time.Second) },
	} {
		if _, err := build(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestInvalidPlaybackInputsSendNothing(t *testing.T) {
	f := newNoticeARI(t)
	ctx, c := soon(t), f.client
	if _, err := c.Sound(ctx, "a/b"); err == nil {
		t.Error("sound")
	}
	for _, source := range []string{"", "room", "bridge:", "bridge:a/b", ":room"} {
		if err := c.Subscribe(ctx, source); err == nil {
			t.Errorf("subscribed to %q", source)
		}
	}
	for _, args := range [][2]string{{"a/b", "id"}, {"room", "a/b"}} {
		if err := c.PlayToBridge(ctx, args[0], args[1], "sound:x", "en"); err == nil {
			t.Errorf("played %q", args)
		}
	}
	if err := c.StopPlayback(ctx, "../x"); err == nil {
		t.Error("stop")
	}
	f.wasAsked(t)
}
