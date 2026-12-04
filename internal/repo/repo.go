// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package repo locates the repository root for tests and test-support code, so
// they do not count "../.." and a directory move does not touch them.
package repo

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const modulePath = "github.com/robotelos/robotelos"

// startDir is the working directory at process start. Tests that change the
// directory later still resolve the same root.
var startDir, startErr = os.Getwd()

var (
	once     sync.Once
	rootPath string
	rootErr  error
)

// Root returns the directory whose go.mod declares the platform module. The
// search starts at the working directory of process start.
func Root() (string, error) {
	once.Do(func() {
		if startErr != nil {
			rootErr = fmt.Errorf("repo root: working directory: %w", startErr)
			return
		}
		rootPath, rootErr = findRoot(startDir)
	})
	return rootPath, rootErr
}

// Path joins elem to the repository root and fails the test when the root is unknown.
func Path(tb testing.TB, elem ...string) string {
	tb.Helper()
	root, err := Root()
	if err != nil {
		tb.Fatalf("%v", err)
	}
	return filepath.Join(append([]string{root}, elem...)...)
}

// findRoot walks up from start to the first directory whose go.mod declares the platform module.
func findRoot(start string) (string, error) {
	dir := start
	for {
		ok, err := declaresModule(filepath.Join(dir, "go.mod"))
		if err != nil {
			return "", err
		}
		if ok {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("repo root: no go.mod for module %s at or above %s", modulePath, start)
		}
		dir = parent
	}
}

func declaresModule(file string) (bool, error) {
	f, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("repo root: %w", err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "//")
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "module" {
			return strings.Trim(fields[1], `"`) == modulePath, nil
		}
	}
	if err := sc.Err(); err != nil {
		return false, fmt.Errorf("repo root: read %s: %w", file, err)
	}
	return false, nil
}
