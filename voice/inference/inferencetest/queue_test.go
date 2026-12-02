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
