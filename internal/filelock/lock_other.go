// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !unix && !windows

package filelock

import (
	"errors"
	"os"
)

func lockFile(*os.File) error   { return errors.New("no file lock on this operating system") }
func unlockFile(*os.File) error { return nil }
