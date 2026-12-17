// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/voice/envconfig"
	"github.com/robotelos/robotelos/voice/gateway"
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
	for value, want := range map[string]int{"": 0, "15s": 0, "soon": 2, "0s": 2, "-1s": 2} {
		vars := maps.Clone(all)
		vars["ROBOTELOS_PHONE_AUTHORITY_STOPS_AFTER"] = value
		if _, _, err := configure(t.Context(), getenv(vars), slog.New(slog.DiscardHandler)); (err != nil) != (want != 0) || (err != nil && envconfig.ExitStatus(err) != want) {
			t.Errorf("an authority that stops after %q: %v", value, err)
		}
	}
	all["ROBOTELOS_PHONE_ARI"] = "http://192.0.2.1:8088/ari"
	if _, _, err := configure(t.Context(), getenv(all), slog.New(slog.DiscardHandler)); envconfig.ExitStatus(err) != 2 || strings.Contains(err.Error(), "ari-secret") {
		t.Errorf("plain http to another machine: %v", err)
	}
}

func TestTheCommandServesUntilItIsStopped(t *testing.T) {
	var lc net.ListenConfig
	free, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	vars := settings(t)
	vars["ROBOTELOS_PHONE_LISTEN"] = free.Addr().String()
	getenv := func(name string) string { return vars[name] }
	log := slog.New(slog.DiscardHandler)
	if err := run(t.Context(), getenv, log); envconfig.ExitStatus(err) != 1 {
		t.Errorf("the address is taken: %v", err)
	}
	if err := free.Close(); err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- run(ctx, getenv, log) }()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+vars["ROBOTELOS_PHONE_LISTEN"]+"/healthz", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		if res, err := http.DefaultClient.Do(req); err == nil {
			_ = res.Body.Close()
			break
		}
		if time.Now().After(end) {
			t.Fatal("the command never served")
		}
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("stopped with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command did not stop")
	}
	if err := run(t.Context(), func(string) string { return "" }, log); envconfig.ExitStatus(err) != 2 {
		t.Errorf("without settings: %v", err)
	}
}

func TestAnUnreachableAgentIsReportedWithoutTheToken(t *testing.T) {
	const token = "person-secret"
	_, _, err := openConversation(t.Context(), gateway.StartRequest{RobotelosURL: "ws://127.0.0.1:1/v1/ws", RobotelosToken: token, ConversationID: "c"})
	if err == nil || strings.Contains(err.Error(), token) {
		t.Errorf("%v", err)
	}
}
