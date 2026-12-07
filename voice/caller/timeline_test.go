// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/caller"
)

// heardPerson is a person who hears stretches of agent speech that a test sets.
type heardPerson struct {
	fakePerson
	hmu    sync.Mutex
	heard  []caller.AgentSpeech
	speak  time.Duration // how long Speak takes
	failed error         // what Speak returns
}

func (p *heardPerson) Speak(context.Context, []int16) error {
	time.Sleep(p.speak)
	return p.failed
}

func (p *heardPerson) AgentStretches() []caller.AgentSpeech {
	p.hmu.Lock()
	defer p.hmu.Unlock()
	return append([]caller.AgentSpeech(nil), p.heard...)
}

func (p *heardPerson) hear(start, end time.Time) {
	p.hmu.Lock()
	defer p.hmu.Unlock()
	p.heard = append(p.heard, caller.AgentSpeech{Start: start, End: end})
}

func startHeard(t *testing.T, p *heardPerson, timelineTimeout time.Duration) (*caller.Caller, *caller.Call) {
	t.Helper()
	c := &caller.Caller{Gateway: &fakeGateway{}, TTS: &fakeTTS{}, NewPerson: func() caller.Person { return p }, TimelineTimeout: timelineTimeout}
	call, err := c.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	if err != nil {
		t.Fatal(err)
	}
	return c, call
}

func get(t *testing.T, srv *httptest.Server, path, token string) (status int, body string) {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, http.NoBody)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

