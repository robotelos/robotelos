// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package speaches

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/robotelos/robotelos/voice"
)

// Client talks to a Speaches server. The zero value of every field but BaseURL is usable.
type Client struct {
	// BaseURL ends in /v1, for example http://localhost:8000/v1.
	BaseURL string
	// APIKey is sent as a bearer token when set. Speaches does not check it by default.
	APIKey string
	// HTTP is the client for requests; nil selects http.DefaultClient.
	HTTP *http.Client

	// Threshold is the loudness (RMS of 16-bit samples) above which audio counts as speech;
	// zero selects 500.
	Threshold int
	// EndSilence is the quiet that ends an utterance; zero selects 500 ms. It is not the
	// end of a turn: the gateway's turn builder joins utterances.
	EndSilence time.Duration
	// MaxUtterance cuts speech that never pauses; zero selects 20 s.
	MaxUtterance time.Duration
	// Voices maps a language ("de") to the model and voice that speak it, for languages the
	// default model cannot (Kokoro has no German). A region ("de-DE") uses the entry of its
	// language; a language with no entry is spoken with the options as given.
	Voices map[string]Voice
}

// Voice is a speech model and one of its voices.
type Voice struct {
	Model string
	Voice string
}

var (
	_ voice.STT = Client{}
	_ voice.TTS = Client{}
)

// Defaults of models, for callers that configure none.
const (
	DefaultSTTModel = "Systran/faster-whisper-small"
	DefaultTTSModel = "speaches-ai/Kokoro-82M-v1.0-ONNX"
	DefaultTTSVoice = "af_heart"
)

func (c Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c Client) url(path string) string { return strings.TrimRight(c.BaseURL, "/") + path }

func (c Client) authorize(r *http.Request) {
	if c.APIKey != "" {
		r.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
}

// statusError turns an unsuccessful response into an error that shows what the server said.
func statusError(op string, resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return fmt.Errorf("speaches: %s: %s: %s", op, resp.Status, strings.TrimSpace(string(b)))
}

// ---- synthesis ------------------------------------------------------------------

// Synthesize implements voice.TTS. Like the sentence tokenizer behind LiveKit's TTS StreamAdapter, it
// speaks the text sentence by sentence, so the first audio does not wait for the whole reply.
func (c Client) Synthesize(ctx context.Context, text string, o voice.TTSOptions, emit func(pcm []int16) error) error {
	lang := strings.ToLower(o.Language)
	if v, ok := c.Voices[lang]; ok {
		o.Model, o.Voice = v.Model, v.Voice
	} else if base, _, cut := strings.Cut(lang, "-"); cut {
		if v, ok := c.Voices[base]; ok {
			o.Model, o.Voice = v.Model, v.Voice
		}
	}
	for _, s := range sentences(text) {
		if err := c.synthesize(ctx, s, o, emit); err != nil {
			return err
		}
	}
	return nil
}

// minSentence is the shortest piece sent alone; a shorter one ("Yes.") joins the next.
const minSentence = 12

// sentences cuts text after . ! or ? that is followed by white space. A number such as 3.5 is not cut.
func sentences(text string) []string {
	text = strings.TrimSpace(text)
	var out []string
	start := 0
	rs := []rune(text)
	for i, r := range rs {
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(rs) || unicode.IsSpace(rs[i+1])) {
			if s := strings.TrimSpace(string(rs[start : i+1])); len([]rune(s)) >= minSentence {
				out = append(out, s)
				start = i + 1
			}
		}
	}
	if rest := strings.TrimSpace(string(rs[start:])); rest != "" {
		if len(out) > 0 && len([]rune(rest)) < minSentence {
			out[len(out)-1] += " " + rest
		} else {
			out = append(out, rest)
		}
	}
	return out
}

