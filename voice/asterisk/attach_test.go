// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// attaching is a client of an Asterisk that answers the n-th attach with the status of answer(n), and the count of the attaches.
func attaching(t *testing.T, answer func(n int32) int) (*Client, *atomic.Int32) {
	t.Helper()
	var asked atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(answer(asked.Add(1)))
	}))
	t.Cleanup(server.Close)
	c, err := New(server.URL+"/ari", "lab", "test-only", "lab")
	if err != nil {
		t.Fatal(err)
	}
	return c, &asked
}

// TestAttachWaitsUntilTheChannelIsReady: Asterisk answers a create before the channel is in the application, and refuses it with 422
// until then.
func TestAttachWaitsUntilTheChannelIsReady(t *testing.T) {
	c, asked := attaching(t, func(n int32) int {
		if n < 3 {
			return http.StatusUnprocessableEntity
		}
		return http.StatusNoContent
	})
	if err := c.Attach(t.Context(), "humans", "assistant-1"); err != nil || asked.Load() != 3 {
		t.Fatalf("attach after %d requests: %v", asked.Load(), err)
	}
}

// TestAttachRepeatsNothingElse: after any other answer the channel can be in the bridge.
func TestAttachRepeatsNothingElse(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusInternalServerError} {
		c, asked := attaching(t, func(int32) int { return code })
		var status *StatusError
		if err := c.Attach(t.Context(), "humans", "assistant-1"); !errors.As(err, &status) || status.Code != code || asked.Load() != 1 {
			t.Errorf("%d: %d requests, %v", code, asked.Load(), err)
		}
	}
}

func TestAttachGivesUp(t *testing.T) {
	c, asked := attaching(t, func(int32) int { return http.StatusUnprocessableEntity })
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := c.Attach(ctx, "humans", "assistant-1"); err == nil {
		t.Error("an attach that never succeeded has no error")
	}
	if ended := asked.Load(); ended < 2 {
		t.Errorf("%d requests within the time of the caller", ended)
	}
	start := time.Now()
	var status *StatusError
	if err := c.Attach(t.Context(), "humans", "assistant-1"); !errors.As(err, &status) || status.Code != http.StatusUnprocessableEntity {
		t.Errorf("without a limit of the caller: %v", err)
	}
	if took := time.Since(start); took < attachReady || took > attachReady+2*time.Second {
		t.Errorf("gave up after %v, want %v", took, attachReady)
	}
}
