// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// In Genkit's developer mode Init starts a server, and genkit panics when it cannot. The port here is taken, so it fails before
// anything is written.
func TestOpenReturnsAnErrorWhenGenkitCannotStart(t *testing.T) {
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	t.Setenv("GENKIT_ENV", "dev")
	t.Setenv("GENKIT_REFLECTION_ENABLED", "")
	t.Setenv("GENKIT_REFLECTION_V2_SERVER", "")
	t.Setenv("GENKIT_REFLECTION_HOST", "127.0.0.1")
	t.Setenv("GENKIT_REFLECTION_PORT", strconv.Itoa(l.Addr().(*net.TCPAddr).Port))
	cfg := models.Config{Provider: models.ProviderOllama, OllamaURL: "http://127.0.0.1:1", Planner: models.Spec{Name: "m"}}

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, c := range []struct {
		name string
		ctx  context.Context
	}{{"live", t.Context()}, {"cancelled", cancelled}} {
		m, err := models.Open(c.ctx, cfg)
		if err == nil || m != nil || strings.Contains(err.Error(), "GENKIT_") {
			t.Fatalf("%s: %v %v", c.name, m, err)
		}
		if c.name == "cancelled" && !errors.Is(err, context.Canceled) {
			t.Errorf("a done context is in the error: %v", err)
		}
	}
}
