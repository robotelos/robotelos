// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package usagestore

import (
	"context"
	"testing"
	"time"
)

func valid() Row {
	return Row{SourceKey: "t/1/1", AccountID: "a", OccurredAt: time.Now(), Provider: "p", Model: "m", TrafficClass: TrafficLive, Status: StatusOK}
}

func TestARowThatCannotBeAttributedIsRefusedBeforeAnyWrite(t *testing.T) {
	for name, mut := range map[string]func(*Row){
		"no source key":            func(r *Row) { r.SourceKey = "" },
		"no account":               func(r *Row) { r.AccountID = "" },
		"no time":                  func(r *Row) { r.OccurredAt = time.Time{} },
		"no provider":              func(r *Row) { r.Provider = "" },
		"no model":                 func(r *Row) { r.Model = "" },
		"an unknown environment":   func(r *Row) { r.Environment = "qa" },
		"the local environment":    func(r *Row) { r.Environment = "local" },
		"negative call seconds":    func(r *Row) { r.VoiceSeconds = -1 },
		"a voice call with tokens": func(r *Row) { r.VoiceSeconds = 60; r.InputTokens = 1 },
	} {
		r := valid()
		mut(&r)
		if err := r.validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := valid().validate(); err != nil {
		t.Errorf("a complete row was refused: %v", err)
	}
}

func TestAKnownEnvironmentOrNoneIsAccepted(t *testing.T) {
	for _, env := range []string{"", EnvDev, EnvStg, EnvProd} {
		r := valid()
		r.Environment = env
		if err := r.validate(); err != nil {
			t.Errorf("environment %q refused: %v", env, err)
		}
	}
}

func TestConstructorsRefuseANilPool(t *testing.T) {
	if _, err := NewWriter(nil); err == nil {
		t.Error("NewWriter(nil) succeeded")
	}
	if _, err := NewReader(nil); err == nil {
		t.Error("NewReader(nil) succeeded")
	}
}

func TestBatchSizeIsBounded(t *testing.T) {
	rd := &Reader{}
	for _, n := range []int{0, -1, MaxBatch + 1} {
		if _, err := rd.Unreported(context.Background(), n); err == nil {
			t.Errorf("limit %d accepted", n)
		}
	}
	if n, err := rd.MarkReported(context.Background(), nil); err != nil || n != 0 {
		t.Errorf("marking nothing = %d, %v", n, err)
	}
}

func TestALimitStateThatCannotBeStoredIsRefusedBeforeAnyWrite(t *testing.T) {
	at := time.Now()
	for name, s := range map[string]LimitState{
		"no time":       {Limits: nil},
		"no account":    {ComputedAt: at, Limits: []Limit{{}}},
		"a bad reason":  {ComputedAt: at, Limits: []Limit{{AccountID: "a", Reason: "angry"}}},
		"a doubled one": {ComputedAt: at, Limits: []Limit{{AccountID: "a"}, {AccountID: "a"}}},
	} {
		if err := s.validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := LimitState{ComputedAt: at, Limits: []Limit{{AccountID: "a", Reason: ReasonSuspended}, {AccountID: "b", BlockedMembers: []string{"u"}}}}
	if err := ok.validate(); err != nil {
		t.Errorf("a complete state was refused: %v", err)
	}
	if _, err := NewLimitsWriter(nil); err == nil {
		t.Error("a nil pool was accepted by the writer")
	}
	if _, err := NewLimitsReader(nil); err == nil {
		t.Error("a nil pool was accepted by the reader")
	}
}

func TestAVoiceCallIsARowOfSecondsAndNothingElse(t *testing.T) {
	r := valid()
	r.Provider, r.Model = ProviderVoice, ModelVoice
	r.InputTokens, r.OutputTokens, r.CachedInputTokens, r.ReasoningTokens = 0, 0, 0, 0
	r.VoiceSeconds = 125
	if err := r.validate(); err != nil {
		t.Fatalf("a voice call was refused: %v", err)
	}
	if !r.IsVoice() {
		t.Fatal("a row with seconds is not a voice call")
	}
	// A row without seconds is a model call, whatever its provider says.
	r.VoiceSeconds = 0
	if r.IsVoice() {
		t.Fatal("a row without seconds is a voice call")
	}
}
