// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package filelock is an operating-system lock on a file (LockFileEx on Windows, flock elsewhere). The kernel lets go of it when the
// process ends, however it ends. Each Try opens its own handle, so two holders in one process exclude each other too.
package filelock

import (
	"errors"
	"fmt"
	"os"
)

// ErrHeld is returned by Try when another holder has the lock.
var ErrHeld = errors.New("held")

// Lock is a held file lock.
type Lock struct{ f *os.File }

// Try opens path (creating it, mode 0600) and takes the lock without waiting. It returns an error that wraps ErrHeld when another holder
// has it. The file stays behind after Release and blocks nobody.
func Try(path string) (*Lock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		if errors.Is(err, ErrHeld) {
			return nil, fmt.Errorf("%s: %w", path, ErrHeld)
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return &Lock{f: f}, nil
}

// Release gives the lock up. It is safe to call twice.
func (l *Lock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	f := l.f
	l.f = nil
	err := unlockFile(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}
