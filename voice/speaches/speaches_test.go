// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package speaches_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/inference/inferencetest"
	"github.com/robotelos/robotelos/voice/speaches"
)

// fake is a Speaches server: OpenAI compatible speech and transcription endpoints.
type fake struct {
	URL string

	mu      sync.Mutex
	script  []string
	next    int
	speech  []map[string]any // bodies of speech requests
	uploads [][]byte         // WAV files received for transcription
	models  []string
	auth    []string
	failSTT bool
}

func newFake(tb testing.TB, script ...string) *fake {
	tb.Helper()
	f := &fake{script: script}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/audio/speech", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.speech = append(f.speech, body)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		w.Header().Set("Content-Type", "audio/pcm")
		// 2400 samples 1..2400 in three chunks; the middle one ends on an odd byte, so a
		// sample is split across two chunks and must not be broken.
		const n = 4800
		all := make([]byte, n)
		for i := 0; i < n; i += 2 {
			binary.LittleEndian.PutUint16(all[i:], uint16(int16(i/2+1)))
		}
		// A pause after each flush keeps the chunks apart on a loaded machine, where the client would otherwise
		// read two of them at once and the test could not tell streaming from buffering.
		_, _ = w.Write(all[:1600])
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write(all[1600:3201])
		w.(http.Flusher).Flush()
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write(all[3201:])
	})
	mux.HandleFunc("/v1/audio/transcriptions", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		b, _ := io.ReadAll(file)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.uploads = append(f.uploads, b)
		f.models = append(f.models, r.FormValue("model")+"|"+r.FormValue("language"))
		if f.failSTT {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		text := ""
		if f.next < len(f.script) {
			text = f.script[f.next]
			f.next++
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"text": text})
	})
	srv := httptest.NewServer(mux)
	tb.Cleanup(srv.Close)
	f.URL = srv.URL + "/v1"
	return f
}

func (f *fake) uploadCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.uploads)
}

func ctx(tb testing.TB) context.Context {
	tb.Helper()
	c, cancel := context.WithTimeout(tb.Context(), 20*time.Second)
	tb.Cleanup(cancel)
	return c
}

