// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package auth

import "testing"

func TestSafeNextPathKeepsOnlyPathsOnThisSite(t *testing.T) {
	for _, next := range []string{"/", "/workspace/acme/deployments", "/workspace/acme?tab=tools", "/a/b#top"} {
		if got := safeNextPath(next); got != next {
			t.Errorf("safeNextPath(%q) = %q, want it unchanged", next, got)
		}
	}
	for _, next := range []string{
		"", "workspace", "https://evil.example/", "//evil.example/x", `/\evil.example/x`, `\\evil.example`,
		"/ok\r\nSet-Cookie: x=y", "/\t/evil.example", "///evil.example", "javascript:alert(1)",
		"/ ", "/\x00",
	} {
		if got := safeNextPath(next); got != "/" {
			t.Errorf("safeNextPath(%q) = %q, want %q", next, got, "/")
		}
	}
}
