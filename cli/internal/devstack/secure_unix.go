// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package devstack

import (
	"fmt"
	"os"
)

// restrictFile makes a file readable and writable by its owner only (0600).
func restrictFile(path string) error {
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("set permissions on %s: %w", path, err)
	}
	return nil
}

// restrictDir makes a directory usable by its owner only (0700), also when it existed with a wider mode.
func restrictDir(path string) error {
	if err := os.Chmod(path, 0o700); err != nil {
		return fmt.Errorf("set permissions on %s: %w", path, err)
	}
	return nil
}
