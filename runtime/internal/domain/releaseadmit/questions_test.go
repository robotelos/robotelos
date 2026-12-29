// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

func TestTheQuestionLimitIsReadOrRefusedByName(t *testing.T) {
	for behavior, want := range map[string]time.Duration{
		`{}`:                                          0,
		`{"questions":null}`:                          0,
		`{"questions":{}}`:                            0,
		`{"compaction":"on"}`:                         0,
		`{"questions":{"maxOpenSeconds":60}}`:         time.Minute,
		`{"questions":{"maxOpenSeconds":7200}}`:       2 * time.Hour,
		`{"questions":{"maxOpenSeconds":2592000}}`:    30 * 24 * time.Hour,
		`{"questions":{"maxOpenSeconds":0}}`:          -1,
		`{"questions":{"maxOpenSeconds":-5}}`:         -1,
		`{"questions":{"maxOpenSeconds":90.5}}`:       -1,
		`{"questions":{"maxOpenSeconds":2592001}}`:    -1,
		`{"questions":{"maxOpenSeconds":"two days"}}`: -1,
		`{"questions":{"maxOpenHours":2}}`:            -1,
		`{"questions":7200}`:                          -1,
	} {
		var b map[string]any
		if err := json.Unmarshal([]byte(behavior), &b); err != nil {
			t.Fatal(err)
		}
		got, err := releaseadmit.QuestionLimit(b)
		switch {
		case want >= 0 && (err != nil || got != want):
			t.Errorf("%s: %s, %v, want %s", behavior, got, err, want)
		case want < 0 && (err == nil || !strings.Contains(err.Error(), "questions")):
			t.Errorf("%s: %s, %v, want a refusal that names the field", behavior, got, err)
		}
	}
}
