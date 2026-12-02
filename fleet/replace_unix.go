// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package fleet

import (
	"fmt"
	"os"
)

func replaceFile(source, destination string) error {
	if err := os.Rename(source, destination); err != nil {
		return fmt.Errorf("rename %q to %q: %w", source, destination, err)
	}
	return nil
}
