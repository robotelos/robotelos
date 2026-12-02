// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package httpsse

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// redirectTarget records whether a redirected request arrived, and with what credential.
func redirectTarget(t *testing.T) (url string, followed *atomic.Bool, leaked *atomic.Value) {
	t.Helper()
	followed, leaked = new(atomic.Bool), new(atomic.Value)
	to := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		followed.Store(true)
		leaked.Store(r.Header.Get("Authorization"))
	}))
	t.Cleanup(to.Close)
	return to.URL, followed, leaked
}

func TestDialDoesNotFollowARedirectOfTheStream(t *testing.T) {
	to, followed, leaked := redirectTarget(t)
	from := httptest.NewServer(http.RedirectHandler(to, http.StatusTemporaryRedirect))
	defer from.Close()
	if c, err := Dial(t.Context(), from.URL, "token-123456", nil); err == nil {
		_ = c.Close()
		t.Error("a redirected stream was accepted")
	}
	if followed.Load() {
		t.Errorf("the redirect was followed, with Authorization %q", leaked.Load())
	}
}

func TestSendDoesNotFollowARedirect(t *testing.T) {
	to, followed, leaked := redirectTarget(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: connection\ndata: {\"connection_id\":\"c1\"}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	mux.Handle("POST /v1/rpc", http.RedirectHandler(to, http.StatusTemporaryRedirect))
	from := httptest.NewServer(mux)
	defer from.Close()
	c, err := Dial(t.Context(), from.URL, "token-123456", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := c.Send(t.Context(), []byte(`{}`)); err == nil {
		t.Error("a redirected post was accepted")
	}
	if followed.Load() {
		t.Errorf("the redirect was followed, with Authorization %q", leaked.Load())
	}
}
