// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reconcile_test

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/reconcile"
)

func TestProductionIsServedByProdFleetsAndEverythingElseByNonprod(t *testing.T) {
	for env, want := range map[string]string{"prod": "prod", "dev": "nonprod", "stg": "nonprod", "": "nonprod", "production": "nonprod"} {
		if got := reconcile.FleetClass(env); got != want {
			t.Errorf("FleetClass(%q) = %q, want %q", env, got, want)
		}
	}
	if _, err := reconcile.New(nil); err == nil {
		t.Fatal("a nil pool was accepted")
	}
}
