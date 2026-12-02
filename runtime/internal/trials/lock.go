// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrLocked is returned when another runner holds the job directory.
var ErrLocked = errors.New("the job directory is in use by another runner")

// DirLock is the lock of a job directory: one runner at a time. It is an operating-system lock on
// the file DIR/lock (LockFileEx on Windows, flock elsewhere), so the kernel lets go of it when the
// process ends, however it ends. The file itself stays behind after a crash and blocks nobody.
type DirLock struct{ f *os.File }

// Lock takes the lock of dir, creating the directory if need be, without waiting. It returns
// ErrLocked if another process holds it.
func Lock(dir string) (*DirLock, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create the job directory: %w", err)
	}
	path := filepath.Join(dir, "lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		if errors.Is(err, errHeld) {
			return nil, fmt.Errorf("%w: %s", ErrLocked, path)
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return &DirLock{f: f}, nil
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

// errHeld is what lockFile returns when the lock is taken by another holder.
var errHeld = errors.New("held")
