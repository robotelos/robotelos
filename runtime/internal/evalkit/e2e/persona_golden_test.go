// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// A job is resumed and regraded by these digests: a field a spec does not use must not change them. The trials digest is the
// sha256 of the spec in JSON (trials.digestsOf).
func TestTheDigestsOfACommittedSpecDoNotChange(t *testing.T) {
	for file, want := range map[string][2]string{
		"testdata/specs/reserve-table-en.json":            {"d1:237a9119f73c2e1e906ba9c71acdcf466591be91eeec3e1482cad82ea5148417", "823a9f804c4dbca675e825c38db6b76943fd53289a6aa5c3438422e9d1b9ec94"},
		"testdata/model-user/reserve-table-model-en.json": {"d1:ba105bc0760b97d5be2c5fc8d17b8d222ddac57845545c85e859b4ce64dbd4ac", "1fd8633a2432fbd217c674eef709ad524b6789428e813d1071683c5e4d26967c"},
	} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		s, err := evals.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(plain)
		if got := [2]string{e2e.DrivingDigest(s), hex.EncodeToString(sum[:])}; got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}
