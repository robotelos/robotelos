//go:build !devtools

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

// loadDevStore reads nothing: a release build cannot slow its store, whatever its environment
// says. This file is not linted (the lint runs with -tags devtools).
func loadDevStore(func(string) string) (devStore, error) { return devStore{}, nil }
