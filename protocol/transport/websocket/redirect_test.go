// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package websocket

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDialDoesNotFollowARedirect(t *testing.T) {
	var followed atomic.Bool
	var leaked atomic.Value
	to := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		followed.Store(true)
		leaked.Store(r.Header.Get("Authorization"))
	}))
	defer to.Close()
	from := httptest.NewServer(http.RedirectHandler(to.URL, http.StatusTemporaryRedirect))
	defer from.Close()
	if c, err := Dial(t.Context(), "ws"+strings.TrimPrefix(from.URL, "http"), "token-123456"); err == nil {
		_ = c.Close()
		t.Error("a redirected socket was accepted")
	}
	if followed.Load() {
		t.Errorf("the redirect was followed, with Authorization %q", leaked.Load())
	}
}
