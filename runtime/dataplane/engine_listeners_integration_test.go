//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package dataplane

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// The engine role serves its probes and its profiles while it runs, and neither after it stopped.
func TestTheEngineRoleServesProbesAndProfilesWhileItRuns(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	m := engineEnv()
	m["ROBOTELOS_ENGINE_DATABASE_URL"], m["ROBOTELOS_ENGINE_APP_DATABASE_URL"] = sd.Engine, sd.App
	health, profiles := freeAddr(t), freeAddr(t)
	m["ROBOTELOS_ENGINE_HTTP_ADDR"], m["ROBOTELOS_ENGINE_DIAG_ADDR"] = health, profiles
	stop := start(t, m)
	defer func() { _ = stop() }()

	waitFor(t, "http://"+health+"/healthz")
	if code := get(t, "http://"+health+"/readyz"); code != http.StatusOK {
		t.Errorf("readyz = %d, want 200", code)
	}
	if code := get(t, "http://"+profiles+"/debug/pprof/goroutine?debug=1"); code != http.StatusOK {
		t.Errorf("pprof = %d, want 200", code)
	}
	if err := stop(); err != nil {
		t.Fatalf("a clean stop returned %v", err)
	}
	if h, p := get(t, "http://"+health+"/healthz"), get(t, "http://"+profiles+"/debug/pprof/"); h != 0 || p != 0 {
		t.Errorf("after the role ended: health %d, profiles %d; want both closed", h, p)
	}
}

func TestTheEngineRoleDoesNotStartWhenItsHealthAddressIsInUse(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	m := engineEnv()
	m["ROBOTELOS_ENGINE_DATABASE_URL"], m["ROBOTELOS_ENGINE_APP_DATABASE_URL"] = sd.Engine, sd.App
	m["ROBOTELOS_ENGINE_HTTP_ADDR"] = takenAddr(t)
	cfg, err := LoadEngineConfig(env(m))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := runEngine(ctx, cfg, quiet()); err == nil || !strings.Contains(err.Error(), "health") {
		t.Fatalf("got %v, want the health listener to fail on the taken port", err)
	}
}