func TestTheTimelineListsTheAgentsStretchesAndTheOwnSoundsSinceTheCallJoined(t *testing.T) {
	p := &heardPerson{speak: 100 * time.Millisecond}
	before := time.Now()
	c, call := startHeard(t, p, 0)
	srv := httptest.NewServer(c.Handler("secret"))
	t.Cleanup(srv.Close)
	path := "/v1/calls/" + call.ID + "/timeline"

	if status, body := get(t, srv, path, "secret"); status != http.StatusOK || body != `{"settled":true,"agent":[],"sounds":[],"markers":[]}` {
		t.Fatalf("an empty timeline: %d %s", status, body)
	}
	joined := time.Now()
	p.hear(joined.Add(time.Second), joined.Add(3*time.Second))
	if _, err := call.Say(t.Context(), "hello", "", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := call.Say(t.Context(), "", "", 0, caller.Noise(50*time.Millisecond), caller.TalkOver(0)); !errors.Is(err, caller.ErrAgentSilent) {
		t.Fatal(err) // nothing was said, so nothing is recorded
	}
	p.failed = errors.New("track gone")
	if _, err := call.Say(t.Context(), "", "", 0, caller.Noise(50*time.Millisecond)); err == nil {
		t.Fatal("no error")
	}
	elapsed := time.Since(before).Milliseconds()

	status, body := get(t, srv, path, "secret")
	var got caller.Timeline
	if err := json.Unmarshal([]byte(body), &got); err != nil || status != http.StatusOK {
		t.Fatalf("%d %s %v", status, body, err)
	}
	if len(got.Agent) != 1 || got.Agent[0].StartMS < 1000 || got.Agent[0].StartMS > 1000+elapsed || got.Agent[0].EndMS-got.Agent[0].StartMS != 2000 {
		t.Errorf("agent = %+v", got.Agent)
	}
	// A sound that failed was still being played.
	if len(got.Sounds) != 2 {
		t.Fatalf("sounds = %+v", got.Sounds)
	}
	first := got.Sounds[0]
	if first.Over || first.StartMS < 0 || first.EndMS-first.StartMS < 90 || first.EndMS > elapsed || got.Sounds[1].StartMS < first.EndMS {
		t.Errorf("sounds = %+v after %d ms", got.Sounds, elapsed)
	}
	for _, key := range []string{`"settled":true`, `"start_ms":`, `"end_ms":`, `"over":false`} {
		if !strings.Contains(body, key) {
			t.Errorf("no %s in %s", key, body)
		}
	}
}

func TestATalkOverSoundIsMarkedAsOver(t *testing.T) {
	p := &overPerson{quietAfter: 100 * time.Millisecond}
	_, call := startOver(t, p)
	if _, err := call.Say(t.Context(), "stop", "", 0, caller.TalkOver(0)); err != nil {
		t.Fatal(err)
	}
	got, err := call.Timeline(t.Context(), 0)
	if err != nil || len(got.Sounds) != 1 || !got.Sounds[0].Over {
		t.Errorf("%+v %v", got, err)
	}
}

func TestSettlingWaitsForAQuietAfterTheLastAgentStretchAndOwnSound(t *testing.T) {
	const settle = 300 * time.Millisecond
	p := &heardPerson{speak: 200 * time.Millisecond}
	_, call := startHeard(t, p, 0)
	said := make(chan error, 1)
	began := time.Now()
	go func() {
		_, err := call.Say(t.Context(), "hello", "", 0)
		said <- err
	}()
	later := make(chan time.Time, 1)
	go func() { // the agent answers after the sound, within the settle time
		time.Sleep(400 * time.Millisecond)
		end := time.Now()
		p.hear(end.Add(-50*time.Millisecond), end)
		later <- end
	}()
	time.Sleep(50 * time.Millisecond) // the sound is in progress
	got, err := call.Timeline(t.Context(), settle)
	done := time.Now()
	if err != nil || !got.Settled || len(got.Agent) != 1 || len(got.Sounds) != 1 {
		t.Fatalf("%+v %v after %v", got, err, done.Sub(began))
	}
	if d := done.Sub(<-later); d < settle {
		t.Errorf("settled %v after the agent's last audio, want %v or more", d, settle)
	}
	if err := <-said; err != nil {
		t.Fatal(err)
	}
}

func TestATimelineThatDoesNotSettleInTimeSaysSo(t *testing.T) {
	p := &heardPerson{}
	c, call := startHeard(t, p, 100*time.Millisecond)
	p.hear(time.Now(), time.Now())
	srv := httptest.NewServer(c.Handler(""))
	t.Cleanup(srv.Close)
	began := time.Now()
	status, body := get(t, srv, "/v1/calls/"+call.ID+"/timeline?settle_ms=15000", "")
	if d := time.Since(began); status != http.StatusOK || !strings.Contains(body, `"settled":false`) || !strings.Contains(body, `"start_ms"`) || d < 100*time.Millisecond || d > 5*time.Second {
		t.Errorf("%d %s after %v", status, body, d)
	}
}

func TestWaitingForTheTimelineEndsWithTheContextAndWithTheCall(t *testing.T) {
	p := &heardPerson{}
	_, call := startHeard(t, p, 0)
	p.hear(time.Now(), time.Now())
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := call.Timeline(ctx, 10*time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
	ended := make(chan error, 1)
	go func() {
		_, err := call.Timeline(t.Context(), 10*time.Second)
		ended <- err
	}()
	time.Sleep(50 * time.Millisecond)
	if err := call.Hangup(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if !errors.Is(err, caller.ErrHungUp) {
			t.Errorf("err = %v, want ErrHungUp", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("still waiting after the hang-up")
	}
}

func TestTheTimelineRouteRefusesWhatItShould(t *testing.T) {
	c, call := startHeard(t, &heardPerson{}, 0)
	srv := httptest.NewServer(c.Handler("secret"))
	t.Cleanup(srv.Close)
	path := "/v1/calls/" + call.ID + "/timeline"
	for name, tc := range map[string]struct {
		path, token string
		want        int
	}{
		"no token":     {path, "", http.StatusUnauthorized},
		"unknown call": {"/v1/calls/zzz/timeline", "secret", http.StatusNotFound},
		"negative":     {path + "?settle_ms=-1", "secret", http.StatusBadRequest},
		"too long":     {path + "?settle_ms=15001", "secret", http.StatusBadRequest},
		"not a number": {path + "?settle_ms=soon", "secret", http.StatusBadRequest},
		"the default":  {path, "secret", http.StatusOK},
		"the limit":    {path + "?settle_ms=15000", "secret", http.StatusOK}, // nothing was heard or said
	} {
		if status, body := get(t, srv, tc.path, tc.token); status != tc.want {
			t.Errorf("%s: %d %s, want %d", name, status, body, tc.want)
		}
	}
}

func TestTheServedTimelineMarksWhereTheAgentPausedAndResumed(t *testing.T) {
	p := &heardPerson{speak: 100 * time.Millisecond}
	c, call := startHeard(t, p, 0)
	joined := time.Now()
	srv := httptest.NewServer(c.Handler("secret"))
	t.Cleanup(srv.Close)
	path := "/v1/calls/" + call.ID + "/timeline"

	// The person makes a sound; the agent stops in the middle of it and speaks again later.
	if _, err := call.Say(t.Context(), "", "", 0, caller.Noise(100*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var sound caller.Timeline
	if status, body := get(t, srv, path, "secret"); status != http.StatusOK || json.Unmarshal([]byte(body), &sound) != nil || len(sound.Sounds) != 1 {
		t.Fatalf("the sound: %d %s", status, body)
	}
	s := sound.Sounds[0]
	mid := time.Duration((s.StartMS+s.EndMS)/2) * time.Millisecond
	after := time.Duration(s.EndMS+50) * time.Millisecond
	p.hear(joined.Add(2*time.Millisecond), joined.Add(mid))
	p.hear(joined.Add(after), joined.Add(after+50*time.Millisecond))
	time.Sleep(after + 200*time.Millisecond) // both stretches lie in the past, so the timeline settles

	status, body := get(t, srv, path, "secret")
	var got caller.Timeline
	if err := json.Unmarshal([]byte(body), &got); err != nil || status != http.StatusOK {
		t.Fatalf("%d %s %v", status, body, err)
	}
	if len(got.Markers) != 2 || got.Markers[0].Kind != caller.MarkerPause || got.Markers[1].Kind != caller.MarkerResume {
		t.Fatalf("markers = %+v in %s", got.Markers, body)
	}
	for _, m := range got.Markers {
		if !m.Derived {
			t.Errorf("marker %+v is not labelled derived", m)
		}
	}
	if !strings.Contains(body, `"markers":[{"kind":"pause"`) {
		t.Errorf("the pause marker is missing from the JSON: %s", body)
	}
}
