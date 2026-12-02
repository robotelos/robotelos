// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/caller"
)

// 500 ms of silence and 100 ms of speech: the person's onset is half a second after the start of Speak.
const (
	leadingSilence = 500 * time.Millisecond
	voiced         = 100 * time.Millisecond
)

type lateTTS struct{ order func(string) }

func (l lateTTS) Synthesize(_ context.Context, _ string, _ voice.TTSOptions, emit func([]int16) error) error {
	if l.order != nil {
		l.order("synthesize")
	}
	pcm := make([]int16, int((leadingSilence+voiced)*voice.TTSRate/time.Second))
	for i := int(leadingSilence * voice.TTSRate / time.Second); i < len(pcm); i++ {
		pcm[i] = 8000
	}
	return emit(pcm)
}

// overPerson is a person in front of an agent that speaks. Speak takes real time, and the agent goes quiet quietAfter after the onset.
type overPerson struct {
	fakePerson
	silent     bool          // the agent never speaks
	quietAfter time.Duration // after the person's onset; negative: the agent had finished before it
	talksOn    bool          // the agent does not stop within the window

	mu      sync.Mutex
	events  []string
	since   time.Time
	awaited time.Time // when AwaitAgentSpeaking returned
	begun   time.Time // when Speak began
}

func (p *overPerson) event(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, s)
}

func (p *overPerson) seen() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.events)
}

func (p *overPerson) AwaitAgentSpeaking(_ context.Context, _ time.Duration) (time.Time, bool, error) {
	p.event("await")
	if p.silent {
		return time.Time{}, false, nil
	}
	p.since, p.awaited = time.Now().Add(-time.Second), time.Now()
	return p.since, true, nil
}

func (p *overPerson) Speak(_ context.Context, pcm []int16) error {
	p.event("speak")
	p.begun = time.Now()
	time.Sleep(time.Duration(len(pcm)) * time.Second / voice.TTSRate)
	return nil
}

func (p *overPerson) ListenForAgent(_ context.Context, after time.Time, within time.Duration) (caller.AgentSpeech, bool, error) {
	if !after.Equal(p.since) { // the answer
		p.event("listen for the answer")
		return caller.AgentSpeech{Start: after.Add(700 * time.Millisecond), End: after.Add(900 * time.Millisecond)}, true, nil
	}
	p.event("listen for quiet")
	if p.talksOn {
		time.Sleep(within)
		return caller.AgentSpeech{Start: p.since, End: time.Now()}, true, nil
	}
	return caller.AgentSpeech{Start: p.since, End: p.begun.Add(leadingSilence + p.quietAfter)}, true, nil
}

func startOver(t *testing.T, p *overPerson) (*caller.Caller, *caller.Call) {
	t.Helper()
	c := &caller.Caller{Gateway: &fakeGateway{}, TTS: lateTTS{order: p.event}, NewPerson: func() caller.Person { return p }, TalkOverTimeout: 300 * time.Millisecond}
	call, err := c.Start(t.Context(), caller.StartRequest{ConversationID: "c", RobotelosToken: "t"})
	if err != nil {
		t.Fatal(err)
	}
	return c, call
}

