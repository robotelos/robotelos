// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package inferencetest is a fake of the LiveKit Inference gateway for speech. It speaks the
// protocol subset the client uses, checks the JWT and its inference grant as the real gateway
// must, recognizes by loudness (a stretch of sound followed by silence is one phrase, and
// the next scripted line is its transcript) and synthesizes a tone whose length follows the
// text. Tests of the gateway run against it with no network.
package inferencetest

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"
	"github.com/livekit/protocol/auth"
)

// Server is a running fake gateway.
type Server struct {
	// URL is the base URL to give the client (it ends in /v1).
	URL string

	secret string

	mu     sync.Mutex
	script []string
	next   int
	// queue holds what people are about to say, recognized before the script.
	queue []utterance
	// Spoken are the texts the fake was asked to synthesize, in order.
	spoken []string
	// Recognitions counts the phrases it recognized.
	recognitions int
}

// utterance is what the recognizer hears in one phrase: words, or noise in which it finds none.
type utterance struct {
	text  string
	noise bool
}

// New starts a fake gateway. The script is what the recognizer "hears", one line per phrase.
func New(tb testing.TB, secret string, script ...string) *Server {
	tb.Helper()
	s := NewServer(secret, script...)
	srv := httptest.NewServer(s.Handler())
	tb.Cleanup(srv.Close)
	s.URL = srv.URL + "/v1"
	return s
}

// NewServer returns a fake gateway that is not listening yet: serve Handler, for example from a
// command that runs it next to a gateway and a caller. URL is not set.
func NewServer(secret string, script ...string) *Server {
	return &Server{secret: secret, script: script}
}

// Handler serves the speech protocol and, at POST /_script with {"text": "..."}, the way a
// simulated person tells the recognizer what it is about to say: the words are recognized
// verbatim for the next phrase, once, before any scripted line. With {"noise": true} instead, that phrase has
// no words: a final transcript with empty text and no interim one. With {"forget": true} the queued lines that were not heard yet
// are dropped and the script goes on where it was: a call of two people sends it before each line and at hang-up, so that a line of
// the other person that the gateway never transcribed cannot become the transcript of the user's next phrase.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_script" {
			s.handleScript(w, r)
			return
		}
		s.handle(s.secret, w, r)
	})
}

