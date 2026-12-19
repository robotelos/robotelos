// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/robotelos/robotelos/voice"
	"github.com/robotelos/robotelos/voice/gateway"
)

// Handler is the caller's HTTP API (the contract of runtime/internal/evalkit/e2e HTTPChannel):
//
//	POST   /v1/calls           {conversation_id, robotelos_token, robotelos_url, robotelos_transport, language} -> 201 {id}
//	POST   /v1/calls/{id}/say  {text or noise_ms, language, listen_ms, talk_over_ms, by}               -> 200 {speech_ms, first_audio_ms, agent_audio_ms, quiet_after_onset_ms}
//	POST   /v1/calls/{id}/mark {after_ms}                                                              -> 200 {at_ms}
//	POST   /v1/calls/{id}/dismiss                                                                      -> 204
//	GET    /v1/calls/{id}/timeline?settle_ms=N                                                         -> 200 {settled, agent, sounds, markers}
//	GET    /v1/calls/{id}/recording                                                                    -> 200 {tracks, truncated, duration_ms, agent, error}
//	GET    /v1/calls/{id}/recording/{name}                                                             -> 200 person.wav, agent.wav, mix.wav or timeline.json
//	DELETE /v1/calls/{id}                                                                              -> 204
//	GET    /healthz
//
// A start request with "call" is a call of two people (see SharedCall). It is answered when the assistant has joined them. dismiss sends
// the assistant away and is answered when the last lines of the people have been said; it is a 409 for any other call and the second time.
// A say with "by": "other" is a line of the other person of such a call (see As): a 400 on a call of one, for a noise or a talk-over and
// for any other speaker but "user", and a 502 when the user's end did not hear it (ErrNotHeard).
//
// say takes exactly one of text and noise_ms (1 to 10000), a noise without words of that length (see Noise). timeline waits until
// settle_ms (0 to 15000, default 0) have passed since the last agent audio and own sound (see Call.Timeline).
//
// mark takes after_ms (0 to 60000), for text typed while the agent speaks: it waits as a talk-over does and notes the time, without
// any audio (see Call.Mark).
//
// talk_over_ms is optional; with it, also when it is 0, the person talks over the agent (see TalkOver, which also says why a value below
// 3000 cannot interrupt the first reply). An agent that does not speak is a 502.
//
// A start request with "record": true is refused with 403 unless the process allows recording (CALLER_RECORDING=on). A recording is
// available after the call has ended and for RecordingRetention; before that, for a call that was not recorded and for any other
// name the recording routes answer 404.
//
// With a token, every route except /healthz needs it as a bearer token.
func (c *Caller) Handler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /v1/calls", func(w http.ResponseWriter, r *http.Request) {
		var req StartRequest
		if !decode(w, r, &req) {
			return
		}
		if req.ConversationID == "" || req.RobotelosToken == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "conversation_id and robotelos_token are required"})
			return
		}
		call, err := c.Start(r.Context(), req)
		if err != nil {
			if errors.Is(err, ErrRecordingNotAllowed) {
				writeJSON(w, http.StatusForbidden, errorJSON(err))
				return
			}
			status := http.StatusBadGateway
			if errors.Is(err, ErrInvalidCall) {
				status = http.StatusBadRequest
			}
			writeJSON(w, status, errorJSON(err))
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"id": call.ID})
	})
	mux.HandleFunc("POST /v1/calls/{id}/say", func(w http.ResponseWriter, r *http.Request) {
		call, ok := c.Call(r.PathValue("id"))
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such call"})
			return
		}
		var req struct {
			Text     string `json:"text"`
			Language string `json:"language"`
			ListenMS int    `json:"listen_ms"`
			// TalkOverMS makes the person talk over the agent that long into its speech; nil: do not.
			TalkOverMS *int `json:"talk_over_ms"`
			// NoiseMS makes the person produce noise that long instead of speaking a text.
			NoiseMS *int `json:"noise_ms"`
			// By is who of a call of two says the text: "other" or "user"; empty is the user (see As).
			By string `json:"by"`
		}
		if !decode(w, r, &req) {
			return
		}
		if (strings.TrimSpace(req.Text) != "") == (req.NoiseMS != nil) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "exactly one of text and noise_ms is required"})
			return
		}
		var options []SayOption
		if req.NoiseMS != nil {
			if *req.NoiseMS < 1 || *req.NoiseMS > maxNoiseMS {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "noise_ms must be 1 to 10000"})
				return
			}
			options = append(options, Noise(time.Duration(*req.NoiseMS)*time.Millisecond))
		}
		if req.TalkOverMS != nil {
			if *req.TalkOverMS < 0 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "talk_over_ms must not be negative"})
				return
			}
			options = append(options, TalkOver(time.Duration(*req.TalkOverMS)*time.Millisecond))
		}
		if req.By != "" {
			options = append(options, As(req.By))
		}
		m, err := call.Say(r.Context(), req.Text, req.Language, time.Duration(req.ListenMS)*time.Millisecond, options...)
		switch {
		case errors.Is(err, ErrHungUp):
			writeJSON(w, http.StatusNotFound, errorJSON(err))
		case errors.Is(err, ErrInvalidCall):
			writeJSON(w, http.StatusBadRequest, errorJSON(err))
		case err != nil:
			writeJSON(w, http.StatusBadGateway, errorJSON(err))
		default:
			writeJSON(w, http.StatusOK, m)
		}
	})
	mux.HandleFunc("POST /v1/calls/{id}/mark", c.handleMark)
	mux.HandleFunc("POST /v1/calls/{id}/dismiss", c.handleDismiss)
	mux.HandleFunc("GET /v1/calls/{id}/timeline", c.handleTimeline)
	mux.HandleFunc("GET /v1/calls/{id}/recording", c.handleRecording)
	mux.HandleFunc("GET /v1/calls/{id}/recording/{name}", c.handleRecordingFile)
	mux.HandleFunc("DELETE /v1/calls/{id}", func(w http.ResponseWriter, r *http.Request) {
		if call, ok := c.Call(r.PathValue("id")); ok {
			if err := call.Hangup(r.Context()); err != nil {
				writeJSON(w, http.StatusBadGateway, errorJSON(err))
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if token == "" {
		return mux
	}
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// The longest noise of one say, the longest wait of a mark into the agent's speech and the longest quiet a timeline can be asked to
// wait for.
const (
	maxNoiseMS  = 10000
	maxAfterMS  = 60000
	maxSettleMS = 15000
)

func (c *Caller) handleMark(w http.ResponseWriter, r *http.Request) {
	call, ok := c.Call(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such call"})
		return
	}
	var req struct {
		AfterMS *int `json:"after_ms"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.AfterMS == nil || *req.AfterMS < 0 || *req.AfterMS > maxAfterMS {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "after_ms must be 0 to 60000"})
		return
	}
	at, err := call.Mark(r.Context(), time.Duration(*req.AfterMS)*time.Millisecond)
	switch {
	case errors.Is(err, ErrHungUp):
		writeJSON(w, http.StatusNotFound, errorJSON(err))
	case err != nil:
		writeJSON(w, http.StatusBadGateway, errorJSON(err))
	default:
		writeJSON(w, http.StatusOK, map[string]int64{"at_ms": at})
	}
}

func (c *Caller) handleTimeline(w http.ResponseWriter, r *http.Request) {
	call, ok := c.Call(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such call"})
		return
	}
	settle := 0
	if v := r.URL.Query().Get("settle_ms"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > maxSettleMS {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "settle_ms must be 0 to 15000"})
			return
		}
		settle = n
	}
	t, err := call.Timeline(r.Context(), time.Duration(settle)*time.Millisecond)
	switch {
	case errors.Is(err, ErrHungUp):
		writeJSON(w, http.StatusNotFound, errorJSON(err))
	case err != nil:
		writeJSON(w, http.StatusBadGateway, errorJSON(err))
	default:
		writeJSON(w, http.StatusOK, t)
	}
}

var tokenPattern = regexp.MustCompile(`eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]*`)

// Redact removes anything that looks like a JWT from a message. The client of a room can put the
// token it joined with into its error, and the answers of the caller end up in reports and logs.
func Redact(s string) string { return tokenPattern.ReplaceAllString(s, "[token removed]") }

func errorJSON(err error) map[string]string { return map[string]string{"error": Redact(err.Error())} }

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request: " + err.Error()})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// HTTPGateway is a Gateway that calls the voice gateway's control API over HTTP.
type HTTPGateway struct {
	BaseURL string
	Token   string
	Client  *http.Client
}

var _ Gateway = (*HTTPGateway)(nil)

// Start implements Gateway.
func (g *HTTPGateway) Start(ctx context.Context, r gateway.StartRequest) (gateway.StartResponse, error) {
	var out gateway.StartResponse
	if err := g.do(ctx, http.MethodPost, "/v1/sessions", r, &out); err != nil {
		return gateway.StartResponse{}, err
	}
	return out, nil
}

// Stop implements Gateway.
func (g *HTTPGateway) Stop(ctx context.Context, id string) error {
	return g.do(ctx, http.MethodDelete, "/v1/sessions/"+id, nil, nil)
}

func (g *HTTPGateway) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("caller: encode the gateway request: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(g.BaseURL, "/")+path, body)
	if err != nil {
		return fmt.Errorf("caller: build the gateway request: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	client := g.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("caller: reach the gateway: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("caller: the gateway answered %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("caller: read the gateway's answer: %w", err)
	}
	return nil
}

// Timings implements TimingsGateway.
func (g *HTTPGateway) Timings(ctx context.Context, id string) ([]voice.Stages, error) {
	var out struct {
		Stages []voice.Stages `json:"stages"`
	}
	if err := g.do(ctx, http.MethodGet, "/v1/sessions/"+id+"/timings", nil, &out); err != nil {
		return nil, err
	}
	return out.Stages, nil
}

func (c *Caller) handleRecording(w http.ResponseWriter, r *http.Request) {
	info, ok := c.recordingInfo(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no recording"})
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (c *Caller) handleRecordingFile(w http.ResponseWriter, r *http.Request) {
	b, contentType, ok := c.recordingFile(r.PathValue("id"), r.PathValue("name"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such recording file"})
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}
