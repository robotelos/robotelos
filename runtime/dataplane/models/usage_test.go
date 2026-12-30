// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models_test

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/interaction"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
)

type recorder struct {
	mu    sync.Mutex
	calls []models.UsageCall
}

func (r *recorder) RecordUsage(_ context.Context, c models.UsageCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
}

func openWithRecorder(t *testing.T, srv *ollama) (*models.Models, *recorder, *obstest.Observer) {
	t.Helper()
	o := obstest.New(t)
	rec := &recorder{}
	m, err := models.Open(context.Background(), models.Config{
		OllamaURL: srv.srv.URL, Interpreter: models.Spec{Name: "qwen3:8b"}, Telemetry: o.Providers, Usage: rec,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, rec, o
}

func infer(ctx context.Context, m *models.Models) error {
	_, err := m.Interpreter().Infer(ctx, interaction.Request{SystemPrompt: "s", TurnText: "book a table"})
	return err
}

// One call writes one usage record with the origin, a key that counts up, and the tokens the provider stated.
func TestACallRecordsItsUsageUnderTheOriginOfTheTurn(t *testing.T) {
	m, rec, _ := openWithRecorder(t, newOllama(t, interpretation))
	ctx := usage.WithOrigin(context.Background(), &usage.Origin{AccountID: "acct_1", TurnID: "turn_1", Attempt: 1, AgentID: "agent_1", TrafficClass: usage.ClassLive})
	for range 2 {
		if err := infer(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if len(rec.calls) != 2 {
		t.Fatalf("%d records for two calls", len(rec.calls))
	}
	first := rec.calls[0]
	if first.SourceKey != "turn_1/1/1" || rec.calls[1].SourceKey != "turn_1/1/2" {
		t.Errorf("keys %q and %q", first.SourceKey, rec.calls[1].SourceKey)
	}
	if first.Status != "ok" || first.Input != fakePromptTokens || first.Output != fakeAnswerTokens || first.Provider != "ollama" || first.Model != "qwen3:8b" {
		t.Errorf("record %+v", first)
	}
	if first.Origin.AccountID != "acct_1" || first.Origin.TrafficClass != usage.ClassLive || first.OccurredAt.IsZero() {
		t.Errorf("origin %+v at %v", first.Origin, first.OccurredAt)
	}
}

// A failed call is a record with zero tokens, so the failure is visible and costs nothing.
func TestAFailedCallRecordsFailedWithZeroTokens(t *testing.T) {
	srv := newOllama(t, interpretation)
	srv.status = http.StatusInternalServerError
	m, rec, _ := openWithRecorder(t, srv)
	ctx := usage.WithOrigin(context.Background(), &usage.Origin{AccountID: "acct_1", TurnID: "turn_1", Attempt: 1})
	if err := infer(ctx, m); err == nil {
		t.Fatal("the server failed")
	}
	if len(rec.calls) != 1 || rec.calls[0].Status != "failed" || rec.calls[0].Input != 0 || rec.calls[0].Output != 0 {
		t.Fatalf("records %+v", rec.calls)
	}
}

// A call with no origin cannot be attributed: nothing is written and the count says so.
func TestACallWithNoOriginIsCountedAndNotRecorded(t *testing.T) {
	m, rec, o := openWithRecorder(t, newOllama(t, interpretation))
	if err := infer(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 0 {
		t.Fatalf("recorded %+v without an origin", rec.calls)
	}
	if n := o.Count("robotelos.usage.unattributed"); n != 1 {
		t.Fatalf("unattributed = %d, want 1", n)
	}
}
