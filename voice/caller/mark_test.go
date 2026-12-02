// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/caller"
)

// listeningPerson is in front of an agent that does not start to speak until the wait is given up.
type listeningPerson struct {
	fakePerson
	waiting chan struct{} // gets a value when a wait begins
}

func (p *listeningPerson) AwaitAgentSpeaking(ctx context.Context, _ time.Duration) (time.Time, bool, error) {
	p.waiting <- struct{}{}
	select {
	case <-ctx.Done():
		return time.Time{}, false, ctx.Err()
	case <-time.After(5 * time.Second):
		return time.Time{}, false, nil
	}
}

type markedTimeline struct {
	Settled bool `json:"settled"`
	Sounds  []struct {
		StartMS int64 `json:"start_ms"`
		EndMS   int64 `json:"end_ms"`
		Over    bool  `json:"over"`
		Typed   *bool `json:"typed"`
	} `json:"sounds"`
}

func timelineOf(t *testing.T, srv *httptest.Server, call *caller.Call, query string) markedTimeline {
	t.Helper()
	status, body := get(t, srv, "/v1/calls/"+call.ID+"/timeline"+query, "")
	var got markedTimeline
	if err := json.Unmarshal([]byte(body), &got); err != nil || status != http.StatusOK {
		t.Fatalf("timeline: %d %s %v", status, body, err)
	}
	return got
}

func serveCaller(t *testing.T, c *caller.Caller) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(c.Handler(""))
	t.Cleanup(srv.Close)
	return srv
}

func TestAMarkWaitsIntoTheAgentsSpeechAndRecordsATypedSoundWithoutAnyAudio(t *testing.T) {
	before := time.Now()
	p := &overPerson{}
	c, call := startOver(t, p)
	srv := serveCaller(t, c)

	resp, out := post(t, srv, "/v1/calls/"+call.ID+"/mark", "", map[string]any{"after_ms": 200})
	elapsed := time.Since(before).Milliseconds()
	at, ok := out["at_ms"].(float64)
	if resp.StatusCode != http.StatusOK || len(out) != 1 || !ok || at < 200 || int64(at) > elapsed {
		t.Fatalf("mark: %d %v after %d ms", resp.StatusCode, out, elapsed)
	}
	// Nothing was synthesized and nothing was published.
	if want := []string{"await"}; !slices.Equal(p.seen(), want) {
		t.Errorf("events = %v, want %v", p.seen(), want)
	}
	got := timelineOf(t, srv, call, "")
	if len(got.Sounds) != 1 {
		t.Fatalf("sounds = %+v", got.Sounds)
	}
	s := got.Sounds[0]
	if s.StartMS != int64(at) || s.EndMS != int64(at) || !s.Over || s.Typed == nil || !*s.Typed {
		t.Errorf("sound = %+v, want a typed talk-over of no length at %v", s, at)
	}
}

func TestASpokenSoundIsNotTyped(t *testing.T) {
	c, call := startOver(t, &overPerson{})
	srv := serveCaller(t, c)
	if _, err := call.Say(t.Context(), "stop", "", 0, caller.TalkOver(0)); err != nil {
		t.Fatal(err)
	}
	got := timelineOf(t, srv, call, "")
	if len(got.Sounds) != 1 || got.Sounds[0].Typed == nil || *got.Sounds[0].Typed {
		t.Errorf("sounds = %+v", got.Sounds)
	}
}

func TestSettlingCountsTheMarkLikeAnOwnSound(t *testing.T) {
	const settle = 300 * time.Millisecond
	c, call := startOver(t, &overPerson{})
	srv := serveCaller(t, c)
	began := time.Now()
	if resp, out := post(t, srv, "/v1/calls/"+call.ID+"/mark", "", map[string]any{"after_ms": 0}); resp.StatusCode != http.StatusOK {
		t.Fatalf("mark: %d %v", resp.StatusCode, out)
	}
	if got := timelineOf(t, srv, call, "?settle_ms=300"); !got.Settled || time.Since(began) < settle {
		t.Errorf("%+v after %v, want %v or more", got, time.Since(began), settle)
	}
}

func TestAMarkRunsAfterASayInProgress(t *testing.T) {
	p := &overPerson{}
	c, call := startOver(t, p)
	srv := serveCaller(t, c)
	said := make(chan error, 1)
	go func() {
		_, err := call.Say(t.Context(), "hello", "", 0) // speaks for 600 ms
		said <- err
	}()
	for !slices.Contains(p.seen(), "speak") {
		time.Sleep(5 * time.Millisecond)
	}
	if resp, out := post(t, srv, "/v1/calls/"+call.ID+"/mark", "", map[string]any{"after_ms": 0}); resp.StatusCode != http.StatusOK {
		t.Fatalf("mark: %d %v", resp.StatusCode, out)
	}
	if err := <-said; err != nil {
		t.Fatal(err)
	}
	got := timelineOf(t, srv, call, "")
	if len(got.Sounds) != 2 || got.Sounds[0].EndMS-got.Sounds[0].StartMS < 500 || got.Sounds[1].StartMS < got.Sounds[0].EndMS {
		t.Errorf("sounds = %+v", got.Sounds)
	}
}

