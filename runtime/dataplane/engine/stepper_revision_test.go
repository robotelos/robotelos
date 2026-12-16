// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

// A call settled for lack of an effective revision has a refusal text, so the run goes on; the text names no URL and
// no secret.
func TestACallWithoutARevisionHasARefusalText(t *testing.T) {
	text, ok := refusalText[steps.ReasonNoRevision]
	if !ok || text == "" {
		t.Fatalf("no refusal text for %q", steps.ReasonNoRevision)
	}
	for _, word := range []string{"http", "/", "secret", "sha256"} {
		if strings.Contains(text, word) {
			t.Errorf("the refusal %q contains %q", text, word)
		}
	}
}
