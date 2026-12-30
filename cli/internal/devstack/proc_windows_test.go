// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package devstack

import (
	"testing"

	"golang.org/x/sys/windows"
)

func unsupportedLinkErr() error { return windows.ERROR_NOT_SUPPORTED }

func TestOnWindowsSharingErrorsAreRetriedAndOthersAreNot(t *testing.T) {
	for _, e := range []error{windows.ERROR_ACCESS_DENIED, windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION} {
		calls := 0
		_ = retryFS(func() error { calls++; return e })
		if calls < 2 {
			t.Fatalf("%v: %d calls, want retries", e, calls)
		}
	}
	for _, e := range []error{windows.ERROR_ALREADY_EXISTS, windows.ERROR_FILE_NOT_FOUND, windows.ERROR_FILE_EXISTS} {
		calls := 0
		_ = retryFS(func() error { calls++; return e })
		if calls != 1 {
			t.Fatalf("%v: %d calls, want 1", e, calls)
		}
	}
}

func TestWindowsHardLinkUnsupportedErrors(t *testing.T) {
	for _, e := range []error{windows.ERROR_INVALID_FUNCTION, windows.ERROR_NOT_SUPPORTED} {
		if !hardLinkUnsupported(e) {
			t.Fatalf("%v must count as unsupported", e)
		}
	}
	if hardLinkUnsupported(windows.ERROR_ALREADY_EXISTS) {
		t.Fatal("already exists is not 'unsupported'")
	}
}
