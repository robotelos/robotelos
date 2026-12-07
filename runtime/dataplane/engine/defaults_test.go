// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"database/sql"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

type defModel struct{ Model }

type defCatalog struct{ taskplanner.Catalog }

type defPolicy struct{ taskplanner.Policy }

func TestTheEngineDefaultsItsTimeLimits(t *testing.T) {
	e, err := New(Config{DB: &sql.DB{}, Owner: "o", Model: defModel{}, Catalog: defCatalog{}, Policy: defPolicy{}})
	if err != nil {
		t.Fatal(err)
	}
	if e.cfg.Lease != 75*time.Second || e.cfg.ModelTimeout != 60*time.Second || e.cfg.AbandonPoll != 500*time.Millisecond || e.cfg.Poll != 100*time.Millisecond {
		t.Errorf("lease %s, model timeout %s, abandon poll %s, poll %s", e.cfg.Lease, e.cfg.ModelTimeout, e.cfg.AbandonPoll, e.cfg.Poll)
	}
}
