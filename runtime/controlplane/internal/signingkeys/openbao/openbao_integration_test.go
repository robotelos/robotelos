//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package openbao_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/robotelos/robotelos/runtime/controlplane/internal/signingkeys/openbao"
)

// A real OpenBao in a container, the way a developer or a CI job runs the open-source key backend: no cloud account, no
// secret outside the test. It proves the provider against the real Transit API, not only against the fake.
func startBao(t *testing.T) (addr, token string) {
	t.Helper()
	ctx := context.Background()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "openbao/openbao:2",
			ExposedPorts: []string{"8200/tcp"},
			Env:          map[string]string{"BAO_DEV_ROOT_TOKEN_ID": "root-for-tests", "BAO_DEV_LISTEN_ADDRESS": "0.0.0.0:8200"},
			WaitingFor:   wait.ForHTTP("/v1/sys/health").WithPort("8200/tcp").WithStartupTimeout(90 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("start OpenBao: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	host, err := c.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := c.MappedPort(ctx, "8200/tcp")
	if err != nil {
		t.Fatal(err)
	}
	return "http://" + host + ":" + port.Port(), "root-for-tests"
}

func baoDo(t *testing.T, addr, token, method, path string, body any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, addr+path, bytes.NewReader(raw))
	req.Header.Set("X-Vault-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("%s %s = HTTP %d", method, path, resp.StatusCode)
	}
}

func TestARealOpenBaoSignsTheTokensTheGatewayVerifiesAndRotationKeepsOldTokensValid(t *testing.T) {
	addr, token := startBao(t)
	baoDo(t, addr, token, http.MethodPost, "/v1/sys/mounts/transit", map[string]any{"type": "transit"})
	baoDo(t, addr, token, http.MethodPost, "/v1/transit/keys/robotelos-tokens", map[string]any{"type": "ecdsa-p256"})

	path := tokenFile(t, token)
	s, err := openbao.Open(t.Context(), openbao.Config{Addr: addr, TokenFile: path, Key: "robotelos-tokens"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.Sign(newClaims())
	if err != nil {
		t.Fatal(err)
	}
	a := gatewayAuth(t, s)
	if p, err := a.Authenticate(t.Context(), first); err != nil || p.ID != "par_user-1" || p.Account != "acct-1" {
		t.Fatalf("the gateway = %+v, %v; want the token OpenBao signed accepted from the published keys alone", p, err)
	}
	oldKID := s.KeyID()

	baoDo(t, addr, token, http.MethodPost, "/v1/transit/keys/robotelos-tokens/rotate", map[string]any{})
	if err := s.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.KeyID() == oldKID {
		t.Fatal("the rotated version does not sign after Refresh")
	}
	second, err := s.Sign(newClaims())
	if err != nil {
		t.Fatal(err)
	}
	a = gatewayAuth(t, s)
	for name, tok := range map[string]string{"the token signed before the rotation": first, "the token of the new version": second} {
		if _, err := a.Authenticate(t.Context(), tok); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	// A wrong token is refused by OpenBao itself, and nothing is signed.
	bad, err := openbao.Open(t.Context(), openbao.Config{Addr: addr, TokenFile: tokenFile(t, "not-the-token"), Key: "robotelos-tokens"})
	if err == nil {
		t.Fatalf("Open with a wrong token succeeded: %v", bad)
	}
	// A key of another type is refused at Open, so a deployment that picked the wrong key does not start.
	baoDo(t, addr, token, http.MethodPost, "/v1/transit/keys/wrong-type", map[string]any{"type": "ed25519"})
	if _, err := openbao.Open(t.Context(), openbao.Config{Addr: addr, TokenFile: path, Key: "wrong-type"}); err == nil {
		t.Fatal("an ed25519 key was accepted for ES256 tokens")
	}
	_ = os.Remove(path)
}
