// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package trials

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func replaceFile(source, destination string) error {
	if err := os.Rename(source, destination); err != nil {
		return fmt.Errorf("rename %q to %q: %w", source, destination, err)
	}
	return nil
}

func renameDir(source, destination string) error {
	if err := os.Rename(source, destination); err != nil {
		return fmt.Errorf("rename directory %q to %q: %w", source, destination, err)
	}
	return nil
}

// syncDir flushes the directory entry of a renamed file. Some file systems cannot sync a directory
// (EINVAL); the rename is then as durable as that file system makes it.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open directory %q: %w", dir, err)
	}
	err = d.Sync()
	if err != nil {
		err = fmt.Errorf("sync directory %q: %w", dir, err)
	}
	if closeErr := d.Close(); err == nil {
		if closeErr != nil {
			err = fmt.Errorf("close directory %q: %w", dir, closeErr)
		}
	}
	if errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return err
}
