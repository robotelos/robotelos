// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build race

package wasmhost

import "github.com/tetratelabs/wazero"

// Race instrumentation makes native compilation of the full Go WASI module
// exceed go test's default timeout. The interpreter exercises the same WASI
// transport contract in the race suite; ordinary conformance runs use the
// default runtime configuration, which selects a compiler where supported and
// falls back to the interpreter on other hosts.
func newRuntimeConfig() wazero.RuntimeConfig {
	return wazero.NewRuntimeConfigInterpreter()
}
