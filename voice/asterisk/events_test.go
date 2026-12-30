// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const eventsPassword = "ari-password-4712"

// eventsServer sends the messages on the channel to the one who listens, and ends the connection when the channel closes.
func eventsServer(t *testing.T, messages <-chan string) *Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "lab" || password != eventsPassword {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/ari/events" || r.URL.RawQuery != "app=lab-app" {
			t.Errorf("request %s %s", r.Method, r.URL)
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = ws.CloseNow() }()
		ctx := ws.CloseRead(r.Context())
		for {
			select {
			case m, ok := <-messages:
				if !ok {
					return
				}
				_ = ws.Write(ctx, websocket.MessageText, []byte(m))
			case <-ctx.Done():
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	c, err := New(server.URL+"/ari", "lab", eventsPassword, "lab-app")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func listen(t *testing.T, c *Client) *Events {
	t.Helper()
	events, err := c.Events(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = events.Close() })
	return events
}

func soon(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestEventsDecodeAndSkipWhatIsNotJSON(t *testing.T) {
	messages := make(chan string, 2)
	events := listen(t, eventsServer(t, messages))
	messages <- `not json`
	messages <- `{"type":"StasisStart","channel":{"id":"person.1","name":"PJSIP/core-00000001"}}`
	got, err := events.Next(soon(t))
	want := Event{Type: "StasisStart", Channel: Channel{ID: "person.1", Name: "PJSIP/core-00000001"}}
	if err != nil || got != want {
		t.Fatalf("next = %+v, %v, want %+v", got, err, want)
	}
}

func TestEventsEndWhenTheServerCloses(t *testing.T) {
	messages := make(chan string)
	events := listen(t, eventsServer(t, messages))
	close(messages)
	ctx := soon(t)
	if _, err := events.Next(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("next after the server closed: %v", err)
	}
}

func TestCloseEndsABlockedNextAndASecondCloseIsHarmless(t *testing.T) {
	events := listen(t, eventsServer(t, make(chan string)))
	ctx := soon(t)
	ended := make(chan error, 1)
	go func() {
		_, err := events.Next(ctx)
		ended <- err
	}()
	time.Sleep(20 * time.Millisecond) // let Next block; Close must end it in either order
	if err := events.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
	select {
	case err := <-ended:
		if err == nil || ctx.Err() != nil {
			t.Errorf("next after close: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("Close did not end Next")
	}
	if err := events.Close(); err != nil {
		t.Errorf("second close: %v", err)
	}
}

func TestNextFailsOnceItsContextEndsAndStaysFailed(t *testing.T) {
	messages := make(chan string, 1)
	events := listen(t, eventsServer(t, messages))
	short, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	if _, err := events.Next(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("next: %v", err)
	}
	messages <- `{"type":"StasisStart"}`
	if _, err := events.Next(soon(t)); err == nil {
		t.Fatal("a later Next worked on a closed socket")
	}
	if err := events.Close(); err != nil {
		t.Errorf("close after the context ended: %v", err)
	}
}

func TestARefusedEventsRequestSaysNeitherURLNorPassword(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	for name, endpoint := range map[string]string{"refused": server.URL, "nothing listens": deadURL} {
		c, err := New(endpoint+"/ari-prefix", "ari-user-4711", eventsPassword, "lab-app")
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Events(t.Context())
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		for _, secret := range []string{"http://", "ws://", "/ari-prefix", "ari-user-4711", eventsPassword, "app="} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error holds %q: %v", name, secret, err)
			}
		}
	}
}

func TestBridgeCreateAndDestroy(t *testing.T) {
	var status int
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		w.WriteHeader(status)
	}))
	defer server.Close()
	c, err := New(server.URL+"/ari", "lab", eventsPassword, "lab-app")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	status = http.StatusOK
	if err := c.CreateBridge(ctx, "phone-lab-1"); err != nil {
		t.Errorf("create: %v", err)
	}
	status = http.StatusNoContent
	if err := c.DestroyBridge(ctx, "phone-lab-1"); err != nil {
		t.Errorf("destroy: %v", err)
	}
	status = http.StatusNotFound
	if err := c.DestroyBridge(ctx, "phone-lab-1"); err != nil {
		t.Errorf("destroy of a bridge that is gone: %v", err)
	}
	for name, call := range map[string]func() error{
		"create":  func() error { return c.CreateBridge(ctx, "phone-lab-1") },
		"destroy": func() error { return c.DestroyBridge(ctx, "phone-lab-1") },
	} {
		status = http.StatusServiceUnavailable
		var refused *StatusError
		if err := call(); !errors.As(err, &refused) || refused.Code != http.StatusServiceUnavailable {
			t.Errorf("%s refused: %v", name, err)
		}
	}
	want := []string{
		"POST /ari/bridges?bridgeId=phone-lab-1&type=mixing%2Cproxy_media",
		"DELETE /ari/bridges/phone-lab-1?",
		"DELETE /ari/bridges/phone-lab-1?",
	}
	if len(asked) != 5 || strings.Join(asked[:3], "\n") != strings.Join(want, "\n") {
		t.Errorf("asked %q", asked)
	}
	before := len(asked)
	for _, id := range []string{"", "../channels", "a/b"} {
		if c.CreateBridge(ctx, id) == nil || c.DestroyBridge(ctx, id) == nil {
			t.Errorf("id %q was accepted", id)
		}
	}
	if len(asked) != before {
		t.Errorf("an invalid id reached the server: %q", asked[before:])
	}
}
