//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationapp

import (
	"os"
	"testing"

	"go.uber.org/goleak"

	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

// On Windows go-winio, which the Docker client behind Testcontainers uses, keeps one goroutine for the life of the process.
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(withPostgres{m}, goleak.IgnoreAnyFunction("github.com/Microsoft/go-winio.ioCompletionProcessor"))
}

// binaryDir is the directory of the built binary of the process. It is made on first use and removed here, because goleak ends the
// process and a Cleanup of a test would be too early for a binary that later tests use.
var binaryDir string

// withPostgres stops the PostgreSQL of this binary and removes the built binary before goleak looks.
type withPostgres struct{ m *testing.M }

func (w withPostgres) Run() int {
	code := pgtest.Run(w.m)
	if binaryDir != "" {
		_ = os.RemoveAll(binaryDir)
	}
	return code
}
