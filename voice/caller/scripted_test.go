// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
)

// With a fake recognizer the simulated person tells it what it is about to say, so that the
// words come back verbatim, and then speaks as usual.
func TestScriptedSpeechTellsTheRecognizerFirstAndThenSynthesizes(t *testing.T) {
	var order []string
	var told string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "script")
		var b struct{ Text string }
		_ = decodeJSON(r, &b)
		told = b.Text
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	inner := &orderTTS{order: &order}
	tts := caller.ScriptedTTS{Inner: inner, ScriptURL: srv.URL + "/_script"}
	if err := tts.Synthesize(t.Context(), "Hallo Welt", voice.TTSOptions{}, func([]int16) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if told != "Hallo Welt" || len(order) != 2 || order[0] != "script" || order[1] != "synthesize" {
		t.Errorf("told %q, order %v", told, order)
	}
}

func TestScriptedSpeechDoesNotSpeakWhenTheRecognizerCannotBeTold(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusInternalServerError) }))
	t.Cleanup(srv.Close)
	var order []string
	tts := caller.ScriptedTTS{Inner: &orderTTS{order: &order}, ScriptURL: srv.URL}
	if err := tts.Synthesize(t.Context(), "x", voice.TTSOptions{}, func([]int16) error { return nil }); err == nil {
		t.Error("no error")
	}
	if len(order) != 0 {
		t.Errorf("the inner synthesizer ran: %v", order)
	}
	if err := (caller.ScriptedTTS{Inner: &orderTTS{order: &order}, ScriptURL: "http://127.0.0.1:1"}).Synthesize(t.Context(), "x", voice.TTSOptions{}, nil); err == nil {
		t.Error("an unreachable recognizer was ignored")
	}
}

type orderTTS struct{ order *[]string }

func (o *orderTTS) Synthesize(_ context.Context, _ string, _ voice.TTSOptions, emit func([]int16) error) error {
	*o.order = append(*o.order, "synthesize")
	return emit(make([]int16, 100))
}

var _ = errors.New
