// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"log/slog"
	"slices"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/conversations/postgres"
)

// devStore is what a build with the tag devtools adds to the conversation store, to slow one of
// its operations on purpose (docs/architecture/benchmarks.md, "Judging a run"). It is read by
// loadDevStore, which in a release build reads nothing and returns the zero value.
type devStore struct {
	options   []postgres.Option
	operation string // the slowed operation, empty without one
	delay     time.Duration
}

// storeOptions are the options of the store with what devtools adds, which it says aloud.
func (d devStore) storeOptions(logger *slog.Logger, options ...postgres.Option) []postgres.Option {
	if d.operation != "" {
		logger.Warn("devtools: a store operation is slowed on purpose", "operation", d.operation, "delay", d.delay.String())
	}
	return slices.Concat(options, d.options)
}
