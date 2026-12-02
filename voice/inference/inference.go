// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package inference is a client of the LiveKit Inference gateway for speech: streaming
// recognition (STT) and synthesis (TTS) over WebSocket. LiveKit does not document the
// protocol; it is taken from the Apache-2.0 Node Agents SDK and was verified against the
// real gateway (docs/architecture/voice-e2e-plan.md, "V0 spike result"). It can change.
// That is why the gateway uses it only through the voice.STT and voice.TTS interfaces,
// and why a fake gateway (package inferencetest) pins the protocol in tests.
package inference

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/livekit/protocol/auth"

	"github.com/robotelos/robotelos/voice"
)

// DefaultURL is the production gateway the LiveKit Agents SDKs use.
const DefaultURL = "https://agent-gateway.livekit.cloud/v1"

// Client talks to the gateway with a LiveKit project's API key and secret.
type Client struct {
	BaseURL string // empty selects DefaultURL
	Key     string
	Secret  string
}

var (
	_ voice.STT = Client{}
	_ voice.TTS = Client{}
)

// Token is a short-lived JWT that carries the inference grant.
func (c Client) Token() (string, error) {
	at := auth.NewAccessToken(c.Key, c.Secret)
	at.SetIdentity("agent").SetValidFor(10 * time.Minute).SetInferenceGrant(&auth.InferenceGrant{Perform: true})
	token, err := at.ToJWT()
	if err != nil {
		return "", fmt.Errorf("sign inference token: %w", err)
	}
	return token, nil
}

func (c Client) dial(ctx context.Context, path string) (*websocket.Conn, error) {
	base := c.BaseURL
	if base == "" {
		base = DefaultURL
	}
	base = strings.Replace(strings.Replace(base, "https://", "wss://", 1), "http://", "ws://", 1)
	tok, err := c.Token()
	if err != nil {
		return nil, fmt.Errorf("inference: token: %w", err)
	}
	conn, _, err := websocket.Dial(ctx, base+path, &websocket.DialOptions{
		HTTPHeader: map[string][]string{"Authorization": {"Bearer " + tok}},
	})
	if err != nil {
		return nil, fmt.Errorf("inference: dial %s: %w", path, err)
	}
	conn.SetReadLimit(8 << 20)
	return conn, nil
}

type event struct {
	Type       string  `json:"type"`
	Audio      string  `json:"audio"`
	Transcript string  `json:"transcript"`
	Language   string  `json:"language"`
	Confidence float64 `json:"confidence"`
	Message    string  `json:"message"`
}

func send(ctx context.Context, c *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode inference request: %w", err)
	}
	return c.Write(ctx, websocket.MessageText, b)
}

func recv(ctx context.Context, c *websocket.Conn) (event, error) {
	_, b, err := c.Read(ctx)
	if err != nil {
		return event{}, fmt.Errorf("read inference event: %w", err)
	}
	var e event
	if err := json.Unmarshal(b, &e); err != nil {
		return event{}, fmt.Errorf("inference: event: %w", err)
	}
	if e.Type == "error" {
		return e, fmt.Errorf("inference: the gateway reported an error: %s", string(b))
	}
	return e, nil
}

func pcmBytes(pcm []int16) []byte {
	b := make([]byte, 2*len(pcm))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(v))
	}
	return b
}

func pcmSamples(b []byte) []int16 {
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return out
}

// ---- recognition ----------------------------------------------------------------

// frameSamples is 50 ms of 16 kHz audio, the frame size the gateway is used with.
const frameSamples = voice.STTRate / 20

// Open implements voice.STT.
func (c Client) Open(ctx context.Context, o voice.STTOptions) (voice.STTStream, error) {
	conn, err := c.dial(ctx, "/stt")
	if err != nil {
		return nil, err
	}
	settings := map[string]any{"sample_rate": strconv.Itoa(voice.STTRate), "encoding": "pcm_s16le", "extra": map[string]any{}}
	if o.Language != "" {
		settings["language"] = o.Language
	}
	create := map[string]any{"type": "session.create", "settings": settings}
	if o.Model != "" {
		create["model"] = o.Model
	}
	if err := send(ctx, conn, create); err != nil {
		_ = conn.CloseNow()
		return nil, err
	}
	s := &sttStream{conn: conn, out: make(chan voice.Transcript, 64), done: make(chan struct{})}
	s.ctx, s.cancel = context.WithCancel(ctx)
	go s.read()
	return s, nil
}

