// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build !windows

package devstack

import (
	"syscall"
	"testing"
)

func unsupportedLinkErr() error { return syscall.EPERM }

func TestOnUnixNothingIsRetried(t *testing.T) {
	for _, e := range []error{syscall.EACCES, syscall.EBUSY, syscall.EPERM} {
		calls := 0
		_ = retryFS(func() error { calls++; return e })
		if calls != 1 {
			t.Fatalf("%v: %d calls, want 1", e, calls)
		}
	}
}

func TestUnixHardLinkUnsupportedErrors(t *testing.T) {
	for _, e := range []error{syscall.EPERM, syscall.EXDEV, syscall.EOPNOTSUPP, syscall.ENOTSUP} {
		if !hardLinkUnsupported(e) {
			t.Fatalf("%v must count as unsupported", e)
		}
	}
	if hardLinkUnsupported(syscall.EEXIST) || hardLinkUnsupported(syscall.ENOENT) {
		t.Fatal("other errors are not 'unsupported'")
	}
}
