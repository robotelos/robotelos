// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// The voice gateway runs in a container (docs/architecture/voice-e2e-plan.md). The console
// asks it to start a call for a conversation and gets a LiveKit room and a token for the
// person to join. The LiveKit secret never reaches the console.
//
//	CONSOLE_VOICE_GATEWAY   address of the gateway's control API (default http://localhost:8090)
//	CONSOLE_VOICE_GATEWAY_TOKEN  the gateway's shared secret (ROBOTELOS_VOICE_GATEWAY_TOKEN on its side)
//	CONSOLE_VOICE_HOST      how the gateway reaches this machine (default host.docker.internal)
//	CONSOLE_BIND            the address the embedded server listens on (default 127.0.0.1; use
//	                        0.0.0.0 when the gateway runs in a container and cannot reach loopback)

// VoiceInfo is what the UI needs to join a call.
type VoiceInfo struct {
	ID         string `json:"id"`
	Room       string `json:"room"`
	LiveKitURL string `json:"livekitUrl"`
	UserToken  string `json:"userToken"`
}

// authorize adds the gateway's shared secret, CONSOLE_VOICE_GATEWAY_TOKEN, when one is set.
func authorize(req *http.Request) {
	if t := os.Getenv("CONSOLE_VOICE_GATEWAY_TOKEN"); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
}

func voiceGateway() string {
	if v := os.Getenv("CONSOLE_VOICE_GATEWAY"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "http://localhost:8090"
}

// asSeenByTheGateway rewrites a loopback address to the name the gateway container uses
// for this machine.
func asSeenByTheGateway(addr string) string {
	host := os.Getenv("CONSOLE_VOICE_HOST")
	if host == "" {
		host = "host.docker.internal"
	}
	rewrite := func(h string) string {
		if h == "127.0.0.1" || h == "localhost" || h == "::1" || h == "0.0.0.0" || h == "::" || h == "" {
			return host
		}
		return h
	}
	if strings.Contains(addr, "://") {
		u, err := url.Parse(addr)
		if err != nil {
			return addr
		}
		if port := u.Port(); port != "" {
			u.Host = net.JoinHostPort(rewrite(u.Hostname()), port)
		} else {
			u.Host = rewrite(u.Hostname())
		}
		return u.String()
	}
	h, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return net.JoinHostPort(rewrite(h), port)
}

// VoiceGateway reports where the console expects the gateway, for the UI to show.
func (h *Hub) VoiceGateway() string { return voiceGateway() }

// VoiceStart starts a call for a conversation as the person of the given client session.
// The gateway connects to the embedded server as that person and joins the conversation, so
// the call and the text clients of the same person show the same conversation.
func (h *Hub) VoiceStart(sessionID, conversationID, language string) (VoiceInfo, error) {
	s, err := h.get(sessionID)
	if err != nil {
		return VoiceInfo{}, err
	}
	body, err := json.Marshal(map[string]string{
		"conversation_id":     conversationID,
		"robotelos_token":     s.req.Token,
		"robotelos_url":       asSeenByTheGateway(s.req.URL),
		"robotelos_transport": s.req.Transport,
		"language":            language,
		"user_identity":       "console-" + sessionID,
		"user_name":           s.info.Name,
	})
	if err != nil {
		return VoiceInfo{}, fmt.Errorf("encode voice session: %w", err)
	}
	c := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequestWithContext(h.ctx, http.MethodPost, voiceGateway()+"/v1/sessions", bytes.NewReader(body))
	if err != nil {
		return VoiceInfo{}, fmt.Errorf("prepare voice session request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	authorize(req)
	resp, err := c.Do(req)
	if err != nil {
		return VoiceInfo{}, fmt.Errorf("the voice gateway at %s is not reachable (is the container running?): %w", voiceGateway(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusCreated {
		return VoiceInfo{}, fmt.Errorf("the voice gateway refused the call (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out struct {
		ID         string `json:"id"`
		Room       string `json:"room"`
		LiveKitURL string `json:"livekit_url"`
		UserToken  string `json:"user_token"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return VoiceInfo{}, fmt.Errorf("the voice gateway answered something unexpected: %w", err)
	}
	return VoiceInfo{ID: out.ID, Room: out.Room, LiveKitURL: out.LiveKitURL, UserToken: out.UserToken}, nil
}

// VoiceStop ends a call.
func (h *Hub) VoiceStop(voiceID string) error {
	req, err := http.NewRequestWithContext(h.ctx, http.MethodDelete, voiceGateway()+"/v1/sessions/"+url.PathEscape(voiceID), http.NoBody)
	if err != nil {
		return fmt.Errorf("prepare voice stop request: %w", err)
	}
	authorize(req)
	c := &http.Client{Timeout: 15 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("the voice gateway is not reachable: %w", err)
	}
	_ = resp.Body.Close()
	return nil
}
