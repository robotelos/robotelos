// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/voice/envconfig"
)

func settings(t *testing.T) map[string]string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "phones.json")
	phones := `{"proxy":"127.0.0.1:5060","room":"sip:3@ims","user":{"identity":"sip:1@ims","address":"127.0.0.1:5092","route":""},"other":{"identity":"sip:2@ims","address":"127.0.0.1:5093","route":""}}`
	if err := os.WriteFile(file, []byte(phones), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"ROBOTELOS_PHONE_FILE": file, "ROBOTELOS_PHONE_ARI": "http://127.0.0.1:8088/ari", "ROBOTELOS_PHONE_ARI_USER": "lab", "ROBOTELOS_PHONE_ARI_PASSWORD": "ari-secret",
		"ROBOTELOS_PHONE_SPEACHES_URL": "http://127.0.0.1:8000/v1", "ROBOTELOS_PHONE_RECORDINGS": t.TempDir(),
		"ROBOTELOS_PHONE_ALLOWED_URL": "ws://127.0.0.1:8787", "ROBOTELOS_PHONE_TOKEN": "caller-secret",
	}
}

func TestTheCommandIsConfiguredByItsEnvironment(t *testing.T) {
	all := settings(t)
	getenv := func(vars map[string]string) func(string) string {
		return func(name string) string { return vars[name] }
	}
	srv, _, err := configure(t.Context(), getenv(all), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if srv.Addr != "127.0.0.1:8095" {
		t.Errorf("listens on %s", srv.Addr)
	}
	for path, want := range map[string]int{"/healthz": http.StatusOK, "/v1/calls/x/timeline": http.StatusUnauthorized} {
		w := httptest.NewRecorder()
		srv.Handler.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody))
		if w.Code != want {
			t.Errorf("%s: %d, want %d", path, w.Code, want)
		}
	}
	for name := range all {
		vars := maps.Clone(all)
		delete(vars, name)
		_, _, err := configure(t.Context(), getenv(vars), slog.New(slog.DiscardHandler))
		if envconfig.ExitStatus(err) != 2 || !strings.Contains(err.Error(), name) {
			t.Errorf("without %s: %v", name, err)
		}
	}
	all["ROBOTELOS_PHONE_ARI"] = "http://192.0.2.1:8088/ari"
	if _, _, err := configure(t.Context(), getenv(all), slog.New(slog.DiscardHandler)); envconfig.ExitStatus(err) != 2 || strings.Contains(err.Error(), "ari-secret") {
		t.Errorf("plain http to another machine: %v", err)
	}
}
