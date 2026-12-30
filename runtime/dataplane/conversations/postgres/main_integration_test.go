//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"testing"

	"go.uber.org/goleak"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// A leaked goroutine after the whole suite means a server, store, listener or
// proxy was not closed. The child process of the process-fault tests re-runs this
// binary and never returns from its helper test, so it is not checked.
// On Windows the Docker client behind Testcontainers talks over a named pipe, and go-winio keeps one
// I/O completion goroutine for the life of the process; it is not ours to close.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(withPostgres{m}, goleak.IgnoreAnyFunction("github.com/Microsoft/go-winio.ioCompletionProcessor"))
}

// withPostgres runs the tests with the PostgreSQL of this binary, which is terminated before
// goleak looks for goroutines that are still running.
type withPostgres struct{ m *testing.M }

func (w withPostgres) Run() int { return pgtest.Run(w.m) }
