// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package providerstub

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robotelos/robotelos/faultkit/proxy"
)

func TestSameKeyWithDifferentArgumentsReturnsConflict(t *testing.T) {
	server := NewServer()
	var calls atomic.Int32
	if err := server.Register("restaurant.reserve", ApplyFunc(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		calls.Add(1)
		return json.RawMessage(`{"reservation_id":"res-1"}`), nil
	})); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	first := postOperation(t, httpServer.URL, "stable-key", `{"party_size":2}`)
	if first.code != http.StatusCreated {
		t.Fatalf("first write status = %d, want %d: %s", first.code, http.StatusCreated, first.body)
	}
	changed := postOperation(t, httpServer.URL, "stable-key", `{"party_size":4}`)
	if changed.code != http.StatusConflict {
		t.Fatalf("changed write status = %d, want %d: %s", changed.code, http.StatusConflict, changed.body)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider handler calls = %d, want 1", got)
	}
}

func TestConcurrentDuplicateWritesApplyOnceAndReturnSameReceipt(t *testing.T) {
	server := NewServer()
	var calls atomic.Int32
	if err := server.Register("restaurant.reserve", ApplyFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		calls.Add(1)
		time.Sleep(10 * time.Millisecond)
		return json.RawMessage(`{"reservation_id":"res-1"}`), nil
	})); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	results := make(chan httpResult, 2)
	for range 2 {
		go func() {
			results <- postOperation(t, httpServer.URL, "stable-key", `{"party_size":2}`)
		}()
	}
	one, two := <-results, <-results
	// Which caller answers first is up to the scheduler: one of them created the effect (201), the other got its receipt back (200).
	if (one.code != http.StatusCreated || two.code != http.StatusOK) && (one.code != http.StatusOK || two.code != http.StatusCreated) {
		t.Fatalf("duplicate statuses = (%d, %d), want one 201 and one 200 in either order", one.code, two.code)
	}
	if !bytes.Equal(one.body, two.body) {
		t.Fatalf("duplicate receipts differ:\n%s\n%s", one.body, two.body)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("provider handler calls = %d, want 1", got)
	}
}

func TestUnknownLookupDoesNotCreateEffect(t *testing.T) {
	server := NewServer()
	if err := server.Register("restaurant.reserve", ApplyFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"reservation_id":"res-1"}`), nil
	})); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/operations/restaurant.reserve/missing", http.NoBody)
	server.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("lookup status = %d, want %d", recorder.Code, http.StatusNotFound)
	}
	effects := httptest.NewRecorder()
	server.ServeHTTP(effects, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/v1/effects", http.NoBody))
	if effects.Code != http.StatusOK || effects.Body.String() != "[]\n" {
		t.Fatalf("effect read-back = (%d, %q), want empty list", effects.Code, effects.Body.String())
	}
}

func TestRestaurantRefusalAndLostReplyReadBack(t *testing.T) {
	t.Run("refusal applies no effect", func(t *testing.T) {
		server := NewServer()
		if err := RegisterRestaurant(server, RestaurantRefuse); err != nil {
			t.Fatal(err)
		}
		httpServer := httptest.NewServer(server)
		defer httpServer.Close()
		response := postOperation(t, httpServer.URL, "refused-key", `{"party_size":2}`)
		if response.code != http.StatusUnprocessableEntity {
			t.Fatalf("refusal status = %d, want %d", response.code, http.StatusUnprocessableEntity)
		}
		effects := readEffects(t, httpServer.URL)
		if len(effects) != 0 {
			t.Fatalf("refusal effects = %v, want none", effects)
		}
	})

	t.Run("committed effect survives lost response", func(t *testing.T) {
		server := NewServer()
		if err := RegisterRestaurant(server, RestaurantConfirm); err != nil {
			t.Fatal(err)
		}
		httpServer := httptest.NewServer(server)
		defer httpServer.Close()
		providerURL, err := url.Parse(httpServer.URL)
		if err != nil {
			t.Fatal(err)
		}
		faultProxy := proxy.New(t, providerURL.Host)
		faultProxy.DropReplies(true)
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+faultProxy.Addr()+"/v1/operations/"+RestaurantReserve, strings.NewReader(`{"party_size":2}`))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Idempotency-Key", "lost-reply-key")
		response, err := http.DefaultClient.Do(request)
		if response != nil {
			_ = response.Body.Close()
		}
		if err == nil {
			t.Fatal("request through reply-dropping proxy unexpectedly succeeded")
		}
		effects := readEffects(t, httpServer.URL)
		if len(effects) != 1 || effects[0].IdempotencyKey != "lost-reply-key" {
			t.Fatalf("independent provider read-back = %v, want the committed booking", effects)
		}
		retry := postOperation(t, httpServer.URL, "lost-reply-key", `{"party_size":2}`)
		if retry.code != http.StatusOK {
			t.Fatalf("same-key retry status = %d, want %d", retry.code, http.StatusOK)
		}
		if got := len(readEffects(t, httpServer.URL)); got != 1 {
			t.Fatalf("effects after same-key retry = %d, want 1", got)
		}
	})
}

func readEffects(t *testing.T, baseURL string) []Effect {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, baseURL+"/v1/effects", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var effects []Effect
	if err := json.NewDecoder(response.Body).Decode(&effects); err != nil {
		t.Fatal(err)
	}
	return effects
}

type httpResult struct {
	code int
	body []byte
}

func postOperation(t *testing.T, baseURL, key, input string) httpResult {
	t.Helper()
	request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, baseURL+"/v1/operations/"+RestaurantReserve, strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Idempotency-Key", key)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request.WithContext(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return httpResult{code: response.StatusCode, body: body}
}

// An effect says which conversation and which trace caused it, so that a reader that runs next to others can tell its own effects from theirs.
// The first write keeps its record: a retry with other headers does not change who caused the effect.
func TestAnEffectRecordsTheConversationAndTheTraceThatCausedIt(t *testing.T) {
	server := NewServer()
	if err := server.Register("restaurant.reserve", ApplyFunc(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"reservation_id":"res-1"}`), nil
	})); err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	post := func(conversation, trace string) {
		t.Helper()
		request, err := http.NewRequestWithContext(context.Background(), http.MethodPost, httpServer.URL+"/v1/operations/restaurant.reserve", strings.NewReader(`{"party_size":2}`))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Idempotency-Key", "key-1")
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set(ConversationHeader, conversation)
		request.Header.Set("Traceparent", trace)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
	}
	post("conv_a", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	post("conv_b", "00-11111111111111111111111111111111-2222222222222222-01") // a retry of the same key

	effects := server.Effects()
	if len(effects) != 1 {
		t.Fatalf("%d effects, want 1", len(effects))
	}
	if effects[0].ConversationID != "conv_a" || !strings.Contains(effects[0].Traceparent, "0af7651916cd43dd8448eb211c80319c") {
		t.Errorf("the effect does not say who caused it, or the retry changed it: %+v", effects[0])
	}
}
