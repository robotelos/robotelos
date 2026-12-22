// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package notify

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestSimulatedAcceptsOncePerKeyAndGivesEvidence(t *testing.T) {
	var buf bytes.Buffer
	s := &Simulated{Name: "push", Log: slog.New(slog.NewTextHandler(&buf, nil))}
	ctx := context.Background()
	n := Notification{Key: "ntf_1", Channel: "push", Address: "+4915100000123", Template: TemplateUpdate, ConversationID: "conv_1", EventID: "evt_1"}
	if _, found, err := s.Lookup(ctx, "ntf_1"); err != nil || found {
		t.Fatalf("before the send: found %v, %v", found, err)
	}
	r1, err := s.Send(ctx, n)
	if err != nil || r1 == "" {
		t.Fatalf("send: %q, %v", r1, err)
	}
	r2, err := s.Send(ctx, n)
	if err != nil || r2 != r1 {
		t.Fatalf("second send of the same key: %q, %v; want %q", r2, err, r1)
	}
	if r, found, err := s.Lookup(ctx, "ntf_1"); err != nil || !found || r != r1 {
		t.Fatalf("lookup: %q %v %v", r, found, err)
	}
	if s.Sent() != 1 {
		t.Fatalf("accepted %d, want 1", s.Sent())
	}
	out := buf.String()
	if strings.Count(out, "simulated delivery") != 1 || strings.Contains(out, "+4915100000123") || !strings.Contains(out, "123") {
		t.Fatalf("log %q: want one line, the address masked", out)
	}
}

func TestMasked(t *testing.T) {
	for in, want := range map[string]string{"": "", "ab": "**", "abcd": "***d", "+4915100000123": "***********123", "Jörg-Müller": "********ler", "äöü": "**ü"} {
		if got := masked(in); got != want {
			t.Errorf("masked(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSimulatedPlaysFailures(t *testing.T) {
	calls := 0
	s := &Simulated{Name: "push", Log: slog.New(slog.DiscardHandler), Fail: func(Notification) error {
		calls++
		if calls == 1 {
			return ErrNotSent
		}
		return nil
	}}
	n := Notification{Key: "ntf_2", Address: "device-1"}
	if _, err := s.Send(context.Background(), n); err != ErrNotSent { //nolint:errorlint // the sentinel itself is returned
		t.Fatalf("first send: %v, want ErrNotSent", err)
	}
	if _, found, _ := s.Lookup(context.Background(), "ntf_2"); found {
		t.Fatal("a failed send was recorded")
	}
	if _, err := s.Send(context.Background(), n); err != nil || s.Sent() != 1 {
		t.Fatalf("second send: %v, sent %d", err, s.Sent())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Send(ctx, Notification{Key: "ntf_3"}); err != ErrNotSent { //nolint:errorlint // the sentinel itself is returned
		t.Fatalf("send on a cancelled context: %v", err)
	}
}
