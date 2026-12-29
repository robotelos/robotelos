// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !race

package wasmhost

import "github.com/tetratelabs/wazero"

func newRuntimeConfig() wazero.RuntimeConfig {
	return wazero.NewRuntimeConfig()
}