func TestTheMarkRouteRefusesWhatItShould(t *testing.T) {
	p := &overPerson{}
	c, call := startOver(t, p)
	srv := httptest.NewServer(c.Handler("secret"))
	t.Cleanup(srv.Close)
	path := "/v1/calls/" + call.ID + "/mark"
	for name, tc := range map[string]struct {
		path, token, body string
		want              int
	}{
		"no token":      {path, "", `{"after_ms":0}`, http.StatusUnauthorized},
		"unknown call":  {"/v1/calls/zzz/mark", "secret", `{"after_ms":0}`, http.StatusNotFound},
		"no body":       {path, "secret", ``, http.StatusBadRequest},
		"no after_ms":   {path, "secret", `{}`, http.StatusBadRequest},
		"null":          {path, "secret", `{"after_ms":null}`, http.StatusBadRequest},
		"negative":      {path, "secret", `{"after_ms":-1}`, http.StatusBadRequest},
		"too long":      {path, "secret", `{"after_ms":60001}`, http.StatusBadRequest},
		"a fraction":    {path, "secret", `{"after_ms":1.5}`, http.StatusBadRequest},
		"not a number":  {path, "secret", `{"after_ms":"1"}`, http.StatusBadRequest},
		"unknown field": {path, "secret", `{"after_ms":0,"text":"x"}`, http.StatusBadRequest},
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+tc.path, bytes.NewBufferString(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Errorf("%s: %d, want %d", name, resp.StatusCode, tc.want)
		}
	}
	if len(p.seen()) != 0 {
		t.Errorf("a refused mark waited for the agent: %v", p.seen())
	}
}

func TestAMarkOnAnAgentThatStaysSilentIsABadGatewayAndRecordsNothing(t *testing.T) {
	c, call := startOver(t, &overPerson{silent: true})
	srv := serveCaller(t, c)
	resp, out := post(t, srv, "/v1/calls/"+call.ID+"/mark", "", map[string]any{"after_ms": 60000})
	if resp.StatusCode != http.StatusBadGateway || out["error"] != caller.ErrAgentSilent.Error() {
		t.Errorf("mark: %d %v", resp.StatusCode, out)
	}
	if got := timelineOf(t, srv, call, ""); len(got.Sounds) != 0 {
		t.Errorf("sounds = %+v", got.Sounds)
	}
}

func TestAMarkEndsWithTheRequestsContextAndRecordsNothing(t *testing.T) {
	c, call := startOver(t, &overPerson{})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/calls/"+call.ID+"/mark", bytes.NewBufferString(`{"after_ms":60000}`))
	rec := httptest.NewRecorder()
	began := time.Now()
	c.Handler("").ServeHTTP(rec, req)
	if d := time.Since(began); rec.Code != http.StatusBadGateway || d > 5*time.Second {
		t.Errorf("%d %s after %v", rec.Code, rec.Body, d)
	}
	got, err := call.Timeline(t.Context(), 0)
	if err != nil || len(got.Sounds) != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestAMarkEndsWithTheCall(t *testing.T) {
	waiting := &listeningPerson{waiting: make(chan struct{}, 1)}
	speaking := &overPerson{}
	for name, tc := range map[string]struct {
		person caller.Person
		begun  func() bool
	}{
		"while waiting for the agent": {waiting, func() bool {
			select {
			case <-waiting.waiting:
				return true
			case <-time.After(2 * time.Second):
				return false
			}
		}},
		"while waiting into its speech": {speaking, func() bool {
			for until := time.Now().Add(2 * time.Second); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
				if slices.Contains(speaking.seen(), "await") {
					return true
				}
			}
			return false
		}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &caller.Caller{Gateway: &fakeGateway{}, TTS: &fakeTTS{}, NewPerson: func() caller.Person { return tc.person }}
			call, err := c.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
			if err != nil {
				t.Fatal(err)
			}
			srv := serveCaller(t, c)
			status := make(chan int, 1)
			go func() {
				req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/v1/calls/"+call.ID+"/mark", bytes.NewBufferString(`{"after_ms":60000}`))
				if err != nil {
					status <- 0
					return
				}
				req.Header.Set("Content-Type", "application/json")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					status <- 0
					return
				}
				_ = resp.Body.Close()
				status <- resp.StatusCode
			}()
			if !tc.begun() {
				t.Fatal("the mark never waited for the agent")
			}
			if err := call.Hangup(t.Context()); err != nil && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			select {
			case got := <-status:
				if got != http.StatusNotFound {
					t.Errorf("status %d, want 404", got)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("still waiting after the hang-up")
			}
		})
	}
}
