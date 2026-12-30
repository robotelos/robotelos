// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package websocket

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport"
)

const secretToken = "secret-token-123456"

// refusingServer answers every request with status, and repeats the login in a header and in the body: the worst a server can do.
func refusingServer(t *testing.T, status int) (url string) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Login", r.Header.Get("Authorization"))
		http.Error(w, "no entry for "+r.Header.Get("Authorization"), status)
	}))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http")
}

func TestDialReportsARefusedLogin(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			url := refusingServer(t, status)
			c, err := Dial(t.Context(), url+"/v1/ws?ticket="+secretToken, secretToken)
			if err == nil {
				_ = c.Close()
				t.Fatal("a refused login was accepted")
			}
			refused, ok := errors.AsType[*transport.RefusedError](err)
			if !ok {
				t.Fatalf("the error is not a refusal: %v", err)
			}
			if refused.Status != status {
				t.Errorf("status = %d, want %d", refused.Status, status)
			}
			for _, secret := range []string{secretToken, "Bearer", "no entry", strings.TrimPrefix(url, "ws://")} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("the error text contains %q: %s", secret, err)
				}
			}
			if !strings.Contains(err.Error(), "(status "+strconv.Itoa(status)+")") {
				t.Errorf("the error text does not name the status: %s", err)
			}
		})
	}
}

// The handler of this package refuses with a status that Dial recognises.
func TestDialRecognisesTheRefusalOfTheHandler(t *testing.T) {
	srv, err := server.New(server.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ts := httptest.NewServer(Handler(srv, func(*http.Request) (server.Principal, bool) { return server.Principal{}, false }))
	t.Cleanup(ts.Close)
	c, err := Dial(t.Context(), "ws"+strings.TrimPrefix(ts.URL, "http"), secretToken)
	if err == nil {
		_ = c.Close()
		t.Fatal("a refused login was accepted")
	}
	if refused, ok := errors.AsType[*transport.RefusedError](err); !ok || refused.Status != http.StatusUnauthorized {
		t.Fatalf("want a refusal with status 401, got: %v", err)
	}
}

// Only 401 and 403 say something about the login. Everything else may pass, so it must not look like a refusal.
func TestDialDoesNotCallAnotherFailureARefusal(t *testing.T) {
	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	down := "ws://" + lis.Addr().String()
	_ = lis.Close()
	for name, url := range map[string]string{
		"503":  refusingServer(t, http.StatusServiceUnavailable),
		"404":  refusingServer(t, http.StatusNotFound),
		"429":  refusingServer(t, http.StatusTooManyRequests),
		"down": down,
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Dial(t.Context(), url, secretToken)
			if err == nil {
				_ = c.Close()
				t.Fatal("the dial succeeded")
			}
			if _, ok := errors.AsType[*transport.RefusedError](err); ok {
				t.Errorf("reported as a refused login: %v", err)
			}
			if strings.Contains(err.Error(), secretToken) {
				t.Errorf("the error text contains the token: %s", err)
			}
		})
	}
}
