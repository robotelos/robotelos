// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package fleet

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func replaceFile(source, destination string) error {
	sourcePath, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return fmt.Errorf("convert the source path: %w", err)
	}
	destinationPath, err := windows.UTF16PtrFromString(destination)
	if err != nil {
		return fmt.Errorf("convert the destination path: %w", err)
	}
	if err := windows.MoveFileEx(sourcePath, destinationPath, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return fmt.Errorf("replace the file: %w", err)
	}
	return nil
}
