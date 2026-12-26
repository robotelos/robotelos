// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isRefused says whether a dial failed because nobody listens. Windows' syscall.ECONNREFUSED is an invented value that
// does not match what a socket returns.
func isRefused(err error) bool { return errors.Is(err, windows.WSAECONNREFUSED) }
