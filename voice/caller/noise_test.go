// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
)

// startHTTP serves the caller and makes one call through its API.
func startHTTP(t *testing.T, c *caller.Caller) (srv *httptest.Server, call string) {
	t.Helper()
	srv = httptest.NewServer(c.Handler(""))
	t.Cleanup(srv.Close)
	_, out := post(t, srv, "/v1/calls", "", map[string]string{"conversation_id": "c", "robotelos_token": "t"})
	id, _ := out["id"].(string)
	return srv, "/v1/calls/" + id
}

func TestSayingNoisePlaysDeterministicLoudNoiseWithoutSynthesis(t *testing.T) {
	p, tts := &fakePerson{speech: &caller.AgentSpeech{}}, &fakeTTS{}
	srv, call := startHTTP(t, newCaller(&fakeGateway{}, p, tts))
	for range 2 {
		// Noise is not answered: nothing is listened for.
		resp, out := post(t, srv, call+"/say", "", map[string]any{"noise_ms": 250, "listen_ms": 5000})
		if resp.StatusCode != http.StatusOK || len(out) != 1 || out["speech_ms"] != float64(250) {
			t.Fatalf("noise: %d %v", resp.StatusCode, out)
		}
	}
	if len(tts.texts) != 0 {
		t.Errorf("synthesized %q", tts.texts)
	}
	if len(p.spoken) != 2 || len(p.spoken[0]) != voice.TTSRate/4 || !slices.Equal(p.spoken[0], p.spoken[1]) {
		t.Fatalf("spoken %d sounds, want the same 250 ms twice", len(p.spoken))
	}
	var sum float64
	for _, v := range p.spoken[0] {
		sum += float64(v) * float64(v)
	}
	if rms := math.Sqrt(sum / float64(len(p.spoken[0]))); rms < 3000 {
		t.Errorf("RMS = %v, the noise is not loud", rms)
	}
}

func TestSayTakesExactlyOneOfTextAndNoise(t *testing.T) {
	p := &fakePerson{}
	srv, call := startHTTP(t, newCaller(&fakeGateway{}, p, &fakeTTS{}))
	for name, body := range map[string]map[string]any{
		"neither":    {},
		"both":       {"text": "x", "noise_ms": 100},
		"zero":       {"noise_ms": 0},
		"negative":   {"noise_ms": -1},
		"too long":   {"noise_ms": 10001},
		"blank text": {"text": "  "},
	} {
		if resp, _ := post(t, srv, call+"/say", "", body); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, resp.StatusCode)
		}
	}
	if len(p.spoken) != 0 {
		t.Errorf("%d sounds were played", len(p.spoken))
	}
	for _, ms := range []int{1, 10000} {
		if resp, _ := post(t, srv, call+"/say", "", map[string]any{"noise_ms": ms}); resp.StatusCode != http.StatusOK {
			t.Errorf("noise_ms %d: %d", ms, resp.StatusCode)
		}
	}
}

func TestNoiseCanTalkOverTheAgent(t *testing.T) {
	p := &overPerson{quietAfter: 100 * time.Millisecond}
	c, call := startOver(t, p)
	srv := httptest.NewServer(c.Handler(""))
	t.Cleanup(srv.Close)
	resp, out := post(t, srv, "/v1/calls/"+call.ID+"/say", "", map[string]any{"noise_ms": 300, "talk_over_ms": 0})
	if _, ok := out["quiet_after_onset_ms"]; resp.StatusCode != http.StatusOK || !ok || out["speech_ms"] != float64(300) {
		t.Errorf("%d %v", resp.StatusCode, out)
	}
	if want := []string{"await", "speak", "listen for quiet"}; !slices.Equal(p.seen(), want) {
		t.Errorf("order = %v, want %v", p.seen(), want)
	}
}

// With a fake recognizer the noise is announced too, so that the recognizer finds no words in it.
func TestScriptedNoiseTellsTheRecognizer(t *testing.T) {
	var told []map[string]any
	script := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = decodeJSON(r, &b)
		told = append(told, b)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(script.Close)
	inner, p := &fakeTTS{}, &fakePerson{}
	c := newCaller(&fakeGateway{}, p, &fakeTTS{})
	c.TTS = caller.ScriptedTTS{Inner: inner, ScriptURL: script.URL + "/_script"}
	srv, call := startHTTP(t, c)
	if resp, out := post(t, srv, call+"/say", "", map[string]any{"noise_ms": 100}); resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %v", resp.StatusCode, out)
	}
	if len(told) != 1 || len(told[0]) != 1 || told[0]["noise"] != any(true) || len(inner.texts) != 0 || len(p.spoken) != 1 {
		t.Errorf("told %v, synthesized %q, spoken %d", told, inner.texts, len(p.spoken))
	}
	script.Close()
	if resp, _ := post(t, srv, call+"/say", "", map[string]any{"noise_ms": 100}); resp.StatusCode != http.StatusBadGateway || len(p.spoken) != 1 {
		t.Errorf("an unreachable recognizer: %d, spoken %d", resp.StatusCode, len(p.spoken))
	}
}