// synthesize asks for raw 24 kHz PCM of one piece of text and hands the audio on as it arrives.
func (c Client) synthesize(ctx context.Context, text string, o voice.TTSOptions, emit func(pcm []int16) error) error {
	body := map[string]any{
		"model": o.Model, "voice": o.Voice, "input": text,
		"response_format": "pcm", "sample_rate": voice.TTSRate,
	}
	b, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode speech request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("/audio/speech"), bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("speaches: speech request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	c.authorize(req)
	resp, err := c.http().Do(req)
	if err != nil {
		return fmt.Errorf("speaches: speech request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return statusError("speech", resp)
	}
	buf := make([]byte, 8192)
	var carry []byte // a chunk may end in the middle of a sample
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			data := append(carry, buf[:n]...)
			even := len(data) &^ 1
			carry = append([]byte(nil), data[even:]...)
			if even > 0 {
				if err := emit(samples(data[:even])); err != nil {
					return err
				}
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return fmt.Errorf("speaches: read speech: %w", rerr)
		}
	}
}

func samples(b []byte) []int16 {
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return out
}

// ---- recognition ----------------------------------------------------------------

const (
	frameSamples = voice.STTRate / 50 // 20 ms
	preroll      = 25                 // frames kept before the first loud one (500 ms, the prefix padding of LiveKit's VAD)
	tailFrames   = 10                 // quiet frames kept after the last loud one (200 ms)
	minVoiced    = 8                  // loud frames an utterance needs (160 ms), so a click is not sent
)

// Open implements voice.STT. Speaches transcribes whole files, so the stream cuts the audio
// into utterances by loudness: speech, then EndSilence of quiet, is one utterance. Each is
// sent as a WAV file, one after the other, and its text is delivered as a final transcript.
// There are no interim transcripts.
func (c Client) Open(ctx context.Context, o voice.STTOptions) (voice.STTStream, error) {
	if c.BaseURL == "" {
		return nil, errors.New("speaches: no base URL")
	}
	s := &stream{c: c, o: o, out: make(chan voice.Transcript, 64), queue: make(chan []int16, 16), done: make(chan struct{})}
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.threshold = c.Threshold
	if s.threshold <= 0 {
		s.threshold = 500
	}
	s.endFrames = frames(c.EndSilence, 500*time.Millisecond)
	s.maxFrames = frames(c.MaxUtterance, 20*time.Second)
	s.idleAfter = time.Duration(s.endFrames) * 20 * time.Millisecond
	go s.work()
	return s, nil
}

func frames(d, def time.Duration) int {
	if d <= 0 {
		d = def
	}
	return max(1, int(d/(20*time.Millisecond)))
}

type stream struct {
	c      Client
	o      voice.STTOptions
	ctx    context.Context
	cancel context.CancelFunc
	out    chan voice.Transcript
	queue  chan []int16
	done   chan struct{} // closed when the worker has ended

	threshold, endFrames, maxFrames int

	mu        sync.Mutex
	closed    bool
	err       error
	part      []int16   // the frame being filled
	pre       [][]int16 // quiet frames before speech
	utt       []int16   // the utterance in progress
	loud      int       // loud frames in the utterance
	quiet     int       // quiet frames since the last loud one
	inUtt     bool
	uttLen    int         // frames in the utterance
	idle      *time.Timer // ends the utterance when audio stops arriving
	idleAfter time.Duration

	// What Busy reads without mu, which Write holds while the queue to the worker is full.
	speaking atomic.Bool  // an utterance is in progress
	owed     atomic.Int32 // utterances queued or being transcribed
	ended    atomic.Bool  // the worker has ended: nothing more is coming
}

// Busy implements voice.BusyReporter. The order of the reads follows the order in which an utterance moves on, so that it is not missed
// between two of them.
func (s *stream) Busy() bool {
	return !s.ended.Load() && (s.speaking.Load() || s.owed.Load() > 0 || len(s.out) > 0)
}

// Write implements voice.STTStream.
func (s *stream) Write(pcm []int16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("speaches: the recognition session is closed")
	}
	if s.err != nil {
		return s.err
	}
	s.part = append(s.part, pcm...)
	for len(s.part) >= frameSamples {
		fr := append([]int16(nil), s.part[:frameSamples]...)
		s.part = s.part[frameSamples:]
		if err := s.frame(fr); err != nil {
			return err
		}
	}
	s.armIdle()
	return nil
}

// armIdle ends the utterance in progress if no audio arrives for the end-of-utterance quiet.
// Browsers stop sending packets while a person is silent (Opus DTX), so the quiet may never
// arrive as audio. The caller holds the lock.
func (s *stream) armIdle() {
	if !s.inUtt {
		return
	}
	if s.idle == nil {
		s.idle = time.AfterFunc(s.idleAfter, s.idleEnd)
	} else {
		s.idle.Reset(s.idleAfter)
	}
}

func (s *stream) idleEnd() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.err != nil || !s.inUtt {
		return
	}
	_ = s.finish()
}

func rms(fr []int16) int {
	var sum float64
	for _, v := range fr {
		sum += float64(v) * float64(v)
	}
	return int(math.Sqrt(sum / float64(len(fr))))
}

