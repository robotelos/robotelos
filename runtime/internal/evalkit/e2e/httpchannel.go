// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// HTTPChannel is a Channel that speaks into a call through a voice caller service
// (voice/cmd/voice-caller): the service makes the simulated person join a LiveKit room, speaks
// the words with speech synthesis and has the voice gateway carry them into the conversation.
// The runner stays free of media code; it only knows these calls (a noise is a say with noise_ms and talk_over_ms only):
//
//	POST   /v1/calls              {conversation_id, robotelos_token, robotelos_url, robotelos_transport, language, call?}  -> {id}
//	POST   /v1/calls/{id}/say     {text, language, listen_ms, talk_over_ms, by}                               -> {speech_ms, first_audio_ms, ...}
//	POST   /v1/calls/{id}/mark    {after_ms}                                                                -> {at_ms}
//	GET    /v1/calls/{id}/timeline?settle_ms=N                                                              -> {settled, agent, sounds, markers}
//	POST   /v1/calls/{id}/dismiss                                                                           -> 204
//	DELETE /v1/calls/{id}
//
// call is sent only for a spec with a call block (sharedCallBody); the caller then answers when the lines before the assistant and
// the notice have been said.
type HTTPChannel struct {
	BaseURL string // the caller service, for example http://127.0.0.1:8091
	Token   string // its bearer token
	// RobotelosToken, RobotelosURL and RobotelosTransport are what the voice gateway needs to act as the
	// person in the conversation. The URL is the one the gateway reaches the target by, which may
	// differ from the runner's (a container cannot use 127.0.0.1).
	RobotelosToken     string
	RobotelosURL       string
	RobotelosTransport string
	Language           string
	// ListenFor is how long the person listens for the agent's spoken answer after each
	// utterance, so that the latency of the answer is measured; zero does not listen.
	ListenFor time.Duration
	// Client defaults to a client without a deadline; every request is bounded by the context.
	Client *http.Client
}

var _ Channel = (*HTTPChannel)(nil)

