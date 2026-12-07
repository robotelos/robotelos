// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/narrator"
)

func TestTheAcceptanceFactCarriesNoRequestSoTheNarratorCannotPromiseIt(t *testing.T) {
	f := workAccepted("w1")
	if f.ID != "w1" || f.Kind != narrator.KindWorkAccepted {
		t.Fatalf("the fact is the narrator's work.accepted under the given id: %+v", f)
	}
	if len(f.Data) != 0 {
		t.Errorf("the plan has not been checked yet; the fact must say only that work started: %v", f.Data)
	}
}
