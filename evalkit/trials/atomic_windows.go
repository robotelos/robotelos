// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package trials

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"golang.org/x/sys/windows"
)

// replaceRetries is how often a rename that fails with a sharing violation is tried again: a virus
// scanner or an indexer may hold the file for a few milliseconds.
const replaceRetries = 50

func replaceFile(source, destination string) error {
	return moveFile(source, destination, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

// renameDir renames a directory to a name that is not taken (a directory cannot be moved with
// MOVEFILE_REPLACE_EXISTING). A scanner that holds a file inside it answers with access denied.
func renameDir(source, destination string) error {
	return moveFile(source, destination, windows.MOVEFILE_WRITE_THROUGH, windows.ERROR_ACCESS_DENIED)
}

func moveFile(source, destination string, flags uint32, alsoBusy ...error) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return fmt.Errorf("convert the source path: %w", err)
	}
	to, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return fmt.Errorf("convert the destination path: %w", err)
	}
	for attempt := 0; ; attempt++ {
		err = windows.MoveFileEx(from, to, flags)
		if err == nil {
			return nil
		}
		busy := errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION) ||
			slices.ContainsFunc(alsoBusy, func(target error) bool { return errors.Is(err, target) })
		if attempt >= replaceRetries || !busy {
			return fmt.Errorf("move the file: %w", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// syncDir does nothing: MOVEFILE_WRITE_THROUGH returns after the move is on disk.
func syncDir(string) error { return nil }
