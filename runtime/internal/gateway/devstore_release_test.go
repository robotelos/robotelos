//go:build !devtools

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import "testing"

// A release build cannot be slowed: whatever ROBOTELOS_DEVTOOLS_STORE_DELAY says, also nonsense, the
// store gets no option and the configuration loads as without it. internal/architecture checks
// that no release file holds the setter.
func TestAReleaseBuildIgnoresTheStoreDelay(t *testing.T) {
	for _, value := range []string{"update=250ms", "view=10s", "create=1ms", "nonsense", "update=1h"} {
		t.Setenv("ROBOTELOS_DEVTOOLS_STORE_DELAY", value)
		m := valid()
		m["ROBOTELOS_DEVTOOLS_STORE_DELAY"] = value
		cfg, err := LoadConfig(env(m))
		if err != nil {
			t.Errorf("%q: %v", value, err)
		}
		if cfg.devStore.options != nil || cfg.devStore.operation != "" || cfg.devStore.delay != 0 {
			t.Errorf("%q: %+v", value, cfg.devStore)
		}
	}
}