type sttStream struct {
	conn   *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
	out    chan voice.Transcript
	done   chan struct{} // closed when the reader ends

	mu     sync.Mutex
	buf    []int16
	closed bool
}

// Write implements voice.STTStream: it cuts the audio into 50 ms frames.
func (s *sttStream) Write(pcm []int16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("inference: the recognition session is closed")
	}
	s.buf = append(s.buf, pcm...)
	for len(s.buf) >= frameSamples {
		frame := s.buf[:frameSamples]
		msg := map[string]string{"type": "input_audio", "audio": base64.StdEncoding.EncodeToString(pcmBytes(frame))}
		if err := send(s.ctx, s.conn, msg); err != nil {
			return fmt.Errorf("inference: send audio: %w", err)
		}
		s.buf = s.buf[frameSamples:]
	}
	return nil
}

func (s *sttStream) read() {
	defer close(s.done)
	defer close(s.out)
	for {
		e, err := recv(s.ctx, s.conn)
		if err != nil {
			return
		}
		switch e.Type {
		case "interim_transcript", "final_transcript", "preflight_transcript":
			if e.Type == "preflight_transcript" {
				continue
			}
			t := voice.Transcript{Text: e.Transcript, Final: e.Type == "final_transcript", Language: e.Language, Confidence: e.Confidence}
			select {
			case s.out <- t:
			case <-s.ctx.Done():
				return
			}
		case "session.closed":
			return
		}
	}
}

// Transcripts implements voice.STTStream.
func (s *sttStream) Transcripts() <-chan voice.Transcript { return s.out }

// Close implements voice.STTStream: it appends a little silence so the recognizer closes
// the last phrase, asks it to finalize, and waits briefly for the last transcripts.
func (s *sttStream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	silence := make([]int16, voice.STTRate*8/10)
	s.buf = append(s.buf, silence...)
	for len(s.buf) >= frameSamples {
		_ = send(s.ctx, s.conn, map[string]string{"type": "input_audio", "audio": base64.StdEncoding.EncodeToString(pcmBytes(s.buf[:frameSamples]))})
		s.buf = s.buf[frameSamples:]
	}
	_ = send(s.ctx, s.conn, map[string]string{"type": "session.finalize"})
	s.mu.Unlock()
	select {
	case <-s.done:
	case <-time.After(3 * time.Second): // the gateway does not always say session.closed
	}
	s.cancel()
	_ = s.conn.CloseNow()
	return nil
}

// ---- synthesis ------------------------------------------------------------------

// Synthesize implements voice.TTS.
func (c Client) Synthesize(ctx context.Context, text string, o voice.TTSOptions, emit func(pcm []int16) error) error {
	conn, err := c.dial(ctx, "/tts")
	if err != nil {
		return err
	}
	defer func() { _ = conn.CloseNow() }()
	create := map[string]any{"type": "session.create", "sample_rate": strconv.Itoa(voice.TTSRate), "encoding": "pcm_s16le", "extra": map[string]any{}}
	if o.Model != "" {
		create["model"] = o.Model
	}
	if o.Voice != "" {
		create["voice"] = o.Voice
	}
	if o.Language != "" {
		create["language"] = o.Language
	}
	if err := send(ctx, conn, create); err != nil {
		return err
	}
	if err := send(ctx, conn, map[string]string{"type": "input_transcript", "transcript": text + " "}); err != nil {
		return err
	}
	if err := send(ctx, conn, map[string]string{"type": "session.flush"}); err != nil {
		return err
	}
	var carry []byte // a chunk may end in the middle of a sample
	for {
		e, err := recv(ctx, conn)
		if err != nil {
			return err
		}
		switch e.Type {
		case "output_audio":
			b, err := base64.StdEncoding.DecodeString(e.Audio)
			if err != nil {
				return fmt.Errorf("inference: audio: %w", err)
			}
			b = append(carry, b...)
			n := len(b) &^ 1
			carry = append([]byte(nil), b[n:]...)
			if n > 0 {
				if err := emit(pcmSamples(b[:n])); err != nil {
					return err
				}
			}
		case "done", "session.closed":
			_ = send(ctx, conn, map[string]string{"type": "session.close"})
			return nil
		}
	}
}
