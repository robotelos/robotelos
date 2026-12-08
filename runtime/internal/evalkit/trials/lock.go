// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/robotelos/robotelos/runtime/internal/filelock"
)

// ErrLocked is returned when another runner holds the job directory.
var ErrLocked = errors.New("the job directory is in use by another runner")

// DirLock is the lock of a job directory: one runner at a time. It is an operating-system lock on
// the file DIR/lock (see package filelock), so the kernel lets go of it when the process ends,
// however it ends. The file itself stays behind after a crash and blocks nobody.
type DirLock struct{ l *filelock.Lock }

// Lock takes the lock of dir, creating the directory if need be, without waiting. It returns
// ErrLocked if another process holds it.
func Lock(dir string) (*DirLock, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create the job directory: %w", err)
	}
	path := filepath.Join(dir, "lock")
	l, err := filelock.Try(path)
	if err != nil {
		if errors.Is(err, filelock.ErrHeld) {
			return nil, fmt.Errorf("%w: %s", ErrLocked, path)
		}
		return nil, fmt.Errorf("lock the job directory: %w", err)
	}
	return &DirLock{l: l}, nil
}

// LockExisting is Lock for a directory that must be there already: it creates no directory.
func LockExisting(dir string) (*DirLock, error) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, refuse("%s holds no job (it is not a directory)", dir)
	}
	return Lock(dir)
}

// Release gives the lock up. It is safe to call twice.
func (l *DirLock) Release() error {
	if l == nil {
		return nil
	}
	if err := l.l.Release(); err != nil {
		return fmt.Errorf("release the job directory lock: %w", err)
	}
	return nil
}
