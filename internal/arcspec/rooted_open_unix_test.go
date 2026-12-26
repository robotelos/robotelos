//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestOpenRootedFIFOIsNonblocking(t *testing.T) {
	rootPath := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(rootPath, "raced.md"), 0o600); err != nil {
		t.Skipf("FIFO creation is unavailable: %v", err)
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("close rooted test directory: %v", err)
		}
	})
	done := make(chan error, 1)
	go func() {
		file, err := openRootedFileForRead(root, "raced.md")
		if err == nil {
			info, statErr := file.Stat()
			_ = file.Close()
			if statErr != nil {
				err = statErr
			} else if info.Mode().IsRegular() {
				err = os.ErrInvalid
			}
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("nonblocking FIFO open failed: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("FIFO open blocked")
	}
}