// Open implements Channel.
func (c *HTTPChannel) Open(ctx context.Context, conversationID string, who Cast) (UserSide, error) {
	s := &callSide{c: c, conversationID: conversationID, who: who}
	if err := s.start(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

type callSide struct {
	c              *HTTPChannel
	conversationID string
	who            Cast
	id             string // empty while the person is not on a call
}

func (s *callSide) language() string {
	if s.who.Language != "" {
		return s.who.Language
	}
	return s.c.Language
}

// sharedCallBody is the call block as the caller service reads it: the words are text and the voice is voice, as in its other requests.
type sharedCallBody struct {
	Other struct {
		Name  string `json:"name"`
		Voice string `json:"voice,omitempty"`
	} `json:"other"`
	Before []callLineBody `json:"before,omitempty"`
	Notice string         `json:"notice"`
	After  []callLineBody `json:"after,omitempty"`
}

type callLineBody struct {
	By   string `json:"by"`
	Text string `json:"text"`
}

func sharedCallOf(c *evals.SharedCall) sharedCallBody {
	lines := func(in []evals.CallLine) (out []callLineBody) {
		for _, l := range in {
			out = append(out, callLineBody{By: l.By, Text: l.Say})
		}
		return out
	}
	b := sharedCallBody{Before: lines(c.Before), Notice: c.Notice, After: lines(c.After)}
	b.Other.Name, b.Other.Voice = c.Other.Name, c.Other.TTSVoice
	return b
}

func (s *callSide) start(ctx context.Context) error {
	var out struct {
		ID string `json:"id"`
	}
	req := map[string]any{
		"conversation_id": s.conversationID, "robotelos_token": s.c.RobotelosToken,
		"robotelos_url": s.c.RobotelosURL, "robotelos_transport": s.c.RobotelosTransport, "language": s.language(), "voice": s.who.Voice,
	}
	if s.who.Call != nil {
		req["call"] = sharedCallOf(s.who.Call)
	}
	if err := s.c.do(ctx, http.MethodPost, "/v1/calls", req, &out); err != nil {
		return fmt.Errorf("start a call: %w", err)
	}
	if out.ID == "" {
		return errors.New("start a call: the caller returned no id")
	}
	s.id = out.ID
	return nil
}

// Hangup implements Hangupper.
func (s *callSide) Hangup(ctx context.Context) error {
	if s.id == "" {
		return nil
	}
	id := s.id
	s.id = ""
	if err := s.c.do(ctx, http.MethodDelete, "/v1/calls/"+id, nil, nil); err != nil {
		return fmt.Errorf("hang up: %w", err)
	}
	return nil
}

// Rejoin implements Rejoiner: a new call for the same conversation.
func (s *callSide) Rejoin(ctx context.Context) error {
	if s.id != "" {
		return errors.New("rejoin: the person is still on the call")
	}
	return s.start(ctx)
}

// Say implements UserSide.
func (s *callSide) Say(ctx context.Context, u evals.Utterance) (Said, error) {
	if s.id == "" {
		return Said{}, errors.New("the person is not on a call")
	}
	lang := u.Language
	if lang == "" {
		lang = s.language()
	}
	if u.NoiseMS > 0 && u.Over != nil {
		noise := map[string]any{"noise_ms": u.NoiseMS, "talk_over_ms": u.Over.AfterMS}
		if err := s.c.do(ctx, http.MethodPost, "/v1/calls/"+s.id+"/say", noise, nil); err != nil {
			return Said{}, fmt.Errorf("make a noise: %w", err)
		}
		return Said{}, nil
	}
	req := map[string]any{"text": u.Say, "language": lang, "listen_ms": s.c.ListenFor.Milliseconds()}
	if u.By != "" {
		req["by"] = u.By // the other person of a call of two says it; the user's lines carry no speaker
	}
	switch {
	case u.Over != nil:
		req["talk_over_ms"] = u.Over.AfterMS
	case u.NoListen:
		req["listen_ms"] = 0
	}
	var metrics map[string]float64
	if err := s.c.do(ctx, http.MethodPost, "/v1/calls/"+s.id+"/say", req, &metrics); err != nil {
		return Said{}, fmt.Errorf("speak: %w", err)
	}
	return Said{Metrics: metrics}, nil
}

// Mark implements Marker.
func (s *callSide) Mark(ctx context.Context, afterMS int) (float64, error) {
	if s.id == "" {
		return 0, errors.New("the person is not on a call")
	}
	var out struct {
		AtMS *float64 `json:"at_ms"`
	}
	if err := s.c.do(ctx, http.MethodPost, "/v1/calls/"+s.id+"/mark", map[string]int{"after_ms": afterMS}, &out); err != nil {
		return 0, err
	}
	if out.AtMS == nil {
		return 0, errors.New("the caller returned no at_ms")
	}
	return *out.AtMS, nil
}

// Dismiss implements Dismisser.
func (s *callSide) Dismiss(ctx context.Context) error {
	if s.id == "" {
		return errors.New("the person is not on a call")
	}
	return s.c.do(ctx, http.MethodPost, "/v1/calls/"+s.id+"/dismiss", nil, nil)
}

// The caller answers with the timeline once the call has been at rest for timelineSettle, which may take it up to 30 s.
const (
	timelineSettle = 6 * time.Second
	timelineLimit  = 40 * time.Second
)

// Timeline implements Timeliner, for the live call only.
func (s *callSide) Timeline(ctx context.Context) (evals.Timeline, error) {
	if s.id == "" {
		return evals.Timeline{}, errors.New("the person is not on a call")
	}
	ctx, cancel := context.WithTimeout(ctx, timelineLimit)
	defer cancel()
	var out evals.Timeline
	path := fmt.Sprintf("/v1/calls/%s/timeline?settle_ms=%d", s.id, timelineSettle.Milliseconds())
	if err := s.c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return evals.Timeline{}, fmt.Errorf("timeline: %w", err)
	}
	return out, nil
}

// Close hangs up. It uses its own deadline: the run's context may be over.
func (s *callSide) Close() error {
	limit := 10 * time.Second
	if s.who.Call != nil {
		limit = 70 * time.Second // two phones hang up and the recording is written; the next call needs the line
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	return s.Hangup(ctx)
}

var tokenPattern = regexp.MustCompile(`eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)

// redact removes anything that looks like a JWT: errors end up in reports.
func redact(s string) string { return tokenPattern.ReplaceAllString(s, "[token removed]") }

func (c *HTTPChannel) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode the request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, body)
	if err != nil {
		return fmt.Errorf("build the request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := c.Client
	if client == nil {
		client = &http.Client{}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("reach the caller: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("the caller answered %d: %s", resp.StatusCode, redact(strings.TrimSpace(string(msg))))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("read the caller's answer: %w", err)
	}
	return nil
}
