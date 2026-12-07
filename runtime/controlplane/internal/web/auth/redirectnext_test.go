// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRedirectToNextGoesOnlyToAPathOnThisSite(t *testing.T) {
	for next, want := range map[string]string{
		"/workspace/acme":        "/workspace/acme",
		"":                       "/",
		"//evil.example/x":       "/",
		"https://evil.example/":  "/",
		"/\tevil.example":        "/",
		"/\\evil.example":        "/",
		"/ok\r\nSet-Cookie: a=b": "/",
	} {
		rec := httptest.NewRecorder()
		redirectToNext(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/auth/callback", http.NoBody), next)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want {
			t.Errorf("next %q: %d to %q, want 303 to %q", next, rec.Code, rec.Header().Get("Location"), want)
		}
	}
}
