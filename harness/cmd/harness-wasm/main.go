// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command harness-wasm is the harness compiled to WASI. It serves the same
// runtime over stdin and stdout, for hosts such as the wazero-based wasmhost.
// Build with: GOOS=wasip1 GOARCH=wasm go build ./cmd/harness-wasm
package main

import (
	"fmt"
	"os"

	harness "github.com/robotelos/robotelos/harness/internal"
	"github.com/robotelos/robotelos/harness/operations"
)

func main() {
	runtime := harness.NewRuntime(operations.Default())
	if err := harness.ServeStdio(os.Stdin, os.Stdout, runtime); err != nil {
		fmt.Fprintln(os.Stderr, "harness-wasm:", err)
		os.Exit(1)
	}
}
