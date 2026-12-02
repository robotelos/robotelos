// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package providerstub implements a small, extensible HTTP provider simulator
// for integration and end-to-end tests. Its operation store is independent of
// the system under test, so tests can verify external effects through read-back.
package providerstub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const maxRequestBytes = 1 << 20

// ApplyFunc applies one provider operation and returns its provider response.
// Returning an error models a provider rejection before the effect is stored.
type ApplyFunc func(ctx context.Context, idempotencyKey string, input json.RawMessage) (json.RawMessage, error)

// Apply invokes f and makes ApplyFunc satisfy ApplyHandler.
func (f ApplyFunc) Apply(ctx context.Context, idempotencyKey string, input json.RawMessage) (json.RawMessage, error) {
	return f(ctx, idempotencyKey, input)
}

// ApplyHandler allows a capability-specific provider simulation to be
// registered without coupling the server to a particular provider or domain.
type ApplyHandler interface {
	Apply(context.Context, string, json.RawMessage) (json.RawMessage, error)
}

// Server is an HTTP provider simulator. Effects are retained in memory for the
// lifetime of the server and may be read independently from operation replies.
type Server struct {
	mu       sync.Mutex
	handlers map[string]ApplyHandler
	effects  map[string]Effect
}

// Effect is the provider-side record for one applied operation.
type Effect struct {
	Capability     string          `json:"capability"`
	IdempotencyKey string          `json:"idempotency_key"`
	InputDigest    string          `json:"input_digest"`
	Input          json.RawMessage `json:"input"`
	Result         json.RawMessage `json:"result"`
	AppliedAt      time.Time       `json:"applied_at"`
	// ConversationID and Traceparent say which conversation and which trace caused the effect, as the caller told it in the headers
	// ConversationHeader and Traceparent. The first write keeps them: a retry does not change who caused the effect. They let a reader that
	// runs next to others tell its own effects from theirs.
	ConversationID string `json:"conversation_id,omitempty"`
	Traceparent    string `json:"traceparent,omitempty"`
}

// ConversationHeader is the header in which a caller says which conversation an operation belongs to.
const ConversationHeader = "X-Robotelos-Conversation"

// NewServer creates an empty provider simulator. Register all capabilities
// before serving requests.
func NewServer() *Server {
	return &Server{handlers: make(map[string]ApplyHandler), effects: make(map[string]Effect)}
}

// Register adds a capability handler. Capability names are provider-neutral
// identifiers such as "restaurant.reserve". Duplicate or invalid names fail.
func (s *Server) Register(capability string, handler ApplyHandler) error {
	if !validSegment(capability) || handler == nil {
		return errors.New("providerstub: capability and handler are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.handlers[capability]; exists {
		return fmt.Errorf("providerstub: capability %q already registered", capability)
	}
	s.handlers[capability] = handler
	return nil
}

// ServeHTTP implements:
//
//	POST /v1/operations/{capability} (Idempotency-Key header, JSON body)
//	GET  /v1/operations/{capability}/{key}
//	GET  /v1/effects
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/v1/effects" {
		s.readEffects(w)
		return
	}
	path := r.URL.EscapedPath()
	if !strings.HasPrefix(path, "/v1/operations/") {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/v1/operations/"), "/")
	switch {
	case r.Method == http.MethodPost && len(parts) == 1 && validSegment(parts[0]):
		s.apply(w, r, parts[0])
	case r.Method == http.MethodGet && len(parts) == 2 && validSegment(parts[0]):
		key, err := url.PathUnescape(parts[1])
		if err != nil || !validIdempotencyKey(key) {
			http.NotFound(w, r)
			return
		}
		s.lookup(w, parts[0], key)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) apply(w http.ResponseWriter, r *http.Request, capability string) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !validIdempotencyKey(key) {
		http.Error(w, "valid Idempotency-Key header required", http.StatusBadRequest)
		return
	}
	if mediaType := r.Header.Get("Content-Type"); !strings.HasPrefix(mediaType, "application/json") {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return
	}
	input, err := readJSON(r.Body)
	if err != nil {
		http.Error(w, "invalid JSON request", http.StatusBadRequest)
		return
	}
	digest := digest(input)
	storeKey := capability + "\x00" + key

	// Hold the lock through Apply so concurrent duplicates cannot create the
	// same external effect twice. Handlers should remain bounded and local.
	s.mu.Lock()
	defer s.mu.Unlock()
	handler, ok := s.handlers[capability]
	if !ok {
		http.Error(w, "unknown capability", http.StatusNotFound)
		return
	}
	if existing, found := s.effects[storeKey]; found {
		if existing.InputDigest != digest {
			http.Error(w, "idempotency key is already bound to different input", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, existing)
		return
	}
	result, err := handler.Apply(r.Context(), key, input)
	if err != nil {
		http.Error(w, "provider did not apply operation", http.StatusUnprocessableEntity)
		return
	}
	if !json.Valid(result) {
		http.Error(w, "provider returned invalid JSON", http.StatusBadGateway)
		return
	}
	effect := Effect{
		Capability: capability, IdempotencyKey: key, InputDigest: digest,
		Input: append(json.RawMessage(nil), input...), Result: append(json.RawMessage(nil), result...), AppliedAt: time.Now().UTC(),
		ConversationID: strings.TrimSpace(r.Header.Get(ConversationHeader)), Traceparent: strings.TrimSpace(r.Header.Get("Traceparent")),
	}
	s.effects[storeKey] = effect
	writeJSON(w, http.StatusCreated, effect)
}

func (s *Server) lookup(w http.ResponseWriter, capability, key string) {
	s.mu.Lock()
	effect, ok := s.effects[capability+"\x00"+key]
	s.mu.Unlock()
	if !ok {
		http.Error(w, "operation not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, effect)
}

// Effects returns what the server has applied, sorted by capability and key.
func (s *Server) Effects() []Effect {
	s.mu.Lock()
	defer s.mu.Unlock()
	effects := make([]Effect, 0, len(s.effects))
	for _, effect := range s.effects {
		effects = append(effects, effect)
	}
	sort.Slice(effects, func(i, j int) bool {
		if effects[i].Capability == effects[j].Capability {
			return effects[i].IdempotencyKey < effects[j].IdempotencyKey
		}
		return effects[i].Capability < effects[j].Capability
	})
	return effects
}

func (s *Server) readEffects(w http.ResponseWriter) {
	s.mu.Lock()
	effects := make([]Effect, 0, len(s.effects))
	for _, effect := range s.effects {
		effects = append(effects, effect)
	}
	s.mu.Unlock()
	sort.Slice(effects, func(i, j int) bool {
		if effects[i].Capability == effects[j].Capability {
			return effects[i].IdempotencyKey < effects[j].IdempotencyKey
		}
		return effects[i].Capability < effects[j].Capability
	})
	writeJSON(w, http.StatusOK, effects)
}

func readJSON(body io.Reader) (json.RawMessage, error) {
	limited := io.LimitReader(body, maxRequestBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil || len(data) == 0 || len(data) > maxRequestBytes {
		return nil, errors.New("invalid or oversized body")
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode the input: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("multiple JSON values")
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode the input: %w", err)
	}
	return canonical, nil
}

func digest(input json.RawMessage) string {
	sum := sha256.Sum256(input)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validSegment(value string) bool {
	if value == "" || len(value) > 200 {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '.' && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func validIdempotencyKey(value string) bool {
	if value == "" || len(value) > 200 || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if r < 0x21 || r == 0x7f {
			return false
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