// frame takes one 20 ms frame; the caller holds the lock.
func (s *stream) frame(fr []int16) error {
	loud := rms(fr) >= s.threshold
	if !s.inUtt {
		if !loud {
			s.pre = append(s.pre, fr)
			if len(s.pre) > preroll {
				s.pre = s.pre[1:]
			}
			return nil
		}
		s.inUtt, s.loud, s.quiet, s.uttLen = true, 0, 0, 0
		s.speaking.Store(true)
		for _, p := range s.pre {
			s.utt = append(s.utt, p...)
			s.uttLen++
		}
		s.pre = nil
	}
	s.utt = append(s.utt, fr...)
	s.uttLen++
	if loud {
		s.loud++
		s.quiet = 0
	} else {
		s.quiet++
	}
	if s.quiet >= s.endFrames || s.uttLen >= s.maxFrames {
		return s.finish()
	}
	return nil
}

// finish ends the utterance in progress; the caller holds the lock.
func (s *stream) finish() error {
	utt, loud, quiet := s.utt, s.loud, s.quiet
	s.utt, s.inUtt, s.loud, s.quiet, s.uttLen = nil, false, 0, 0, 0
	if loud < minVoiced {
		s.speaking.Store(false)
		return nil
	}
	if extra := quiet - tailFrames; extra > 0 {
		utt = utt[:len(utt)-extra*frameSamples]
	}
	s.owed.Add(1) // before speaking is cleared
	s.speaking.Store(false)
	select {
	case s.queue <- utt:
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}

// work sends the utterances in order. It ends when the queue is closed (Close) and also when the context the stream was opened with ends:
// the session waits for the reader of the transcripts before it closes the stream, so a worker that only listened to the queue would never
// let it go.
func (s *stream) work() {
	defer close(s.done)
	defer close(s.out)
	defer s.ended.Store(true)
	for {
		var utt []int16
		select {
		case <-s.ctx.Done():
			return
		case u, ok := <-s.queue:
			if !ok {
				return
			}
			utt = u
		}
		text, err := s.c.transcribe(s.ctx, utt, s.o)
		if err != nil {
			s.fail(err)
			s.cancel() // senders to the queue stop waiting for a dead worker
			return
		}
		if text != "" {
			select {
			case s.out <- voice.Transcript{Text: text, Final: true, Language: s.o.Language}:
			case <-s.ctx.Done():
				return
			}
		}
		s.owed.Add(-1) // after the text is in out
	}
}

func (s *stream) fail(err error) {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
	}
	s.mu.Unlock()
}

// Transcripts implements voice.STTStream.
func (s *stream) Transcripts() <-chan voice.Transcript { return s.out }

// Close implements voice.STTStream: speech heard but not yet followed by quiet is sent as
// the last utterance, and Close returns when its text has been delivered.
func (s *stream) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	if s.inUtt && s.err == nil {
		_ = s.finish()
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	close(s.queue)
	s.mu.Unlock()
	<-s.done
	s.cancel()
	return nil
}

func (c Client) transcribe(ctx context.Context, pcm []int16, o voice.STTOptions) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	model := o.Model
	if model == "" {
		model = DefaultSTTModel
	}
	_ = mw.WriteField("model", model)
	if o.Language != "" {
		_ = mw.WriteField("language", o.Language)
	}
	_ = mw.WriteField("response_format", "json")
	fw, err := mw.CreateFormFile("file", "utterance.wav")
	if err != nil {
		return "", fmt.Errorf("create transcription attachment: %w", err)
	}
	_, _ = fw.Write(wav(pcm))
	if err := mw.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url("/audio/transcriptions"), &body)
	if err != nil {
		return "", fmt.Errorf("speaches: transcription request: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	c.authorize(req)
	resp, err := c.http().Do(req)
	if err != nil {
		return "", fmt.Errorf("speaches: transcription request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return "", statusError("transcription", resp)
	}
	var r struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return "", fmt.Errorf("speaches: transcription response: %w", err)
	}
	return strings.TrimSpace(r.Text), nil
}

// wav wraps 16 kHz mono 16-bit PCM in a WAV header.
func wav(pcm []int16) []byte {
	n := len(pcm) * 2
	b := make([]byte, 44+n)
	copy(b[0:], "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+n))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], 1) // mono
	binary.LittleEndian.PutUint32(b[24:], voice.STTRate)
	binary.LittleEndian.PutUint32(b[28:], voice.STTRate*2)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(n))
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(b[44+2*i:], uint16(v))
	}
	return b
}
