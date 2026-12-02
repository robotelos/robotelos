// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package retention

import (
	"testing"
	"time"
)

func TestNewAppliesDefaults(t *testing.T) {
	p, err := New(nil, Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.BatchSize != 100 || p.cfg.Interval != time.Minute || p.cfg.LockTimeout != 5*time.Second {
		t.Fatalf("defaults = %+v", p.cfg)
	}
	if p.cfg.ReceiptTTL != 30*24*time.Hour {
		t.Fatalf("ReceiptTTL = %s, want 30 days", p.cfg.ReceiptTTL)
	}
	if p.cfg.TurnTTL != p.cfg.ReceiptTTL+24*time.Hour {
		t.Fatalf("TurnTTL = %s, want one day past the receipt window", p.cfg.TurnTTL)
	}
	if p.log == nil {
		t.Fatal("a nil logger must fall back to the default logger")
	}
}

func TestNewKeepsExplicitValues(t *testing.T) {
	p, err := New(nil, Config{BatchSize: 7, ReceiptTTL: time.Hour, TurnTTL: 2 * time.Hour, Interval: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.BatchSize != 7 || p.cfg.ReceiptTTL != time.Hour || p.cfg.TurnTTL != 2*time.Hour || p.cfg.Interval != time.Second {
		t.Fatalf("cfg = %+v", p.cfg)
	}
}

// A retried command must be stopped by its receipt before the turn's unique key is
// needed, so the turn must outlive the receipt. ADR 0004 and the README state this.
func TestNewRejectsTurnsThatExpireBeforeReceipts(t *testing.T) {
	_, err := New(nil, Config{ReceiptTTL: 48 * time.Hour, TurnTTL: 24 * time.Hour}, nil)
	if err == nil {
		t.Fatal("New accepted a TurnTTL shorter than ReceiptTTL")
	}
}
