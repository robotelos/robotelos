// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package asterisk

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The error of a request says what failed on the network, so it may name host and port. It must not repeat the URL (scheme, path,
// query) or the credentials, because a process logs it.
func TestTheErrorOfARequestHoldsNoURLAndNoCredentials(t *testing.T) {
	const user, password = "ari-user-4711", "ari-password-4712"
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done() // the request that never gets an answer
	}))
	defer server.Close()
	endpoint := server.URL + "/ari-prefix"

	dead := httptest.NewServer(http.NotFoundHandler())
	deadEndpoint := dead.URL + "/ari-prefix"
	dead.Close() // nothing listens any more

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	late, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer stop()

	for name, tc := range map[string]struct {
		endpoint string
		ctx      context.Context
		is       error
	}{
		"nothing listens":    {deadEndpoint, t.Context(), nil},
		"a canceled context": {endpoint, canceled, context.Canceled},
		"a deadline":         {endpoint, late, context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := New(tc.endpoint, user, password, "lab")
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.List(tc.ctx, "assistant-")
			if err == nil {
				t.Fatal("no error")
			}
			text := err.Error()
			for _, secret := range []string{"http://", "https://", "/ari-prefix", "channels", user, password, "?"} {
				if strings.Contains(text, secret) {
					t.Errorf("the error holds %q: %s", secret, text)
				}
			}
			if tc.is != nil && !errors.Is(err, tc.is) {
				t.Errorf("errors.Is(%v) is false for: %v", tc.is, err)
			}
			if _, wrapped := errors.AsType[*url.Error](err); wrapped {
				t.Errorf("the error still wraps a *url.Error: %v", err)
			}
		})
	}
}
