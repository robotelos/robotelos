// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"

	backlogv1 "github.com/robotelos/robotelos/architecture/backlog/v1"
)

const maxBacklogFileBytes = 1 << 20

// readBacklogFile reads a catalog or schema file of the repository. Where the
// repository has no file of that name, the standard one of the CLI applies. A
// file that is there but cannot be read is an error, never replaced silently.
func readBacklogFile(path string) ([]byte, error) {
	file, err := openRegularFileNoSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		if standard, standardErr := backlogv1.Files.ReadFile(filepath.Base(path)); standardErr == nil {
			return standard, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxBacklogFileBytes+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > maxBacklogFileBytes {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, maxBacklogFileBytes)
	}
	return data, nil
}
