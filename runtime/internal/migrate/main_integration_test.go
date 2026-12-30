//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package migrate_test

import (
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

var usesExternalTestDatabase = os.Getenv("ROBOTELOS_TEST_DATABASE_URL") != ""

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }
