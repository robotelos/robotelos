//go:build aix || darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"fmt"
	"os"
	"syscall"
)

// Opening non-blocking closes the Lstat-to-Open FIFO race. Regular files ignore
// O_NONBLOCK; a raced FIFO opens immediately and is rejected by Stat.
func openRootedFileForRead(root *os.Root, name string) (*os.File, error) {
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open rooted file %s without blocking: %w", name, err)
	}
	return file, nil
}
