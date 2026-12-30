// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package callusage

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/usagestore"
	"github.com/robotelos/robotelos/voice/envconfig"
	"github.com/robotelos/robotelos/voice/gateway"
)

type fakeStore struct {
	rows  []usagestore.Row
	fails int // the first writes that fail
}

func (f *fakeStore) Insert(_ context.Context, r usagestore.Row) (bool, error) {
	f.rows = append(f.rows, r)
	if len(f.rows) <= f.fails {
		return false, errors.New("the database is down")
	}
	return true, nil
}

var at = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func call() gateway.FinishedCall {
	return gateway.FinishedCall{SourceKey: "voice/abc", AccountID: "acct-1", MemberID: "u1", AgentID: "agent-1", Environment: "prod", OccurredAt: at, Seconds: 125}
}

func TestACallBecomesARowOfSecondsWithTheVoiceProviderAndNoTokens(t *testing.T) {
	s := &fakeStore{}
	r := newRecorder(s, 3, time.Millisecond)
	if err := r.RecordCall(context.Background(), call()); err != nil {
		t.Fatal(err)
	}
	if len(s.rows) != 1 {
		t.Fatalf("%d rows written", len(s.rows))
	}
	row := s.rows[0]
	want := usagestore.Row{
		SourceKey: "voice/abc", AccountID: "acct-1", OccurredAt: at, AgentID: "agent-1", MemberID: "u1", Provider: usagestore.ProviderVoice,
		Model: usagestore.ModelVoice, TrafficClass: usagestore.TrafficLive, Status: usagestore.StatusOK, Environment: "prod", VoiceSeconds: 125,
	}
	if row != want {
		t.Fatalf("row %+v, want %+v", row, want)
	}
}

func TestAFailedWriteIsRetriedWithTheSameKeyAndGivenUpAfterTheAttempts(t *testing.T) {
	s := &fakeStore{fails: 2}
	if err := newRecorder(s, 3, time.Millisecond).RecordCall(context.Background(), call()); err != nil {
		t.Fatalf("a write that succeeds on the third try failed: %v", err)
	}
	if len(s.rows) != 3 || s.rows[0].SourceKey != s.rows[2].SourceKey {
		t.Fatalf("%d writes, want 3 with one key", len(s.rows))
	}
	down := &fakeStore{fails: 100}
	err := newRecorder(down, 3, time.Millisecond).RecordCall(context.Background(), call())
	if err == nil || len(down.rows) != 3 {
		t.Fatalf("err %v after %d writes, want an error after 3", err, len(down.rows))
	}
}

func TestAnEnvironmentThatIsNotDevStgOrProdIsNotNamed(t *testing.T) {
	s := &fakeStore{}
	c := call()
	c.Environment = "qa"
	if err := newRecorder(s, 1, time.Millisecond).RecordCall(context.Background(), c); err != nil || s.rows[0].Environment != "" {
		t.Fatalf("err %v, environment %q; want the unknown environment dropped", err, s.rows[0].Environment)
	}
}

func TestAWriteOutlivesTheContextOfTheSession(t *testing.T) {
	s := &fakeStore{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := newRecorder(s, 1, time.Millisecond).RecordCall(ctx, call()); err != nil || len(s.rows) != 1 {
		t.Fatalf("a cancelled context lost the call: %v, %d rows", err, len(s.rows))
	}
}

func TestWithoutADatabaseThereIsNoRecorderAndWithoutATokenItIsRefused(t *testing.T) {
	rec, closeFn, err := Connect(context.Background(), "", "")
	if err != nil || rec != nil || closeFn == nil {
		t.Fatalf("no database: recorder %v, err %v; want none and no error", rec, err)
	}
	closeFn()
	_, _, err = Connect(context.Background(), "postgres://voice@localhost/db", "")
	if err == nil {
		t.Fatal("a recorder without the API token was allowed: any caller could name any account")
	}
	// The error names the setting by its current name and is a configuration error: the gateway exits 2 (ADR 0045).
	if !strings.Contains(err.Error(), "ROBOTELOS_VOICE_GATEWAY_TOKEN") || envconfig.ExitStatus(err) != 2 {
		t.Fatalf("missing token: %v (exit status %d); want the name ROBOTELOS_VOICE_GATEWAY_TOKEN and exit status 2", err, envconfig.ExitStatus(err))
	}
	_, _, err = Connect(context.Background(), "::not a url::", "token")
	if err == nil {
		t.Fatal("a database URL that cannot be read was accepted")
	}
	if envconfig.ExitStatus(err) != 2 {
		t.Fatalf("unreadable database URL: %v (exit status %d); want a configuration error, exit status 2", err, envconfig.ExitStatus(err))
	}
	rec, closeFn, err = Connect(context.Background(), "postgres://voice@localhost:1/db?connect_timeout=1", "token")
	if err != nil || rec == nil {
		t.Fatalf("a well formed URL: recorder %v, err %v", rec, err)
	}
	closeFn()
}

// The deadline of the caller holds even though its cancellation does not: three attempts of 5 s do not run past it.
func TestTheWriteKeepsTheDeadlineOfTheCaller(t *testing.T) {
	r := newRecorder(slowStore{}, 3, time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	began := time.Now()
	err := r.RecordCall(ctx, gateway.FinishedCall{SourceKey: "k", AccountID: "a", OccurredAt: time.Now(), Seconds: 1})
	if err == nil {
		t.Fatal("a write that never answers succeeded")
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("the write took %v, want it to stop at the caller's deadline of 150 ms", took)
	}
}

type slowStore struct{}

func (slowStore) Insert(ctx context.Context, _ usagestore.Row) (bool, error) {
	<-ctx.Done()
	return false, ctx.Err()
}