func TestTalkingOverWaitsForTheAgentThenSpeaksAndReportsWhenItWentQuietAfterTheOnset(t *testing.T) {
	p := &overPerson{quietAfter: 300 * time.Millisecond}
	_, call := startOver(t, p)
	m, err := call.Say(t.Context(), "stop right now", "", 0, caller.TalkOver(200*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"synthesize", "await", "speak", "listen for quiet"}; !slices.Equal(p.seen(), want) {
		t.Errorf("order = %v, want %v", p.seen(), want)
	}
	if d := p.begun.Sub(p.awaited); d < 200*time.Millisecond {
		t.Errorf("the person spoke %v after the agent was speaking, want 200 ms or more", d)
	}
	// From the first loud sample: from the start of Speak it would be about 800 ms.
	if got := m["quiet_after_onset_ms"]; got < 250 || got > 350 {
		t.Errorf("quiet_after_onset_ms = %v, want about 300 (metrics %v)", got, m)
	}
	if m["speech_ms"] != 600 {
		t.Errorf("speech_ms = %v", m["speech_ms"])
	}
}

func TestTalkingOverStillMeasuresTheAnswerWhenAskedToListen(t *testing.T) {
	p := &overPerson{quietAfter: 100 * time.Millisecond}
	_, call := startOver(t, p)
	m, err := call.Say(t.Context(), "stop", "", time.Second, caller.TalkOver(0))
	if err != nil {
		t.Fatal(err)
	}
	if m["first_audio_ms"] != 700 || m["agent_audio_ms"] != 200 || m["quiet_after_onset_ms"] <= 0 {
		t.Errorf("metrics = %v", m)
	}
}

func TestNoQuietIsReportedWhenTheTalkOverDidNotCutAnything(t *testing.T) {
	for name, p := range map[string]*overPerson{
		"the agent had finished before the onset": {quietAfter: -100 * time.Millisecond},
		"the agent talks on past the window":      {talksOn: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, call := startOver(t, p)
			m, err := call.Say(t.Context(), "stop", "", 0, caller.TalkOver(0))
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := m["quiet_after_onset_ms"]; ok || m["speech_ms"] != 600 {
				t.Errorf("metrics = %v", m)
			}
		})
	}
}

func TestTalkingOverAnAgentThatStaysSilentIsAnErrorAndNothingIsSaid(t *testing.T) {
	p := &overPerson{silent: true}
	_, call := startOver(t, p)
	if _, err := call.Say(t.Context(), "stop", "", 0, caller.TalkOver(0)); !errors.Is(err, caller.ErrAgentSilent) {
		t.Errorf("err = %v, want ErrAgentSilent", err)
	}
	if slices.Contains(p.seen(), "speak") {
		t.Errorf("the person spoke: %v", p.seen())
	}
}

func TestTalkingOverEndsWithTheContextBeforeThePersonSpeaks(t *testing.T) {
	p := &overPerson{}
	_, call := startOver(t, p)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := call.Say(ctx, "stop", "", 0, caller.TalkOver(time.Minute)); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
	if slices.Contains(p.seen(), "speak") {
		t.Errorf("the person spoke: %v", p.seen())
	}
}

func TestTheHTTPAPITalksOverOnlyWhenAsked(t *testing.T) {
	p := &overPerson{quietAfter: 300 * time.Millisecond}
	c, call := startOver(t, p)
	srv := httptest.NewServer(c.Handler(""))
	t.Cleanup(srv.Close)
	path := "/v1/calls/" + call.ID + "/say"

	resp, out := post(t, srv, path, "", map[string]any{"text": "hi", "language": "en", "listen_ms": 0})
	if resp.StatusCode != http.StatusOK || len(out) != 1 || out["speech_ms"] != float64(600) {
		t.Fatalf("without talk_over_ms: %d %v", resp.StatusCode, out)
	}
	if slices.Contains(p.seen(), "await") {
		t.Fatalf("without talk_over_ms the caller waited for the agent: %v", p.seen())
	}
	// Zero is a talk-over too: as soon as the agent speaks.
	resp, out = post(t, srv, path, "", map[string]any{"text": "stop", "talk_over_ms": 0})
	if q, _ := out["quiet_after_onset_ms"].(float64); resp.StatusCode != http.StatusOK || q < 250 || q > 350 {
		t.Errorf("with talk_over_ms: %d %v", resp.StatusCode, out)
	}
	if resp, _ = post(t, srv, path, "", map[string]any{"text": "stop", "talk_over_ms": -1}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("negative talk_over_ms: %d, want 400", resp.StatusCode)
	}
	p.silent = true
	if resp, out = post(t, srv, path, "", map[string]any{"text": "stop", "talk_over_ms": 10}); resp.StatusCode != http.StatusBadGateway {
		t.Errorf("a silent agent: %d %v, want 502", resp.StatusCode, out)
	}
}