func TestSynthesisAsksForRawPCMAndStreamsWholeSamples(t *testing.T) {
	f := newFake(t)
	c := speaches.Client{BaseURL: f.URL, APIKey: "local-only"}
	var got []int16
	chunks := 0
	err := c.Synthesize(ctx(t), "Hello there", voice.TTSOptions{Model: "kokoro", Voice: "af_heart"}, func(pcm []int16) error {
		chunks++
		got = append(got, pcm...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2400 || chunks < 1 {
		t.Fatalf("%d samples in %d chunks", len(got), chunks)
	}
	// How many chunks arrive depends on how the network coalesces writes, so only the content is asserted.
	for i, v := range got {
		if int(v) != i+1 {
			t.Fatalf("sample %d is %d: samples were split or reordered", i, v)
		}
	}
	req := f.speech[0]
	if req["input"] != "Hello there" || req["model"] != "kokoro" || req["voice"] != "af_heart" ||
		req["response_format"] != "pcm" || req["sample_rate"] != float64(voice.TTSRate) {
		t.Errorf("request %v", req)
	}
	if f.auth[0] != "Bearer local-only" {
		t.Errorf("authorization %q", f.auth[0])
	}
}

func TestSynthesisStopsWhenTheConsumerFails(t *testing.T) {
	f := newFake(t)
	c := speaches.Client{BaseURL: f.URL}
	stop := errors.New("stop")
	if err := c.Synthesize(ctx(t), "one two", voice.TTSOptions{}, func([]int16) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("%v", err)
	}
}

func TestSynthesisReportsAServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"detail":"model not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()
	c := speaches.Client{BaseURL: srv.URL + "/v1"}
	err := c.Synthesize(ctx(t), "x", voice.TTSOptions{}, func([]int16) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "404") || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("%v", err)
	}
}

// phrase writes speech then silence in odd sized pieces.
func phrase(tb testing.TB, s voice.STTStream, speechMs int) {
	tb.Helper()
	audio := append(inferencetest.Tone(speechMs), inferencetest.Silence(800)...)
	for off := 0; off < len(audio); off += 777 {
		if err := s.Write(audio[off:min(off+777, len(audio))]); err != nil {
			tb.Fatal(err)
		}
	}
}

func next(tb testing.TB, s voice.STTStream) voice.Transcript {
	tb.Helper()
	select {
	case tr, ok := <-s.Transcripts():
		if !ok {
			tb.Fatal("transcripts closed")
		}
		return tr
	case <-time.After(5 * time.Second):
		tb.Fatal("no transcript")
	}
	return voice.Transcript{}
}

func TestRecognitionSendsOneUtterancePerPhraseAsWAV(t *testing.T) {
	f := newFake(t, "Book a table", "for two people")
	c := speaches.Client{BaseURL: f.URL}
	s, err := c.Open(ctx(t), voice.STTOptions{Model: "whisper-small", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	phrase(t, s, 700)
	phrase(t, s, 500)
	a, b := next(t, s), next(t, s)
	if !a.Final || a.Text != "Book a table" || !b.Final || b.Text != "for two people" {
		t.Fatalf("%+v %+v", a, b)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.uploads) != 2 {
		t.Fatalf("%d uploads", len(f.uploads))
	}
	wav := f.uploads[0]
	if string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || binary.LittleEndian.Uint32(wav[24:]) != voice.STTRate {
		t.Fatalf("not a 16 kHz WAV: % x", wav[:44])
	}
	// The utterance holds the speech (700 ms) and not much more than a short lead and tail.
	samples := (len(wav) - 44) / 2
	if samples < 16000*700/1000 || samples > 16000*1400/1000 {
		t.Errorf("utterance of %d samples", samples)
	}
	if f.models[0] != "whisper-small|en" {
		t.Errorf("model and language %q", f.models[0])
	}
}

func TestSilenceAloneIsNotSent(t *testing.T) {
	f := newFake(t, "never")
	c := speaches.Client{BaseURL: f.URL}
	s, _ := c.Open(ctx(t), voice.STTOptions{})
	_ = s.Write(inferencetest.Silence(3000))
	_ = s.Close()
	if n := f.uploadCount(); n != 0 {
		t.Fatalf("%d uploads for silence", n)
	}
	if _, open := <-s.Transcripts(); open {
		t.Fatal("transcripts still open after Close")
	}
}

func TestClosingFinalizesSpeechWithoutTrailingSilence(t *testing.T) {
	f := newFake(t, "Goodbye")
	c := speaches.Client{BaseURL: f.URL}
	s, _ := c.Open(ctx(t), voice.STTOptions{})
	_ = s.Write(inferencetest.Tone(500))
	_ = s.Close()
	var got []string
	for tr := range s.Transcripts() {
		if tr.Final {
			got = append(got, tr.Text)
		}
	}
	if len(got) != 1 || got[0] != "Goodbye" {
		t.Fatalf("%q", got)
	}
	if err := s.Write(inferencetest.Tone(20)); err == nil {
		t.Error("a closed session accepted audio")
	}
}

func TestLongSpeechIsCutAtTheMaximum(t *testing.T) {
	f := newFake(t, "part one", "part two")
	c := speaches.Client{BaseURL: f.URL, MaxUtterance: time.Second}
	s, _ := c.Open(ctx(t), voice.STTOptions{})
	_ = s.Write(inferencetest.Tone(1600)) // never pauses
	first := next(t, s)
	_ = s.Close()
	if first.Text != "part one" {
		t.Fatalf("%+v", first)
	}
	if n := f.uploadCount(); n != 2 {
		t.Fatalf("%d uploads", n)
	}
}

func TestARecognitionErrorEndsTheStream(t *testing.T) {
	f := newFake(t)
	f.failSTT = true
	c := speaches.Client{BaseURL: f.URL}
	s, _ := c.Open(ctx(t), voice.STTOptions{})
	phrase(t, s, 500)
	select {
	case _, open := <-s.Transcripts():
		if open {
			t.Fatal("a transcript arrived from a failing server")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end")
	}
	if err := s.Write(inferencetest.Tone(20)); err == nil {
		t.Error("a failed session accepted audio")
	}
}

// A browser's Opus encoder sends nothing while the person is silent (discontinuous
// transmission), so the quiet that ends an utterance may never arrive as audio.
func TestAnUtteranceEndsWhenAudioStopsArriving(t *testing.T) {
	f := newFake(t, "Hello, can you hear me?")
	c := speaches.Client{BaseURL: f.URL, EndSilence: 300 * time.Millisecond}
	s, _ := c.Open(ctx(t), voice.STTOptions{})
	defer func() { _ = s.Close() }()
	_ = s.Write(inferencetest.Tone(600)) // and then nothing at all, the call stays open
	if got := next(t, s); got.Text != "Hello, can you hear me?" || !got.Final {
		t.Fatalf("%+v", got)
	}
}

func TestAnIdleGapDoesNotSendTwice(t *testing.T) {
	f := newFake(t, "one", "never")
	c := speaches.Client{BaseURL: f.URL, EndSilence: 200 * time.Millisecond}
	s, _ := c.Open(ctx(t), voice.STTOptions{})
	_ = s.Write(inferencetest.Tone(600))
	_ = next(t, s)
	time.Sleep(600 * time.Millisecond)
	_ = s.Close()
	if n := f.uploadCount(); n != 1 {
		t.Fatalf("%d uploads", n)
	}
}

// LiveKit's TTS StreamAdapter splits text into sentences and synthesizes them one by one, so the
// first audio does not wait for the whole reply.
func TestSynthesisSpeaksSentenceBySentence(t *testing.T) {
	f := newFake(t)
	c := speaches.Client{BaseURL: f.URL}
	var samples int
	err := c.Synthesize(ctx(t), "One two three four. Five six seven eight! Nine ten eleven twelve?", voice.TTSOptions{}, func(pcm []int16) error {
		samples += len(pcm)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var inputs []string
	for _, r := range f.speech {
		inputs = append(inputs, r["input"].(string))
	}
	want := []string{"One two three four.", "Five six seven eight!", "Nine ten eleven twelve?"}
	if strings.Join(inputs, "|") != strings.Join(want, "|") {
		t.Fatalf("requests %q", inputs)
	}
	if samples != 3*2400 {
		t.Errorf("%d samples", samples)
	}
}

func TestSynthesisDoesNotSplitNumbersOrShortFragments(t *testing.T) {
	f := newFake(t)
	c := speaches.Client{BaseURL: f.URL}
	for _, text := range []string{"Version 3.5 is out for everyone today.", "Yes. Okay then.", "No trailing space"} {
		f.speech = nil
		if err := c.Synthesize(ctx(t), text, voice.TTSOptions{}, func([]int16) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if len(f.speech) != 1 || f.speech[0]["input"] != text {
			t.Errorf("%q was sent as %v", text, f.speech)
		}
	}
}

func TestSynthesisStopsAtAFailingSentence(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls == 2 {
			http.Error(w, "gone", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(make([]byte, 480))
	}))
	defer srv.Close()
	c := speaches.Client{BaseURL: srv.URL + "/v1"}
	var samples int
	err := c.Synthesize(ctx(t), "First sentence here now. Second sentence here now. Third sentence here now.", voice.TTSOptions{}, func(p []int16) error { samples += len(p); return nil })
	if err == nil || !strings.Contains(err.Error(), "500") || calls != 2 || samples != 240 {
		t.Fatalf("err %v, %d calls, %d samples", err, calls, samples)
	}
}

// The Silero VAD of LiveKit keeps 0.5 s of audio before the speech, so the first word is not clipped.
func TestAnUtteranceKeepsHalfASecondBeforeTheSpeech(t *testing.T) {
	f := newFake(t, "late word")
	c := speaches.Client{BaseURL: f.URL}
	s, _ := c.Open(ctx(t), voice.STTOptions{})
	defer func() { _ = s.Close() }()
	_ = s.Write(inferencetest.Silence(1500))
	phrase(t, s, 300)
	_ = next(t, s)
	f.mu.Lock()
	defer f.mu.Unlock()
	samples := (len(f.uploads[0]) - 44) / 2
	if samples < 16000*(300+450)/1000 {
		t.Errorf("the utterance has %d samples: the lead-in was cut", samples)
	}
}

// Kokoro has no German voice; Piper does. A language picks its own model and voice.
func TestSynthesisPicksTheVoiceOfTheLanguage(t *testing.T) {
	f := newFake(t)
	c := speaches.Client{BaseURL: f.URL, Voices: map[string]speaches.Voice{"de": {Model: "piper-de", Voice: "thorsten"}}}
	for _, tc := range []struct{ lang, model, voice string }{
		{"de", "piper-de", "thorsten"},
		{"de-DE", "piper-de", "thorsten"}, // a region falls back to the language
		{"en", "kokoro", "af_heart"},      // no entry: the options as given
		{"", "kokoro", "af_heart"},
	} {
		f.speech = nil
		if err := c.Synthesize(ctx(t), "Guten Tag zusammen.", voice.TTSOptions{Model: "kokoro", Voice: "af_heart", Language: tc.lang}, func([]int16) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if f.speech[0]["model"] != tc.model || f.speech[0]["voice"] != tc.voice {
			t.Errorf("language %q was spoken with %v/%v, want %s/%s", tc.lang, f.speech[0]["model"], f.speech[0]["voice"], tc.model, tc.voice)
		}
	}
}

// A call that ends cancels the context the recognizer was opened with. The stream must then end by itself: its transcripts channel closes,
// without anybody calling Close, because the session waits for the reader of that channel before it closes the recognizer (found with a
// real call: the hang-up request of the gateway timed out, the session never ended).
func TestTheStreamEndsWhenTheContextItWasOpenedWithIsCancelled(t *testing.T) {
	f := newFake(t, "Hello")
	c := speaches.Client{BaseURL: f.URL}
	opened, cancel := context.WithCancel(ctx(t))
	s, err := c.Open(opened, voice.STTOptions{})
	if err != nil {
		t.Fatal(err)
	}
	phrase(t, s, 500) // an utterance was sent and its text delivered; the worker waits for the next one
	if tr := next(t, s); tr.Text != "Hello" {
		t.Fatalf("%+v", tr)
	}
	cancel()
	select {
	case _, open := <-s.Transcripts():
		if open {
			t.Fatal("a transcript came after the cancellation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the transcripts channel stayed open after the context was cancelled")
	}
	_ = s.Close() // closing a stream that has ended is allowed and returns
}

// heldRecognizer answers a transcription only when the test releases it.
func heldRecognizer(t *testing.T) (url string, reply chan string) {
	t.Helper()
	reply = make(chan string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case text := <-reply:
			if text == "fail" {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"text": text})
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1", reply
}

func busy(t *testing.T, s voice.STTStream) func() bool {
	t.Helper()
	b, ok := s.(voice.BusyReporter)
	if !ok {
		t.Fatal("the stream does not report whether it is busy")
	}
	return b.Busy
}

func becomes(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// Busy from the first loud frame until the text of the utterance has been read, or until it is known that there is none.
func TestTheStreamIsBusyUntilItsTextIsRead(t *testing.T) {
	url, reply := heldRecognizer(t)
	s, err := speaches.Client{BaseURL: url}.Open(ctx(t), voice.STTOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	isBusy := busy(t, s)
	if err := s.Write(inferencetest.Silence(500)); err != nil || isBusy() {
		t.Fatalf("busy after silence, %v", err)
	}
	if err := s.Write(inferencetest.Tone(500)); err != nil || !isBusy() {
		t.Fatalf("not busy with an utterance in progress, %v", err)
	}
	if err := s.Write(inferencetest.Silence(800)); err != nil || !isBusy() {
		t.Fatalf("not busy with an utterance being transcribed, %v", err)
	}
	reply <- "hello there"
	time.Sleep(100 * time.Millisecond)
	if !isBusy() {
		t.Error("not busy with a text that was not read")
	}
	next(t, s)
	becomes(t, "idle after the text was read", func() bool { return !isBusy() })

	phrase(t, s, 500) // and one without text
	if !isBusy() {
		t.Error("not busy")
	}
	reply <- ""
	becomes(t, "idle after an empty result", func() bool { return !isBusy() })

	phrase(t, s, 60) // a click is not an utterance
	becomes(t, "idle after a click", func() bool { return !isBusy() })

	phrase(t, s, 500)
	reply <- "fail"
	becomes(t, "idle after the recognition failed", func() bool { return !isBusy() })
}

// Write holds the stream while the queue to the recognizer is full. Busy is polled by the session's tick and must not wait for it.
func TestBusyDoesNotWaitForABlockedWrite(t *testing.T) {
	url, _ := heldRecognizer(t)
	opened, cancel := context.WithCancel(ctx(t))
	s, err := speaches.Client{BaseURL: url}.Open(opened, voice.STTOptions{})
	if err != nil {
		t.Fatal(err)
	}
	isBusy := busy(t, s)
	var phrases atomic.Int32
	written := make(chan struct{})
	go func() {
		defer close(written)
		for range 40 {
			if s.Write(append(inferencetest.Tone(300), inferencetest.Silence(600)...)) != nil {
				return
			}
			phrases.Add(1)
		}
	}()
	becomes(t, "a full queue", func() bool { return phrases.Load() >= 16 })
	time.Sleep(100 * time.Millisecond)
	if phrases.Load() >= 40 {
		t.Fatal("Write did not block")
	}
	answer := make(chan bool, 1)
	go func() { answer <- isBusy() }()
	select {
	case b := <-answer:
		if !b {
			t.Error("not busy with a full queue")
		}
	case <-time.After(2 * time.Second):
		t.Error("Busy waited for the blocked Write")
	}
	cancel()
	<-written
	becomes(t, "idle after the stream ended", func() bool { return !isBusy() })
	_ = s.Close()
}
