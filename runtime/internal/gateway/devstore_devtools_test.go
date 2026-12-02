//go:build devtools

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"strings"
	"testing"
	"time"
)

func delayed(value string) (Config, error) {
	m := valid()
	m["ROBOTELOS_DEVTOOLS_STORE_DELAY"] = value
	return LoadConfig(env(m))
}

func TestADevtoolsBuildReadsTheStoreDelay(t *testing.T) {
	for value, want := range map[string]struct {
		operation string
		delay     time.Duration
	}{
		"update=250ms": {"update", 250 * time.Millisecond},
		"view=10s":     {"view", 10 * time.Second},
		"create=1ns":   {"create", time.Nanosecond},
	} {
		cfg, err := delayed(value)
		if err != nil {
			t.Fatalf("%q: %v", value, err)
		}
		if d := cfg.devStore; d.operation != want.operation || d.delay != want.delay || len(d.options) != 1 {
			t.Errorf("%q: %+v", value, d)
		}
	}
	cfg, err := delayed("")
	if err != nil || cfg.devStore.options != nil || cfg.devStore.operation != "" {
		t.Errorf("unset: %+v %v", cfg.devStore, err)
	}
}

func TestADevtoolsBuildRefusesABadStoreDelay(t *testing.T) {
	for _, value := range []string{
		"update", "=1s", "update=", "claim_turn=1s", "delete=1s", "Update=1s", "update=0s", "update=-1s", "update=10001ms",
		"update=soon", "update=5", "update=1s=2s", "update=1s,view=1s", " ",
	} {
		if _, err := delayed(value); err == nil || !strings.Contains(err.Error(), "ROBOTELOS_DEVTOOLS_STORE_DELAY") {
			t.Errorf("%q: %v", value, err)
		}
	}
}
