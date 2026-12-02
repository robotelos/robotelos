// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package substrate

import (
	"context"
	"crypto/tls"
	"os"
	"testing"
	"time"

	ateapi "go.ate.dev/substrate/api/ateapi/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/robotelos/robotelos/api/robotelos/execution"
)

type bearerToken string

func (t bearerToken) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + string(t)}, nil
}

func (bearerToken) RequireTransportSecurity() bool { return false }

// This live test is opt-in. It requires a Substrate control API, an access
// token authorized for the configured atespace, and a ready WorkerPool.
func TestSubstrateExecutionHostLifecycle(t *testing.T) {
	addr := os.Getenv("ROBOTELOS_SUBSTRATE_ADDR")
	token := os.Getenv("ROBOTELOS_SUBSTRATE_TOKEN")
	if tokenFile := os.Getenv("ROBOTELOS_SUBSTRATE_TOKEN_FILE"); token == "" && tokenFile != "" {
		contents, err := os.ReadFile(tokenFile)
		if err != nil {
			t.Fatalf("read Substrate token file: %v", err)
		}
		token = string(contents)
	}
	atespace := os.Getenv("ROBOTELOS_SUBSTRATE_ATESPACE")
	template := os.Getenv("ROBOTELOS_SUBSTRATE_TEMPLATE")
	if addr == "" || token == "" || atespace == "" || template == "" {
		t.Skip("set ROBOTELOS_SUBSTRATE_ADDR, ROBOTELOS_SUBSTRATE_TOKEN(_FILE), ROBOTELOS_SUBSTRATE_ATESPACE, and ROBOTELOS_SUBSTRATE_TEMPLATE to run the live test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{InsecureSkipVerify: true})), // Local port-forward test only.
		grpc.WithAuthority("api.ate-system.svc"),
		grpc.WithPerRPCCredentials(bearerToken(token)),
	)
	if err != nil {
		t.Fatalf("dial Substrate: %v", err)
	}
	defer func() { _ = conn.Close() }()
	client := ateapi.NewControlClient(conn)
	provider, err := New(client, Config{Atespace: atespace, TemplateAtespace: atespace, TemplateName: template})
	if err != nil {
		t.Fatal(err)
	}

	executionID := execution.ExecutionID("it-" + time.Now().UTC().Format("150405.000000000"))
	actorID, err := provider.Ensure(ctx, executionID)
	if err != nil {
		t.Fatalf("ensure actor: %v", err)
	}
	defer func() {
		_, _ = client.DeleteActor(context.Background(), &ateapi.DeleteActorRequest{Actor: provider.ref(actorID)})
	}()
	if err := provider.Resume(ctx, actorID); err != nil {
		t.Fatalf("resume actor: %v", err)
	}
	status, err := provider.Inspect(ctx, actorID)
	if err != nil {
		t.Fatalf("inspect running actor: %v", err)
	}
	if status.State != execution.StateRunning {
		t.Fatalf("actor state = %q, want %q", status.State, execution.StateRunning)
	}
	if err := provider.Suspend(ctx, actorID); err != nil {
		t.Fatalf("suspend actor: %v", err)
	}
	status, err = provider.Inspect(ctx, actorID)
	if err != nil {
		t.Fatalf("inspect suspended actor: %v", err)
	}
	if status.State != execution.StateWaiting {
		t.Fatalf("actor state = %q, want %q", status.State, execution.StateWaiting)
	}
	if err := provider.Resume(ctx, actorID); err != nil {
		t.Fatalf("resume actor after suspend: %v", err)
	}
	if status, err = provider.Inspect(ctx, actorID); err != nil || status.State != execution.StateRunning {
		t.Fatalf("inspect resumed actor: status=%+v err=%v", status, err)
	}
}
