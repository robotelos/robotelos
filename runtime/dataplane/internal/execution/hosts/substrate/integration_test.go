// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package substrate_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	"github.com/robotelos/robotelos/runtime/dataplane/internal/execution/hosts/substrate"
	"github.com/robotelos/robotelos/runtime/internal/platform/config"
)

// TestSubstrateLifecycle runs against a real Agent Substrate installation. It is
// skipped unless ROBOTELOS_SUBSTRATE_ADDRESS is set, so `go test ./...` stays
// runnable without a cluster. See features/local-development.md for setup.
//
// Required environment: ROBOTELOS_SUBSTRATE_ADDRESS, ROBOTELOS_SUBSTRATE_CA_FILE,
// ROBOTELOS_SUBSTRATE_ATESPACE, ROBOTELOS_SUBSTRATE_TEMPLATE_ATESPACE,
// ROBOTELOS_SUBSTRATE_TEMPLATE_NAME, and either
// ROBOTELOS_SUBSTRATE_CLIENT_CREDENTIALS_FILE or ROBOTELOS_SUBSTRATE_TOKEN_FILE.
func TestSubstrateLifecycle(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Substrate.Enabled() {
		t.Skip("ROBOTELOS_SUBSTRATE_ADDRESS is not set; skipping real Substrate test")
	}
	s := cfg.Substrate

	client, err := substrate.Dial(substrate.DialConfig{
		Address:               s.Address,
		ServerName:            s.ServerName,
		CAFile:                s.CAFile,
		ClientCredentialsFile: s.ClientCredentialsFile,
		TokenFile:             s.TokenFile,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	host, err := substrate.New(client.Control, substrate.Config{
		Atespace:         s.Atespace,
		TemplateAtespace: s.TemplateAtespace,
		TemplateName:     s.TemplateName,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// A fresh ID per run keeps reruns from reusing an actor left behind.
	suffix := make([]byte, 4)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	executionID := execution.ExecutionID("it-" + hex.EncodeToString(suffix))

	id, err := host.Ensure(ctx, executionID)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	t.Cleanup(func() {
		_, err := client.Control.DeleteActor(context.Background(), &ateapi.DeleteActorRequest{
			Actor: &ateapi.ObjectRef{Atespace: s.Atespace, Name: string(id)},
		})
		if err != nil {
			t.Logf("cleanup: delete actor %q: %v", id, err)
		}
	})

	if err := host.Resume(ctx, id); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	status, err := host.Inspect(ctx, id)
	if err != nil {
		t.Fatalf("Inspect after resume: %v", err)
	}
	if status.State != execution.StateRunning {
		t.Fatalf("state after resume = %q, want %q", status.State, execution.StateRunning)
	}
	if err := host.Suspend(ctx, id); err != nil {
		t.Fatalf("Suspend: %v", err)
	}
}
