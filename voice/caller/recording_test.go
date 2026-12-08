// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
)

const recToken = "caller-secret"

type recFixture struct {
	srv   *httptest.Server
	g     *fakeGateway
	p     *fakePerson
	c     *caller.Caller
	clock *fakeClock
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t = f.t.Add(d)
}

// newRecFixture serves a caller whose recording switch is allowed. With person set, it is used instead of the fakePerson.
func newRecFixture(t *testing.T, allowed bool, wrap func(*fakePerson) caller.Person) *recFixture {
	t.Helper()
	f := &recFixture{g: &fakeGateway{}, p: &fakePerson{}, clock: &fakeClock{t: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)}}
	f.c = &caller.Caller{
		Gateway: f.g, TTS: &fakeTTS{}, TTSOptions: voice.TTSOptions{Model: "m"},
		RecordingAllowed: allowed, Now: f.clock.Now,
		NewPerson: func() caller.Person {
			if wrap != nil {
				return wrap(f.p)
			}
			return f.p
		},
	}
	f.srv = httptest.NewServer(f.c.Handler(recToken))
	t.Cleanup(func() {
		f.srv.Close()
		f.c.Close(context.Background())
	})
	return f
}

func (f *recFixture) do(t *testing.T, method, path, token string, body any) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader = http.NoBody
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(t.Context(), method, f.srv.URL+path, r)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func (f *recFixture) start(t *testing.T, record bool) string {
	t.Helper()
	resp, b := f.do(t, http.MethodPost, "/v1/calls", recToken, map[string]any{"conversation_id": "c", "robotelos_token": "t", "record": record})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("start: %d %s", resp.StatusCode, b)
	}
	var raw map[string]string
	_ = json.Unmarshal(b, &raw)
	return raw["id"]
}

func (f *recFixture) say(t *testing.T, id string) {
	t.Helper()
	if resp, b := f.do(t, http.MethodPost, "/v1/calls/"+id+"/say", recToken, map[string]any{"text": "Hello"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("say: %d %s", resp.StatusCode, b)
	}
}

func (f *recFixture) hangup(t *testing.T, id string) {
	t.Helper()
	if resp, b := f.do(t, http.MethodDelete, "/v1/calls/"+id, recToken, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("hang up: %d %s", resp.StatusCode, b)
	}
}

type recList struct {
	Tracks []struct {
		Name string `json:"name"`
	} `json:"tracks"`
	Truncated  bool   `json:"truncated"`
	DurationMS int    `json:"duration_ms"`
	Agent      bool   `json:"agent"`
	Error      string `json:"error"`
}

func (l recList) names() []string {
	var out []string
	for _, tr := range l.Tracks {
		out = append(out, tr.Name)
	}
	return out
}

func (f *recFixture) list(t *testing.T, id string) (int, recList) {
	t.Helper()
	resp, b := f.do(t, http.MethodGet, "/v1/calls/"+id+"/recording", recToken, nil)
	var l recList
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatalf("list: %v: %s", err, b)
		}
	}
	return resp.StatusCode, l
}

type wavHead struct{ channels, rate, samples int }

func parseWAV(t *testing.T, b []byte) wavHead {
	t.Helper()
	if len(b) < 44 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		t.Fatalf("not a WAV file (%d bytes)", len(b))
	}
	ch := int(binary.LittleEndian.Uint16(b[22:]))
	return wavHead{channels: ch, rate: int(binary.LittleEndian.Uint32(b[24:])), samples: int(binary.LittleEndian.Uint32(b[40:])) / 2 / ch}
}

func (f *recFixture) file(t *testing.T, id, name string) (*http.Response, []byte) {
	t.Helper()
	return f.do(t, http.MethodGet, "/v1/calls/"+id+"/recording/"+name, recToken, nil)
}

func TestRecordingRefusedWith403WithoutTheProcessSwitchAndNoSessionStarts(t *testing.T) {
	f := newRecFixture(t, false, nil)
	resp, b := f.do(t, http.MethodPost, "/v1/calls", recToken, map[string]any{"conversation_id": "c", "robotelos_token": "t", "record": true})
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(b), "CALLER_RECORDING=on") {
		t.Fatalf("got %d %s, want 403 naming CALLER_RECORDING=on", resp.StatusCode, b)
	}
	if len(f.g.started) != 0 {
		t.Errorf("the gateway was asked for a session: %v", f.g.started)
	}
	_, err := f.c.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t", Record: true})
	if !errors.Is(err, caller.ErrRecordingNotAllowed) {
		t.Errorf("Start error = %v, want ErrRecordingNotAllowed", err)
	}
	if len(f.g.started) != 0 {
		t.Errorf("Start reached the gateway")
	}
}

