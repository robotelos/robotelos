// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package arcspec contains the development tools of the architecture specification.
package arcspec

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"strings"
)

func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return output, nil
}

func bytesSplitNUL(data []byte) [][]byte {
	var records [][]byte
	start := 0
	for i, b := range data {
		if b == 0 {
			records = append(records, data[start:i])
			start = i + 1
		}
	}
	if start < len(data) {
		records = append(records, data[start:])
	}
	return records
}

func isLocalSlashPath(value string) bool {
	return value != "" && !strings.Contains(value, "\\") && !strings.ContainsRune(value, 0) &&
		!path.IsAbs(value) && path.Clean(value) == value && value != "." && !strings.HasPrefix(value, "../")
}
