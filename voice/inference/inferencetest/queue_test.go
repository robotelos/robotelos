// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package inferencetest_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/voice/inference/inferencetest"
)

func TestQueuedLinesAreRecognizedFirstAndOnlyOnce(t *testing.T) {
	s := inferencetest.NewServer("secret", "scripted a", "scripted b")
	s.Queue("said one")
	s.Queue("said two")
	if got := s.Pending(); got != 2 {
		t.Fatalf("pending = %d", got)
	}
	var heard []string
	for range 5 {
		heard = append(heard, s.NextLine())
	}
	want := []string{"said one", "said two", "scripted a", "scripted b", "scripted a"}
	if strings.Join(heard, "|") != strings.Join(want, "|") {
		t.Errorf("heard %q, want %q", heard, want)
	}
	if s.Pending() != 0 {
		t.Errorf("pending = %d after they were heard", s.Pending())
	}
}

// {"forget": true} drops the queued lines that were not heard, so that a line the gateway never transcribed cannot become the
// transcript of the next phrase; the script goes on where it was.
func TestForgettingDropsTheUnheardQueuedLinesOnly(t *testing.T) {
	s := inferencetest.NewServer("secret", "scripted a", "scripted b")
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	post := func(body string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/_script", strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := s.NextLine(); got != "scripted a" {
		t.Fatalf("heard %q", got)
	}
	for _, body := range []string{`{"text":"the other person, never transcribed"}`, `{"forget":true}`, `{"text":"Hey Robo"}`} {
		if code := post(body); code != http.StatusNoContent {
			t.Fatalf("%s: status %d", body, code)
		}
	}
	if got := s.NextLine(); got != "Hey Robo" {
		t.Errorf("heard %q, want the line queued after the forgetting", got)
	}
	if code := post(`{"forget":true}`); code != http.StatusNoContent || s.Pending() != 0 {
		t.Errorf("forgetting an empty queue: %d, pending %d", code, s.Pending())
	}
	if got := s.NextLine(); got != "scripted b" {
		t.Errorf("heard %q, want the script where it was", got)
	}
	for _, body := range []string{`{"forget":true,"text":"x"}`, `{"forget":true,"noise":true}`, `{"forget":false}`} {
		if code := post(body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", body, code)
		}
	}
}

func TestTheScriptEndpointQueuesTheWordsAPersonWillSay(t *testing.T) {
	s := inferencetest.NewServer("secret")
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	post := func(body string) int {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/_script", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(`{"text":"Hallo, ich möchte einen Tisch"}`); code != http.StatusNoContent {
		t.Fatalf("status %d", code)
	}
	if got := s.NextLine(); got != "Hallo, ich möchte einen Tisch" {
		t.Errorf("heard %q", got)
	}
	for name, body := range map[string]string{"empty": `{"text":" "}`, "not json": `{`, "unknown field": `{"text":"x","y":1}`} {
		if code := post(body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	if s.Pending() != 0 {
		t.Error("a refused line was queued")
	}
}