func TestACallThatDoesNotAskIsNotRecordedEvenWhenTheProcessAllows(t *testing.T) {
	f := newRecFixture(t, true, nil)
	id := f.start(t, false)
	f.say(t, id)
	f.hangup(t, id)
	if code, _ := f.list(t, id); code != http.StatusNotFound {
		t.Errorf("list = %d, want 404", code)
	}
	if resp, _ := f.file(t, id, "person.wav"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("file = %d, want 404", resp.StatusCode)
	}
}

func TestARecordedCallServesItsFilesAfterHangup(t *testing.T) {
	f := newRecFixture(t, true, nil)
	id := f.start(t, true)
	f.say(t, id)
	f.p.hear(time.Now(), make([]int16, voice.STTRate)) // one second of agent audio
	if code, _ := f.list(t, id); code != http.StatusNotFound {
		t.Errorf("a live call has a recording list: %d, want 404", code)
	}
	_, tl := f.do(t, http.MethodGet, "/v1/calls/"+id+"/timeline", recToken, nil)
	f.hangup(t, id)

	code, l := f.list(t, id)
	if code != http.StatusOK {
		t.Fatalf("list after DELETE = %d", code)
	}
	if got := strings.Join(l.names(), ","); got != "person.wav,agent.wav,mix.wav,timeline.json" {
		t.Errorf("tracks = %s", got)
	}
	if l.Truncated || !l.Agent || l.Error != "" || l.DurationMS < 990 || l.DurationMS > 1300 {
		t.Errorf("list = %+v", l)
	}
	for name, want := range map[string]wavHead{
		"person.wav": {1, voice.TTSRate, voice.TTSRate},
		"agent.wav":  {1, voice.STTRate, voice.STTRate},
	} {
		resp, b := f.file(t, id, name)
		got := parseWAV(t, b)
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "audio/wav" || got.channels != want.channels || got.rate != want.rate || got.samples < want.samples || got.samples > want.samples+voice.STTRate/5 {
			t.Errorf("%s: %d %q %+v, want about %+v", name, resp.StatusCode, resp.Header.Get("Content-Type"), got, want)
		}
	}
	_, b := f.file(t, id, "mix.wav")
	if mix := parseWAV(t, b); mix.channels != 2 || mix.rate != voice.STTRate {
		t.Errorf("mix.wav = %+v, want stereo 16 kHz", mix)
	}
	resp, b := f.file(t, id, "timeline.json")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("timeline.json: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	var saved, served caller.Timeline
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(tl, &served); err != nil {
		t.Fatal(err)
	}
	if len(saved.Sounds) != 1 || len(saved.Sounds) != len(served.Sounds) || saved.Sounds[0] != served.Sounds[0] {
		t.Errorf("saved timeline %+v differs from the served one %+v", saved, served)
	}
}

func TestTheRecordingKeepsTheAudioThatArrivesWhileThePersonLeaves(t *testing.T) {
	f := newRecFixture(t, true, nil)
	f.p.flush = make([]int16, voice.STTRate/2)
	id := f.start(t, true)
	f.hangup(t, id)
	_, b := f.file(t, id, "agent.wav")
	if got := parseWAV(t, b); got.samples < voice.STTRate/2 || got.samples > voice.STTRate/2+voice.STTRate/10 {
		t.Errorf("agent.wav has %d samples, want about the %d delivered while leaving", got.samples, voice.STTRate/2)
	}
}

func TestRecordingRoutesNeedTheToken(t *testing.T) {
	f := newRecFixture(t, true, nil)
	id := f.start(t, true)
	f.hangup(t, id)
	for _, path := range []string{"/v1/calls/" + id + "/recording", "/v1/calls/" + id + "/recording/person.wav"} {
		if resp, _ := f.do(t, http.MethodGet, path, "", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without a token = %d, want 401", path, resp.StatusCode)
		}
		if resp, _ := f.do(t, http.MethodGet, path, "wrong", nil); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s with a wrong token = %d, want 401", path, resp.StatusCode)
		}
	}
}

func TestRecordingRoutesAnswer404ForWhatIsNotARecording(t *testing.T) {
	f := newRecFixture(t, true, nil)
	id := f.start(t, true)
	f.hangup(t, id)
	for _, path := range []string{
		"/v1/calls/nope/recording",
		"/v1/calls/nope/recording/person.wav",
		"/v1/calls/" + id + "/recording/other.wav",
		"/v1/calls/" + id + "/recording/..",
		"/v1/calls/" + id + "/recording/%2e%2e%2fperson.wav",
		"/v1/calls/" + id + "/recording/..%5cperson.wav",
		"/v1/calls/" + id + "/recording/%2e%2e",
		"/v1/calls/" + id + "/recording/PERSON.WAV",
		"/v1/calls/" + id + "/recording/person.wav%00",
	} {
		resp, _ := f.do(t, http.MethodGet, path, recToken, nil)
		if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMovedPermanently && resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s = %d, want 404 (or a refusal by the router)", path, resp.StatusCode)
		}
		if resp.StatusCode == http.StatusOK {
			t.Errorf("%s was served", path)
		}
	}
}

