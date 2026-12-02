// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package operations holds the operations shipped with the reference harness.
// The same set is used by the harness process, the WASI module, and the
// conformance suite so every transport runs identical behaviour.
package operations

import (
	"errors"

	harness "github.com/robotelos/robotelos/harness/internal"
)

// Default returns the reference operation set.
func Default() map[string]harness.Operation {
	return map[string]harness.Operation{
		// lookup echoes the query back as the result value.
		"lookup": func(input map[string]any) (map[string]any, error) {
			return map[string]any{"value": input["query"]}, nil
		},
		// fail always fails, to exercise the FAILED receipt path.
		"fail": func(map[string]any) (map[string]any, error) {
			return nil, errors.New("operation failed on purpose")
		},
	}
}
