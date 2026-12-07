// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releases_test

import (
	"bytes"
	"testing"
)

// The compiled artifact is what an existing release holds and its digest names. The digest was taken before the API message
// of an agent release was merged; a change of names in the API must not move it. The one move so far is the platform rename (the apiVersion moved to robotelos.io/v1), which changes the bytes of every newly compiled artifact; releases already stored keep their own bytes and digest.
func TestTheArtifactOfAReleaseKeepsItsDigest(t *testing.T) {
	const golden = "sha256:c37b57c9ec04f925edc84f38ba3fffd0e61ed7f06b726ffb737ace9d840557cc"
	a := mustCompile(t, baseSource())
	if a.Digest != golden {
		t.Fatalf("digest = %s, want %s\n%s", a.Digest, golden, a.Bytes)
	}
	for _, kept := range []string{`"kind":"AgentRelease"`, `"versionId":"av-9"`} {
		if !bytes.Contains(a.Bytes, []byte(kept)) {
			t.Errorf("the artifact lost %s: %s", kept, a.Bytes)
		}
	}
}