func TestARecordingIsRemovedAfterSevenDays(t *testing.T) {
	f := newRecFixture(t, true, nil)
	id := f.start(t, true)
	f.hangup(t, id)
	f.clock.Advance(caller.RecordingRetention - time.Minute)
	if code, _ := f.list(t, id); code != http.StatusOK {
		t.Fatalf("before the retention: %d", code)
	}
	f.clock.Advance(2 * time.Minute)
	if code, _ := f.list(t, id); code != http.StatusNotFound {
		t.Errorf("after the retention: list = %d, want 404", code)
	}
	if resp, _ := f.file(t, id, "person.wav"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("after the retention: file = %d, want 404", resp.StatusCode)
	}
	if caller.RecordingRetention != 7*24*time.Hour {
		t.Errorf("retention = %v", caller.RecordingRetention)
	}
}

func TestARecordingPastTheCapIsTruncated(t *testing.T) {
	f := newRecFixture(t, true, nil)
	id := f.start(t, true)
	f.say(t, id)
	f.p.hear(time.Now(), make([]int16, 130*voice.STTRate))
	f.say(t, id) // the call goes on after the cap
	f.hangup(t, id)
	_, l := f.list(t, id)
	if !l.Truncated || l.DurationMS != 120000 {
		t.Errorf("list = %+v, want truncated at 120000 ms", l)
	}
	_, b := f.file(t, id, "agent.wav")
	if got := parseWAV(t, b); got.samples != 120*voice.STTRate {
		t.Errorf("agent.wav has %d samples, want the cap", got.samples)
	}
}

// bare hides every optional interface of the person.
type bare struct{ caller.Person }

func TestAPersonWithoutASinkIsRecordedWithoutAnAgentTrack(t *testing.T) {
	f := newRecFixture(t, true, func(p *fakePerson) caller.Person { return bare{p} })
	id := f.start(t, true)
	f.say(t, id)
	f.hangup(t, id)
	code, l := f.list(t, id)
	if code != http.StatusOK || l.Agent || strings.Join(l.names(), ",") != "person.wav,timeline.json" {
		t.Fatalf("list = %d %+v, want person.wav and timeline.json with agent false", code, l)
	}
	for _, name := range []string{"agent.wav", "mix.wav"} {
		if resp, _ := f.file(t, id, name); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", name, resp.StatusCode)
		}
	}
	if resp, _ := f.file(t, id, "person.wav"); resp.StatusCode != http.StatusOK {
		t.Errorf("person.wav = %d", resp.StatusCode)
	}
}

func TestOnlyWhatWasSpokenSuccessfullyIsRecorded(t *testing.T) {
	f := newRecFixture(t, true, nil)
	f.p.speakErr = errors.New("room closed")
	id := f.start(t, true)
	if resp, _ := f.do(t, http.MethodPost, "/v1/calls/"+id+"/say", recToken, map[string]any{"text": "Hello"}); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("say = %d, want 502", resp.StatusCode)
	}
	f.hangup(t, id)
	_, b := f.file(t, id, "person.wav")
	if got := parseWAV(t, b); got.samples != 0 {
		t.Errorf("person.wav has %d samples of a failed speech", got.samples)
	}
}

func TestParseRecordingSwitch(t *testing.T) {
	for in, want := range map[string]bool{"on": true, "off": false, "": false} {
		got, err := caller.ParseRecordingSwitch(in)
		if err != nil || got != want {
			t.Errorf("ParseRecordingSwitch(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"ON", "true", "1", "yes", " on", "on "} {
		if got, err := caller.ParseRecordingSwitch(in); err == nil || got {
			t.Errorf("ParseRecordingSwitch(%q) = %v, %v; want an error", in, got, err)
		}
	}
}

func TestRecordingUnderConcurrency(t *testing.T) {
	f := newRecFixture(t, true, nil)
	ids := make([]string, 8)
	for i := range ids {
		ids[i] = f.start(t, true)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				f.p.hear(time.Now(), make([]int16, 160))
				f.clock.Advance(time.Hour)
			}
		}
	})
	for _, id := range ids {
		wg.Go(func() {
			_, _ = f.c.Call(id)
			f.do(t, http.MethodDelete, "/v1/calls/"+id, recToken, nil)
			f.do(t, http.MethodGet, "/v1/calls/"+id+"/recording", recToken, nil)
			f.do(t, http.MethodGet, "/v1/calls/"+id+"/recording/mix.wav", recToken, nil)
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(stop)
	wg.Wait()
}
