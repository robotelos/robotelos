// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reportstore_test

import (
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/reportstore"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/reportstore/reportstoretest"
)

func TestTheMemoryStorePassesTheConformanceSuite(t *testing.T) {
	reportstoretest.Run(t, func(_ *testing.T, now func() time.Time) reportstore.Store { return reportstore.NewMemory(now) })
}