func (s *Server) handleScript(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Text   string `json:"text"`
		Noise  bool   `json:"noise"`
		Forget bool   `json:"forget"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	ok := r.Method == http.MethodPost && dec.Decode(&b) == nil
	switch {
	case b.Forget:
		ok = ok && b.Text == "" && !b.Noise
	case b.Noise:
		ok = ok && b.Text == ""
	default:
		ok = ok && strings.TrimSpace(b.Text) != ""
	}
	if !ok {
		http.Error(w, "POST {\"text\": \"...\"}, {\"noise\": true} or {\"forget\": true}", http.StatusBadRequest)
		return
	}
	if b.Forget {
		s.mu.Lock()
		s.queue = nil
		s.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.queueUtterance(utterance{text: b.Text, noise: b.Noise})
	w.WriteHeader(http.StatusNoContent)
}

// Queue adds words that the recognizer will hear next, once.
func (s *Server) Queue(text string) { s.queueUtterance(utterance{text: text}) }

func (s *Server) queueUtterance(u utterance) {
	s.mu.Lock()
	s.queue = append(s.queue, u)
	s.mu.Unlock()
}

// Pending is how many queued lines have not been heard yet.
func (s *Server) Pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// Spoken returns the texts synthesized so far.
func (s *Server) Spoken() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.spoken...)
}

// Recognitions returns how many phrases were recognized.
func (s *Server) Recognitions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recognitions
}

// NextLine is what the recognizer hears for the next phrase: a queued line first, then the script
// in turn, or "hello" when there is none.
func (s *Server) NextLine() string { return s.nextUtterance().text }

func (s *Server) nextUtterance() utterance {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) > 0 {
		u := s.queue[0]
		s.queue = s.queue[1:]
		s.recognitions++
		return u
	}
	if len(s.script) == 0 {
		return utterance{text: "hello"}
	}
	line := s.script[s.next%len(s.script)]
	s.next++
	s.recognitions++
	return utterance{text: line}
}

func (s *Server) handle(secret string, w http.ResponseWriter, r *http.Request) {
	v, err := auth.ParseAPIToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if err != nil {
		http.Error(w, "bad token", http.StatusUnauthorized)
		return
	}
	_, grants, err := v.Verify(secret)
	if err != nil || grants.Inference == nil || !grants.Inference.Perform {
		http.Error(w, "no inference grant", http.StatusUnauthorized)
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	ctx := r.Context()
	read := func() map[string]any {
		_, b, err := c.Read(ctx)
		if err != nil {
			return nil
		}
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	write := func(v any) { b, _ := json.Marshal(v); _ = c.Write(ctx, websocket.MessageText, b) }

	switch r.URL.Path {
	case "/v1/tts":
		read() // session.create
		write(map[string]string{"type": "session.created", "session_id": "tts"})
		var text strings.Builder
		for m := read(); m != nil; m = read() {
			switch m["type"] {
			case "input_transcript":
				text.WriteString(m["transcript"].(string))
			case "session.flush":
				s.mu.Lock()
				s.spoken = append(s.spoken, strings.TrimSpace(text.String()))
				s.mu.Unlock()
				for _, chunk := range tone(len(strings.Fields(text.String()))) {
					write(map[string]string{"type": "output_audio", "session_id": "tts", "audio": base64.StdEncoding.EncodeToString(chunk)})
				}
				write(map[string]string{"type": "done", "session_id": "tts"})
			case "session.close":
				return
			}
		}
	case "/v1/stt":
		read()
		write(map[string]string{"type": "session.created", "session_id": "stt"})
		var loud, quiet int // frames of sound heard in this phrase, frames of silence since
		endPhrase := func() {
			if loud == 0 {
				return
			}
			u := s.nextUtterance()
			if !u.noise {
				write(map[string]any{"type": "interim_transcript", "transcript": firstWord(u.text), "language": "en", "confidence": 0.8, "words": []any{}})
			}
			write(map[string]any{"type": "final_transcript", "transcript": u.text, "language": "en", "confidence": 0.95, "words": []any{}})
			loud, quiet = 0, 0
		}
		for m := read(); m != nil; m = read() {
			switch m["type"] {
			case "input_audio":
				b, _ := base64.StdEncoding.DecodeString(m["audio"].(string))
				if rms(b) > 500 {
					loud++
					quiet = 0
				} else if loud > 0 {
					quiet++
					if quiet >= 8 { // 400 ms of silence ends a phrase
						endPhrase()
					}
				}
			case "session.finalize":
				endPhrase()
				write(map[string]string{"type": "session.finalized", "session_id": "stt"})
			case "session.close":
				write(map[string]string{"type": "session.closed", "session_id": "stt"})
				return
			}
		}
	}
}

func firstWord(s string) string {
	if f := strings.Fields(s); len(f) > 0 {
		return f[0]
	}
	return s
}

func rms(b []byte) float64 {
	n := len(b) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := range n {
		v := float64(int16(binary.LittleEndian.Uint16(b[2*i:])))
		sum += v * v
	}
	return math.Sqrt(sum / float64(n))
}

// tone returns audio for a number of words: 120 ms of 440 Hz at 24 kHz per word and at least 360 ms (one word
// must outlast the speech onset of barge-in, 200 ms), in chunks of about 40 ms, so the client sees streaming.
func tone(words int) [][]byte {
	total := 24000 * max(360, 120*words) / 1000
	var out [][]byte
	const chunk = 24000 * 40 / 1000
	for off := 0; off < total; off += chunk {
		n := min(chunk, total-off)
		b := make([]byte, 2*n)
		for i := range n {
			v := int16(8000 * math.Sin(2*math.Pi*440*float64(off+i)/24000))
			binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
		}
		out = append(out, b)
	}
	return out
}

// Tone returns PCM16 audio of a sine at 16 kHz, for tests that play "speech" into the gateway.
func Tone(ms int) []int16 {
	n := 16000 * ms / 1000
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(8000 * math.Sin(2*math.Pi*300*float64(i)/16000))
	}
	return out
}

// Silence returns PCM16 silence at 16 kHz.
func Silence(ms int) []int16 { return make([]int16, 16000*ms/1000) }
