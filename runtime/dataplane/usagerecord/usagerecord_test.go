// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagerecord

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/robotelos/robotelos/protocol/usage"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/obstest"
	"github.com/robotelos/robotelos/usagestore"
)

type fakeStore struct {
	failFirst int
	calls     int
	rows      []usagestore.Row
}

func (f *fakeStore) Insert(_ context.Context, r usagestore.Row) (bool, error) {
	f.calls++
	if f.calls <= f.failFirst {
		return false, errors.New("database unavailable")
	}
	f.rows = append(f.rows, r)
	return true, nil
}

func call() models.UsageCall {
	return models.UsageCall{
		Origin:    &usage.Origin{AccountID: "acct_1", ConversationID: "conv_1", TurnID: "turn_1", Attempt: 1, AgentID: "agent_1", MemberID: "user_1", TrafficClass: usage.ClassLive},
		SourceKey: "turn_1/1/1", OccurredAt: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), Provider: "ollama", Model: "m",
		Input: 11, Output: 7, Cached: 2, Reasoning: 1, Status: "ok",
	}
}

func recorder(s store, o *obstest.Observer) *Recorder {
	return newRecorder(s, o.Providers, slog.New(slog.NewTextHandler(io.Discard, nil)), 3, time.Millisecond)
}

func TestACallBecomesOneRowWithItsOriginAndCounts(t *testing.T) {
	s := &fakeStore{}
	recorder(s, obstest.New(t)).RecordUsage(context.Background(), call())
	if len(s.rows) != 1 {
		t.Fatalf("%d rows", len(s.rows))
	}
	r := s.rows[0]
	if r.SourceKey != "turn_1/1/1" || r.AccountID != "acct_1" || r.MemberID != "user_1" || r.TrafficClass != "live" || r.InputTokens != 11 || r.OutputTokens != 7 || r.CachedInputTokens != 2 || r.ReasoningTokens != 1 || r.Status != "ok" {
		t.Fatalf("row %+v", r)
	}
}

// The process runs in one environment, so the recorder stamps it on every row; a local run states none (no tenant meter).
func TestARowCarriesTheEnvironmentOfTheProcess(t *testing.T) {
	for env, want := range map[string]string{"dev": "dev", "stg": "stg", "prod": "prod", "local": "", "": ""} {
		s := &fakeStore{}
		r := recorder(s, obstest.New(t))
		r.environment = environmentOf(env)
		r.RecordUsage(context.Background(), call())
		if len(s.rows) != 1 || s.rows[0].Environment != want {
			t.Errorf("process in %q: rows %+v, want environment %q", env, s.rows, want)
		}
	}
}

func TestAWriteThatFailsTwiceIsRetriedAndStoredOnce(t *testing.T) {
	s := &fakeStore{failFirst: 2}
	o := obstest.New(t)
	recorder(s, o).RecordUsage(context.Background(), call())
	if len(s.rows) != 1 || s.calls != 3 {
		t.Fatalf("rows %d after %d tries; want one row on the third", len(s.rows), s.calls)
	}
	if n := o.Count("robotelos.usage.write_failures"); n != 0 {
		t.Fatalf("a write that succeeded counted %d failures", n)
	}
}

func TestAWriteThatNeverSucceedsIsCountedAndDoesNotPanicOrBlock(t *testing.T) {
	s := &fakeStore{failFirst: 100}
	o := obstest.New(t)
	recorder(s, o).RecordUsage(context.Background(), call())
	if s.calls != 3 {
		t.Fatalf("%d tries, want 3", s.calls)
	}
	if n := o.Count("robotelos.usage.write_failures"); n != 1 {
		t.Fatalf("write failures = %d, want 1", n)
	}
}

func TestACanceledTurnStillWritesTheCallItMade(t *testing.T) {
	s := &fakeStore{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	recorder(s, obstest.New(t)).RecordUsage(ctx, call())
	if len(s.rows) != 1 {
		t.Fatal("the usage of a call that finished was dropped because the turn was canceled")
	}
}
