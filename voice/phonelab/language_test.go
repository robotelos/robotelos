// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package phonelab

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/voice"
)

var _ voice.Notice = (*labNotice)(nil)

func TestTheLabNoticeRefusesAnotherLanguageBeforeAnythingPlays(t *testing.T) {
	w := &world{}
	lab, _ := testLab(t, w)
	c := lab.newCall(sharedRequest())
	c.room = w
	err := (&labNotice{call: c}).Give(t.Context(), "de")
	if err == nil || !strings.Contains(err.Error(), `phonelab: the notice is in "en", not "de"`) {
		t.Fatalf("give: %v", err)
	}
	if steps := w.steps(); len(steps) != 0 {
		t.Errorf("steps %v", steps)
	}
}
